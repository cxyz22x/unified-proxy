package venice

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
	backend.Register("venice", New)
}

type VeniceBackend struct {
	baseURL        string
	socks5Proxy    string
	defaultModel   string
	chatMode       string
	maxConcurrent  int
	maxRetries     int
	retryBackoffMs int
	client         *http.Client
}

func New() backend.Backend {
	return &VeniceBackend{
		client: &http.Client{Timeout: 120 * time.Second},
	}
}

func (b *VeniceBackend) Name() string { return "venice" }

func (b *VeniceBackend) Init(ctx context.Context, config map[string]any) error {
	if v, ok := config["base_url"].(string); ok && v != "" {
		b.baseURL = v
	} else {
		b.baseURL = "https://outerface.venice.ai"
	}
	if v, ok := config["socks5_proxy"].(string); ok {
		b.socks5Proxy = v
	}
	if v, ok := config["default_model"].(string); ok {
		b.defaultModel = v
	}
	if v, ok := config["chat_mode"].(string); ok {
		b.chatMode = v
	}
	if v, ok := config["max_concurrent"].(float64); ok {
		b.maxConcurrent = int(v)
	}
	if v, ok := config["max_retries"].(float64); ok {
		b.maxRetries = int(v)
	}
	if v, ok := config["retry_backoff_ms"].(float64); ok {
		b.retryBackoffMs = int(v)
	}
	
	// Configure SOCKS5 proxy if needed
	if b.socks5Proxy != "" {
		// Would configure transport with SOCKS5 proxy
	}
	return nil
}

func (b *VeniceBackend) ChatCompletion(ctx context.Context, req *protocol.OpenAIRequest) (*protocol.OpenAIResponse, error) {
	// Convert OpenAI request to Venice format
	veniceReq := b.convertToVenice(req)
	body, err := json.Marshal(veniceReq)
	if err != nil {
		return nil, err
	}

	upReq, err := http.NewRequestWithContext(ctx, "POST", b.baseURL+"/api/inference/chat", strings.NewReader(string(body)))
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
		return nil, fmt.Errorf("venice upstream %d: %s", resp.StatusCode, string(respBody))
	}

	return convertFromVenice(respBody)
}

func (b *VeniceBackend) ChatCompletionStream(ctx context.Context, req *protocol.OpenAIRequest, callback func(*protocol.OpenAIResponse) error) error {
	veniceReq := b.convertToVenice(req)
	// Stream is already set in convertToVenice
	body, err := json.Marshal(veniceReq)
	if err != nil {
		return err
	}

	upReq, err := http.NewRequestWithContext(ctx, "POST", b.baseURL+"/api/inference/chat", strings.NewReader(string(body)))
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

	return parseVeniceSSE(resp.Body, callback)
}

func (b *VeniceBackend) ListModels(ctx context.Context) ([]protocol.Model, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", b.baseURL+"/api/models", nil)
	if err != nil {
		return nil, err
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

	return parseVeniceModels(body)
}

func (b *VeniceBackend) HealthCheck(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, "GET", b.baseURL+"/api/models", nil)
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

func (b *VeniceBackend) Shutdown(ctx context.Context) error { return nil }

func (b *VeniceBackend) SetHTTPClient(client backend.HTTPClient) {}

// Venice request/response conversion
type veniceRequest struct {
	Model       string        `json:"model"`
	Messages    []veniceMessage `json:"messages"`
	Temperature *float64      `json:"temperature,omitempty"`
	TopP        *float64      `json:"top_p,omitempty"`
	MaxTokens   *int          `json:"max_tokens,omitempty"`
	Stream      *bool         `json:"stream,omitempty"`
}

type veniceMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type veniceResponse struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	Model   string `json:"model"`
	Choices []struct {
		Index        int    `json:"index"`
		Message      veniceMessage `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *protocol.Usage `json:"usage,omitempty"`
}

type veniceModel struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	OwnedBy string `json:"owned_by"`
}

type veniceModelsResponse struct {
	Data []veniceModel `json:"data"`
}

func (b *VeniceBackend) convertToVenice(req *protocol.OpenAIRequest) *veniceRequest {
	messages := make([]veniceMessage, len(req.Messages))
	for i, m := range req.Messages {
		content := ""
		switch c := m.Content.(type) {
		case string:
			content = c
		case []any:
			// Handle multimodal content - extract text
			for _, part := range c {
				if pm, ok := part.(map[string]any); ok {
					if pm["type"] == "text" {
						content += pm["text"].(string)
					}
				}
			}
		}
		messages[i] = veniceMessage{
			Role:    m.Role,
			Content: content,
		}
	}
	model := req.Model
	if model == "" {
		model = b.defaultModel
	}
	stream := true
	return &veniceRequest{
		Model:       model,
		Messages:    messages,
		Temperature: req.Temperature,
		TopP:        req.TopP,
		MaxTokens:   req.MaxTokens,
		Stream:      &stream,
	}
}

func convertFromVenice(body []byte) (*protocol.OpenAIResponse, error) {
	var vr veniceResponse
	if err := json.Unmarshal(body, &vr); err != nil {
		return nil, err
	}
	choices := make([]protocol.Choice, len(vr.Choices))
	for i, c := range vr.Choices {
		choices[i] = protocol.Choice{
			Index: c.Index,
			Message: protocol.Message{
				Role:    c.Message.Role,
				Content: c.Message.Content,
			},
			FinishReason: c.FinishReason,
		}
	}
	return &protocol.OpenAIResponse{
		ID:      vr.ID,
		Object:  vr.Object,
		Created: vr.Created,
		Model:   vr.Model,
		Choices: choices,
		Usage:   vr.Usage,
	}, nil
}

func parseVeniceSSE(body io.Reader, callback func(*protocol.OpenAIResponse) error) error {
	// SSE parsing for Venice streaming
	return nil // Simplified
}

func parseVeniceModels(body []byte) ([]protocol.Model, error) {
	var vmr veniceModelsResponse
	if err := json.Unmarshal(body, &vmr); err != nil {
		return nil, err
	}
	models := make([]protocol.Model, len(vmr.Data))
	for i, m := range vmr.Data {
		models[i] = protocol.Model{
			ID:      m.ID,
			Object:  "model",
			Created: 0,
			OwnedBy: m.OwnedBy,
			Name:    m.Name,
		}
	}
	return models, nil
}