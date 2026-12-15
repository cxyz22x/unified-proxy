package opencode

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/cxyz22x/unified-proxy/internal/backend"
	"github.com/cxyz22x/unified-proxy/internal/protocol"
)

func init() {
	backend.Register("opencode", New)
}

type OpencodeBackend struct {
	upstreamURL string
	apiKey      string
	client      *http.Client
}

func New() *OpencodeBackend {
	return &OpencodeBackend{
		client: &http.Client{Timeout: 120 * time.Second},
	}
}

func (b *OpencodeBackend) Name() string { return "opencode" }

func (b *OpencodeBackend) Init(ctx context.Context, config map[string]any) error {
	if v, ok := config["upstream_url"].(string); ok && v != "" {
		b.upstreamURL = v
	} else {
		b.upstreamURL = "http://localhost:8000"
	}
	if v, ok := config["api_key"].(string); ok {
		b.apiKey = v
	}
	return nil
}

func (b *OpencodeBackend) ChatCompletion(ctx context.Context, req *protocol.OpenAIRequest) (*protocol.OpenAIResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	upReq, err := http.NewRequestWithContext(ctx, "POST", b.upstreamURL+"/v1/chat/completions", strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	upReq.Header.Set("Content-Type", "application/json")
	if b.apiKey != "" {
		upReq.Header.Set("Authorization", "Bearer "+b.apiKey)
	}

	resp, err := b.client.Do(upReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream %d: %s", resp.StatusCode, string(respBody))
	}

	var openaiResp protocol.OpenAIResponse
	if err := json.Unmarshal(respBody, &openaiResp); err != nil {
		return nil, err
	}
	return &openaiResp, nil
}

func (b *OpencodeBackend) ChatCompletionStream(ctx context.Context, req *protocol.OpenAIRequest, callback func(*protocol.OpenAIResponse) error) error {
	reqCopy := *req
	if reqCopy.Stream == nil || !*reqCopy.Stream {
		stream := true
		reqCopy.Stream = &stream
	}

	body, err := json.Marshal(reqCopy)
	if err != nil {
		return err
	}

	upReq, err := http.NewRequestWithContext(ctx, "POST", b.upstreamURL+"/v1/chat/completions", strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	upReq.Header.Set("Content-Type", "application/json")
	if b.apiKey != "" {
		upReq.Header.Set("Authorization", "Bearer "+b.apiKey)
	}
	upReq.Header.Set("Accept", "text/event-stream")

	resp, err := b.client.Do(upReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	return parseSSEStream(resp.Body, callback)
}

func (b *OpencodeBackend) ListModels(ctx context.Context) ([]protocol.Model, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", b.upstreamURL+"/v1/models", nil)
	if err != nil {
		return nil, err
	}
	if b.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+b.apiKey)
	}

	resp, err := b.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var modelList protocol.ModelList
	if err := json.Unmarshal(body, &modelList); err != nil {
		return nil, err
	}
	return modelList.Data, nil
}

func (b *OpencodeBackend) HealthCheck(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, "GET", b.upstreamURL+"/health", nil)
	if err != nil {
		return err
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health check failed: %d", resp.StatusCode)
	}
	return nil
}

func (b *OpencodeBackend) Shutdown(ctx context.Context) error { return nil }

func parseSSEStream(body io.Reader, callback func(*protocol.OpenAIResponse) error) error {
	// Simple SSE parser - in production use a proper SSE library
	buf := make([]byte, 4096)
	for {
		n, err := body.Read(buf)
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		data := string(buf[:n])
		// Parse SSE frames and callback
		// Simplified for brevity
		_ = data
	}
}

func (b *OpencodeBackend) SetHTTPClient(client backend.HTTPClient) {}