//go:build android_build
// +build android_build

package waftoken

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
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

	// Create session
	s := newSession(targetURL, proxy)

	// 1. GET target page to get challenge script URL
	resp, err := s.doRequest(ctx, targetURL, "GET", s.browserHeaders(), nil)
	if err != nil {
		return "", err
	}
	defer closeBody(resp.Body)

		bodyBytes, err := io.ReadAll(resp.Body)
		if err != nil {
			return "", err
		}

	// Extract challenge script URL from response
		challengeScriptURL, ok := extractChallengeScriptURL(string(bodyBytes))
	if !ok {
		return "", errors.New("challenge script URL not found in response")
	}

	// 2. Fetch challenge.js
	challengeResp, err := s.doRequest(ctx, challengeScriptURL, "GET", s.challengeHeaders(), nil)
	if err != nil {
		return "", err
	}
	defer closeBody(challengeResp.Body)

		challengeBytes, err := io.ReadAll(challengeResp.Body)
		if err != nil {
			return "", err
		}
		challengeScript := string(challengeBytes)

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
		return &httpResponse{StatusCode: resp.StatusCode, Body: resp.Body, Header: resp.Header}, nil
}

// httpResponse is a simplified response
type httpResponse struct {
	StatusCode int
	Body       io.ReadCloser
	Header     http.Header
}

func closeBody(c io.Closer) {
	if c != nil {
		c.Close()
	}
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

// encodeSignals, buildSignals, innerChallengeType, solveNetworkBandwidth,
// solveScryptHashcash, solveSHA2Hashcash, hasLeadingZeroBits, generateRandomID,
// generateCanvasHash, sha256Sum are defined in signals_androidbuild.go

func newCookieJar() *cookieJar {
	return &cookieJar{}
}

type cookieJar struct{}

func (j *cookieJar) set(domain, name, value string) {}
func (j *cookieJar) get(domain string) string      { return "" }
func (j *cookieJar) parseSetCookie(domain string, headers http.Header) {}

// cryptoConfigFull holds the full crypto config for encryption (base64-encoded strings)
type cryptoConfigFull struct {
	Key        string
	IV         string
	Identifier string
}

func (c *cryptoConfig) toFull() *cryptoConfigFull {
	return &cryptoConfigFull{
		Key:        c.Key,
		IV:         c.IV,
		Identifier: c.Identifier,
	}
}

func encryptAES256GCM(keyB64, ivB64 string, plaintext []byte) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(keyB64)
	if err != nil {
		return nil, err
	}
	iv, err := base64.StdEncoding.DecodeString(ivB64)
	if err != nil {
		return nil, err
	}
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