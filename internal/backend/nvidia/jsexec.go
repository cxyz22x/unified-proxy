//go:build nvidia || android_build

package nvidia

import (
	"fmt"

	"github.com/cxyz22x/unified-proxy/internal/jsExecutor"
)

// JSExecutor is an alias for jsExecutor.JSExecutor
type JSExecutor = jsExecutor.JSExecutor

// WAFTokenConfig is an alias for jsExecutor.WAFTokenConfig
type WAFTokenConfig = jsExecutor.WAFTokenConfig

// HSWSolver is an alias for jsExecutor.HSWSolver
type HSWSolver = jsExecutor.HSWSolver

// HSWLoader is an alias for jsExecutor.HSWLoader
type HSWLoader = jsExecutor.HSWLoader

// HSWBundle is an alias for jsExecutor.HSWBundle
type HSWBundle = jsExecutor.HSWBundle

// HSWHeapStats is an alias for jsExecutor.HSWHeapStats
type HSWHeapStats = jsExecutor.HSWHeapStats

// NewJSExecutor creates a new JSExecutor based on the platform (v8go on desktop, WebView on Android)
func NewJSExecutor() (JSExecutor, error) {
	// This will be implemented by the platform-specific files
	return nil, fmt.Errorf("NewJSExecutor not implemented for this platform")
}
