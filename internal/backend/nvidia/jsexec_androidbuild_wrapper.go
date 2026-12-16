//go:build android_build

package nvidia

// NewWebViewExecutor is a wrapper for the WebView-based JSExecutor on Android
func NewWebViewExecutor() (JSExecutor, error) {
	return NewWebViewExecutorImpl()
}