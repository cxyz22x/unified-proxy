package cline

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
	backend.Register("cline", New)
}

type ClineBackend struct {
	upstreamURL    string
	modelsUpstream string
	apiKey         string
	client         *http.Client
}

func New() backend.Backend {
	return &ClineBackend{
		client: &http.Client{Timeout: 120 * time.Second},
	}
}

func (b *ClineBackend) Name() string { return "cline" }

func (b *ClineBackend) Init(ctx context.Context, config map[string]any) error {
	if v, ok := config["upstream_url"].(string); ok && v != "" {
		b.upstreamURL = v
	} else {
		b.upstreamURL = "https://api.cline.bot/api/v1/chat/completions"
	}
	if v, ok := config["models_upstream"].(string); ok && v != "" {
		b.modelsUpstream = v
	} else {
		b.modelsUpstream = "https://api.cline.bot/api/v1/ai/cline/recommended-models"
	}
	if v, ok := config["api_key"].(string); ok {
		b.apiKey = v
	}
	return nil
}

func (b *ClineBackend) ChatCompletion(ctx context.Context, req *protocol.OpenAIRequest) (*protocol.OpenAIResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	upReq, err := http.NewRequestWithContext(ctx, "POST", b.upstreamURL, strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	upReq.Header.Set("Content-Type", "application/json")
	upReq.Header.Set("User-Agent", "Cline/3.0.38")
	upReq.Header.Set("x-client-type", "cline-cli")
	
	auth := b.apiKey
	if auth == "" {
		// In real implementation, extract from req headers
	}
	if auth != "" {
		if !strings.HasPrefix(auth, "Bearer ") {
			auth = "Bearer " + auth
		}
		upReq.Header.Set("Authorization", auth)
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
		return nil, fmt.Errorf("cline upstream %d: %s", resp.StatusCode, string(respBody))
	}

	// Rewrite reasoning -> reasoning_content
	return rewriteClineResponse(respBody)
}

func (b *ClineBackend) ChatCompletionStream(ctx context.Context, req *protocol.OpenAIRequest, callback func(*protocol.OpenAIResponse) error) error {
	reqCopy := *req
	if reqCopy.Stream == nil || !*reqCopy.Stream {
		stream := true
		reqCopy.Stream = &stream
	}

	body, err := json.Marshal(reqCopy)
	if err != nil {
		return err
	}

	upReq, err := http.NewRequestWithContext(ctx, "POST", b.upstreamURL, strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	upReq.Header.Set("Content-Type", "application/json")
	upReq.Header.Set("User-Agent", "Cline/3.0.38")
	upReq.Header.Set("x-client-type", "cline-cli")
	upReq.Header.Set("Accept", "text/event-stream")
	
	auth := b.apiKey
	if auth != "" {
		if !strings.HasPrefix(auth, "Bearer ") {
			auth = "Bearer " + auth
		}
		upReq.Header.Set("Authorization", auth)
	}

	resp, err := b.client.Do(upReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	return parseAndRewriteSSE(resp.Body, callback)
}

func (b *ClineBackend) ListModels(ctx context.Context) ([]protocol.Model, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", b.modelsUpstream, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Cline/3.0.38")

	resp, err := b.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	return parseClineModels(body)
}

func (b *ClineBackend) HealthCheck(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, "GET", b.upstreamURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Cline/3.0.38")
	resp, err := b.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}

func (b *ClineBackend) Shutdown(ctx context.Context) error { return nil }

func (b *ClineBackend) SetHTTPClient(client backend.HTTPClient) {}

// Cline response rewriting: reasoning -> reasoning_content
func rewriteClineResponse(body []byte) (*protocol.OpenAIResponse, error) {
	var resp protocol.OpenAIResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	for i := range resp.Choices {
		if resp.Choices[i].Message.Reasoning != "" && resp.Choices[i].Message.ReasoningContent == "" {
			resp.Choices[i].Message.ReasoningContent = resp.Choices[i].Message.Reasoning
		}
		if resp.Choices[i].Delta != nil && resp.Choices[i].Delta.Reasoning != "" && resp.Choices[i].Delta.ReasoningContent == "" {
			resp.Choices[i].Delta.ReasoningContent = resp.Choices[i].Delta.Reasoning
		}
	}
	return &resp, nil
}

func parseAndRewriteSSE(body io.Reader, callback func(*protocol.OpenAIResponse) error) error {
	// SSE parsing with reasoning rewrite
	return nil // Simplified
}

func parseClineModels(body []byte) ([]protocol.Model, error) {
	var data struct {
		Free []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"free"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, err
	}
	models := make([]protocol.Model, len(data.Free))
	for i, m := range data.Free {
		ownedBy := "cline"
		if idx := strings.Index(m.ID, "/"); idx >= 0 {
			ownedBy = m.ID[:idx]
		}
		models[i] = protocol.Model{
			ID:          m.ID,
			Object:      "model",
			Created:     0,
			OwnedBy:     ownedBy,
			Name:        m.Name,
			Description: m.Description,
		}
	}
	return models, nil
}