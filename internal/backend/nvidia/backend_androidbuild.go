//go:build android_build

package nvidia

import (
	"context"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/captcha"
	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/captchatls"
	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/hcaptcha"
	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/hcaptchapow"
	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/models"
	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/provider/nvidia"
	"github.com/cxyz22x/unified-proxy/internal/jsExecutor"

	tlsclient "github.com/bogdanfinn/tls-client"
	tlsprofiles "github.com/bogdanfinn/tls-client/profiles"

	"github.com/cxyz22x/unified-proxy/internal/backend"
	"github.com/cxyz22x/unified-proxy/internal/protocol"
)

// AndroidBackend is the NVIDIA backend for Android
type AndroidBackend struct {
	*NvidiaBackend
}

func New() backend.Backend {
	b := &NvidiaBackend{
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
	
	// Initialize JSExecutor for Android
	jsExec, err := NewWebViewExecutor()
	if err != nil {
		log.Printf("Android WebView JSExecutor init failed: %v", err)
	} else {
		b.jsExecutor = jsExec
		log.Printf("Android WebView JSExecutor initialized")
	}
	
	return &AndroidBackend{b}
}

func init() {
	backend.Register("nvidia", New)
}

// Init initializes the Android backend
func (b *AndroidBackend) Init(ctx context.Context, config map[string]any) error {
	return b.NvidiaBackend.InitAndroid(ctx, config)
}

// Close closes the Android backend
func (b *AndroidBackend) Close() error {
	if b.NvidiaBackend.jsExecutor != nil {
		b.NvidiaBackend.jsExecutor.Close()
	}
	if b.NvidiaBackend.cancel != nil {
		b.NvidiaBackend.cancel()
	}
	return nil
}

// Name returns the backend name
func (b *AndroidBackend) Name() string {
	return "nvidia"
}

// AndroidNvidiaBackend wraps the NVIDIA backend for Android with JSExecutor integration
type AndroidNvidiaBackend struct {
	*NvidiaBackend
	jsExecutor JSExecutor
}

func NewAndroid() backend.Backend {
	b := &NvidiaBackend{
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
	
	// Initialize JSExecutor for Android
	jsExec, err := NewWebViewExecutor()
	if err != nil {
		log.Printf("Android WebView JSExecutor init failed: %v", err)
	} else {
		b.jsExecutor = jsExec
		log.Printf("Android WebView JSExecutor initialized")
	}
	
	return b
}

// InitAndroid initializes the backend with Android-specific JSExecutor integration
func (b *NvidiaBackend) InitAndroid(ctx context.Context, config map[string]any) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.started {
		return nil
	}

	// Parse config (same as Init)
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
		return err
	}

	// Set HTTP clients for hcaptcha and hsw
	hcaptcha.SetHTTPClient(&http.Client{Timeout: 60 * time.Second, Transport: captchaTransport})
	
	// Set HSWLoader on hcaptcha to use our JSExecutor's HSWLoader
	if b.jsExecutor != nil {
		hswLoader := b.jsExecutor.HSWLoader()
		if hswLoader != nil {
			hcaptcha.SetHSWLoader(hswLoader)
			log.Printf("HSWLoader set on hcaptcha from JSExecutor")
		}
	}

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

	// For Android, we use the JSExecutor for WAF token extraction
	// The waftoken package on Android will use the JSExecutor via SetJSExecutor
	if b.jsExecutor != nil {
		// Note: waftoken.SetJSExecutor would be called here if waftoken package was available
		// For now, we rely on the JSExecutor abstraction directly
		log.Printf("WAF token extraction available via JSExecutor")
	}

	// Model cache persistence
	models.SetCacheFile(b.modelCache)

	// Load cached models at startup
	if m, err := models.LoadCache(); err == nil {
		models.Replace(m)
		log.Printf("model cache: loaded %d models from %s", len(m), b.modelCache)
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
	log.Printf("NVIDIA backend initialized (Android) (auto_captcha=%v pool_size=%d coalesce_ms=%d max_inflight=%d)",
		b.autoCaptcha, b.poolSize, b.coalesceMs, b.maxInflight)
	return nil
}

// Override Init to use Android initialization
func (b *NvidiaBackend) Init(ctx context.Context, config map[string]any) error {
	return b.InitAndroid(ctx, config)
}

// Override Close to clean up JSExecutor
func (b *NvidiaBackend) Close() error {
	if b.jsExecutor != nil {
		b.jsExecutor.Close()
	}
	if b.cancel != nil {
		b.cancel()
	}
	return nil
}