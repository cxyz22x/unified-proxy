//go:build android_build
// +build android_build

package hsw

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/cxyz22x/unified-proxy/internal/jsExecutor"
)

const (
	// ChecksiteBase is the checksiteconfig URL for hCaptcha
	ChecksiteBase = "https://newassets.hcaptcha.com/checksiteconfig"

	// AssetBase is where hCaptcha serves hsw.js and challenge assets.
	AssetBase = "https://newassets.hcaptcha.com"
)

var (
	httpClient *http.Client
	jsExec     jsExecutor.HSWLoader
)

// SetHTTPClient sets the HTTP client for hsw fetches
func SetHTTPClient(c *http.Client) {
	httpClient = c
}

// SetHSWLoader sets the HSWLoader for hsw bundle loading
func SetHSWLoader(loader jsExecutor.HSWLoader) {
	jsExec = loader
}

func getHTTPClient() *http.Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 60 * time.Second}
	}
	return httpClient
}

// FetchAsset fetches the hsw.js asset from newassets.hcaptcha.com
func FetchAsset(ctx context.Context, assetURL, referer, sri, userAgent string) ([]byte, error) {
	client := getHTTPClient()
	req, err := http.NewRequestWithContext(ctx, "GET", assetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", "en-US,en;q=0.5")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch asset: status %d", resp.StatusCode)
	}

	// Read body
	body := make([]byte, 0, 1024*1024)
	buf := make([]byte, 32*1024)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			body = append(body, buf[:n]...)
		}
		if err != nil {
			break
		}
	}
	return body, nil
}

// FetchChallenge fetches the hCaptcha challenge
func FetchChallenge(ctx context.Context, sitekey, host string) (jwt, location string, err error) {
	// Placeholder - would need actual implementation
	return "", "", errors.New("not implemented on Android")
}

// LocationFromJWT extracts location from JWT
func LocationFromJWT(jwt string) (string, error) {
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		return "", errors.New("invalid JWT format")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", err
	}
	var claims map[string]interface{}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return "", err
	}
	if loc, ok := claims["l"].(string); ok {
		return loc, nil
	}
	return "", errors.New("location not found in JWT")
}

	// ChecksiteResponse mirrors the relevant fields of checksiteconfig.
	type ChecksiteResponse struct {
		C struct {
			Type string `json:"type"`
			Req  string `json:"req"`
			Key  string `json:"key"`
			JWT  string `json:"jwt"`
		} `json:"c"`
		L        string `json:"l"`
		Pass     bool   `json:"pass"`
		Features struct {
			EncGetReq bool `json:"enc_get_req"`
		} `json:"features"`
	}

// AssetURL returns the asset URL for a location
func AssetURL(location string) string {
		if strings.HasPrefix(location, "/") {
			return AssetBase + location + "/hsw.js"
		}
		return AssetBase + "/c/" + location + "/hsw.js"
}

// Download downloads the hsw bundle
func Download(ctx context.Context, location string) ([]byte, error) {
	url := AssetURL(location)
	return FetchAsset(ctx, url, "", "", "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36")
}

// Bundle represents a prepared hsw bundle (Android implementation)
type Bundle struct {
	Version string
	Source  string
	Exports string
	URL     string // full download URL
}

// Close implements jsExecutor.HSWBundle
func (b *Bundle) Close() {}

// HeapStats implements jsExecutor.HSWBundle
func (b *Bundle) HeapStats() jsExecutor.HSWHeapStats {
	return jsExecutor.HSWHeapStats{}
}

// Load loads and prepares a hsw bundle from location
func Load(ctx context.Context, location string) (*Bundle, error) {
	// Use JSExecutor's HSWLoader if available
	if jsExec != nil {
		_, err := jsExec.Load(ctx, location)
		if err != nil {
			return nil, err
		}
		// Convert jsExecutor.HSWBundle to our Bundle
		// For now, return a basic bundle
		return &Bundle{Version: "v1", Source: "loaded from JSExecutor", Exports: "hsw"}, nil
	}
	// Fallback to downloading and preparing
	raw, err := Download(ctx, location)
	if err != nil {
		return nil, err
	}
	return Prepare(raw)
}

// Prepare prepares a hsw bundle from raw bytes
func Prepare(raw []byte) (*Bundle, error) {
	// Simplified - just create a basic bundle
	return &Bundle{
		Version: "v1",
		Source:  string(raw),
		Exports: "hsw",
	}, nil
}

// SyncWasmInstantiate patches WASM instantiation
func syncWasmInstantiate(src string) (out string, count int) {
	return src, 0
}

// wasmTrapPatchJS returns JS to patch WASM trap
func wasmTrapPatchJS(bytesVar string) string {
	return ""
}

// syncWasmInstantiateBare patches bare WASM instantiation
func syncWasmInstantiateBare(src string) (out string, count int) {
	return src, 0
}

// CloseBody closes an io.Closer
func CloseBody(c interface{}) {
	if closer, ok := c.(interface{ Close() error }); ok {
		closer.Close()
	}
}

// ResetConnections resets HTTP connections (no-op on Android)
func ResetConnections() {
	// No-op on Android - connections are managed by JSExecutor
}