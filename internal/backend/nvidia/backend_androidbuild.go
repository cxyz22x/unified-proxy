//go:build android_build

package nvidia

import (
	"context"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/captcha"
	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/captchatls"
	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/hcaptcha"
	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/models"
	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/provider/nvidia"
	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/waftoken"
	"github.com/cxyz22x/unified-proxy/internal/jsExecutor"
	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/hsw"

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
	jsExec, err := NewJSExecutor()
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
	return b.NvidiaBackend.Close()
}

// Name returns the backend name
func (b *AndroidBackend) Name() string {
	return "nvidia"
}

// hcaptchaHSWLoaderAdapter adapts jsExecutor.HSWLoader to hcaptcha.HSWLoader
type hcaptchaHSWLoaderAdapter struct {
	loader jsExecutor.HSWLoader
}

func (a *hcaptchaHSWLoaderAdapter) LoadSolver(ctx context.Context, location string) (hcaptcha.HSWSolver, error) {
	jsSolver, err := a.loader.LoadSolver(ctx, location)
	if err != nil {
		return nil, err
	}
	return &hcaptchaHSWSolverAdapter{solver: jsSolver}, nil
}

// hcaptchaHSWSolverAdapter adapts jsExecutor.HSWSolver to hcaptcha.HSWSolver
type hcaptchaHSWSolverAdapter struct {
	solver jsExecutor.HSWSolver
}

func (a *hcaptchaHSWSolverAdapter) SolveRequest(ctx context.Context, jwt, href string) (string, error) {
	return a.solver.SolveRequest(ctx, jwt, href)
}

func (a *hcaptchaHSWSolverAdapter) Crypto(ctx context.Context, rounds int, plain []byte) ([]byte, error) {
	return a.solver.Crypto(ctx, rounds, plain)
}

func (a *hcaptchaHSWSolverAdapter) Close() {
	a.solver.Close()
}

// InitAndroid initializes the backend with Android-specific JSExecutor integration
func (b *NvidiaBackend) InitAndroid(ctx context.Context, config map[string]any) error {
	if b.started {
		return nil
	}

	// Parse config using shared function
	b.parseConfig(config)

	// Initialize shared components
	if err := b.InitShared(ctx); err != nil {
		return err
	}

	// Android-specific: Setup HTTP transport for captcha/PoW and catalog
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           b.dialer.DialContext,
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

	b.client = &http.Client{Timeout: 0, Transport: transport}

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
	
	// Set HSWLoader on hcaptcha to use our JSExecutor's HSWLoader (with adapter)
	if b.jsExecutor != nil {
		hswLoader := b.jsExecutor.HSWLoader()
		if hswLoader != nil {
			hcaptcha.SetHSWLoader(&hcaptchaHSWLoaderAdapter{loader: hswLoader})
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

	// Register Android-specific implementations for waftoken and hsw
	waftoken.SetJSExecutor(b.jsExecutor)
	hsw.SetHSWLoader(b.jsExecutor.HSWLoader())

	// Load cached models at startup
	b.loadModelCache()

	// Create captcha pool if auto mode (shared function)
	b.createCaptchaPool()

	// Create NVIDIA executor (shared function)
	b.createExecutor()

	b.started = true
	log.Printf("NVIDIA backend initialized (Android) (auto_captcha=%v pool_size=%d coalesce_ms=%d max_inflight=%d)",
		b.autoCaptcha, b.poolSize, b.coalesceMs, b.maxInflight)
	return nil
}