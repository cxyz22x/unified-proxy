package vpn

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/cxyz22x/unified-proxy/internal/backend"
	"github.com/cxyz22x/unified-proxy/internal/protocol"
)

type VPNBackend struct {
	mu            sync.RWMutex
	proxies       []ProxyConfig
	activeProxy   string
	client        *http.Client
	updateInterval time.Duration
	stopChan      chan struct{}
}

type ProxyConfig struct {
	Name     string `json:"name"`
	URL      string `json:"url"`
	Type     string `json:"type"`     // http, socks5, v2ray, trojan, shadowsocks
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	Region   string `json:"region,omitempty"`
	Latency  int    `json:"latency_ms,omitempty"`
	Score    int    `json:"score,omitempty"`
	LastUsed time.Time `json:"last_used,omitempty"`
}

func New() backend.Backend {
	return &VPNBackend{
		client: &http.Client{Timeout: 10 * time.Second},
		proxies: make([]ProxyConfig, 0),
		updateInterval: 30 * time.Minute,
		stopChan: make(chan struct{}),
	}
}

func (b *VPNBackend) Name() string { return "vpn" }

func (b *VPNBackend) Init(ctx context.Context, config map[string]any) error {
	// Load built-in proxy sources
	b.loadBuiltinSources()

	// Start auto-updater
	go b.autoUpdate(ctx)

	// Initial fetch
	return b.fetchAllSources(ctx)
}

func (b *VPNBackend) loadBuiltinSources() {
	// Well-known free proxy/VPN list sources
	sources := []string{
		"https://raw.githubusercontent.com/TheSpeedX/PROXY-List/master/http.txt",
		"https://raw.githubusercontent.com/TheSpeedX/PROXY-List/master/socks5.txt",
		"https://raw.githubusercontent.com/TheSpeedX/PROXY-List/master/socks4.txt",
		"https://raw.githubusercontent.com/monosans/proxy-list/main/proxies/http.txt",
		"https://raw.githubusercontent.com/monosans/proxy-list/main/proxies/socks5.txt",
		"https://raw.githubusercontent.com/mmpx12/proxy-list/master/http.txt",
		"https://raw.githubusercontent.com/mmpx12/proxy-list/master/socks5.txt",
		"https://raw.githubusercontent.com/hookzof/socks5_list/master/proxy.txt",
		"https://raw.githubusercontent.com/ShiftyTR/Proxy-List/master/http.txt",
		"https://raw.githubusercontent.com/ShiftyTR/Proxy-List/master/socks5.txt",
		"https://api.proxyscrape.com/v2/?request=displayproxies&protocol=http&timeout=10000&country=all&ssl=all&anonymity=all",
		"https://api.proxyscrape.com/v2/?request=displayproxies&protocol=socks5&timeout=10000&country=all&ssl=all&anonymity=all",
		"https://www.proxy-list.download/api/v1/get?type=http",
		"https://www.proxy-list.download/api/v1/get?type=socks5",
		"https://proxylist.geonode.com/api/proxy-list?limit=500&page=1&sort_by=lastChecked&sort_type=desc&protocols=http%2Chttps%2Csocks4%2Csocks5",
	}

	for _, src := range sources {
		b.mu.Lock()
		b.proxies = append(b.proxies, ProxyConfig{
			Name: "source:" + extractDomain(src),
			URL:  src,
			Type: "source",
		})
		b.mu.Unlock()
	}
}

func (b *VPNBackend) autoUpdate(ctx context.Context) {
	ticker := time.NewTicker(b.updateInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-b.stopChan:
			return
		case <-ticker.C:
			b.fetchAllSources(ctx)
		}
	}
}

func (b *VPNBackend) fetchAllSources(ctx context.Context) error {
	b.mu.RLock()
	sources := make([]ProxyConfig, 0)
	for _, p := range b.proxies {
		if p.Type == "source" {
			sources = append(sources, p)
		}
	}
	b.mu.RUnlock()

	var wg sync.WaitGroup
	for _, src := range sources {
		wg.Add(1)
		go func(s ProxyConfig) {
			defer wg.Done()
			b.fetchSource(ctx, s.URL)
		}(src)
	}
	wg.Wait()

	// Test and score proxies
	b.testAndScoreProxies(ctx)
	return nil
}

func (b *VPNBackend) fetchSource(ctx context.Context, sourceURL string) {
	req, err := http.NewRequestWithContext(ctx, "GET", sourceURL, nil)
	if err != nil {
		return
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; UnifiedProxy/1.0)")

	resp, err := b.client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return
	}

	lines := strings.Split(string(body), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		// Parse proxy line (ip:port or user:pass@ip:port)
		proxy := parseProxyLine(line, sourceURL)
		if proxy != nil {
			b.mu.Lock()
			// Check if already exists
			exists := false
			for i, p := range b.proxies {
				if p.URL == proxy.URL && p.Type != "source" {
					b.proxies[i] = *proxy
					exists = true
					break
				}
			}
			if !exists {
				b.proxies = append(b.proxies, *proxy)
			}
			b.mu.Unlock()
		}
	}
}

func parseProxyLine(line, sourceURL string) *ProxyConfig {
	// Handle various formats: ip:port, user:pass@ip:port, protocol://ip:port
	var proxyURL string
	proxyType := "http"

	if strings.Contains(line, "://") {
		u, err := url.Parse(line)
		if err != nil {
			return nil
		}
		proxyURL = u.Host
		proxyType = u.Scheme
	} else if strings.Contains(line, "@") {
		// user:pass@ip:port
		proxyURL = line
		if strings.Contains(line, "socks5") {
			proxyType = "socks5"
		}
	} else {
		// ip:port
		proxyURL = line
	}

	// Determine type from source URL
	if strings.Contains(sourceURL, "socks5") {
		proxyType = "socks5"
	} else if strings.Contains(sourceURL, "socks4") {
		proxyType = "socks4"
	}

	return &ProxyConfig{
		Name:   proxyURL,
		URL:    proxyURL,
		Type:   proxyType,
		Region: "auto",
	}
}

func (b *VPNBackend) testAndScoreProxies(ctx context.Context) {
	b.mu.RLock()
	proxies := make([]ProxyConfig, 0)
	for _, p := range b.proxies {
		if p.Type != "source" {
			proxies = append(proxies, p)
		}
	}
	b.mu.RUnlock()

	var wg sync.WaitGroup
	sem := make(chan struct{}, 50) // Limit concurrent tests

	for i := range proxies {
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int) {
			defer wg.Done()
			defer func() { <-sem }()

			start := time.Now()
			err := b.testProxy(ctx, proxies[idx].URL, proxies[idx].Type)
			latency := time.Since(start)

			b.mu.Lock()
			for j := range b.proxies {
				if b.proxies[j].URL == proxies[idx].URL && b.proxies[j].Type != "source" {
					if err == nil {
						b.proxies[j].Latency = int(latency.Milliseconds())
						b.proxies[j].Score = b.calculateScore(latency)
						b.proxies[j].LastUsed = time.Now()
					} else {
						b.proxies[j].Score = -1
					}
					break
				}
			}
			b.mu.Unlock()
		}(i)
	}
	wg.Wait()

	// Sort by score
	b.mu.Lock()
	// Simple bubble sort for top proxies
	for i := 0; i < len(b.proxies)-1; i++ {
		for j := 0; j < len(b.proxies)-i-1; j++ {
			if b.proxies[j].Score < b.proxies[j+1].Score {
				b.proxies[j], b.proxies[j+1] = b.proxies[j+1], b.proxies[j]
			}
		}
	}
	b.mu.Unlock()
}

func (b *VPNBackend) testProxy(ctx context.Context, proxyURL, proxyType string) error {
	// Build proxy URL
	var proxy *url.URL
	var err error

	switch proxyType {
	case "socks5":
		proxy, err = url.Parse("socks5://" + proxyURL)
	case "socks4":
		proxy, err = url.Parse("socks4://" + proxyURL)
	default:
		proxy, err = url.Parse("http://" + proxyURL)
	}
	if err != nil {
		return err
	}

	transport := &http.Transport{
		Proxy: http.ProxyURL(proxy),
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   5 * time.Second,
	}

	req, err := http.NewRequestWithContext(ctx, "GET", "http://httpbin.org/ip", nil)
	if err != nil {
		return err
	}

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	return nil
}

func (b *VPNBackend) calculateScore(latency time.Duration) int {
	ms := latency.Milliseconds()
	if ms < 100 {
		return 1000 - int(ms)
	} else if ms < 500 {
		return 500 - int(ms)
	} else if ms < 1000 {
		return 200 - int(ms/5)
	}
	return 50 - int(ms/20)
}

func (b *VPNBackend) ChatCompletion(ctx context.Context, req *protocol.OpenAIRequest) (*protocol.OpenAIResponse, error) {
	// VPN backend doesn't do inference, it provides proxy routing
	// This would be used to route requests through best proxy
	return &protocol.OpenAIResponse{
		ID:      "vpn-" + fmt.Sprintf("%d", time.Now().UnixNano()),
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   "vpn-proxy",
		Choices: []protocol.Choice{
			{
				Index: 0,
				Message: protocol.Message{
					Role:    "assistant",
					Content: "VPN proxy backend - use for routing requests through proxies",
				},
				FinishReason: "stop",
			},
		},
		Usage: &protocol.Usage{},
	}, nil
}

func (b *VPNBackend) ChatCompletionStream(ctx context.Context, req *protocol.OpenAIRequest, callback func(*protocol.OpenAIResponse) error) error {
	_, err := b.ChatCompletion(ctx, req) // Simplified
	return err
}

func (b *VPNBackend) ListModels(ctx context.Context) ([]protocol.Model, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	models := []protocol.Model{
		{ID: "auto-best", Object: "model", Created: 0, OwnedBy: "vpn", Name: "Auto Best Proxy"},
		{ID: "auto-fastest", Object: "model", Created: 0, OwnedBy: "vpn", Name: "Fastest Proxy"},
		{ID: "auto-random", Object: "model", Created: 0, OwnedBy: "vpn", Name: "Random Proxy"},
	}

	// Add top proxies as models
	count := 0
	for _, p := range b.proxies {
		if p.Type != "source" && p.Score > 0 && count < 20 {
			models = append(models, protocol.Model{
				ID:      "proxy-" + p.URL,
				Object:  "model",
				Created: 0,
				OwnedBy: "vpn",
				Name:    fmt.Sprintf("%s (%dms, score:%d)", p.URL, p.Latency, p.Score),
			})
			count++
		}
	}

	return models, nil
}

func (b *VPNBackend) HealthCheck(ctx context.Context) error {
	b.mu.RLock()
	working := 0
	for _, p := range b.proxies {
		if p.Type != "source" && p.Score > 0 {
			working++
		}
	}
	b.mu.RUnlock()

	if working == 0 {
		return fmt.Errorf("no working proxies")
	}
	return nil
}

func (b *VPNBackend) Shutdown(ctx context.Context) error {
	close(b.stopChan)
	return nil
}

func (b *VPNBackend) SetHTTPClient(client backend.HTTPClient) {}

func (b *VPNBackend) GetBestProxy() *ProxyConfig {
	b.mu.RLock()
	defer b.mu.RUnlock()

	for _, p := range b.proxies {
		if p.Type != "source" && p.Score > 0 {
			return &p
		}
	}
	return nil
}

func (b *VPNBackend) GetAllProxies() []ProxyConfig {
	b.mu.RLock()
	defer b.mu.RUnlock()

	result := make([]ProxyConfig, 0)
	for _, p := range b.proxies {
		if p.Type != "source" {
			result = append(result, p)
		}
	}
	return result
}

func extractDomain(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	return u.Host
}

func init() {
	backend.Register("vpn", New)
}