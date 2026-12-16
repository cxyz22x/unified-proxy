//go:build android_build

package main

import (
	_ "github.com/cxyz22x/unified-proxy/internal/backend/cline"
	_ "github.com/cxyz22x/unified-proxy/internal/backend/copilot"
	_ "github.com/cxyz22x/unified-proxy/internal/backend/edgeone"
	_ "github.com/cxyz22x/unified-proxy/internal/backend/mistral"
	_ "github.com/cxyz22x/unified-proxy/internal/backend/nvidia"
	_ "github.com/cxyz22x/unified-proxy/internal/backend/opencode"
	_ "github.com/cxyz22x/unified-proxy/internal/backend/pplx"
	_ "github.com/cxyz22x/unified-proxy/internal/backend/venice"
	_ "github.com/cxyz22x/unified-proxy/internal/backend/vpn"
	_ "github.com/cxyz22x/unified-proxy/internal/backend/v2tun"

	_ "github.com/cxyz22x/unified-proxy/internal/jni"
)

// Enable cgo for C source files
import "C"

func main() {}