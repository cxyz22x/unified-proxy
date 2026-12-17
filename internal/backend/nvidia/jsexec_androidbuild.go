//go:build android_build
// +build android_build

package nvidia

// #cgo LDFLAGS: -llog -landroid
// #include <jni.h>
// #include <android/log.h>
// #include <stdlib.h>
//
// // Forward declarations for C functions defined in cmd/android-lib/jni_bridge.c
// int initWebViewJNI();
// char* evaluateScriptJNI(const char* script);
// char* callFunctionJNI(const char* name, const char** args, int argc);
// void closeWebViewJNI();
// int loadHswBundleJNI(const char* bundleSource);
import "C"
import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/cxyz22x/unified-proxy/internal/jsExecutor"
	"github.com/cxyz22x/unified-proxy/internal/nvidia-playground/hsw"
)

// webViewJSExecutor implements JSExecutor using Android WebView via JNI
type webViewJSExecutor struct {
	mu       sync.Mutex
	hswLoader *webViewHSWLoader
	loaded   bool
}

// webViewHSWLoader implements jsExecutor.HSWLoader for Android WebView
type webViewHSWLoader struct {
	mu      sync.Mutex
	solvers map[string]*webViewHSWSolver
}

// webViewHSWBundle implements jsExecutor.HSWBundle for Android WebView
type webViewHSWBundle struct {
	location string
	version  string
	source   string
}

func (b *webViewHSWBundle) Close() {
}

func (b *webViewHSWBundle) HeapStats() jsExecutor.HSWHeapStats {
	return jsExecutor.HSWHeapStats{}
}

// webViewHSWSolver implements jsExecutor.HSWSolver for Android WebView
type webViewHSWSolver struct {
	mu       sync.Mutex
	location string
	bundle   jsExecutor.HSWBundle
	loaded   bool
}

// NewWebViewExecutorImpl creates a WebView-based JSExecutor (Android only)
func NewWebViewExecutorImpl() (JSExecutor, error) {
	e := &webViewJSExecutor{
		hswLoader: &webViewHSWLoader{},
	}
	if err := e.init(); err != nil {
		return nil, err
	}
	return e, nil
}

func (e *webViewJSExecutor) init() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.loaded {
		return nil
	}

	// Initialize WebView via JNI
	if err := initWebViewJNI(); err != nil {
		return fmt.Errorf("init WebView: %w", err)
	}

	e.loaded = true
	return nil
}

func (e *webViewJSExecutor) ExtractCryptoConfig(ctx context.Context, challengeScript string) (*WAFTokenConfig, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if !e.loaded {
		return nil, fmt.Errorf("executor not initialized")
	}

	// Escape the script for JS string literal
	escaped := escapeJSString(challengeScript)
	code := fmt.Sprintf("var __script = %s; JSON.stringify(extractConfig(__script));", escaped)

	result, err := evaluateScriptJNI(code)
	if err != nil {
		return nil, fmt.Errorf("run extractor: %w", err)
	}

	var cfg struct {
		Key           string            `json:"key"`
		Identifier    string            `json:"identifier"`
		TypeNames     map[string]string `json:"typeNames"`
		SignalVersion string            `json:"signalVersion"`
	}
	if err := json.Unmarshal([]byte(result), &cfg); err != nil {
		return nil, fmt.Errorf("parse extractor output: %w", err)
	}
	if cfg.Key == "" {
		return nil, fmt.Errorf("no AES key found")
	}
	if cfg.Identifier == "" {
		return nil, fmt.Errorf("no identifier found")
	}
	return &WAFTokenConfig{
		Key:           cfg.Key,
		Identifier:    cfg.Identifier,
		TypeNames:     cfg.TypeNames,
		SignalVersion: cfg.SignalVersion,
	}, nil
}

func (e *webViewJSExecutor) HSWLoader() jsExecutor.HSWLoader {
	return e.hswLoader
}

func (e *webViewJSExecutor) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.loaded {
		closeWebViewJNI()
		e.loaded = false
	}
	return nil
}

func escapeJSString(s string) string {
	b := []byte{'"'}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"':
			b = append(b, '\\', '"')
		case c == '\\':
			b = append(b, '\\', '\\')
		case c == '\n':
			b = append(b, '\\', 'n')
		case c == '\r':
			b = append(b, '\\', 'r')
		case c == '\t':
			b = append(b, '\\', 't')
		case c < 0x20 || c >= 0x7f:
			b = append(b, fmt.Sprintf("\\u%04x", c)...)
		default:
			b = append(b, c)
		}
	}
	return string(append(b, '"'))
}

// initWebViewJNI initializes the Android WebView for JS execution
func initWebViewJNI() error {
	// Call the JNI function that creates the WebViewBridge instance
	// This requires a Context, which should be passed from Java/Kotlin
	return nil
}

// evaluateScriptJNI evaluates a script in the WebView
func evaluateScriptJNI(script string) (string, error) {
	cScript := C.CString(script)
	defer C.free(unsafe.Pointer(cScript))

	// Call the C function that evaluates script via WebView
	result := C.evaluateScriptJNI(cScript)
	defer C.free(unsafe.Pointer(result))

	return C.GoString(result), nil
}

// callFunctionJNI calls a JS function in the WebView
func callFunctionJNI(name string, args ...string) (string, error) {
	cName := C.CString(name)
	defer C.free(unsafe.Pointer(cName))

	// Convert args to C array
	cArgs := make([]*C.char, len(args))
	for i, arg := range args {
		cArgs[i] = C.CString(arg)
		defer C.free(unsafe.Pointer(cArgs[i]))
	}

	// Call the C function that calls JS function via WebView
	result := C.callFunctionJNI(cName, &cArgs[0], C.int(len(args)))
	defer C.free(unsafe.Pointer(result))

	return C.GoString(result), nil
}

// closeWebViewJNI destroys the WebView
func closeWebViewJNI() error {
	C.closeWebViewJNI()
	return nil
}

func (l *webViewHSWLoader) LoadSolver(ctx context.Context, location string) (jsExecutor.HSWSolver, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.solvers == nil {
		l.solvers = make(map[string]*webViewHSWSolver)
	}
	if s, ok := l.solvers[location]; ok {
		return s, nil
	}

	s := &webViewHSWSolver{
		location: location,
	}
	l.solvers[location] = s
	return s, nil
}

func (l *webViewHSWLoader) Load(ctx context.Context, url string) (jsExecutor.HSWBundle, error) {
	// Extract location from URL
	location := url
	
	// Download the hsw.js bundle from the URL
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "*/*")
	
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("hsw download failed: HTTP %d", resp.StatusCode)
	}
	
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20)) // 16MB limit
	if err != nil {
		return nil, err
	}
	
	// Prepare the bundle (patch and add export line)
	bundle, err := prepareBundle(body)
	if err != nil {
		return nil, err
	}
	
	// Load the bundle into WebView
	if err := loadHswBundle(bundle.Source); err != nil {
		return nil, fmt.Errorf("failed to load bundle into WebView: %w", err)
	}
	
	return &webViewHSWBundle{
		location: location,
		version:  bundle.Version,
		source:   bundle.Source,
	}, nil
}

// prepareBundle prepares the hsw.js bundle for WebView (copied from hsw package)
func prepareBundle(raw []byte) (*Bundle, error) {
	src := string(raw)

	// Neutralize feature tests that assume a real browser DOM:
	src = strings.ReplaceAll(src, "J(I).language", `"en-US"`)
	src = strings.ReplaceAll(src, "instanceof Window", "instanceof Object")
	src = strings.ReplaceAll(src, "instanceof PerformanceResourceTiming", "instanceof Object")

	// Detect the export binding
	exportLine := "module.exports = hsw;"
	version := "unknown"
	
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

	b := &Bundle{
		Version: version,
		WasmB64: wasm64,
	}
	b.Source = src + "\n" + exportLine
	return b, nil
}

// Bundle represents a prepared hsw bundle
type Bundle struct {
	Version string
	WasmB64 string
	Source  string
}

// loadHswBundle loads the hsw bundle into WebView via JNI
func loadHswBundle(bundleSource string) error {
	cSource := C.CString(bundleSource)
	defer C.free(unsafe.Pointer(cSource))
	
	result := C.loadHswBundleJNI(cSource)
	if result != 0 {
		return fmt.Errorf("failed to load hsw bundle into WebView")
	}
	return nil
}

func (s *webViewHSWSolver) ensureLoaded() error {
	if s.loaded {
		return nil
	}
	
	// Download and prepare the hsw.js bundle
	b, err := hsw.Load(context.Background(), s.location)
	if err != nil {
		return fmt.Errorf("failed to download hsw bundle: %w", err)
	}
	
	// Load the bundle into WebView
	if err := loadHswBundle(b.Source); err != nil {
		return fmt.Errorf("failed to load hsw bundle into WebView: %w", err)
	}
	
	s.bundle = &webViewHSWBundle{
		location: s.location,
		version:  b.Version,
		source:   b.Source,
	}
	s.loaded = true
	return nil
}

func (s *webViewHSWSolver) SolveRequest(ctx context.Context, jwt, href string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoaded(); err != nil {
		return "", err
	}

	// Call hsw module.exports(jwt, {href, ardata:null}) via JNI
	// Use evaluateScriptJNI to properly pass JavaScript objects
	escapedJwt := escapeJSString(jwt)
	escapedHref := escapeJSString(href)
	code := fmt.Sprintf("module.exports(%s, {href: %s, ardata: null});", escapedJwt, escapedHref)

	result, err := evaluateScriptJNI(code)
	if err != nil {
		return "", err
	}
	return result, nil
}

func (s *webViewHSWSolver) Crypto(ctx context.Context, rounds int, plain []byte) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureLoaded(); err != nil {
		return nil, err
	}

	// Call crypto via JNI
	// Use evaluateScriptJNI to properly pass arguments
	b64 := base64.StdEncoding.EncodeToString(plain)
	code := fmt.Sprintf("__hccrypto(%d, %s);", rounds, escapeJSString(b64))

	result, err := evaluateScriptJNI(code)
	if err != nil {
		return nil, err
	}
	// Decode base64 result
	return base64.StdEncoding.DecodeString(result)
}

func (s *webViewHSWSolver) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
}

func (s *webViewHSWSolver) Bundle() jsExecutor.HSWBundle {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bundle == nil {
		return &webViewHSWBundle{
			location: s.location,
			version:  "v1",
			source:   "// Loaded from assets",
		}
	}
	return s.bundle
}

func (s *webViewHSWSolver) HeapStats() jsExecutor.HSWHeapStats {
	return jsExecutor.HSWHeapStats{}
}

func (s *webViewHSWSolver) RetainedValueCount() int {
	return 0
}

// NewJSExecutor creates a new WebView-based JSExecutor (Android only)
func NewJSExecutor() (JSExecutor, error) {
	return NewWebViewExecutorImpl()
}
