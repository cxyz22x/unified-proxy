//go:build android_build

package nvidia

import (
	"github.com/cxyz22x/unified-proxy/internal/jsExecutor"
)

// NewWebViewExecutor is a wrapper for the WebView-based JSExecutor on Android
func NewWebViewExecutor() (jsExecutor.JSExecutor, error) {
	return NewWebViewExecutorImpl()
}