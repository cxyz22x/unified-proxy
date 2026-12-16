// Package nvidia provides the NVIDIA playground backend using the actual nvidia-playgroud-go codebase.
//go:build nvidia
package nvidia

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/captcha"
	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/captchatls"
	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/hcaptcha"
	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/models"
	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/provider/nvidia"
	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/waftoken"
	"github.com/cxyz22x/unified-proxy/internal/jsExecutor"

	tlsclient "github.com/bogdanfinn/tls-client"
	tlsprofiles "github.com/bogdanfinn/tls-client/profiles"

	"github.com/cxyz22x/unified-proxy/internal/backend"
	"github.com/cxyz22x/unified-proxy/internal/protocol"
	
	clipexec "github.com/router-for-me/CLIProxyAPI/v7/sdk/cliproxy/executor"
	sdktranslator "github.com/router-for-me/CLIProxyAPI/v7/sdk/translator"
)

func init() {
	backend.Register("nvidia", New)
}

func New() backend.Backend {
	return &NvidiaBackend{
		// Defaults matching nvidia-playgroud-go cmd/serve
		autoCaptcha:  true,
		poolSize:     3,
		poolWorkers:  1,
		poolTTL:      90 * time.Second,
		poolIdle:     3 * time.Minute,
		captchaWait:  30 * time.Second,
		coalesceMs:   16,
		maxInflight:  8,
		inflightWait: 30 * time.Second,
		modelRefresh: 6 * time.Hour,
		modelCache:   "models_cache.json",
	}
}

func (b *NvidiaBackend) Name() string { return "nvidia" }

func (b *NvidiaBackend) Init(ctx context.Context, config map[string]any) error {
	// Parse config first
	b.parseConfig(config)

	// Initialize shared components
	if err := b.InitShared(ctx); err != nil {
		return err
	}

	// Desktop-specific: Initialize v8go JSExecutor for WAF token extraction and hCaptcha hsw
	var err error
	b.jsExecutor, err = NewV8goExecutor()
	if err != nil {
		log.Printf("JSExecutor init failed: %v (WAF token extraction will use fallback)", err)
	} else {
		waftoken.SetJSExecutor(b.jsExecutor)
		log.Printf("JSExecutor initialized for WAF token extraction")
	}

	// Desktop-specific: Setup proxy for waftoken package
	waftoken.SetProxy(b.captchaProxy.String())
	models.RegisterMinter(waftoken.Mint)
	log.Printf("model catalog: auto WAF token minting enabled (proxy=%v)", b.captchaProxy != nil)

	// Desktop-specific: Load cached models
	b.loadModelCache()

	// Create captcha pool if auto mode
	b.createCaptchaPool()

	// Create NVIDIA executor
	b.createExecutor()

	b.started = true
	log.Printf("NVIDIA backend initialized (auto_captcha=%v pool_size=%d coalesce_ms=%d max_inflight=%d)",
		b.autoCaptcha, b.poolSize, b.coalesceMs, b.maxInflight)
	return nil
}


func (b *NvidiaBackend) ChatCompletion(ctx context.Context, req *protocol.OpenAIRequest) (*protocol.OpenAIResponse, error) {
	if b.exec == nil {
		return nil, errors.New("NVIDIA backend not initialized")
	}

	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	clipReq := clipexec.Request{
		Model:   req.Model,
		Payload: body,
		Headers: http.Header{},
	}

	opts := clipexec.Options{
		SourceFormat:     sdktranslator.FormatOpenAI,
		OriginalRequest:  req,
		Headers:          http.Header{},
	}

	resp, err := b.exec.Execute(ctx, nil, clipReq, opts)
	if err != nil {
		return nil, err
	}

	var out protocol.OpenAIResponse
	if err := json.Unmarshal(resp.Payload, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (b *NvidiaBackend) ChatCompletionStream(ctx context.Context, req *protocol.OpenAIRequest, callback func(*protocol.OpenAIResponse) error) error {
	if b.exec == nil {
		return errors.New("NVIDIA backend not initialized")
	}

	if req.Stream == nil || !*req.Stream {
		stream := true
		req.Stream = &stream
	}

	body, err := json.Marshal(req)
	if err != nil {
		return err
	}

	clipReq := clipexec.Request{
		Model:   req.Model,
		Payload: body,
		Headers: http.Header{},
	}

	opts := clipexec.Options{
		SourceFormat:     sdktranslator.FormatOpenAI,
		OriginalRequest:  req,
		Headers:          http.Header{},
	}

	streamResult, err := b.exec.ExecuteStream(ctx, nil, clipReq, opts)
	if err != nil {
		return err
	}

	for chunk := range streamResult.Chunks {
		if chunk.Err != nil {
			return chunk.Err
		}
		var out protocol.OpenAIResponse
		if err := json.Unmarshal(chunk.Payload, &out); err != nil {
			return err
		}
		if err := callback(&out); err != nil {
			return err
		}
	}
	return nil
}

func (b *NvidiaBackend) ListModels(ctx context.Context) ([]protocol.Model, error) {
	modelList := models.All()
	result := make([]protocol.Model, 0, len(modelList))
	for id := range modelList {
		result = append(result, protocol.Model{
			ID:      id,
			Object:  "model",
			Created: time.Now().Unix(),
			OwnedBy: "nvidia",
		})
	}
	return result, nil
}

func (b *NvidiaBackend) HealthCheck(ctx context.Context) error {
	if b.exec == nil {
		return errors.New("NVIDIA backend not initialized")
	}
	modelList := models.All()
	if len(modelList) == 0 {
		return errors.New("no models available")
	}
	return nil
}

func (b *NvidiaBackend) Shutdown(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.cancel != nil {
		b.cancel()
	}
	if b.pool != nil {
		b.pool.Close()
	}
	if b.jsExecutor != nil {
		b.jsExecutor.Close()
		b.jsExecutor = nil
	}
	b.started = false
	return nil
}

func (b *NvidiaBackend) SetHTTPClient(client backend.HTTPClient) {
	// Not directly applicable - we manage our own HTTP clients
}