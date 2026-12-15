package copilot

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
	backend.Register("copilot", New)
}

type CopilotBackend struct {
	upstreamURL string
	apiKey      string
	client      *http.Client
}

func New() *CopilotBackend {
	return &CopilotBackend{
		client: &http.Client{Timeout: 120 * time.Second},
	}
}

func (b *CopilotBackend) Name() string { return "copilot" }

func (b *CopilotBackend) Init(ctx context.Context, config map[string]any) error {
	if v, ok := config["upstream_url"].(string); ok && v != "" {
		b.upstreamURL = v
	} else {
		b.upstreamURL = "https://api.githubcopilot.com"
	}
	if v, ok := config["api_key"].(string); ok {
		b.apiKey = v
	}
	return nil
}

func (b *CopilotBackend) ChatCompletion(ctx context.Context, req *protocol.OpenAIRequest) (*protocol.OpenAIResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	upReq, err := http.NewRequestWithContext(ctx, "POST", b.upstreamURL+"/chat/completions", strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	upReq.Header.Set("Content-Type", "application/json")
	upReq.Header.Set("Authorization", "Bearer "+b.apiKey)
	upReq.Header.Set("User-Agent", "GitHubCopilotChat/1.0")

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
		return nil, fmt.Errorf("copilot upstream %d: %s", resp.StatusCode, string(respBody))
	}

	var openaiResp protocol.OpenAIResponse
	if err := json.Unmarshal(respBody, &openaiResp); err != nil {
		return nil, err
	}
	return &openaiResp, nil
}

func (b *CopilotBackend) ChatCompletionStream(ctx context.Context, req *protocol.OpenAIRequest, callback func(*protocol.OpenAIResponse) error) error {
	reqCopy := *req
	if reqCopy.Stream == nil || !*reqCopy.Stream {
		stream := true
		reqCopy.Stream = &stream
	}

	body, err := json.Marshal(reqCopy)
	if err != nil {
		return err
	}

	upReq, err := http.NewRequestWithContext(ctx, "POST", b.upstreamURL+"/chat/completions", strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	upReq.Header.Set("Content-Type", "application/json")
	upReq.Header.Set("Authorization", "Bearer "+b.apiKey)
	upReq.Header.Set("Accept", "text/event-stream")
	upReq.Header.Set("User-Agent", "GitHubCopilotChat/1.0")

	resp, err := b.client.Do(upReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	return parseSSEStream(resp.Body, callback)
}

func (b *CopilotBackend) ListModels(ctx context.Context) ([]protocol.Model, error) {
	// Copilot models
	return []protocol.Model{
		{ID: "gpt-4", Object: "model", Created: 0, OwnedBy: "github", Name: "GPT-4"},
		{ID: "gpt-4o", Object: "model", Created: 0, OwnedBy: "github", Name: "GPT-4o"},
		{ID: "gpt-3.5-turbo", Object: "model", Created: 0, OwnedBy: "github", Name: "GPT-3.5 Turbo"},
	}, nil
}

func (b *CopilotBackend) HealthCheck(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, "GET", b.upstreamURL+"/health", nil)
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

func (b *CopilotBackend) Shutdown(ctx context.Context) error { return nil }

func (b *CopilotBackend) SetHTTPClient(client backend.HTTPClient) {}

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