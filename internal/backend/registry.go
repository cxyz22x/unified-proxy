package backend

import (
	"context"
	"io"
	"net/http"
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

func (w *HTTPClientWrapper) Do(req *HTTPRequest) (*HTTPResponse, error) {
	httpReq, err := http.NewRequest(req.Method, req.URL, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range req.Headers {
		httpReq.Header.Set(k, v)
	}
	if req.Body != nil {
		httpReq.Body = http.NoBody
	}
	resp, err := w.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	headers := make(map[string]string)
	for k, v := range resp.Header {
		if len(v) > 0 {
			headers[k] = v[0]
		}
	}
	return &HTTPResponse{
		StatusCode: resp.StatusCode,
		Headers:    headers,
		Body:       body,
	}, nil
}

func NewHTTPClientWrapper(client *http.Client) HTTPClient {
	return &HTTPClientWrapper{client: client}
}