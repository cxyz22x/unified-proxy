// Package nvidia provides the NVIDIA playground backend using the actual nvidia-playgroud-go codebase.
//go:build nvidia && !android_build
package nvidia

import (
	"context"
)

// HSWSolver defines the interface for hCaptcha hsw.js proof-of-work solving.
// Implemented by v8go on desktop and WebView on Android.
type HSWSolver interface {
	// SolveN runs module.exports(jwt, fpB64) and returns the resolved n.
	SolveN(ctx context.Context, jwt, fpB64 string) (string, error)
	// SolveRequest runs module.exports(jwt, {href, ardata:null}).
	SolveRequest(ctx context.Context, jwt, href string) (string, error)
	// Crypto runs one of the hsw bundle's crypto modes (1=encrypt, 0=decrypt).
	Crypto(ctx context.Context, mode int, data []byte) ([]byte, error)
	// Close releases the underlying resources.
	Close() error
	// Bundle returns the prepared bundle metadata.
	Bundle() *HSWBundle
	// HeapStats returns the isolate's current heap statistics.
	HeapStats() HSWHeapStats
	// RetainedValueCount returns how many values are currently pinned.
	RetainedValueCount() int
}

// HSWBundle represents a prepared hsw.js bundle.
type HSWBundle struct {
	Location string
	Version  string
	Source   string
}

// HSWHeapStats represents V8 heap statistics.
type HSWHeapStats struct {
	TotalHeapSize           uint64
	TotalHeapSizeExecutable uint64
	TotalPhysicalSize       uint64
	TotalAvailableSize      uint64
	UsedHeapSize            uint64
	HeapSizeLimit           uint64
}

// HSWLoader loads and prepares hsw bundles.
type HSWLoader interface {
	// LoadSolver downloads, prepares, and instantiates a Solver for location.
	LoadSolver(ctx context.Context, location string) (HSWSolver, error)
	// Load downloads and prepares a bundle for location.
	Load(ctx context.Context, location string) (*HSWBundle, error)
}