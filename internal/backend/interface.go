package backend

import (
	"context"

	"github.com/cxyz22x/unified-proxy/internal/protocol"
)

// Backend defines the interface all backends must implement
type Backend interface {
	// Name returns the unique backend identifier
	Name() string

	// Init initializes the backend with configuration
	Init(ctx context.Context, config map[string]any) error

	// ChatCompletion processes a chat completion request
	ChatCompletion(ctx context.Context, req *protocol.OpenAIRequest) (*protocol.OpenAIResponse, error)

	// ChatCompletionStream processes a streaming chat completion request
	ChatCompletionStream(ctx context.Context, req *protocol.OpenAIRequest, callback func(*protocol.OpenAIResponse) error) error

	// ListModels returns available models
	ListModels(ctx context.Context) ([]protocol.Model, error)

	// HealthCheck verifies backend connectivity
	HealthCheck(ctx context.Context) error

	// Shutdown gracefully stops the backend
	Shutdown(ctx context.Context) error
}

// HTTPBackend extends Backend for HTTP-based proxies
type HTTPBackend interface {
	Backend
	// SetHTTPClient allows injecting a custom HTTP client (for testing/proxy)
	SetHTTPClient(client HTTPClient)
}

type HTTPClient interface {
	Do(req *HTTPRequest) (*HTTPResponse, error)
}

type HTTPRequest struct {
	Method  string
	URL     string
	Headers map[string]string
	Body    []byte
}

type HTTPResponse struct {
	StatusCode int
	Headers    map[string]string
	Body       []byte
}