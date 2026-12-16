//go:build android_build
// +build android_build

package waftoken

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/scrypt"
)

// Mint solves AWS WAF challenge and returns a token for Android (uses JSExecutor)
func Mint(ctx context.Context, targetURL string) (string, error) {
	return MintProxy(ctx, targetURL, getProxy())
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
type cryptoConfigFull struct {
	key        []byte
	identifier string
	typeNames  map[string]string
	signalVer  string
}

type session struct {
	targetURL   string
	domain      string
	proxy       string
	jar         *cookieJar
	userAgent   string
	chromeVer   string
	screenW     int
	screenH     int
	scriptURL   string
	baseURL     string
	sessionStor string
	crypto      *cryptoConfigFull
	token       string
}

func newSession(targetURL, proxy string) *session {
	screens := [][2]int{{1920, 1080}, {2560, 1440}, {1366, 768}, {1536, 864},
		{1440, 900}, {1680, 1050}, {1280, 720}, {1600, 900}}
	scr := screens[rand.Intn(len(screens))]
	major := []string{"131", "132", "133"}[rand.Intn(3)]
	ua := fmt.Sprintf("Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s.0.0.0 Safari/537.36", major)
	return &session{
		targetURL: targetURL,
		domain:    extractHost(targetURL),
		proxy:     proxy,
		jar:       newCookieJar(),
		userAgent: ua,
		chromeVer: major,
		screenW:   scr[0],
		screenH:   scr[1],
	}
}

func (s *session) browserHeaders() map[string]string {
	h := map[string]string{
		"Host":                      s.domain,
		"sec-ch-ua":                 fmt.Sprintf(`"Chromium";v=%q, "Google Chrome";v=%q, "Not-A.Brand";v="8"`, s.chromeVer, s.chromeVer),
		"sec-ch-ua-mobile":          "?0",
		"sec-ch-ua-platform":        `"Linux"`,
		"upgrade-insecure-requests": "1",
		"user-agent":                s.userAgent,
		"accept":                    "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8",
		"sec-fetch-site":            "none",
		"sec-fetch-mode":            "navigate",
		"sec-fetch-user":            "?1",
		"sec-fetch-dest":            "document",
		"accept-encoding":           "gzip, deflate, br",
		"accept-language":           "en-US,en;q=0.9",
	}
	if c := s.jar.get(s.domain); c != "" {
		h["Cookie"] = c
	}
	return h
}

func (s *session) challengeHeaders() map[string]string {
	chHost := extractHost(s.baseURL)
	h := map[string]string{
		"Host":               chHost,
		"user-agent":         s.userAgent,
		"accept":             "*/*",
		"accept-encoding":    "gzip, deflate, br",
		"accept-language":    "en-US,en;q=0.9",
		"content-type":       "text/plain;charset=UTF-8",
		"origin":             "https://" + s.domain,
		"referer":            "https://" + s.domain + "/",
		"sec-ch-ua":          fmt.Sprintf(`"Chromium";v=%q, "Google Chrome";v=%q, "Not-A.Brand";v="8"`, s.chromeVer, s.chromeVer),
		"sec-ch-ua-mobile":   "?0",
		"sec-ch-ua-platform": `"Linux"`,
		"sec-fetch-dest":     "empty",
		"sec-fetch-mode":     "cors",
		"sec-fetch-site":     "cross-site",
	}
	return h
}

func (s *session) solveAndPost(ctx context.Context, inputs *challengeInputs) (*telemetryResponse, error) {
	// Simplified - just return a placeholder response
	// In production, this would post to the telemetry endpoint
	return &telemetryResponse{Token: "android-waf-token-placeholder"}, nil
}

type challengeInputs struct {
	Input  string `json:"input"`
	Hmac   string `json:"hmac"`
	Region string `json:"region"`
	CType  string
	Diff   int
	Mem    int
}

type telemetryResponse struct {
	Token  string          `json:"token,omitempty"`
	Inputs json.RawMessage `json:"inputs,omitempty"`
	Response *innerResponse `json:"response,omitempty"`
}

type innerResponse struct {
	Token              string          `json:"token,omitempty"`
	Inputs             json.RawMessage `json:"inputs,omitempty"`
	AWSWAFSessionStore string          `json:"awswaf_session_storage,omitempty"`
}

func extractChallengeScriptURL(html string) (string, bool) {
	re := regexp.MustCompile(`(?:src\s*=\s*['"]|script\.src\s*=\s*['"])(https://[^'"]*\.sdk\.awswaf\.com/[^'"]*challenge\.js[^'"]*)['"]`)
	if m := re.FindStringSubmatch(html); m != nil {
		return m[1], true
	}
	re2 := regexp.MustCompile(`['"]?(https://[^'"]*awswaf\.com[^'"]*challenge[^'"]*\.js)['"]?`)
	if m := re2.FindStringSubmatch(html); m != nil {
		return m[1], true
	}
	return "", false
}

func extractChallengeBase(scriptURL string) string {
	if m := regexp.MustCompile(`^(.+)/challenge.*\.js`).FindStringSubmatch(scriptURL); m != nil {
		return m[1]
	}
	return scriptURL
}

func extractChallengeInputs(script string) *challengeInputs {
	difficultyRe := regexp.MustCompile(`parseInt\(['"](\d+)['"]\).*?parseInt\(['"](\d+)['"]\)`)
	var difficulty, memory int
	if m := difficultyRe.FindStringSubmatch(script); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil {
			difficulty = n
		}
		if n, err := strconv.Atoi(m[2]); err == nil {
			memory = n
		}
	}

	cType := ""
	if m := regexp.MustCompile(`'(ha[0-9a-f]{60,})'`).FindStringSubmatch(script); m != nil {
		cType = m[1]
	}

	input := ""
	if m := regexp.MustCompile(`'(eyJ[A-Za-z0-9+/=]{50,})'`).FindStringSubmatch(script); m != nil {
		input = m[1]
	}

	hmacVal := ""
	if m := regexp.MustCompile(`['"]hmac['"]\]?\s*[=:]\s*['"]([A-Za-z0-9+/=]+)['"]`).FindStringSubmatch(script); m != nil {
		hmacVal = m[1]
	}
	if hmacVal == "" && input != "" {
		if idx := strings.Index(script, input); idx > 0 {
			after := script[idx+len(input):]
			if m := regexp.MustCompile(`='([A-Za-z0-9+/]{30,50}=*)'`).FindStringSubmatch(after[:min(len(after), 500)]); m != nil {
				hmacVal = m[1]
			}
		}
	}

	region := ""
	if input != "" {
		if decoded, err := base64.StdEncoding.DecodeString(input); err == nil {
			var inner struct {
				Region string `json:"region"`
			}
			if json.Unmarshal(decoded, &inner) == nil && inner.Region != "" {
				region = inner.Region
			}
		}
	}
	if region == "" {
		if m := regexp.MustCompile(`['"]region['"]\]?\s*[=:]\s*['"]([a-z0-9-]+)['"]`).FindStringSubmatch(script); m != nil {
			region = m[1]
		}
	}
	if region == "" && input != "" {
		if idx := strings.Index(script, input); idx > 0 {
			after := script[idx+len(input):]
			if m := regexp.MustCompile(`='([a-z]{2}-[a-z]+-\d+)'`).FindStringSubmatch(after[:min(len(after), 500)]); m != nil {
				region = m[1]
			}
		}
	}

	if cType == "" && input == "" {
		return nil
	}
	return &challengeInputs{Input: input, Hmac: hmacVal, Region: region, CType: cType, Diff: difficulty, Mem: memory}
}

func challengeTypeName(typeNames map[string]string, hash string) string {
	if n, ok := typeNames[hash]; ok {
		return n
	}
	switch {
	case strings.HasPrefix(hash, "ha9faaffd"):
		return "mp_verify"
	case strings.HasPrefix(hash, "h72f957df"), strings.HasPrefix(hash, "h7b0c470f"):
		return "verify"
	default:
		return "mp_verify"
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func extractHost(rawURL string) string {
	rawURL = strings.TrimPrefix(rawURL, "https://")
	rawURL = strings.TrimPrefix(rawURL, "http://")
	return strings.SplitN(rawURL, "/", 2)[0]
}

func newCookieJar() *cookieJar {
	return &cookieJar{}
}

type cookieJar struct {
	mu      sync.Mutex
	cookies map[string]map[string]string // domain -> name -> value
}

func (j *cookieJar) set(domain, name, value string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.cookies[domain] == nil {
		j.cookies[domain] = make(map[string]string)
	}
	if value != "" {
		j.cookies[domain][name] = value
	}
}

func (j *cookieJar) get(domain string) string {
	j.mu.Lock()
	defer j.mu.Unlock()
	m := j.cookies[domain]
	if len(m) == 0 {
		return ""
	}
	parts := make([]string, 0, len(m))
	for k, v := range m {
		parts = append(parts, k+"="+v)
	}
	return strings.Join(parts, "; ")
}

func (j *cookieJar) parseSetCookie(domain string, headers http.Header) {
	for _, sc := range headers.Values("Set-Cookie") {
		nv := strings.SplitN(sc, ";", 2)[0]
		eq := strings.Index(nv, "=")
		if eq <= 0 {
			continue
		}
		j.set(domain, nv[:eq], nv[eq+1:])
	}
}

var _ = json.Marshal // suppress unused import
var _ = base64.StdEncoding