package edgeone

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
	backend.Register("edgeone", New)
}

type EdgeOneBackend struct {
	upstreamURL string
	client      *http.Client
}

func New() backend.Backend {
	return &EdgeOneBackend{
		client: &http.Client{Timeout: 120 * time.Second},
	}
}

func (b *EdgeOneBackend) Name() string { return "edgeone" }

func (b *EdgeOneBackend) Init(ctx context.Context, config map[string]any) error {
	if v, ok := config["upstream_url"].(string); ok && v != "" {
		b.upstreamURL = v
	} else {
		b.upstreamURL = "https://api.edgeone.ai"
	}
	return nil
}

func (b *EdgeOneBackend) ChatCompletion(ctx context.Context, req *protocol.OpenAIRequest) (*protocol.OpenAIResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	upReq, err := http.NewRequestWithContext(ctx, "POST", b.upstreamURL+"/v1/chat/completions", strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	upReq.Header.Set("Content-Type", "application/json")
	upReq.Header.Set("Accept", "application/json")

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
		return nil, fmt.Errorf("edgeone upstream %d: %s", resp.StatusCode, string(respBody))
	}

	var openaiResp protocol.OpenAIResponse
	if err := json.Unmarshal(respBody, &openaiResp); err != nil {
		return nil, err
	}
	return &openaiResp, nil
}

func (b *EdgeOneBackend) ChatCompletionStream(ctx context.Context, req *protocol.OpenAIRequest, callback func(*protocol.OpenAIResponse) error) error {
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
	upReq.Header.Set("Accept", "text/event-stream")

	resp, err := b.client.Do(upReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	return parseSSEStream(resp.Body, callback)
}

func (b *EdgeOneBackend) ListModels(ctx context.Context) ([]protocol.Model, error) {
	return []protocol.Model{
		{ID: "gpt-4o", Object: "model", Created: 0, OwnedBy: "openai", Name: "GPT-4o"},
		{ID: "gpt-4o-mini", Object: "model", Created: 0, OwnedBy: "openai", Name: "GPT-4o Mini"},
		{ID: "claude-3-5-sonnet", Object: "model", Created: 0, OwnedBy: "anthropic", Name: "Claude 3.5 Sonnet"},
		{ID: "claude-3-haiku", Object: "model", Created: 0, OwnedBy: "anthropic", Name: "Claude 3 Haiku"},
	}, nil
}

func (b *EdgeOneBackend) HealthCheck(ctx context.Context) error {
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

func (b *EdgeOneBackend) Shutdown(ctx context.Context) error { return nil }

func (b *EdgeOneBackend) SetHTTPClient(client backend.HTTPClient) {}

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