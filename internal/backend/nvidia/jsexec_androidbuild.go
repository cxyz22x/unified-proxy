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
import "C"
import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sync"
	"unsafe"

	"github.com/cxyz22x/unified-proxy/internal/jsExecutor"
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

// webViewHSWSolver implements jsExecutor.HSWSolver for Android WebView
type webViewHSWSolver struct {
	mu       sync.Mutex
	location string
	bundle   *jsExecutor.HSWBundle
	loaded   bool
}

// jsExecutorHSWBundleAdapter adapts our HSWBundle to jsExecutor.HSWBundle interface
type jsExecutorHSWBundleAdapter struct {
	*HSWBundle
}

func (a *jsExecutorHSWBundleAdapter) Close() error {
	return nil
}

func (a *jsExecutorHSWBundleAdapter) HeapStats() jsExecutor.HSWHeapStats {
	return jsExecutor.HSWHeapStats{}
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
	// Extract location from URL if needed
	location := url
	return &jsExecutorHSWBundleAdapter{
		HSWBundle: &HSWBundle{
			Location: location,
			Version:  "v1",
			Source:   "// Bundle loaded from assets",
		},
	}, nil
}

func (s *webViewHSWSolver) ensureLoaded() error {
	if s.loaded {
		return nil
	}
	// Load hsw bundle from assets via JNI
	// This would be implemented by calling JNI to load the bundle in WebView
	s.bundle = &jsExecutor.HSWBundle{
		Location: s.location,
		Version:  "v1",
		Source:   "// Loaded from assets",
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
	// The bundle is already loaded in WebView via assets
	args := []string{jwt, `{"href": "` + href + `", "ardata": null}`}
	result, err := callFunctionJNI("hsw", args...)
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
	// Convert data to base64
	b64 := base64.StdEncoding.EncodeToString(plain)
	args := []string{string(rune(rounds)), b64}
	result, err := callFunctionJNI("__hccrypto", args...)
	if err != nil {
		return nil, err
	}
	// Decode base64 result
	return base64.StdEncoding.DecodeString(result)
}

func (s *webViewHSWSolver) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return nil
}

func (s *webViewHSWSolver) Bundle() jsExecutor.HSWBundle {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bundle == nil {
		return &jsExecutorHSWBundleAdapter{
			HSWBundle: &HSWBundle{
				Location: s.location,
				Version:  "v1",
				Source:   "// Loaded from assets",
			},
		}
	}
	return &jsExecutorHSWBundleAdapter{HSWBundle: s.bundle}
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
