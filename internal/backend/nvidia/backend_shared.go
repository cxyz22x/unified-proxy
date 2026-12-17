//go:build nvidia || android_build

package nvidia

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/captcha"
	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/captchatls"
	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/hcaptcha"
	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/hcaptchapow"
	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/models"
	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/provider/nvidia"
	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/waftoken"
	"github.com/cxyz22x/unified-proxy/internal/jsExecutor"
	"github.com/cxyz22x/unified-proxy/internal/protocol"

	tlsclient "github.com/bogdanfinn/tls-client"
	tlsprofiles "github.com/bogdanfinn/tls-client/profiles"
	fhttp "github.com/bogdanfinn/fhttp"

	clipexec "github.com/router-for-me/CLIProxyAPI/v7/sdk/cliproxy/executor"
	sdktranslator "github.com/router-for-me/CLIProxyAPI/v7/sdk/translator"

	"github.com/cxyz22x/unified-proxy/internal/backend"
)

// NvidiaBackend is the shared backend implementation for both desktop and Android
type NvidiaBackend struct {
	// Configuration
	autoCaptcha   bool
	poolSize      int
	poolWorkers   int
	poolTTL       time.Duration
	poolIdle      time.Duration
	captchaWait   time.Duration
	coalesceMs    int
	maxInflight   int
	inflightWait  time.Duration
	modelRefresh  time.Duration
	modelCache    string
	flagCaptcha   string
	catalogCookie string
	captchaProxy  *url.URL

	// HTTP client and TLS
	client      *http.Client
	tlsConfig   *tls.Config
	tlsClient   tlsclient.HttpClient
	dialer      *net.Dialer

	// Model registry
	models      []models.ModelInfo
	modelMap    map[string]models.ModelInfo
	lastRefresh time.Time
	modelMu     sync.RWMutex

	// Captcha pool
	pool       *captcha.Pool
	poolMu     sync.Mutex

	// Request coalescing
	inflight    map[string]*inflightRequest
	inflightMu  sync.Mutex
	coalesceTicker *time.Ticker

	// Function ID pinning
	functionIDs map[string]string
	fidMu       sync.RWMutex

	// JSExecutor for WAF token extraction and hCaptcha PoW
	jsExecutor jsExecutor.JSExecutor

	// Lifecycle
	started bool
	ctx     context.Context
	cancel  context.CancelFunc
	exec    *nvidia.Executor
}

// inflightRequest tracks a coalesced request
type inflightRequest struct {
	ctx       context.Context
	req       *protocol.OpenAIRequest
	responses chan *protocol.OpenAIResponse
	err       error
	started   time.Time
}

// bypassHostProxyForEnv returns a proxy function that bypasses proxy for specific hosts
func bypassHostProxyForEnv(proxyURL string) func(*http.Request) (*url.URL, error) {
	if proxyURL == "" {
		return http.ProxyFromEnvironment
	}
	proxy, err := url.Parse(proxyURL)
	if err != nil {
		return http.ProxyFromEnvironment
	}
	return func(req *http.Request) (*url.URL, error) {
		// Bypass proxy for local addresses
		host := req.URL.Hostname()
		if host == "localhost" || host == "127.0.0.1" || host == "::1" ||
			strings.HasSuffix(host, ".local") ||
			strings.HasPrefix(host, "10.") ||
			strings.HasPrefix(host, "192.168.") ||
			(strings.HasPrefix(host, "172.") && isPrivate172(host)) {
			return nil, nil
		}
		return proxy, nil
	}
}

func isPrivate172(host string) bool {
	parts := strings.Split(host, ".")
	if len(parts) < 2 {
		return false
	}
	if parts[0] != "172" {
		return false
	}
	second, err := strconv.Atoi(parts[1])
	if err != nil {
		return false
	}
	return second >= 16 && second <= 31
}

// bypassHostProxy returns a proxy function that bypasses the proxy for a specific host
func bypassHostProxy(proxyFunc func(*http.Request) (*url.URL, error), bypassHost string) func(*http.Request) (*url.URL, error) {
	return func(req *http.Request) (*url.URL, error) {
		if req.URL.Hostname() == bypassHost {
			return nil, nil
		}
		if proxyFunc != nil {
			return proxyFunc(req)
		}
		return nil, nil
	}
}

// createTLSClient creates a tls-client HTTP client
func createTLSClient() (tlsclient.HttpClient, error) {
	jar := tlsclient.NewCookieJar()
	options := []tlsclient.HttpClientOption{
		tlsclient.WithTimeoutSeconds(120),
		tlsclient.WithClientProfile(tlsprofiles.Chrome_120),
		tlsclient.WithCookieJar(jar),
		tlsclient.WithInsecureSkipVerify(),
	}
	return tlsclient.NewHttpClient(tlsclient.NewNoopLogger(), options...)
}

// InitShared initializes shared backend components
func (b *NvidiaBackend) InitShared(ctx context.Context) error {
	b.ctx, b.cancel = context.WithCancel(ctx)

	// Initialize TLS client
	client, err := createTLSClient()
	if err != nil {
		return fmt.Errorf("create TLS client: %w", err)
	}
	b.tlsClient = client

	// Initialize HTTP client with proxy support
	b.client = &http.Client{
		Transport: &http.Transport{
			Proxy:              bypassHostProxyForEnv(""),
			DialContext:        b.dialer.DialContext,
			TLSClientConfig:    b.tlsConfig,
			MaxIdleConns:       100,
			IdleConnTimeout:    90 * time.Second,
			DisableCompression: true,
		},
		Timeout: 120 * time.Second,
	}

	// Initialize captcha pool if auto-captcha is enabled
	if b.autoCaptcha {
		poolCfg := captcha.PoolConfig{
			Size:        b.poolSize,
			Workers:     b.poolWorkers,
			TTL:         b.poolTTL,
			IdleTimeout: b.poolIdle,
		}
		b.pool = captcha.NewPool(b.ctx, b.powExtractTimed(), poolCfg)
	}

	// Load models
	if err := b.loadModels(); err != nil {
		return fmt.Errorf("load models: %w", err)
	}

	// Start coalescing ticker
	b.coalesceTicker = time.NewTicker(time.Duration(b.coalesceMs) * time.Millisecond)
	go b.coalesceLoop()

	b.started = true
	return nil
}

// loadModels loads the model registry from NVIDIA API or cache
func (b *NvidiaBackend) loadModels() error {
	b.modelMu.Lock()
	defer b.modelMu.Unlock()

	// Try to load from cache first
	if data, err := os.ReadFile(b.modelCache); err == nil {
		var cached struct {
			Models      []models.ModelInfo `json:"models"`
			FunctionIDs map[string]string `json:"function_ids"`
			Timestamp   time.Time      `json:"timestamp"`
		}
		if json.Unmarshal(data, &cached) == nil && time.Since(cached.Timestamp) < b.modelRefresh {
			b.models = cached.Models
			b.functionIDs = cached.FunctionIDs
			b.lastRefresh = cached.Timestamp
			for _, m := range b.models {
				b.modelMap[m.Slug] = m
			}
			log.Printf("Loaded %d models from cache", len(b.models))
			return nil
		}
	}

	// Fetch from API
	return b.refreshModels()
}

// refreshModels fetches models from NVIDIA API
func (b *NvidiaBackend) refreshModels() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, "GET", "https://buildapi.ngc.nvidia.com/v3/models?namespace=qc69jvmznzxy", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := b.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("models API returned %d", resp.StatusCode)
	}

	var apiResp struct {
		Models []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Description string `json:"description"`
			FunctionID  string `json:"function_id"`
		} `json:"models"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&apiResp); err != nil {
		return err
	}

	b.models = make([]models.ModelInfo, 0, len(apiResp.Models))
	b.modelMap = make(map[string]models.ModelInfo)
	b.functionIDs = make(map[string]string)

	for _, m := range apiResp.Models {
		model := models.ModelInfo{
			Slug:       m.ID,
			Namespace:  models.Namespace,
			FunctionID: m.FunctionID,
		}
		b.models = append(b.models, model)
		b.modelMap[m.ID] = model
		b.functionIDs[m.ID] = m.FunctionID
	}

	b.lastRefresh = time.Now()

	// Save to cache
	cacheData := struct {
		Models      []models.ModelInfo      `json:"models"`
		FunctionIDs map[string]string   `json:"function_ids"`
		Timestamp   time.Time           `json:"timestamp"`
	}{
		Models:      b.models,
		FunctionIDs: b.functionIDs,
		Timestamp:   b.lastRefresh,
	}
	if data, err := json.Marshal(cacheData); err == nil {
		os.WriteFile(b.modelCache, data, 0644)
	}

	log.Printf("Refreshed %d models from NVIDIA API", len(b.models))
	return nil
}

// coalesceLoop handles request coalescing for streaming responses
func (b *NvidiaBackend) coalesceLoop() {
	for range b.coalesceTicker.C {
		b.inflightMu.Lock()
		for key, req := range b.inflight {
			if time.Since(req.started) > b.inflightWait {
				req.err = fmt.Errorf("inflight timeout")
				close(req.responses)
				delete(b.inflight, key)
			}
		}
		b.inflightMu.Unlock()
	}
}

// getFunctionID returns the function ID for a model
func (b *NvidiaBackend) getFunctionID(modelID string) (string, bool) {
	b.fidMu.RLock()
	defer b.fidMu.RUnlock()
	fid, ok := b.functionIDs[modelID]
	return fid, ok
}

// setFunctionID sets the function ID for a model
func (b *NvidiaBackend) setFunctionID(modelID, functionID string) {
	b.fidMu.Lock()
	defer b.fidMu.Unlock()
	if b.functionIDs == nil {
		b.functionIDs = make(map[string]string)
	}
	b.functionIDs[modelID] = functionID
}


// ListModels returns the list of available models (shared implementation)
func (b *NvidiaBackend) ListModels(ctx context.Context) ([]protocol.Model, error) {
	b.modelMu.RLock()
	defer b.modelMu.RUnlock()
	result := make([]protocol.Model, 0, len(b.models))
	for _, m := range b.models {
		result = append(result, protocol.Model{
			ID:      m.Slug,
			Object:  "model",
			Created: time.Now().Unix(),
			OwnedBy: "nvidia",
			Name:    m.Slug,
		})
	}
	return result, nil
}

// Close cleans up backend resources (shared implementation)
func (b *NvidiaBackend) Close() error {
	if b.coalesceTicker != nil {
		b.coalesceTicker.Stop()
	}
	if b.pool != nil {
		b.pool.Close()
	}
	if b.cancel != nil {
		b.cancel()
	}
	if b.jsExecutor != nil {
		b.jsExecutor.Close()
	}
	return nil
}

// parseConfig parses the configuration map
func (b *NvidiaBackend) parseConfig(config map[string]any) {
	if v, ok := config["auto_captcha"].(bool); ok {
		b.autoCaptcha = v
	}
	if v, ok := config["pool_size"].(float64); ok {
		b.poolSize = int(v)
	}
	if v, ok := config["pool_workers"].(float64); ok {
		b.poolWorkers = int(v)
	}
	if v, ok := config["pool_ttl_seconds"].(float64); ok {
		b.poolTTL = time.Duration(v) * time.Second
	}
	if v, ok := config["pool_idle_seconds"].(float64); ok {
		b.poolIdle = time.Duration(v) * time.Second
	}
	if v, ok := config["captcha_wait_seconds"].(float64); ok {
		b.captchaWait = time.Duration(v) * time.Second
	}
	if v, ok := config["coalesce_ms"].(float64); ok {
		b.coalesceMs = int(v)
	}
	if v, ok := config["max_inflight"].(float64); ok {
		b.maxInflight = int(v)
	}
	if v, ok := config["inflight_wait_seconds"].(float64); ok {
		b.inflightWait = time.Duration(v) * time.Second
	}
	if v, ok := config["flag_captcha"].(string); ok {
		b.flagCaptcha = v
	}
	if v, ok := config["model_refresh_hours"].(float64); ok {
		b.modelRefresh = time.Duration(v) * time.Hour
	}
	if v, ok := config["model_cache"].(string); ok {
		b.modelCache = v
	}
	if v, ok := config["catalog_cookie"].(string); ok {
		b.catalogCookie = v
	}
	if v, ok := config["proxy"].(string); ok {
		b.setupProxy(v)
	}
}

// loadModelCache loads cached models at startup
func (b *NvidiaBackend) loadModelCache() {
	models.SetCacheFile(b.modelCache)
	if m, err := models.LoadCache(); err == nil {
		models.Replace(m)
		log.Printf("model cache: loaded %d models from %s", len(m), b.modelCache)
	} else if !errors.Is(err, os.ErrNotExist) {
		log.Printf("model cache: %v (using compiled-in snapshot)", err)
	}
}

// createCaptchaPool creates the captcha pool if auto mode
func (b *NvidiaBackend) createCaptchaPool() {
	if b.autoCaptcha {
		poolCfg := captcha.PoolConfig{
			Size:        b.poolSize,
			Workers:     b.poolWorkers,
			TTL:         b.poolTTL,
			IdleTimeout: b.poolIdle,
		}
		b.pool = captcha.NewPool(b.ctx, b.powExtractTimed(), poolCfg)
		log.Printf("captcha pool: solver=pow (pure Go, no browser) size=%d workers=%d ttl=%s idle=%s captcha-wait=%s",
			b.poolSize, b.poolWorkers, b.poolTTL, b.poolIdle, b.captchaWait)
	}
}

// createExecutor creates the NVIDIA executor
func (b *NvidiaBackend) createExecutor() {
	b.exec = nvidia.NewExecutor(nvidia.Options{
		FlagCaptcha:  b.flagCaptcha,
		Coalesce:     time.Duration(b.coalesceMs) * time.Millisecond,
		MaxInflight:  b.maxInflight,
		InflightWait: b.inflightWait,
		CaptchaWait:  b.captchaWait,
		HTTPClient:   b.client,
		Pool:         b.pool,
	})
}

func (b *NvidiaBackend) setupProxy(proxyURL string) {
	proxyURL = strings.TrimSpace(proxyURL)
	if proxyURL == "" {
		return
	}
	u, err := url.Parse(proxyURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		log.Printf("proxy: invalid URL %q", proxyURL)
		return
	}
	b.captchaProxy = u
	log.Printf("upstream proxy=%s (PoW solver + catalog; predict API direct)", proxyURL)
}

// powExtractTimed wraps the pure-Go hCaptcha PoW extractor with timing logs
func (b *NvidiaBackend) powExtractTimed() captcha.ExtractFunc {
	var (
		mu      sync.Mutex
		count   int
		total   time.Duration
		lastLog time.Time
	)
	return func(ctx context.Context) (string, error) {
		start := time.Now()
		token, info, err := hcaptcha.CaptchaTokenDetail(ctx, captcha.PlaygroundSitekey, captcha.PlaygroundHost)
		if err != nil {
			return "", err
		}
		elapsed := time.Since(start)

		mu.Lock()
		count++
		total += elapsed
		avg := total / time.Duration(count)
		rate := int(3600 / avg.Seconds())
		shouldLog := count <= 2 || time.Since(lastLog) > time.Minute
		if shouldLog {
			lastLog = time.Now()
		}
		mu.Unlock()

		if !shouldLog {
			return token, nil
		}
		difficulty := "-"
		if pow, perr := hcaptchapow.ParsePow(info.JWT); perr == nil {
			difficulty = strconv.FormatFloat(pow.Difficulty, 'f', -1, 64)
		}
		log.Printf("captcha pool: pow decoded in %s difficulty=%s (avg %s over %d solves, ~%d tokens/h/worker)",
			elapsed.Round(time.Millisecond), difficulty, avg.Round(time.Millisecond), count, rate)
		return token, nil
	}
}

// tlsClientAdapter adapts tls-client to models.TLSClient interface
type tlsClientAdapter struct {
	c tlsclient.HttpClient
}

func (a tlsClientAdapter) Do(req *http.Request) (*http.Response, error) {
	// Convert net/http.Request to fhttp.Request
	freq, err := fhttp.NewRequest(req.Method, req.URL.String(), req.Body)
	if err != nil {
		return nil, err
	}
	
	// Convert headers (both are map[string][]string but different named types)
	freq.Header = fhttp.Header(req.Header.Clone())
	
	freq.TransferEncoding = req.TransferEncoding
	freq.Close = req.Close
	freq.Host = req.Host
	freq.Form = req.Form
	freq.PostForm = req.PostForm
	freq.MultipartForm = req.MultipartForm
	
	// Convert trailer
	freq.Trailer = fhttp.Header(req.Trailer)
	
	freq.RemoteAddr = req.RemoteAddr
	freq.RequestURI = req.RequestURI
	
	// TLS state - fhttp.Request.TLS is ignored by HTTP client, set to nil
	freq.TLS = nil
	
	// Set context on the request
	freq = freq.WithContext(req.Context())

	// Execute with tls-client
	fresp, err := a.c.Do(freq)
	if err != nil {
		return nil, err
	}

	// Convert fhttp.Response to net/http.Response
	// Note: fresp.TLS is *utls.ConnectionState, but http.Response.TLS is *crypto/tls.ConnectionState
	// They have different structures; for client responses, TLS info is rarely needed.
	resp := &http.Response{
		Status:           fresp.Status,
		StatusCode:       fresp.StatusCode,
		Proto:            fresp.Proto,
		ProtoMajor:       fresp.ProtoMajor,
		ProtoMinor:       fresp.ProtoMinor,
		Header:           http.Header(fresp.Header),
		Body:             io.NopCloser(fresp.Body),
		ContentLength:    fresp.ContentLength,
		TransferEncoding: fresp.TransferEncoding,
		Close:            fresp.Close,
		Uncompressed:     fresp.Uncompressed,
		Trailer:          http.Header(fresp.Trailer),
		Request:          req,
		TLS:              nil, // utls.ConnectionState != crypto/tls.ConnectionState
	}
	
	return resp, nil
}

// Name returns the backend name (shared implementation)
func (b *NvidiaBackend) Name() string { return "nvidia" }

// ChatCompletion processes a chat completion request (shared implementation)
func (b *NvidiaBackend) ChatCompletion(ctx context.Context, req *protocol.OpenAIRequest) (*protocol.OpenAIResponse, error) {
	if b.exec == nil {
		return nil, errors.New("NVIDIA backend not initialized")
	}

	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	clipReq := clipexec.Request{
		Model:   req.Model,
		Payload: body,
		Format:  sdktranslator.FormatOpenAI,
	}

	opts := clipexec.Options{
		SourceFormat:     sdktranslator.FormatOpenAI,
		OriginalRequest:  body,
	}

	resp, err := b.exec.Execute(ctx, nil, clipReq, opts)
	if err != nil {
		return nil, err
	}

	var out protocol.OpenAIResponse
	if err := json.Unmarshal(resp.Payload, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ChatCompletionStream processes a streaming chat completion request (shared implementation)
func (b *NvidiaBackend) ChatCompletionStream(ctx context.Context, req *protocol.OpenAIRequest, callback func(*protocol.OpenAIResponse) error) error {
	if b.exec == nil {
		return errors.New("NVIDIA backend not initialized")
	}

	if req.Stream == nil || !*req.Stream {
		stream := true
		req.Stream = &stream
	}

	body, err := json.Marshal(req)
	if err != nil {
		return err
	}

	clipReq := clipexec.Request{
		Model:   req.Model,
		Payload: body,
		Format:  sdktranslator.FormatOpenAI,
	}

	opts := clipexec.Options{
		SourceFormat:     sdktranslator.FormatOpenAI,
		OriginalRequest:  body,
	}

	streamResult, err := b.exec.ExecuteStream(ctx, nil, clipReq, opts)
	if err != nil {
		return err
	}

	for chunk := range streamResult.Chunks {
		if chunk.Err != nil {
			return chunk.Err
		}
		var out protocol.OpenAIResponse
		if err := json.Unmarshal(chunk.Payload, &out); err != nil {
			return err
		}
		if err := callback(&out); err != nil {
			return err
		}
	}
	return nil
}

// HealthCheck verifies backend connectivity (shared implementation)
func (b *NvidiaBackend) HealthCheck(ctx context.Context) error {
	if b.exec == nil {
		return errors.New("NVIDIA backend not initialized")
	}
	modelList := models.All()
	if len(modelList) == 0 {
		return errors.New("no models available")
	}
	return nil
}

// Shutdown gracefully stops the backend (shared implementation)
func (b *NvidiaBackend) Shutdown(ctx context.Context) error {
	if b.coalesceTicker != nil {
		b.coalesceTicker.Stop()
	}
	if b.pool != nil {
		b.pool.Close()
	}
	if b.cancel != nil {
		b.cancel()
	}
	if b.jsExecutor != nil {
		b.jsExecutor.Close()
		b.jsExecutor = nil
	}
	b.started = false
	return nil
}

// SetHTTPClient allows injecting a custom HTTP client (for testing/proxy)
func (b *NvidiaBackend) SetHTTPClient(client backend.HTTPClient) {
	// Not directly applicable - we manage our own HTTP clients
}