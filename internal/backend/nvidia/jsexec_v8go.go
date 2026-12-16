//go:build nvidia && !android_build

package nvidia

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/cxyz22x/unified-proxy/internal/jsExecutor"
	v8 "github.com/tommie/v8go"
)

// v8goJSExecutor implements JSExecutor using v8go
type v8goJSExecutor struct {
	mu       sync.Mutex
	isolate  *v8.Isolate
	ctx      *v8.Context
	extractJS string
	fnExtract *v8.Function
	global    *v8.Object
	hswLoader *v8goHSWLoader
	closed    bool
}

//go:embed extract.js
var waftokenExtractJS string

//go:embed hsw_shim.js
var hswShimJS string

func NewV8goExecutor() (JSExecutor, error) {
	e := &v8goJSExecutor{
		extractJS: waftokenExtractJS,
		hswLoader: &v8goHSWLoader{},
	}
	if err := e.init(); err != nil {
		return nil, err
	}
	return e, nil
}

func (e *v8goJSExecutor) init() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.isolate != nil {
		return nil
	}

	e.isolate = v8.NewIsolate()
	e.ctx = v8.NewContext(e.isolate)

	// Inject base64 functions
	if err := injectBase64(e.ctx, e.isolate); err != nil {
		e.Close()
		return fmt.Errorf("inject base64: %w", err)
	}

	// Load WAF token extractor
	code := e.extractJS + "\nvar extractConfig = extractConfig;"
	if _, err := e.ctx.RunScript(code, "waftoken_extract.js"); err != nil {
		e.Close()
		return fmt.Errorf("load waftoken extractor: %w", err)
	}

	// Get extractConfig function
	global := e.ctx.Global()
	extractVal, err := global.Get("extractConfig")
	if err != nil {
		e.Close()
		return fmt.Errorf("get extractConfig: %w", err)
	}
	if !extractVal.IsFunction() {
		extractVal.Release()
		e.Close()
		return fmt.Errorf("extractConfig is not a function")
	}
	e.fnExtract = &v8.Function{Value: extractVal}
	e.global = global

	return nil
}

func (e *v8goJSExecutor) ExtractCryptoConfig(ctx context.Context, challengeScript string) (*jsExecutor.WAFTokenConfig, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.closed || e.fnExtract == nil {
		return nil, fmt.Errorf("extractor not initialized")
	}

	code := "var __script = " + jsQuote(challengeScript) + ";\nJSON.stringify(extractConfig(__script));"
	val, err := e.ctx.RunScript(code, "waftoken_extract.js")
	if err != nil {
		return nil, fmt.Errorf("run extractor: %w", err)
	}
	raw := val.String()

	var cfg struct {
		Key           string            `json:"key"`
		Identifier    string            `json:"identifier"`
		TypeNames     map[string]string `json:"typeNames"`
		SignalVersion string            `json:"signalVersion"`
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil, fmt.Errorf("parse extractor output: %w (raw: %.200s)", err, raw)
	}
	if cfg.Key == "" {
		return nil, fmt.Errorf("no AES key found")
	}
	if cfg.Identifier == "" {
		return nil, fmt.Errorf("no identifier found")
	}
	return &jsExecutor.WAFTokenConfig{
		Key:           cfg.Key,
		Identifier:    cfg.Identifier,
		TypeNames:     cfg.TypeNames,
		SignalVersion: cfg.SignalVersion,
	}, nil
}

func (e *v8goJSExecutor) HSWLoader() jsExecutor.HSWLoader {
	return e.hswLoader
}

func (e *v8goJSExecutor) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.closed {
		return nil
	}
	e.closed = true

	if e.fnExtract != nil {
		e.fnExtract.Release()
		e.fnExtract = nil
	}
	if e.global != nil {
		e.global.Release()
		e.global = nil
	}
	if e.ctx != nil {
		e.ctx.Close()
		e.ctx = nil
	}
	if e.isolate != nil {
		e.isolate.Close()
		e.isolate = nil
	}
	return nil
}

// jsQuote renders s as a double-quoted JS string literal
func jsQuote(s string) string {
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

// injectBase64 installs native atob/btoa
func injectBase64(ctx *v8.Context, iso *v8.Isolate) error {
	var atobPrev, btoaPrev *v8.Value

	atob := v8.NewFunctionTemplateWithError(iso, func(info *v8.FunctionCallbackInfo) (*v8.Value, error) {
		defer info.Release()
		s := ""
		if len(info.Args()) > 0 && !info.Args()[0].IsUndefined() && !info.Args()[0].IsNull() {
			s = info.Args()[0].String()
		}
		raw, err := lenientBase64Decode(s)
		if err != nil {
			return nil, fmt.Errorf("atob: %w", err)
		}
		val, err := v8.NewValue(iso, latin1ToUTF8(raw))
		if err != nil {
			return nil, fmt.Errorf("atob: %w", err)
		}
		if atobPrev != nil {
			atobPrev.Release()
		}
		atobPrev = val
		return val, nil
	})
	if err := ctx.Global().Set("atob", atob.GetFunction(ctx)); err != nil {
		return err
	}

	btoa := v8.NewFunctionTemplateWithError(iso, func(info *v8.FunctionCallbackInfo) (*v8.Value, error) {
		defer info.Release()
		s := ""
		if len(info.Args()) > 0 && !info.Args()[0].IsUndefined() && !info.Args()[0].IsNull() {
			s = info.Args()[0].String()
		}
		raw, err := fromBinaryString(s)
		if err != nil {
			return nil, fmt.Errorf("btoa: %w", err)
		}
		val, err := v8.NewValue(iso, base64.StdEncoding.EncodeToString(raw))
		if err != nil {
			return nil, fmt.Errorf("btoa: %w", err)
		}
		if btoaPrev != nil {
			btoaPrev.Release()
		}
		btoaPrev = val
		return val, nil
	})
	return ctx.Global().Set("btoa", btoa.GetFunction(ctx))
}

func latin1ToUTF8(raw []byte) string {
	ascii := true
	for _, b := range raw {
		if b >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return string(raw)
	}
	buf := make([]byte, 0, len(raw)*2)
	for _, b := range raw {
		if b < 0x80 {
			buf = append(buf, b)
		} else {
			buf = append(buf, 0xC0|(b>>6), 0x80|(b&0x3F))
		}
	}
	return string(buf)
}

func lenientBase64Decode(s string) ([]byte, error) {
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "\t", "")
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "-", "+")
	s = strings.ReplaceAll(s, "_", "/")
	if rem := len(s) % 4; rem != 0 {
		s += strings.Repeat("=", 4-rem)
	}
	return base64.StdEncoding.DecodeString(s)
}

func fromBinaryString(s string) ([]byte, error) {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		if r > 0xff {
			return nil, fmt.Errorf("character U+%04X out of latin1 range", r)
		}
		out = append(out, byte(r))
	}
	return out, nil
}

// v8goHSWLoader implements jsExecutor.HSWLoader using v8go
type v8goHSWLoader struct {
	mu      sync.Mutex
	solvers map[string]*v8goHSWSolver
}

// v8goHSWSolver implements jsExecutor.HSWSolver using v8go
type v8goHSWSolver struct {
	mu       sync.Mutex
	iso      *v8.Isolate
	vctx     *v8.Context
	global   *v8.Object
	fnSolve  *v8.Function
	fnCrypto *v8.Function
	bundle   *jsExecutor.HSWBundle
	closed   bool
}

const (
	DefaultSolveTimeout = 10 * time.Second
	poolInterval  = 5 * time.Millisecond
	spinInterval  = 50 * time.Microsecond
	backoffFactor = 2
)

func (l *v8goHSWLoader) LoadSolver(ctx context.Context, location string) (jsExecutor.HSWSolver, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.solvers == nil {
		l.solvers = make(map[string]*v8goHSWSolver)
	}
	if s, ok := l.solvers[location]; ok {
		return s, nil
	}

	// Create a new isolate for this solver
	iso := v8.NewIsolate()
	vctx := v8.NewContext(iso)

	// Inject base64 functions
	if err := injectBase64(vctx, iso); err != nil {
		iso.Close()
		return nil, fmt.Errorf("inject base64: %w", err)
	}

	// Load hsw shim
	if _, err := vctx.RunScript(hswShimJS, "hsw_shim.js"); err != nil {
		iso.Close()
		return nil, fmt.Errorf("load hsw shim: %w", err)
	}

	// For now, we need to download the bundle
	// This is a placeholder - the actual bundle would be downloaded from newassets.hcaptcha.com
	bundle := &jsExecutor.HSWBundle{
		Location: location,
		Version:  "v1",
		Source:   "// Bundle would be downloaded from newassets.hcaptcha.com/" + location + "/hsw.js",
	}

	s := &v8goHSWSolver{
		iso:    iso,
		vctx:   vctx,
		bundle: bundle,
	}

	if err := s.init(); err != nil {
		s.Close()
		return nil, err
	}

	l.solvers[location] = s
	return s, nil
}

func (l *v8goHSWLoader) Load(ctx context.Context, location string) (*jsExecutor.HSWBundle, error) {
	// Placeholder - would download from newassets.hcaptcha.com
	return &jsExecutor.HSWBundle{
		Location: location,
		Version:  "v1",
		Source:   "// Bundle would be downloaded from newassets.hcaptcha.com/" + location + "/hsw.js",
	}, nil
}

func (s *v8goHSWSolver) init() error {
	if s.vctx == nil || s.fnSolve != nil {
		return nil
	}

	if err := s.injectBase64(); err != nil {
		return fmt.Errorf("hsw: inject atob/btoa: %w", err)
	}

	name := s.bundle.Location
	if name == "" {
		name = "hsw.js"
	}
	if _, err := s.vctx.RunScript(s.bundle.Source, name); err != nil {
		return fmt.Errorf("hsw: eval %s: %w", name, jsErr(err))
	}

	global := s.vctx.Global()
	s.global = global

	modVal, err := global.Get("module")
	if err != nil {
		return fmt.Errorf("hsw: module lookup: %w", err)
	}
	defer modVal.Release()
	if !modVal.IsObject() {
		return fmt.Errorf("hsw: module is not an object: %w", err)
	}
	exportsVal, err := modVal.Object().Get("exports")
	if err != nil {
		return fmt.Errorf("hsw: module.exports lookup: %w", err)
	}
	if exportsVal.IsUndefined() {
		exportsVal.Release()
		return fmt.Errorf("hsw: module.exports is undefined (bundle variant %q unsupported?)", s.bundle.Version)
	}
	if !exportsVal.IsFunction() {
		exportsVal.Release()
		return fmt.Errorf("hsw: module.exports is not a function (variant %q)", s.bundle.Version)
	}
	s.fnSolve = &v8.Function{Value: exportsVal}

	fnCryptoVal, err := s.vctx.RunScript(hccryptoAdapter, "hccrypto-adapter.js")
	if err != nil {
		return nil
	}
	if !fnCryptoVal.IsFunction() {
		fnCryptoVal.Release()
		return nil
	}
	s.fnCrypto = &v8.Function{Value: fnCryptoVal}
	return nil
}

const hccryptoAdapter = `
(function () {
  if (window.__hccrypto) return window.__hccrypto;
  function b64ToBytes(b64) {
    var bin = atob(b64);
    var u = new Uint8Array(bin.length);
    for (var i = 0; i < bin.length; i++) u[i] = bin.charCodeAt(i);
    return u;
  }
  function bytesToB64(u8) {
    if (!u8 || typeof u8.length !== "number") {
      return btoa(String(u8 || ""));
    }
    var out = [];
    for (var i = 0; i < u8.length; i += 0x8000) {
      out.push(String.fromCharCode.apply(null, u8.subarray(i, i + 0x8000)));
    }
    return btoa(out.join(''));
  }
  window.__hccrypto = function (mode, b64) {
    return window.hsw(mode, b64ToBytes(b64)).then(function (r) {
      return bytesToB64(r);
    });
  };
  return window.__hccrypto;
})();
`

func (s *v8goHSWSolver) SolveN(ctx context.Context, jwt, fpB64 string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.bundle == nil || s.bundle.Source == "" {
		return "", fmt.Errorf("hsw: empty bundle")
	}
	if s.vctx == nil || s.fnSolve == nil {
		if err := s.init(); err != nil {
			return "", err
		}
	}

	deadline, cancel := context.WithTimeout(ctx, DefaultSolveTimeout)
	defer cancel()

	jwtVal, err := v8.NewValue(s.iso, jwt)
	if err != nil {
		return "", fmt.Errorf("hsw: jwt arg: %w", err)
	}
	defer jwtVal.Release()
	fpVal, err := v8.NewValue(s.iso, fpB64)
	if err != nil {
		return "", fmt.Errorf("hsw: fingerprint arg: %w", err)
	}
	defer fpVal.Release()

	res, err := s.fnSolve.Call(s.global, jwtVal, fpVal)
	if err != nil {
		return "", fmt.Errorf("hsw: call module.exports: %w", jsErr(err))
	}
	defer res.Release()

	if !res.IsPromise() {
		return res.String(), nil
	}
	p, err := res.AsPromise()
	if err != nil {
		return "", fmt.Errorf("hsw: result is not a promise: %w", err)
	}

	if p.State() == v8.Pending {
		s.vctx.PerformMicrotaskCheckpoint()
	}

	if p.State() == v8.Pending {
		timer := time.NewTimer(spinInterval)
		defer timer.Stop()
		wait := spinInterval
		for p.State() == v8.Pending {
			if deadline.Err() != nil {
				return "", fmt.Errorf("hsw: solve timed out after %s", DefaultSolveTimeout)
			}
			s.vctx.PerformMicrotaskCheckpoint()
			if p.State() == v8.Pending {
				select {
				case <-deadline.Done():
				case <-timer.C:
					wait *= backoffFactor
					if wait > poolInterval {
						wait = poolInterval
					}
					timer.Reset(wait)
				}
			}
		}
	}

	resultVal := p.Result()
	defer resultVal.Release()
	if p.State() == v8.Fulfilled {
		return resultVal.String(), nil
	}

	msg := resultVal.String()
	if resultVal.IsObject() {
		if m, e := resultVal.Object().Get("message"); e == nil && !m.IsUndefined() {
			msg = m.String()
			m.Release()
		}
	}
	return "", fmt.Errorf("hsw: solve rejected: %s", msg)
}

func (s *v8goHSWSolver) SolveRequest(ctx context.Context, jwt, href string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.bundle == nil || s.bundle.Source == "" {
		return "", fmt.Errorf("hsw: empty bundle")
	}
	if s.vctx == nil || s.fnSolve == nil {
		if err := s.init(); err != nil {
			return "", err
		}
	}

	deadline, cancel := context.WithTimeout(ctx, DefaultSolveTimeout)
	defer cancel()

	jwtVal, err := v8.NewValue(s.iso, jwt)
	if err != nil {
		return "", fmt.Errorf("hsw: jwt arg: %w", err)
	}
	defer jwtVal.Release()
	hrefJSON, err := json.Marshal(href)
	if err != nil {
		return "", fmt.Errorf("hsw: href: %w", err)
	}
	opts, err := s.vctx.RunScript(fmt.Sprintf("({href:%s,ardata:null})", hrefJSON), "hsw-request-opts.js")
	if err != nil {
		return "", fmt.Errorf("hsw: request opts: %w", jsErr(err))
	}
	defer opts.Release()

	res, err := s.fnSolve.Call(s.global, jwtVal, opts)
	if err != nil {
		return "", fmt.Errorf("hsw: call module.exports: %w", jsErr(err))
	}
	defer res.Release()

	if !res.IsPromise() {
		return res.String(), nil
	}
	p, err := res.AsPromise()
	if err != nil {
		return "", fmt.Errorf("hsw: result is not a promise: %w", err)
	}
	if p.State() == v8.Pending {
		s.vctx.PerformMicrotaskCheckpoint()
	}
	if p.State() == v8.Pending {
		timer := time.NewTimer(spinInterval)
		defer timer.Stop()
		wait := spinInterval
		for p.State() == v8.Pending {
			if deadline.Err() != nil {
				return "", fmt.Errorf("hsw: solve timed out after %s", DefaultSolveTimeout)
			}
			s.vctx.PerformMicrotaskCheckpoint()
			if p.State() == v8.Pending {
				select {
				case <-deadline.Done():
				case <-timer.C:
					wait *= backoffFactor
					if wait > poolInterval {
						wait = poolInterval
					}
					timer.Reset(wait)
				}
			}
		}
	}
	resultVal := p.Result()
	defer resultVal.Release()
	if p.State() == v8.Fulfilled {
		return resultVal.String(), nil
	}
	msg := resultVal.String()
	if resultVal.IsObject() {
		if m, e := resultVal.Object().Get("message"); e == nil && !m.IsUndefined() {
			msg = m.String()
			m.Release()
		}
	}
	return "", fmt.Errorf("hsw: solve rejected: %s", msg)
}

func (s *v8goHSWSolver) Crypto(ctx context.Context, rounds int, plain []byte) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.bundle == nil || s.bundle.Source == "" {
		return nil, fmt.Errorf("hsw: empty bundle")
	}
	if s.vctx == nil || s.fnCrypto == nil {
		if err := s.init(); err != nil {
			return nil, err
		}
	}
	if s.fnCrypto == nil {
		return nil, fmt.Errorf("hsw: crypto adapter unavailable")
	}

	deadline, cancel := context.WithTimeout(ctx, DefaultSolveTimeout)
	defer cancel()

	roundsVal, err := v8.NewValue(s.iso, int32(rounds))
	if err != nil {
		return nil, fmt.Errorf("hsw: crypto rounds arg: %w", err)
	}
	defer roundsVal.Release()
	dataVal, err := v8.NewValue(s.iso, base64.StdEncoding.EncodeToString(plain))
	if err != nil {
		return nil, fmt.Errorf("hsw: crypto data arg: %w", err)
	}
	defer dataVal.Release()

	res, err := s.fnCrypto.Call(s.global, roundsVal, dataVal)
	if err != nil {
		return nil, fmt.Errorf("hsw: call crypto rounds %d: %w", rounds, jsErr(err))
	}
	defer res.Release()
	if !res.IsPromise() {
		return nil, fmt.Errorf("hsw: crypto rounds %d did not return a promise", rounds)
	}
	p, err := res.AsPromise()
	if err != nil {
		return nil, fmt.Errorf("hsw: crypto result is not a promise: %w", err)
	}

	if p.State() == v8.Pending {
		s.vctx.PerformMicrotaskCheckpoint()
	}

	if p.State() == v8.Pending {
		timer := time.NewTimer(spinInterval)
		defer timer.Stop()
		wait := spinInterval
		for p.State() == v8.Pending {
			if deadline.Err() != nil {
				return nil, fmt.Errorf("hsw: crypto rounds %d timed out after %s", rounds, DefaultSolveTimeout)
			}
			s.vctx.PerformMicrotaskCheckpoint()
			if p.State() == v8.Pending {
				select {
				case <-deadline.Done():
				case <-timer.C:
					wait *= backoffFactor
					if wait > poolInterval {
						wait = poolInterval
					}
					timer.Reset(wait)
				}
			}
		}
	}

	resultVal := p.Result()
	defer resultVal.Release()

	if p.State() == v8.Rejected {
		msg := resultVal.String()
		if resultVal.IsObject() {
			if m, e := resultVal.Object().Get("message"); e == nil && !m.IsUndefined() {
				msg = m.String()
				m.Release()
			}
		}
		return nil, fmt.Errorf("hsw: crypto rounds %d rejected: %s", rounds, msg)
	}

	b64 := resultVal.String()
	return base64.StdEncoding.DecodeString(b64)
}

func (s *v8goHSWSolver) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.fnSolve != nil {
		s.fnSolve.Release()
		s.fnSolve = nil
	}
	if s.fnCrypto != nil {
		s.fnCrypto.Release()
		s.fnCrypto = nil
	}
	if s.global != nil {
		s.global.Release()
		s.global = nil
	}
	if s.vctx != nil {
		s.vctx.Close()
		s.vctx = nil
	}
	if s.iso != nil {
		s.iso.Close()
		s.iso = nil
	}
	return nil
}

func (s *v8goHSWSolver) Bundle() *jsExecutor.HSWBundle {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bundle
}

func (s *v8goHSWSolver) HeapStats() jsExecutor.HSWHeapStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.iso == nil {
		return jsExecutor.HSWHeapStats{}
	}
	stats := s.iso.GetHeapStatistics()
	return jsExecutor.HSWHeapStats{
		TotalHeapSize:           stats.TotalHeapSize,
		TotalHeapSizeExecutable: stats.TotalHeapSizeExecutable,
		TotalPhysicalSize:       stats.TotalPhysicalSize,
		TotalAvailableSize:      stats.TotalAvailableSize,
		UsedHeapSize:            stats.UsedHeapSize,
		HeapSizeLimit:           stats.HeapSizeLimit,
	}
}

func (s *v8goHSWSolver) RetainedValueCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.vctx == nil {
		return 0
	}
	return s.vctx.RetainedValueCount()
}

func (s *v8goHSWSolver) injectBase64() error {
	var atobPrev, btoaPrev *v8.Value

	atob := v8.NewFunctionTemplateWithError(s.iso, func(info *v8.FunctionCallbackInfo) (*v8.Value, error) {
		defer info.Release()
		s := ""
		if len(info.Args()) > 0 && !info.Args()[0].IsUndefined() && !info.Args()[0].IsNull() {
			s = info.Args()[0].String()
		}
		raw, err := lenientBase64Decode(s)
		if err != nil {
			return nil, fmt.Errorf("atob: %w", err)
		}
		val, err := v8.NewValue(s.iso, latin1ToUTF8(raw))
		if err != nil {
			return nil, fmt.Errorf("atob: %w", err)
		}
		if atobPrev != nil {
			atobPrev.Release()
		}
		atobPrev = val
		return val, nil
	})
	if err := s.vctx.Global().Set("atob", atob.GetFunction(s.vctx)); err != nil {
		return err
	}

	btoa := v8.NewFunctionTemplateWithError(s.iso, func(info *v8.FunctionCallbackInfo) (*v8.Value, error) {
		defer info.Release()
		s := ""
		if len(info.Args()) > 0 && !info.Args()[0].IsUndefined() && !info.Args()[0].IsNull() {
			s = info.Args()[0].String()
		}
		raw, err := fromBinaryString(s)
		if err != nil {
			return nil, fmt.Errorf("btoa: %w", err)
		}
		val, err := v8.NewValue(s.iso, base64.StdEncoding.EncodeToString(raw))
		if err != nil {
			return nil, fmt.Errorf("btoa: %w", err)
		}
		if btoaPrev != nil {
			btoaPrev.Release()
		}
		btoaPrev = val
		return val, nil
	})
	return s.vctx.Global().Set("btoa", btoa.GetFunction(s.vctx))
}

func jsErr(err error) error {
	if err == nil {
		return nil
	}
	var je *v8.JSError
	if errors.As(err, &je) {
		if je.Message != "" {
			return fmt.Errorf("%s (at %s)", je.Message, je.Location)
		}
	}
	return err
}

// NewJSExecutor creates a new v8go-based JSExecutor (desktop only)
func NewJSExecutor() (JSExecutor, error) {
	return NewV8goExecutor()
}
