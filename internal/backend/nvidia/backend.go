// Package nvidia provides the NVIDIA playground backend using the actual nvidia-playgroud-go codebase.
//go:build nvidia && !android_build
package nvidia

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

	tlsclient "github.com/bogdanfinn/tls-client"
	tlsprofiles "github.com/bogdanfinn/tls-client/profiles"

	"github.com/cxyz22x/unified-proxy/internal/backend"
	"github.com/cxyz22x/unified-proxy/internal/protocol"
	
	clipexec "github.com/router-for-me/CLIProxyAPI/v7/sdk/cliproxy/executor"
	sdktranslator "github.com/router-for-me/CLIProxyAPI/v7/sdk/translator"
)

func init() {
	backend.Register("nvidia", New)
}

// NvidiaBackend wraps the actual NVIDIA playground executor from nvidia-playgroud-go
type NvidiaBackend struct {
	exec         *nvidia.Executor
	pool         *captcha.Pool
	httpClient   *http.Client
	captchaProxy *url.URL
	modelRefresh time.Duration
	modelCache   string
	catalogCookie string
	autoCaptcha  bool
	poolSize     int
	poolWorkers  int
	poolTTL      time.Duration
	poolIdle     time.Duration
	captchaWait  time.Duration
	coalesceMs   int
	maxInflight  int
	inflightWait time.Duration
	flagCaptcha  string

	// JSExecutor for WAF token and hCaptcha hsw (v8go on desktop, WebView on Android)
	jsExecutor JSExecutor

	mu      sync.Mutex
	started bool
	ctx     context.Context
	cancel  context.CancelFunc
}

func New() backend.Backend {
	return &NvidiaBackend{
		// Defaults matching nvidia-playgroud-go cmd/serve
		autoCaptcha:  true,
		poolSize:     3,
		poolWorkers:  1,
		poolTTL:      90 * time.Second,
		poolIdle:     3 * time.Minute,
		captchaWait:  30 * time.Second,
		coalesceMs:   16,
		maxInflight:  8,
		inflightWait: 30 * time.Second,
		modelRefresh: 6 * time.Hour,
		modelCache:   "models_cache.json",
	}
}

func (b *NvidiaBackend) Name() string { return "nvidia" }

func (b *NvidiaBackend) Init(ctx context.Context, config map[string]any) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.started {
		return nil
	}

	// Parse config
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

	b.ctx, b.cancel = context.WithCancel(ctx)

	// Initialize JSExecutor for WAF token extraction and hCaptcha hsw (v8go on desktop, WebView on Android)
	var err error
	b.jsExecutor, err = NewJSExecutor()
	if err != nil {
		log.Printf("JSExecutor init failed: %v (WAF token extraction will use fallback)", err)
	} else {
		// Set the JSExecutor for waftoken package
		waftoken.SetJSExecutor(b.jsExecutor)
		log.Printf("JSExecutor initialized for WAF token extraction")
	}

	// Initialize HTTP transport (shared with captcha/PoW solver, catalog scraper)
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   30 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   64,
		MaxConnsPerHost:       0,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ResponseHeaderTimeout: 120 * time.Second,
	}

	// Setup proxy for captcha/PoW and catalog (NOT for predict API)
	if b.captchaProxy != nil {
		transport.Proxy = http.ProxyURL(b.captchaProxy)
	}
	// Predict requests to NVIDIA gateway are latency-sensitive and reachable without proxy
	transport.Proxy = bypassHostProxy(transport.Proxy, models.PredictBase)

	b.httpClient = &http.Client{Timeout: 0, Transport: transport}

	// Dedicated transport for hCaptcha PoW solver (sticky connection for IP consistency)
	baseCaptchaTransport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   30 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     false,
		MaxIdleConns:          4,
		MaxIdleConnsPerHost:   2,
		MaxConnsPerHost:       1,
		IdleConnTimeout:       120 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
	}
	if b.captchaProxy != nil {
		baseCaptchaTransport.Proxy = http.ProxyURL(b.captchaProxy)
	}

	captchaTransport, err := captchatls.New(baseCaptchaTransport, b.captchaProxy)
	if err != nil {
		return fmt.Errorf("captcha transport: %w", err)
	}
	hcaptcha.SetHTTPClient(&http.Client{Timeout: 60 * time.Second, Transport: captchaTransport})
	hsw.SetHTTPClient(&http.Client{Timeout: 60 * time.Second, Transport: captchaTransport})
	models.SetHTTPClient(&http.Client{Timeout: 30 * time.Second, Transport: transport})

	// tls-client for model catalog (Chrome TLS fingerprint)
	tlsOpts := []tlsclient.HttpClientOption{
		tlsclient.WithClientProfile(tlsprofiles.Chrome_131),
		tlsclient.WithTimeoutSeconds(30),
	}
	if b.captchaProxy != nil {
		proxyURL := b.captchaProxy.String()
		tlsOpts = append(tlsOpts, tlsclient.WithProxyUrl(strings.Replace(proxyURL, "socks5h://", "socks5://", 1)))
	}
	if tc, err := tlsclient.NewHttpClient(tlsclient.NewNoopLogger(), tlsOpts...); err == nil {
		models.SetTLSClient(tlsClientAdapter{c: tc})
		log.Printf("model catalog: impersonating Chrome TLS/HTTP2 fingerprint (tls-client)")
	} else {
		log.Printf("model catalog: tls-client init failed (%v); using standard transport", err)
	}

	if b.catalogCookie != "" {
		models.SetCatalogCookie(b.catalogCookie)
		log.Printf("model catalog: using aws-waf-token cookie from config")
	}

	// AWS WAF challenge solving for filtered catalog
	waftoken.SetProxy(b.captchaProxy.String())
	models.RegisterMinter(waftoken.Mint)
	log.Printf("model catalog: auto WAF token minting enabled (proxy=%v)", b.captchaProxy != nil)

	// Model cache persistence
	models.SetCacheFile(b.modelCache)

	// Load cached models at startup
	if m, err := models.LoadCache(); err == nil {
		models.Replace(m)
		log.Printf("model cache: loaded %d models from %s", len(m), b.modelCache)
	} else if !errors.Is(err, os.ErrNotExist) {
		log.Printf("model cache: %v (using compiled-in snapshot)", err)
	}

	// Create captcha pool if auto mode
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

	// Create NVIDIA executor
	b.exec = nvidia.NewExecutor(nvidia.Options{
		FlagCaptcha:  b.flagCaptcha,
		Coalesce:     time.Duration(b.coalesceMs) * time.Millisecond,
		MaxInflight:  b.maxInflight,
		InflightWait: b.inflightWait,
		CaptchaWait:  b.captchaWait,
		HTTPClient:   b.httpClient,
		Pool:         b.pool,
	})

	b.started = true
	log.Printf("NVIDIA backend initialized (auto_captcha=%v pool_size=%d coalesce_ms=%d max_inflight=%d)",
		b.autoCaptcha, b.poolSize, b.coalesceMs, b.maxInflight)
	return nil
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

func (b *NvidiaBackend) ChatCompletion(ctx context.Context, req *protocol.OpenAIRequest) (*protocol.OpenAIResponse, error) {
	if b.exec == nil {
		return nil, errors.New("NVIDIA backend not initialized")
	}

	// Convert protocol.OpenAIRequest to CLIProxyAPI request format
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	clipReq := clipexec.Request{
		Model:   req.Model,
		Payload: body,
		Headers: http.Header{},
	}

	opts := clipexec.Options{
		SourceFormat:     sdktranslator.FormatOpenAI,
		OriginalRequest:  req,
		Headers:          http.Header{},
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

func (b *NvidiaBackend) ChatCompletionStream(ctx context.Context, req *protocol.OpenAIRequest, callback func(*protocol.OpenAIResponse) error) error {
	if b.exec == nil {
		return errors.New("NVIDIA backend not initialized")
	}

	// Force streaming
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
		Headers: http.Header{},
	}

	opts := clipexec.Options{
		SourceFormat:     sdktranslator.FormatOpenAI,
		OriginalRequest:  req,
		Headers:          http.Header{},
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

func (b *NvidiaBackend) ListModels(ctx context.Context) ([]protocol.Model, error) {
	modelList := models.All()
	result := make([]protocol.Model, 0, len(modelList))
	for id := range modelList {
		result = append(result, protocol.Model{
			ID:      id,
			Object:  "model",
			Created: time.Now().Unix(),
			OwnedBy: "nvidia",
		})
	}
	return result, nil
}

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

func (b *NvidiaBackend) Shutdown(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.cancel != nil {
		b.cancel()
	}
	if b.pool != nil {
		b.pool.Close()
	}
	if b.jsExecutor != nil {
		b.jsExecutor.Close()
		b.jsExecutor = nil
	}
	b.started = false
	return nil
}

func (b *NvidiaBackend) SetHTTPClient(client backend.HTTPClient) {
	// Not directly applicable - we manage our own HTTP clients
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
	return a.c.Do(req)
}

// bypassHostProxy wraps pf so that requests to the given base URL always dial directly
func bypassHostProxy(pf func(*http.Request) (*url.URL, error), baseURL string) func(*http.Request) (*url.URL, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return pf
	}
	directHost := strings.ToLower(u.Hostname())
	return func(req *http.Request) (*url.URL, error) {
		if req != nil && req.URL != nil && strings.EqualFold(req.URL.Hostname(), directHost) {
			return nil, nil
		}
		return pf(req)
	}
}