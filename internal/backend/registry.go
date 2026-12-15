package backend

import (
	"context"
	"net/http"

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

// HTTPClientWrapper wraps net/http client for backend interface
type HTTPClientWrapper struct {
	client *http.Client
}

func (w *HTTPClientWrapper) Do(req *http.Request) (*http.Response, error) {
	return w.client.Do(req)
}

func NewHTTPClientWrapper(client *http.Client) HTTPClient {
	return &HTTPClientWrapper{client: client}
}