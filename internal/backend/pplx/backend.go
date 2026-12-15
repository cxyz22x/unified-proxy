package pplx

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
	backend.Register("pplx", New)
}

type PPLXBackend struct {
	apiKey  string
	client  *http.Client
	baseURL string
}

func New() backend.Backend {
	return &PPLXBackend{
		client:  &http.Client{Timeout: 120 * time.Second},
		baseURL: "https://api.perplexity.ai",
	}
}

func (b *PPLXBackend) Name() string { return "pplx" }

func (b *PPLXBackend) Init(ctx context.Context, config map[string]any) error {
	if v, ok := config["api_key"].(string); ok {
		b.apiKey = v
	}
	if v, ok := config["base_url"].(string); ok && v != "" {
		b.baseURL = v
	}
	return nil
}

func (b *PPLXBackend) ChatCompletion(ctx context.Context, req *protocol.OpenAIRequest) (*protocol.OpenAIResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	upReq, err := http.NewRequestWithContext(ctx, "POST", b.baseURL+"/chat/completions", strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	upReq.Header.Set("Content-Type", "application/json")
	upReq.Header.Set("Authorization", "Bearer "+b.apiKey)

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
		return nil, fmt.Errorf("perplexity upstream %d: %s", resp.StatusCode, string(respBody))
	}

	var openaiResp protocol.OpenAIResponse
	if err := json.Unmarshal(respBody, &openaiResp); err != nil {
		return nil, err
	}
	return &openaiResp, nil
}

func (b *PPLXBackend) ChatCompletionStream(ctx context.Context, req *protocol.OpenAIRequest, callback func(*protocol.OpenAIResponse) error) error {
	reqCopy := *req
	if reqCopy.Stream == nil || !*reqCopy.Stream {
		stream := true
		reqCopy.Stream = &stream
	}

	body, err := json.Marshal(reqCopy)
	if err != nil {
		return err
	}

	upReq, err := http.NewRequestWithContext(ctx, "POST", b.baseURL+"/chat/completions", strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	upReq.Header.Set("Content-Type", "application/json")
	upReq.Header.Set("Authorization", "Bearer "+b.apiKey)
	upReq.Header.Set("Accept", "text/event-stream")

	resp, err := b.client.Do(upReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	return parseSSEStream(resp.Body, callback)
}

func (b *PPLXBackend) ListModels(ctx context.Context) ([]protocol.Model, error) {
	return []protocol.Model{
		{ID: "sonar", Object: "model", Created: 0, OwnedBy: "perplexity", Name: "Sonar"},
		{ID: "sonar-pro", Object: "model", Created: 0, OwnedBy: "perplexity", Name: "Sonar Pro"},
		{ID: "sonar-reasoning", Object: "model", Created: 0, OwnedBy: "perplexity", Name: "Sonar Reasoning"},
		{ID: "sonar-reasoning-pro", Object: "model", Created: 0, OwnedBy: "perplexity", Name: "Sonar Reasoning Pro"},
		{ID: "r1-1776", Object: "model", Created: 0, OwnedBy: "perplexity", Name: "R1 1776"},
	}, nil
}

func (b *PPLXBackend) HealthCheck(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, "GET", b.baseURL+"/health", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+b.apiKey)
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

func (b *PPLXBackend) Shutdown(ctx context.Context) error { return nil }

func (b *PPLXBackend) SetHTTPClient(client backend.HTTPClient) {}

func parseSSEStream(body io.Reader, callback func(*protocol.OpenAIResponse) error) error {
	buf := make([]byte, 4096)
	for {
		n, err := body.Read(buf)
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		_ = string(buf[:n])
	}
}