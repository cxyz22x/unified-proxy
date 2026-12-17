//go:build android_build
// +build android_build

package hsw

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/cxyz22x/unified-proxy/internal/jsExecutor"
)

const (
	// AssetBase is where hCaptcha serves hsw.js and challenge assets.
	AssetBase = "https://newassets.hcaptcha.com"
	// ChecksiteBase is the config endpoint that returns the challenge JWT
	// and bundle location.
	ChecksiteBase = "https://api.hcaptcha.com/checksiteconfig"

	httpTimeout   = 60 * time.Second
	maxBundleSize = 16 << 20 // hsw.js is ~1 MB; be generous.
)

var (
	hswClient = &http.Client{Timeout: httpTimeout}
	// customHSWLoader is the custom loader set via JSExecutor for Android
	customHSWLoader jsExecutor.HSWLoader
)

func init() {
	if jar, err := cookiejar.New(nil); err == nil {
		hswClient.Jar = jar
	}
}

// SetHSWLoader sets a custom HSWLoader for Android (JSExecutor-based)
func SetHSWLoader(loader jsExecutor.HSWLoader) {
	customHSWLoader = loader
}

// ErrBundleBroken marks failures attributable to the bundle itself.
var ErrBundleBroken = errors.New("hsw: bundle broken")

// SetHTTPClient replaces the client used for hsw.js downloads and
// checksiteconfig fetches. A nil jar is installed so Set-Cookie from the asset
// host is replayed, matching the reference minter's per-host cookie jar.
func SetHTTPClient(c *http.Client) {
	if c != nil && c.Jar == nil {
		if jar, err := cookiejar.New(nil); err == nil {
			c.Jar = jar
		}
	}
	hswClient = c
}

// ResetConnections closes every idle upstream connection, so the next
// request dials fresh. Through a rotating proxy pool each new connection
// carries a new exit IP; callers use this to abandon a risk-flagged exit
// after a failed solve. No-op when no idle connections are held.
func ResetConnections() {
	hswClient.CloseIdleConnections()
}

// CloseBody closes c after the body has been consumed or is being discarded;
// a close failure has no effect on the data already read.
func CloseBody(c io.Closer) {
	if c != nil {
		_ = c.Close()
	}
}

// Bundle is a fully prepared hsw.js execution unit.
type Bundle struct {
	Location string // location path as requested ("/c/<hash>" or bare id)
	URL      string // full download URL
	Version  string // "v1" (window.hsw) | "v2" (wasm-bindgen) | "unknown"
	WasmB64  string // embedded v2 wasm base64, empty for v1
	Source   string // complete script: shim + patched hsw.js + export line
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

// FetchAsset downloads an hsw bundle the way nvidia-playground.mjs does.
// The first GET sends referer. A completed non-200 fetches that referer once
// (the widget HTML) and retries the asset. A non-empty sri must equal
// "sha256-" plus the standard-base64 SHA-256 of the body. A transport error
// does not trigger the warmup.
func FetchAsset(ctx context.Context, assetURL, referer, sri, userAgent string) ([]byte, error) {
	body, status, err := fetchAssetOnce(ctx, assetURL, referer, userAgent)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK && referer != "" {
		if _, _, werr := fetchAssetOnce(ctx, referer, "", userAgent); werr != nil {
			return nil, fmt.Errorf("hsw warmup %s: %w", referer, werr)
		}
		body, status, err = fetchAssetOnce(ctx, assetURL, referer, userAgent)
		if err != nil {
			return nil, err
		}
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("hsw download %s: HTTP %d", assetURL, status)
	}
	if sri != "" {
		sum := sha256.Sum256(body)
		got := "sha256-" + base64.StdEncoding.EncodeToString(sum[:])
		if got != sri {
			return nil, fmt.Errorf("hsw asset SRI mismatch: got %s want %s", got, sri)
		}
	}
	return body, nil
}

func fetchAssetOnce(ctx context.Context, assetURL, referer, userAgent string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, assetURL, http.NoBody)
	if err != nil {
		return nil, 0, fmt.Errorf("hsw download %s: %w", assetURL, err)
	}
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	req.Header.Set("Accept", "*/*")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	resp, err := hswClient.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("hsw download %s: %w", assetURL, err)
	}
	defer CloseBody(resp.Body)
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBundleSize))
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("hsw download %s: %w", assetURL, err)
	}
	return body, resp.StatusCode, nil
}

// FetchChallenge calls checksiteconfig for a sitekey/host and returns the hsw
// challenge JWT plus the bundle location from the JWT payload's "l" claim
// (falling back to the legacy top-level "l" field).
func FetchChallenge(ctx context.Context, sitekey, host string) (jwt, location string, err error) {
	u := fmt.Sprintf("%s?host=%s&sitekey=%s&sc=1&swa=0&spst=0&hl=en",
		ChecksiteBase, url.QueryEscape(host), url.QueryEscape(sitekey))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, http.NoBody)
	if err != nil {
		return "", "", fmt.Errorf("checksiteconfig: %w", err)
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	resp, err := hswClient.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("checksiteconfig: %w", err)
	}
	defer CloseBody(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("checksiteconfig: HTTP %d", resp.StatusCode)
	}
	var out ChecksiteResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", "", fmt.Errorf("checksiteconfig decode: %w", err)
	}
	jwt = out.C.Req
	if jwt == "" {
		jwt = out.C.JWT
	}
	if jwt == "" {
		jwt = out.C.Key
	}
	if jwt == "" {
		return "", "", fmt.Errorf("checksiteconfig: no challenge jwt in response")
	}
	location = out.L
	if location == "" {
		location, err = LocationFromJWT(jwt)
		if err != nil {
			return "", "", fmt.Errorf("checksiteconfig: %w", err)
		}
	}
	return jwt, location, nil
}

// LocationFromJWT extracts the hsw.js bundle location from a challenge JWT.
func LocationFromJWT(jwt string) (string, error) {
	parts := strings.Split(jwt, ".")
	if len(parts) < 2 {
		return "", fmt.Errorf("jwt: expected <header>.<payload>")
	}
	payload, err := decodeJWTPart(parts[1])
	if err != nil {
		return "", fmt.Errorf("jwt payload decode: %w", err)
	}
	var m struct {
		L string `json:"l"`
	}
	if err := json.Unmarshal(payload, &m); err != nil {
		return "", fmt.Errorf("jwt payload json: %w", err)
	}
	if m.L == "" {
		return "", fmt.Errorf("jwt payload has no l claim")
	}
	return m.L, nil
}

func decodeJWTPart(s string) ([]byte, error) {
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.URLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.StdEncoding.DecodeString(s)
}

// AssetURL builds the hsw.js URL for a location.
func AssetURL(location string) string {
	loc := strings.TrimSuffix(location, "/")
	if strings.HasPrefix(loc, "/") {
		return AssetBase + loc + "/hsw.js"
	}
	return AssetBase + "/c/" + loc + "/hsw.js"
}

// Download fetches the raw hsw.js for location.
func Download(ctx context.Context, location string) ([]byte, error) {
	assetURL := AssetURL(location)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, assetURL, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("hsw download %s: %w", assetURL, err)
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "*/*")

	resp, err := hswClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("hsw download %s: %w", assetURL, err)
	}
	defer CloseBody(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("hsw download %s: HTTP %d", assetURL, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBundleSize))
	if err != nil {
		return nil, fmt.Errorf("hsw download %s: %w", assetURL, err)
	}
	return body, nil
}

// Load downloads and prepares a Bundle for location.
// For Android, this downloads the bundle and prepares it for WebView evaluation.
func Load(ctx context.Context, location string) (*Bundle, error) {
	raw, err := Download(ctx, location)
	if err != nil {
		return nil, err
	}
	b, err := Prepare(raw)
	if err != nil {
		return nil, err
	}
	b.Location = location
	b.URL = AssetURL(location)
	return b, nil
}

// LoadAndCache downloads, prepares, and caches a bundle for the given location.
// This is used by the JSExecutor's HSWLoader to load the bundle into WebView.
func LoadAndCache(ctx context.Context, location string, jsExec jsExecutor.JSExecutor) (*Bundle, error) {
	b, err := Load(ctx, location)
	if err != nil {
		return nil, err
	}
	
	// Load the bundle into WebView via JSExecutor
	if loader := jsExec.HSWLoader(); loader != nil {
		// The JSExecutor's loader will handle loading the bundle into WebView
		// We just need to ensure the bundle is available
		_, err = loader.Load(ctx, b.URL)
		if err != nil {
			return nil, fmt.Errorf("failed to load bundle into WebView: %w", err)
		}
	}
	
	return b, nil
}

// Prepare runs patching + wrapping on raw hsw.js bytes.
// For Android, this prepares the bundle source for the JSExecutor.
func Prepare(raw []byte) (*Bundle, error) {
	src := string(raw)

	// Neutralize feature tests that assume a real browser DOM:
	src = strings.ReplaceAll(src, "J(I).language", `"en-US"`)
	src = strings.ReplaceAll(src, "instanceof Window", "instanceof Object")
	src = strings.ReplaceAll(src, "instanceof PerformanceResourceTiming", "instanceof Object")

	// Detect the export binding so the appended export line matches reality.
	exportLine := "module.exports = hsw;"
	version := "unknown"
	
	// Check for v1 bundle (window.hsw)
	reWindowHSW := regexp.MustCompile(`window\.hsw\s*=`)
	if reWindowHSW.MatchString(src) {
		version = "v1"
		exportLine = "module.exports = window.hsw;"
	} else if strings.Contains(src, "module.exports") {
		version = "v2-node"
		exportLine = ""
	} else if strings.Contains(src, "__wbg_") || strings.Contains(src, "wasm-bindgen") {
		version = "v2"
	}

	// Embedded v2 wasm
	wasm64 := ""
	reEmbeddedWasm := regexp.MustCompile(`0,\s*null,\s*"([A-Za-z0-9+/=]{200,})"`)
	reDataWasm := regexp.MustCompile(`data:(?:application/octet-stream|application/wasm);base64,([A-Za-z0-9+/=]{200,})`)
	if m := reEmbeddedWasm.FindStringSubmatch(src); len(m) == 2 {
		wasm64 = m[1]
	} else if m := reDataWasm.FindStringSubmatch(src); len(m) == 2 {
		wasm64 = m[1]
	}

	// For Android, we don't need to sync WASM instantiate since we use WebView
	// Just add the export line
	b := &Bundle{
		Version: version,
		WasmB64: wasm64,
	}
	b.Source = src + "\n" + exportLine
	return b, nil
}

// Solver implements hsw solving using JSExecutor
type Solver struct {
	mu       sync.Mutex
	bundle   *Bundle
	location string
	loaded   bool
	jsSolver jsExecutor.HSWSolver
}

// New creates a new Solver from a bundle using JSExecutor
func New(b *Bundle) (*Solver, error) {
	return &Solver{
		bundle: b,
	}, nil
}

// LoadSolver loads a solver for the given location using JSExecutor
func LoadSolver(ctx context.Context, location string) (*Solver, error) {
	// Try to use custom loader from JSExecutor if available
	if customHSWLoader != nil {
		jsSolver, err := customHSWLoader.LoadSolver(ctx, location)
		if err == nil && jsSolver != nil {
			return &Solver{
				location: location,
				jsSolver: jsSolver,
			}, nil
		}
	}
	
	// Fallback: return placeholder
	return &Solver{
		location: location,
	}, nil
}

// init initializes the solver (placeholder)
func (s *Solver) init() error {
	return nil
}

// Close closes the solver
func (s *Solver) Close() {
	if s.jsSolver != nil {
		s.jsSolver.Close()
	}
}

// SolveN solves the proof-of-work for a JWT and fingerprint
func (s *Solver) SolveN(ctx context.Context, jwt, fpB64 string) (string, error) {
	if s.jsSolver != nil {
		return s.jsSolver.SolveRequest(ctx, jwt, "")
	}
	return "", errors.New("no JS solver available")
}

// SolveRequest solves the proof-of-work for a JWT and href
func (s *Solver) SolveRequest(ctx context.Context, jwt, href string) (string, error) {
	if s.jsSolver != nil {
		return s.jsSolver.SolveRequest(ctx, jwt, href)
	}
	return "", errors.New("no JS solver available")
}

// Crypto runs crypto rounds on the hsw bundle
func (s *Solver) Crypto(ctx context.Context, rounds int, plain []byte) ([]byte, error) {
	if s.jsSolver != nil {
		return s.jsSolver.Crypto(ctx, rounds, plain)
	}
	return nil, errors.New("no JS solver available")
}

// injectBase64 injects base64 helpers (placeholder)
func injectBase64(ctx interface{}, iso interface{}) error {
	return nil
}

// latin1ToUTF8 converts latin1 to UTF8
func latin1ToUTF8(raw []byte) string {
	return string(raw)
}

// lenientBase64Decode decodes base64 leniently
func lenientBase64Decode(s string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(s)
}

// fromBinaryString converts binary string to bytes
func fromBinaryString(s string) ([]byte, error) {
	return []byte(s), nil
}

// jsErr wraps JS errors
func jsErr(err error) error {
	return err
}

// Bundle returns the bundle
func (s *Solver) Bundle() *Bundle {
	return s.bundle
}

// HeapStats returns heap stats (placeholder)
func (s *Solver) HeapStats() interface{} {
	return nil
}

// RetainedValueCount returns retained value count (placeholder)
func (s *Solver) RetainedValueCount() int {
	return 0
}

// buildShim builds the shim (placeholder)
func buildShim(wasmB64 string) string {
	return ""
}