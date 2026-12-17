//go:build linux || android_build

package v2tun

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/cxyz22x/unified-proxy/internal/backend"
	"github.com/cxyz22x/unified-proxy/internal/protocol"
)

func init() {
	backend.Register("v2tun", New)
}

type V2TUNBackend struct {
	running    bool
	config     V2TUNConfig
	ctx        context.Context
	cancel     context.CancelFunc
}

type V2TUNConfig struct {
	MTU           int    `json:"mtu"`
	Addresses     string `json:"addresses"`
	DNSServers    string `json:"dns_servers"`
	AllowedApps   string `json:"allowed_apps"`
	BlockedApps   string `json:"blocked_apps"`
	RouteMode     string `json:"route_mode"`
	ProxySettings string `json:"proxy_settings"`
}

func New() backend.Backend {
	return &V2TUNBackend{}
}

func (b *V2TUNBackend) Name() string { return "v2tun" }

func (b *V2TUNBackend) Init(ctx context.Context, config map[string]any) error {
	b.ctx, b.cancel = context.WithCancel(ctx)

	if v, ok := config["mtu"].(float64); ok {
		b.config.MTU = int(v)
	} else {
		b.config.MTU = 1500
	}
	if v, ok := config["addresses"].(string); ok {
		b.config.Addresses = v
	} else {
		b.config.Addresses = "10.0.0.1/24"
	}
	if v, ok := config["dns_servers"].(string); ok {
		b.config.DNSServers = v
	} else {
		b.config.DNSServers = "8.8.8.8,1.1.1.1"
	}
	if v, ok := config["allowed_apps"].(string); ok {
		b.config.AllowedApps = v
	}
	if v, ok := config["blocked_apps"].(string); ok {
		b.config.BlockedApps = v
	}
	if v, ok := config["route_mode"].(string); ok {
		b.config.RouteMode = v
	} else {
		b.config.RouteMode = "system"
	}
	if v, ok := config["proxy_settings"].(string); ok {
		b.config.ProxySettings = v
	}

	return nil
}

func (b *V2TUNBackend) Start() error {
	if b.running {
		return nil
	}
	b.running = true
	go b.processPackets()
	return nil
}

func (b *V2TUNBackend) stopInternal() error {
	b.running = false
	if b.cancel != nil {
		b.cancel()
	}
	return nil
}

func (b *V2TUNBackend) processPackets() {
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-b.ctx.Done():
			return
		case <-ticker.C:
			if !b.running {
				return
			}
		}
	}
}

func (b *V2TUNBackend) ChatCompletion(ctx context.Context, req *protocol.OpenAIRequest) (*protocol.OpenAIResponse, error) {
	return &protocol.OpenAIResponse{
		ID:      "v2tun-" + fmt.Sprintf("%d", time.Now().UnixNano()),
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   "v2tun-vpn",
		Choices: []protocol.Choice{
			{
				Index: 0,
				Message: protocol.Message{
					Role:    "assistant",
					Content: "V2-TUN VPN backend - routes traffic through configured proxy",
				},
				FinishReason: "stop",
			},
		},
		Usage: &protocol.Usage{},
	}, nil
}

func (b *V2TUNBackend) ChatCompletionStream(ctx context.Context, req *protocol.OpenAIRequest, callback func(*protocol.OpenAIResponse) error) error {
	_, err := b.ChatCompletion(ctx, req)
	return err
}

func (b *V2TUNBackend) ListModels(ctx context.Context) ([]protocol.Model, error) {
	return []protocol.Model{
		{ID: "v2tun-system", Object: "model", Created: 0, OwnedBy: "v2tun", Name: "V2-TUN System Route"},
		{ID: "v2tun-tun", Object: "model", Created: 0, OwnedBy: "v2tun", Name: "V2-TUN TUN Mode"},
		{ID: "v2tun-proxy", Object: "model", Created: 0, OwnedBy: "v2tun", Name: "V2-TUN Proxy Mode"},
	}, nil
}

func (b *V2TUNBackend) HealthCheck(ctx context.Context) error {
	if !b.running {
		return fmt.Errorf("V2-TUN not running")
	}
	return nil
}

func (b *V2TUNBackend) Shutdown(ctx context.Context) error {
	return b.stopInternal()
}

func (b *V2TUNBackend) SetHTTPClient(client backend.HTTPClient) {}

// JNI-compatible methods
func (b *V2TUNBackend) Setup(ctx context.Context, mtu int, addresses, dns, allowed, blocked string) (string, error) {
	b.config.MTU = mtu
	b.config.Addresses = addresses
	b.config.DNSServers = dns
	b.config.AllowedApps = allowed
	b.config.BlockedApps = blocked

	if err := b.Start(); err != nil {
		return "", err
	}

	return `{"success": true}`, nil
}

func (b *V2TUNBackend) ConfigureProxy(ctx context.Context, proxyJSON string) (string, error) {
	b.config.ProxySettings = proxyJSON
	return `{"success": true}`, nil
}

func (b *V2TUNBackend) GetStats(ctx context.Context) (string, error) {
	stats := map[string]any{
		"running":       b.running,
		"mtu":           b.config.MTU,
		"addresses":     b.config.Addresses,
		"dns_servers":   b.config.DNSServers,
		"route_mode":    b.config.RouteMode,
		"rx_bytes":      0,
		"tx_bytes":      0,
		"rx_packets":    0,
		"tx_packets":    0,
	}

	data, _ := json.Marshal(stats)
	return string(data), nil
}

func (b *V2TUNBackend) StopVPN(ctx context.Context) (string, error) {
	if err := b.stopInternal(); err != nil {
		return "", err
	}
	return `{"success": true}`, nil
}