//go:build !android_build

package nvidia

import (
	"fmt"

	"github.com/cxyz22x/unified-proxy/internal/jsExecutor"
)

// NewWebViewExecutor is not available on non-Android platforms
func NewWebViewExecutor() (JSExecutor, error) {
	return nil, fmt.Errorf("WebView executor not available on this platform")
}