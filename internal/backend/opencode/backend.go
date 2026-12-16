// Package opencode provides the OpenCode backend using the OpenCode Zen API.
// This is a simplified implementation based on the opencode2api reverse-engineered API.
package opencode

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cxyz22x/unified-proxy/internal/backend"
	"github.com/cxyz22x/unified-proxy/internal/protocol"
)

func init() {
	backend.Register("opencode", New)
}

// OpencodeBackend is a direct HTTP client for the OpenCode Zen API.
type OpencodeBackend struct {
	apiBaseURLs   []string
	apiKeys       []string
	keyIndex      atomic.Uint32
	socks5Proxy   string
	client        *http.Client
	sessionID     string
	sessionMu     sync.Mutex
	initialized   bool
	tlsFingerprint string
	userAgent     string
	mu            sync.Mutex
}

type OpencodeBackendConfig struct {
	UpstreamBaseURLs []string `json:"upstream_base_urls"`
	APIKeys          []string `json:"api_keys"`
	Socks5Proxy      string   `json:"socks5_proxy"`
	TLSFingerprint   string   `json:"tls_fingerprint"`
	SessionID        string   `json:"session_id"`
}

func New() backend.Backend {
	return &OpencodeBackend{
		apiBaseURLs: []string{"https://opencode.ai"},
		userAgent:   "opencode/2.0.29",
	}
}

func (b *OpencodeBackend) Name() string { return "opencode" }

func (b *OpencodeBackend) Init(ctx context.Context, configMap map[string]any) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.initialized {
		return nil
	}

	if v, ok := configMap["upstream_base_urls"].([]any); ok {
		urls := make([]string, len(v))
		for i, u := range v {
			if s, ok := u.(string); ok && s != "" {
				urls[i] = strings.TrimSuffix(s, "/")
			}
		}
		if len(urls) > 0 {
			b.apiBaseURLs = urls
		}
	}

	if v, ok := configMap["api_keys"].([]any); ok {
		keys := make([]string, 0, len(v))
		for _, k := range v {
			if s, ok := k.(string); ok && s != "" {
				keys = append(keys, s)
			}
		}
		b.apiKeys = keys
	}

	if v, ok := configMap["socks5_proxy"].(string); ok && v != "" {
		b.socks5Proxy = v
	}

	if v, ok := configMap["tls_fingerprint"].(string); ok && v != "" {
		b.tlsFingerprint = v
	}

	if v, ok := configMap["session_id"].(string); ok && v != "" {
		b.sessionID = v
	}

	// Create HTTP client with optional SOCKS5 proxy
	transport := &http.Transport{
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 32,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	}

	if b.socks5Proxy != "" {
		proxyURL, err := url.Parse(b.socks5Proxy)
		if err != nil {
			return fmt.Errorf("invalid socks5 proxy: %w", err)
		}
		transport.Proxy = http.ProxyURL(proxyURL)
	}

	b.client = &http.Client{
		Transport: transport,
		Timeout:   120 * time.Second,
	}

	// Generate initial session ID if not provided
	if b.sessionID == "" {
		b.sessionID = b.generateSessionID()
	}

	b.initialized = true
	log.Printf("OpenCode backend initialized: base_urls=%v, keys=%d, socks5=%s", b.apiBaseURLs, len(b.apiKeys), b.socks5Proxy)
	return nil
}

func (b *OpencodeBackend) generateSessionID() string {
	const hexChars = "0123456789abcdef"
	const alnumChars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

	ts := uint64(time.Now().UnixMilli())
	counter := atomic.AddUint64(&globalOCIDCounter, 1)
	current := ts*0x1000 + counter
	value := ^current // descending for session

	var b26 [26]byte
	for i := range 6 {
		byteVal := byte(value >> (40 - 8*i))
		b26[i*2] = hexChars[byteVal>>4]
		b26[i*2+1] = hexChars[byteVal&0xf]
	}

	var rnd [14]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		for i := range rnd {
			rnd[i] = alnumChars[(counter+uint64(i)*31)%uint64(len(alnumChars))]
		}
	} else {
		for i := range rnd {
			rnd[i] = alnumChars[rnd[i]%byte(len(alnumChars))]
		}
	}
	copy(b26[12:], rnd[:])
	return "ses_" + string(b26[:])
}

func (b *OpencodeBackend) generateRequestID() string {
	const hexChars = "0123456789abcdef"
	const alnumChars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

	ts := uint64(time.Now().UnixMilli())
	counter := atomic.AddUint64(&globalOCIDCounter, 1)
	current := ts*0x1000 + counter
	value := current // ascending for request

	var b26 [26]byte
	for i := range 6 {
		byteVal := byte(value >> (40 - 8*i))
		b26[i*2] = hexChars[byteVal>>4]
		b26[i*2+1] = hexChars[byteVal&0xf]
	}

	var rnd [14]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		for i := range rnd {
			rnd[i] = alnumChars[(counter+uint64(i)*31)%uint64(len(alnumChars))]
		}
	} else {
		for i := range rnd {
			rnd[i] = alnumChars[rnd[i]%byte(len(alnumChars))]
		}
	}
	copy(b26[12:], rnd[:])
	return "msg_" + string(b26[:])
}

var globalOCIDCounter uint64

func (b *OpencodeBackend) getNextAPIKey() string {
	if len(b.apiKeys) == 0 {
		return ""
	}
	idx := b.keyIndex.Add(1) - 1
	return b.apiKeys[int(idx)%len(b.apiKeys)]
}

func (b *OpencodeBackend) getNextBaseURL() string {
	if len(b.apiBaseURLs) == 0 {
		return "https://opencode.ai"
	}
	idx := b.keyIndex.Add(1) - 1
	return b.apiBaseURLs[int(idx)%len(b.apiBaseURLs)]
}

func (b *OpencodeBackend) ChatCompletion(ctx context.Context, req *protocol.OpenAIRequest) (*protocol.OpenAIResponse, error) {
	if !b.initialized {
		return nil, errors.New("OpenCode backend not initialized")
	}

	stream := false
	if req.Stream != nil {
		stream = *req.Stream
	}
	if stream {
		return nil, errors.New("use ChatCompletionStream for streaming")
	}

	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	return b.doRequest(ctx, body, false)
}

func (b *OpencodeBackend) ChatCompletionStream(ctx context.Context, req *protocol.OpenAIRequest, callback func(*protocol.OpenAIResponse) error) error {
	if !b.initialized {
		return errors.New("OpenCode backend not initialized")
	}

	stream := true
	req.Stream = &stream

	body, err := json.Marshal(req)
	if err != nil {
		return err
	}

	return b.doStreamRequest(ctx, body, callback)
}

func (b *OpencodeBackend) doRequest(ctx context.Context, body []byte, isStream bool) (*protocol.OpenAIResponse, error) {
	// Try each API key/base URL combination
	var lastErr error
	for attempt := 0; attempt < max(len(b.apiKeys), 1)*len(b.apiBaseURLs); attempt++ {
		apiKey := b.getNextAPIKey()
		baseURL := b.getNextBaseURL()

		resp, err := b.executeRequest(ctx, baseURL, apiKey, body, isStream)
		if err != nil {
			lastErr = err
			continue
		}
		if isStream {
			return nil, nil // handled by callback
		}
		return resp, nil
	}
	return nil, fmt.Errorf("all endpoints failed: %w", lastErr)
}

func (b *OpencodeBackend) executeRequest(ctx context.Context, baseURL, apiKey string, body []byte, isStream bool) (*protocol.OpenAIResponse, error) {
	// Build the request URL - OpenCode uses /api/v0/chat/completions or similar
	reqURL := baseURL + "/api/v0/chat/completions"

	httpReq, err := http.NewRequestWithContext(ctx, "POST", reqURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", b.userAgent)
	httpReq.Header.Set("x-opencode-session", b.sessionID)
	httpReq.Header.Set("x-session-id", b.sessionID)
	httpReq.Header.Set("x-opencode-session-id", b.sessionID)
	httpReq.Header.Set("x-opencode-request-id", b.generateRequestID())
	httpReq.Header.Set("x-opencode-project", "global")

	if apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := b.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream error %d: %s", resp.StatusCode, string(respBody))
	}

	var out protocol.OpenAIResponse
	if err := json.Unmarshal(respBody, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (b *OpencodeBackend) doStreamRequest(ctx context.Context, body []byte, callback func(*protocol.OpenAIResponse) error) error {
	var lastErr error
	for attempt := 0; attempt < max(len(b.apiKeys), 1)*len(b.apiBaseURLs); attempt++ {
		apiKey := b.getNextAPIKey()
		baseURL := b.getNextBaseURL()

		err := b.executeStreamRequest(ctx, baseURL, apiKey, body, callback)
		if err != nil {
			lastErr = err
			continue
		}
		return nil
	}
	return fmt.Errorf("all endpoints failed: %w", lastErr)
}

func (b *OpencodeBackend) executeStreamRequest(ctx context.Context, baseURL, apiKey string, body []byte, callback func(*protocol.OpenAIResponse) error) error {
	reqURL := baseURL + "/api/v0/chat/completions"

	httpReq, err := http.NewRequestWithContext(ctx, "POST", reqURL, bytes.NewReader(body))
	if err != nil {
		return err
	}

	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("User-Agent", b.userAgent)
	httpReq.Header.Set("x-opencode-session", b.sessionID)
	httpReq.Header.Set("x-session-id", b.sessionID)
	httpReq.Header.Set("x-opencode-session-id", b.sessionID)
	httpReq.Header.Set("x-opencode-request-id", b.generateRequestID())
	httpReq.Header.Set("x-opencode-project", "global")

	if apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := b.client.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("upstream error %d: %s", resp.StatusCode, string(respBody))
	}

	return b.parseSSEStream(resp.Body, callback)
}

func (b *OpencodeBackend) parseSSEStream(body io.Reader, callback func(*protocol.OpenAIResponse) error) error {
	buf := make([]byte, 4096)
	var dataBuffer strings.Builder

	for {
		n, err := body.Read(buf)
		if n > 0 {
			dataBuffer.Write(buf[:n])
			lines := strings.Split(dataBuffer.String(), "\n")
			dataBuffer.Reset()
			if len(lines) > 0 {
				dataBuffer.WriteString(lines[len(lines)-1])
				lines = lines[:len(lines)-1]
			}

			for _, line := range lines {
				line = strings.TrimSpace(line)
				if !strings.HasPrefix(line, "data: ") {
					continue
				}
				data := strings.TrimPrefix(line, "data: ")
				if data == "[DONE]" {
					return nil
				}
				var out protocol.OpenAIResponse
				if err := json.Unmarshal([]byte(data), &out); err != nil {
					log.Printf("failed to parse SSE chunk: %v, data: %s", err, data)
					continue
				}
				if err := callback(&out); err != nil {
					return err
				}
			}
		}
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

func (b *OpencodeBackend) ListModels(ctx context.Context) ([]protocol.Model, error) {
	if !b.initialized {
		return nil, errors.New("OpenCode backend not initialized")
	}

	// Try to fetch models from the API
	for attempt := 0; attempt < max(len(b.apiKeys), 1)*len(b.apiBaseURLs); attempt++ {
		apiKey := b.getNextAPIKey()
		baseURL := b.getNextBaseURL()

		models, err := b.fetchModels(ctx, baseURL, apiKey)
		if err != nil {
			continue
		}
		return models, nil
	}

	// Return default models if API fails
	return []protocol.Model{
		{ID: "opencode-sonnet", Object: "model", Created: time.Now().Unix(), OwnedBy: "opencode"},
		{ID: "opencode-haiku", Object: "model", Created: time.Now().Unix(), OwnedBy: "opencode"},
		{ID: "opencode-free", Object: "model", Created: time.Now().Unix(), OwnedBy: "opencode"},
	}, nil
}

func (b *OpencodeBackend) fetchModels(ctx context.Context, baseURL, apiKey string) ([]protocol.Model, error) {
	reqURL := baseURL + "/api/v0/models"

	httpReq, err := http.NewRequestWithContext(ctx, "GET", reqURL, nil)
	if err != nil {
		return nil, err
	}

	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", b.userAgent)
	httpReq.Header.Set("x-opencode-session", b.sessionID)

	if apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := b.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("models fetch failed: %d", resp.StatusCode)
	}

	var result struct {
		Data []struct {
			ID      string `json:"id"`
			Object  string `json:"object"`
			Created int64  `json:"created"`
			OwnedBy string `json:"owned_by"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}

	models := make([]protocol.Model, len(result.Data))
	for i, m := range result.Data {
		models[i] = protocol.Model{
			ID:      m.ID,
			Object:  m.Object,
			Created: m.Created,
			OwnedBy: m.OwnedBy,
		}
	}
	return models, nil
}

func (b *OpencodeBackend) HealthCheck(ctx context.Context) error {
	if !b.initialized {
		return errors.New("OpenCode backend not initialized")
	}

	// Quick health check
	baseURL := b.getNextBaseURL()
	reqURL := baseURL + "/health"

	httpReq, err := http.NewRequestWithContext(ctx, "GET", reqURL, nil)
	if err != nil {
		return err
	}
	httpReq.Header.Set("User-Agent", b.userAgent)

	resp, err := b.client.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health check failed: %s", resp.Status)
	}
	return nil
}

func (b *OpencodeBackend) Shutdown(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.client != nil {
		b.client.CloseIdleConnections()
	}
	b.initialized = false
	return nil
}

func (b *OpencodeBackend) SetHTTPClient(client backend.HTTPClient) {
	// This backend manages its own HTTP client; interface is no-op
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}