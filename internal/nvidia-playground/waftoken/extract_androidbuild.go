//go:build android_build
// +build android_build

package waftoken

import (
	"context"
	"errors"

	"github.com/cxyz22x/unified-proxy/internal/jsExecutor"
)

var (
	jsExec jsExecutor.JSExecutor
	proxy  string
)

// SetJSExecutor sets the JSExecutor for crypto config extraction
func SetJSExecutor(exec jsExecutor.JSExecutor) {
	jsExec = exec
}

func getJSExecutor() jsExecutor.JSExecutor {
	return jsExec
}

// SetProxy sets the proxy for WAF token requests
func SetProxy(p string) {
	proxy = p
}

func getProxy() string {
	return proxy
}

// extractCryptoConfig extracts crypto config from challenge script using JSExecutor
func extractCryptoConfig(ctx context.Context, challengeScript string) (*cryptoConfig, error) {
	if jsExec == nil {
		return nil, ErrNoJSExecutor
	}

	cfg, err := jsExec.ExtractCryptoConfig(ctx, challengeScript)
	if err != nil {
		return nil, err
	}

	// Map JSExecutor.WAFTokenConfig to our internal cryptoConfig
	// Note: WAFTokenConfig has Key, IV, Algorithm, ScriptHash
	// We use Algorithm as Identifier and ScriptHash as SignalVersion/ChallengeType
	return &cryptoConfig{
		Key:           cfg.Key,
		IV:            cfg.IV,
		Identifier:    cfg.Algorithm,
		ChallengeType: cfg.ScriptHash,
		SignalVersion: cfg.ScriptHash,
	}, nil
}

var ErrNoJSExecutor = errors.New("no JSExecutor set for WAF token extraction")