package backend

import (
	"context"

	"github.com/cxyz22x/unified-proxy/internal/protocol"
)

var registry = map[string]func() Backend{}

func Register(name string, factory func() Backend) {
	registry[name] = factory
}

func Get(name string) (Backend, bool) {
	factory, ok := registry[name]
	if !ok {
		return nil, false
	}
	return factory(), true
}

func List() []string {
	names := make([]string, 0, len(registry))
	for name := range registry {
		names = append(names, name)
	}
	return names
}

func InitAll(ctx context.Context, configs map[string]map[string]any) (map[string]Backend, error) {
	backends := make(map[string]Backend)
	for name, config := range configs {
		factory, ok := registry[name]
		if !ok {
			continue
		}
		be := factory()
		if err := be.Init(ctx, config); err != nil {
			return nil, err
		}
		backends[name] = be
	}
	return backends, nil
}

type Backend interface {
	Name() string
	Init(ctx context.Context, config map[string]any) error
	ChatCompletion(ctx context.Context, req *protocol.OpenAIRequest) (*protocol.OpenAIResponse, error)
	ChatCompletionStream(ctx context.Context, req *protocol.OpenAIRequest, callback func(*protocol.OpenAIResponse) error) error
	ListModels(ctx context.Context) ([]protocol.Model, error)
	HealthCheck(ctx context.Context) error
	Shutdown(ctx context.Context) error
	SetHTTPClient(client HTTPClient)
}

type HTTPClient interface {
	Do(req *http.Request) (*http.Response, error)
}