//go:build nvidia || android_build
package hcaptcha

import (
	"context"
)

// HSWSolver is an interface for hCaptcha proof-of-work solving.
type HSWSolver interface {
	SolveRequest(ctx context.Context, jwt, href string) (string, error)
	Crypto(ctx context.Context, rounds int, plain []byte) ([]byte, error)
	Close()
}

// HSWLoader is an interface for loading hsw solvers.
// This allows using different implementations (v8go, WebView) via the JSExecutor abstraction.
type HSWLoader interface {
	LoadSolver(ctx context.Context, location string) (HSWSolver, error)
}

// customHSWLoader is a package-level variable that can be set to use a custom HSWLoader.
// If nil, the default v8go-based implementation is used.
var customHSWLoader HSWLoader

// SetHSWLoader sets a custom HSWLoader for hCaptcha proof-of-work solving.
// This is used by the NVIDIA backend to inject the JSExecutor's HSWLoader.
func SetHSWLoader(loader HSWLoader) {
	customHSWLoader = loader
}

// getHSWLoader returns the custom HSWLoader if set, otherwise returns nil.
func getHSWLoader() HSWLoader {
	return customHSWLoader
}

