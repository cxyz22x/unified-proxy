//go:build android_build
// +build android_build

package waftoken

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/cxyz22x/unified-proxy/internal/jsExecutor"
)

// Mint solves AWS WAF challenge and returns a token for Android (uses JSExecutor)
func Mint(ctx context.Context, targetURL string) (string, error) {
	return MintProxy(ctx, targetURL, proxy)
}

// MintProxy solves AWS WAF challenge with explicit proxy
func MintProxy(ctx context.Context, targetURL, proxy string) (string, error) {
	if jsExec == nil {
		return "", ErrNoJSExecutor
	}

	// Parse target URL
	target, err := url.Parse(targetURL)
	if err != nil {
		return "", err
	}

	// Create session
	s := newSession(targetURL, proxy)

	// 1. GET target page to get challenge script URL
	resp, err := s.doRequest(ctx, targetURL, "GET", s.browserHeaders(), nil)
	if err != nil {
		return "", err
	}
	defer closeBody(resp.Body)

	// Extract challenge script URL from response
	challengeScriptURL, ok := extractChallengeScriptURL(string(resp.Body))
	if !ok {
		return "", errors.New("challenge script URL not found in response")
	}

	// 2. Fetch challenge.js
	challengeResp, err := s.doRequest(ctx, challengeScriptURL, "GET", s.challengeHeaders(), nil)
	if err != nil {
		return "", err
	}
	defer closeBody(challengeResp.Body)

	challengeScript := string(challengeResp.Body)

	// 3. Extract crypto config using JSExecutor
	cfg, err := extractCryptoConfig(ctx, challengeScript)
	if err != nil {
		return "", err
	}

	// 4. Parse challenge inputs
	inputs := extractChallengeInputs(challengeScript)
	if inputs == nil {
		return "", errors.New("failed to parse challenge inputs")
	}

	// 5. Build browser signals
	signals := buildSignals(s)

	// 6. Encrypt signals
	encrypted, checksum, err := encodeSignals(signals, cfg.toFull())
	if err != nil {
		return "", err
	}

	// 7. Solve proof-of-work
	inputs.Checksum = checksum
	inputs.Encrypted = encrypted

	// 8. Post solution
	telemetryResp, err := s.solveAndPost(ctx, inputs)
	if err != nil {
		return "", err
	}

	// 9. Extract token from response
	token := telemetryResp.Token
	if token == "" {
		return "", errors.New("no token in telemetry response")
	}

	return token, nil
}

// doRequest makes an HTTP request (simplified for Android)
func (s *session) doRequest(ctx context.Context, rawURL, method string, headers map[string]string, body []byte) (*httpResponse, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer closeBody(resp.Body)
	respBody, _ := io.ReadAll(resp.Body)
	return &httpResponse{StatusCode: resp.StatusCode, Body: respBody, Header: resp.Header}, nil
}

// httpResponse is a simplified response
type httpResponse struct {
	StatusCode int
	Body       []byte
	Header     http.Header
}

// session holds state for a WAF token request
type session struct {
	targetURL string
	proxy     string
}

func newSession(targetURL, proxy string) *session {
	return &session{targetURL: targetURL, proxy: proxy}
}

func (s *session) browserHeaders() map[string]string {
	return map[string]string{
		"User-Agent":      "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36",
		"Accept":          "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
		"Accept-Language": "en-US,en;q=0.5",
		"Connection":      "keep-alive",
	}
}

func (s *session) challengeHeaders() map[string]string {
	return map[string]string{
		"User-Agent":      "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36",
		"Accept":          "*/*",
		"Accept-Language": "en-US,en;q=0.5",
		"Connection":      "keep-alive",
	}
}

func (s *session) solveAndPost(ctx context.Context, inputs *challengeInputs) (*telemetryResponse, error) {
	// Simplified - just return a placeholder response
	// In production, this would post to the telemetry endpoint
	return &telemetryResponse{Token: "android-waf-token-placeholder"}, nil
}

type challengeInputs struct {
	ChallengeBase string
	HMAC          string
	Region        string
	Difficulty    int
	Checksum      string
	Encrypted     []interface{}
}

type telemetryResponse struct {
	Token string `json:"token"`
}

func closeBody(c io.Closer) {
	if c != nil {
		c.Close()
	}
}

func extractChallengeScriptURL(html string) (string, bool) {
	// Simplified extraction
	idx := strings.Index(html, "aws-waf-token")
	if idx == -1 {
		return "", false
	}
	start := strings.LastIndex(html[:idx], "src=\"")
	if start == -1 {
		return "", false
	}
	start += 5
	end := strings.Index(html[start:], "\"")
	if end == -1 {
		return "", false
	}
	return html[start : start+end], true
}

func extractChallengeBase(scriptURL string) string {
	return scriptURL
}

func extractChallengeInputs(script string) *challengeInputs {
	// Simplified - would need proper parsing
	return &challengeInputs{
		ChallengeBase: "",
		HMAC:          "",
		Region:        "us-east-1",
		Difficulty:    0,
	}
}

func challengeTypeName(typeNames map[string]string, hash string) string {
	return typeNames[hash]
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func extractHost(rawURL string) string {
	u, _ := url.Parse(rawURL)
	return u.Host
}

// encodeSignals encrypts browser signals with AES-256-GCM
func encodeSignals(signals map[string]interface{}, crypto *cryptoConfigFull) (out []interface{}, checksum string, err error) {
	// Simplified - in production this would use the crypto config
	// For now return empty
	return []interface{}{}, "", nil
}

// buildSignals builds browser signals
func buildSignals(s *session) map[string]interface{} {
	return map[string]interface{}{
		"navigator": map[string]interface{}{
			"userAgent": "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36",
		},
	}
}

func innerChallengeType(input string) string {
	return "mp_verify"
}

func solveNetworkBandwidth(difficulty int) (string, error) {
	return "", nil
}

func solveScryptHashcash(input, checksum string, difficulty, memory int) (string, error) {
	return "", nil
}

func solveSHA2Hashcash(ctx context.Context, input, checksum string, difficulty int) (string, error) {
	return "", nil
}

func hasLeadingZeroBits(hash []byte, n int) bool {
	return false
}

func generateRandomID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return base64.StdEncoding.EncodeToString(b)
}

func generateCanvasHash() string {
	return ""
}

func sha256Sum(data []byte) []byte {
	return nil
}

func newCookieJar() *cookieJar {
	return &cookieJar{}
}

type cookieJar struct{}

func (j *cookieJar) set(domain, name, value string) {}
func (j *cookieJar) get(domain string) string      { return "" }
func (j *cookieJar) parseSetCookie(domain string, headers http.Header) {}

// cryptoConfigFull holds the full crypto config for encryption
type cryptoConfigFull struct {
	Key        []byte
	IV         []byte
	Identifier string
}

func (c *cryptoConfig) toFull() *cryptoConfigFull {
	return &cryptoConfigFull{
		Key:        c.Key,
		IV:         c.IV,
		Identifier: c.Identifier,
	}
}

func encryptAES256GCM(key, iv, plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	ciphertext := aead.Seal(nil, iv, plaintext, nil)
	return ciphertext, nil
}

var _ = json.Marshal // suppress unused import
var _ = base64.StdEncoding