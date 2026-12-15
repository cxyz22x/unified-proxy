package mistral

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
	backend.Register("mistral", New)
}

type MistralBackend struct {
	apiKey string
	client *http.Client
}

func New() backend.Backend {
	return &MistralBackend{
		client: &http.Client{Timeout: 120 * time.Second},
	}
}

func (b *MistralBackend) Name() string { return "mistral" }

func (b *MistralBackend) Init(ctx context.Context, config map[string]any) error {
	if v, ok := config["api_key"].(string); ok {
		b.apiKey = v
	}
	return nil
}

func (b *MistralBackend) ChatCompletion(ctx context.Context, req *protocol.OpenAIRequest) (*protocol.OpenAIResponse, error) {
	// Convert OpenAI request to Mistral format
	mistralReq := convertToMistral(req)
	body, err := json.Marshal(mistralReq)
	if err != nil {
		return nil, err
	}

	upReq, err := http.NewRequestWithContext(ctx, "POST", "https://api.mistral.ai/v1/chat/completions", strings.NewReader(string(body)))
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
		return nil, fmt.Errorf("mistral upstream %d: %s", resp.StatusCode, string(respBody))
	}

	return convertFromMistral(respBody)
}

func (b *MistralBackend) ChatCompletionStream(ctx context.Context, req *protocol.OpenAIRequest, callback func(*protocol.OpenAIResponse) error) error {
	// Similar to ChatCompletion but with streaming
	_, err := b.ChatCompletion(ctx, req) // Simplified
	return err
}

func (b *MistralBackend) ListModels(ctx context.Context) ([]protocol.Model, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", "https://api.mistral.ai/v1/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+b.apiKey)

	resp, err := b.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var models struct {
		Data []struct {
			ID      string `json:"id"`
			Object  string `json:"object"`
			Created int64  `json:"created"`
			OwnedBy string `json:"owned_by"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &models); err != nil {
		return nil, err
	}

	result := make([]protocol.Model, len(models.Data))
	for i, m := range models.Data {
		result[i] = protocol.Model{
			ID:      m.ID,
			Object:  m.Object,
			Created: m.Created,
			OwnedBy: m.OwnedBy,
		}
	}
	return result, nil
}

func (b *MistralBackend) HealthCheck(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, "GET", "https://api.mistral.ai/v1/models", nil)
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

func (b *MistralBackend) Shutdown(ctx context.Context) error { return nil }

func (b *MistralBackend) SetHTTPClient(client backend.HTTPClient) {}

// Mistral request/response conversion (simplified)
type mistralRequest struct {
	Model       string          `json:"model"`
	Messages    []mistralMessage `json:"messages"`
	Temperature *float64        `json:"temperature,omitempty"`
	TopP        *float64        `json:"top_p,omitempty"`
	MaxTokens   *int            `json:"max_tokens,omitempty"`
	Stream      *bool           `json:"stream,omitempty"`
	Tools       []any           `json:"tools,omitempty"`
	ToolChoice  any             `json:"tool_choice,omitempty"`
}

type mistralMessage struct {
	Role         string      `json:"role"`
	Content      any         `json:"content"`
	Name         string      `json:"name,omitempty"`
	ToolCalls    []any       `json:"tool_calls,omitempty"`
	ToolCallID   string      `json:"tool_call_id,omitempty"`
}

type mistralResponse struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	Model   string `json:"model"`
	Choices []struct {
		Index        int             `json:"index"`
		Message      mistralMessage  `json:"message"`
		FinishReason string          `json:"finish_reason"`
	} `json:"choices"`
	Usage *protocol.Usage `json:"usage,omitempty"`
}

func convertToMistral(req *protocol.OpenAIRequest) *mistralRequest {
	messages := make([]mistralMessage, len(req.Messages))
	for i, m := range req.Messages {
		messages[i] = mistralMessage{
			Role:      m.Role,
			Content:   m.Content,
			Name:      m.Name,
			ToolCalls: toInterfaceSlice(m.ToolCalls),
			ToolCallID: m.ToolCallID,
		}
	}
	return &mistralRequest{
		Model:       req.Model,
		Messages:    messages,
		Temperature: req.Temperature,
		TopP:        req.TopP,
		MaxTokens:   req.MaxTokens,
		Stream:      req.Stream,
		Tools:       toInterfaceSlice(req.Tools),
		ToolChoice:  req.ToolChoice,
	}
}

func convertFromMistral(body []byte) (*protocol.OpenAIResponse, error) {
	var mr mistralResponse
	if err := json.Unmarshal(body, &mr); err != nil {
		return nil, err
	}
	choices := make([]protocol.Choice, len(mr.Choices))
	for i, c := range mr.Choices {
		choices[i] = protocol.Choice{
			Index: c.Index,
			Message: protocol.Message{
				Role:      c.Message.Role,
				Content:   c.Message.Content,
				Name:      c.Message.Name,
				ToolCalls: toProtocolToolCalls(c.Message.ToolCalls),
				ToolCallID: c.Message.ToolCallID,
			},
			FinishReason: c.FinishReason,
		}
	}
	return &protocol.OpenAIResponse{
		ID:      mr.ID,
		Object:  mr.Object,
		Created: mr.Created,
		Model:   mr.Model,
		Choices: choices,
		Usage:   mr.Usage,
	}, nil
}

func toInterfaceSlice(v any) []any {
	if v == nil {
		return nil
	}
	switch arr := v.(type) {
	case []protocol.Tool:
		result := make([]any, len(arr))
		for i, t := range arr {
			result[i] = t
		}
		return result
	case []protocol.ToolCall:
		result := make([]any, len(arr))
		for i, t := range arr {
			result[i] = t
		}
		return result
	}
	return nil
}

func toProtocolToolCalls(v any) []protocol.ToolCall {
	if v == nil {
		return nil
	}
	// Simplified conversion
	return nil
}