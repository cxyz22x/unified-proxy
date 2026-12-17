#!/bin/bash
set -e

cd /mnt/c/Users/anon-/.copilot/chats/2026-12-15/ideal-fishstick-d13dd4e6/unified-proxy
export PATH=/usr/local/go/bin:$PATH
export NDK_ROOT=/opt/android-ndk-r26d
export CGO_ENABLED=1
export GOOS=android
export GOARCH=arm64
export CC=$NDK_ROOT/toolchains/llvm/prebuilt/linux-x86_64/bin/aarch64-linux-android24-clang
export CXX=$NDK_ROOT/toolchains/llvm/prebuilt/linux-x86_64/bin/aarch64-linux-android24-clang++
export CGO_CFLAGS="-fPIC"
export CGO_LDFLAGS="-fPIC -shared -ldl"

echo "Building arm64-v8a..."
go mod tidy
go build -v -buildmode=c-shared -o libunified_proxy_arm64-v8a.so ./cmd/android-lib
ls -la libunified_proxy_arm64-v8a.so