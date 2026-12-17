//go:build nvidia || android_build

package nvidia

import (
	"context"

	"github.com/cxyz22x/unified-proxy/internal/jsExecutor"
)

// JSExecutor is the interface for JavaScript execution.
// On desktop, this uses v8go. On Android, this uses WebView.
type JSExecutor interface {
	// ExtractCryptoConfig extracts the crypto config from AWS WAF challenge JavaScript
	ExtractCryptoConfig(ctx context.Context, challengeScript string) (*jsExecutor.WAFTokenConfig, error)

	// HSWLoader returns an HSWLoader for hCaptcha proof-of-work
	HSWLoader() jsExecutor.HSWLoader

	// Close cleans up resources
	Close() error
}

// WAFTokenConfig is an alias for jsExecutor.WAFTokenConfig
type WAFTokenConfig = jsExecutor.WAFTokenConfig
