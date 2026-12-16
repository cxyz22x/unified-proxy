package jsExecutor

import (
	"context"
)

// JSExecutor is the interface for JavaScript execution.
// On desktop, this uses v8go. On Android, this uses WebView.
type JSExecutor interface {
	// ExtractCryptoConfig extracts the crypto config from AWS WAF challenge JavaScript
	ExtractCryptoConfig(ctx context.Context, challengeScript string) (*WAFTokenConfig, error)
	
	// HSWLoader returns an HSWLoader for hCaptcha proof-of-work
	HSWLoader() HSWLoader
	
	// Close cleans up resources
	Close() error
}

// WAFTokenConfig contains the extracted crypto configuration
type WAFTokenConfig struct {
	Key           string            `json:"key"`
	Identifier    string            `json:"identifier"`
	TypeNames     map[string]string `json:"typeNames"`
	SignalVersion string            `json:"signalVersion"`
}

// HSWSolver is an interface for solving hCaptcha hsw.js proof-of-work challenges
type HSWSolver interface {
	// SolveRequest solves the full hCaptcha request
	SolveRequest(ctx context.Context, jwt string, href string) (string, error)
	
	// Crypto encrypts data using the hCaptcha encryption
	Crypto(ctx context.Context, rounds int, plain []byte) ([]byte, error)
	
	// Close cleans up resources
	Close()
	
	// Bundle returns the HSW bundle
	Bundle() HSWBundle
	
	// HeapStats returns heap statistics
	HeapStats() HSWHeapStats
	
	// RetainedValueCount returns the number of retained values
	RetainedValueCount() int
}

// HSWLoader is an interface for loading HSW solvers
type HSWLoader interface {
	// LoadSolver loads a solver for a given location
	LoadSolver(ctx context.Context, location string) (HSWSolver, error)
	
	// Load loads an HSW bundle from a URL
	Load(ctx context.Context, url string) (HSWBundle, error)
}

// HSWBundle represents an hCaptcha hsw.js bundle
type HSWBundle interface {
	Close()
	HeapStats() HSWHeapStats
}

// HSWHeapStats represents heap statistics from v8
type HSWHeapStats struct {
	TotalHeapSize           int64 `json:"total_heap_size"`
	TotalHeapSizeExecutable int64 `json:"total_heap_size_executable"`
	TotalPhysicalSize       int64 `json:"total_physical_size"`
	TotalAvailableSize      int64 `json:"total_available_size"`
	UsedHeapSize            int64 `json:"used_heap_size"`
	HeapSizeLimit           int64 `json:"heap_size_limit"`
}

