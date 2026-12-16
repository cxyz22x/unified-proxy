//go:build android_build
// +build android_build

package hsw

import (
	"context"
	"encoding/base64"
	"errors"
	"sync"

	"github.com/cxyz22x/unified-proxy/internal/jsExecutor"
)

// ErrBundleBroken marks failures attributable to the bundle itself.
var ErrBundleBroken = errors.New("hsw: bundle broken")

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
	// This would normally use the JSExecutor's HSWLoader to load the bundle
	// For now, return a placeholder
	return &Solver{
		bundle: b,
	}, nil
}

// LoadSolver loads a solver for the given location using JSExecutor
func LoadSolver(ctx context.Context, location string) (*Solver, error) {
	// This would use the JSExecutor's HSWLoader
	// For now, return placeholder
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