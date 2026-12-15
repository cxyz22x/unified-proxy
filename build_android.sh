#!/bin/bash
# Build unified proxy Android .so files using Docker
# Usage: ./build_unified_android.sh

set -e

ARCHS=("arm64-v8a" "armeabi-v7a" "x86" "x86_64")
OUTPUT_DIR="./android-libs"

mkdir -p "$OUTPUT_DIR"

for ARCH in "${ARCHS[@]}"; do
    case $ARCH in
        arm64-v8a)
            GOARCH=arm64
            NDK_ARCH=aarch64
            ;;
        armeabi-v7a)
            GOARCH=arm
            NDK_ARCH=armv7a
            ;;
        x86)
            GOARCH=386
            NDK_ARCH=i686
            ;;
        x86_64)
            GOARCH=amd64
            NDK_ARCH=x86_64
            ;;
    esac

    echo "Building for $ARCH ($GOARCH)..."

    docker run --rm \
        -v "$(pwd):/workspace" \
        -w /workspace \
        golang:1.23 \
        bash -c "
            apt-get update && apt-get install -y wget unzip clang lld 2>/dev/null
            wget -q https://dl.google.com/android/repository/android-ndk-r26d-linux.zip
            unzip -q android-ndk-r26d-linux.zip
            export NDK_ROOT=/workspace/android-ndk-r26d
            export CGO_ENABLED=1
            export GOOS=android
            export GOARCH=$GOARCH
            export CC=\$NDK_ROOT/toolchains/llvm/prebuilt/linux-x86_64/bin/\${NDK_ARCH}-linux-android24-clang
            export CXX=\$NDK_ROOT/toolchains/llvm/prebuilt/linux-x86_64/bin/\${NDK_ARCH}-linux-android24-clang++
            export CGO_CFLAGS='-fPIC'
            export CGO_LDFLAGS='-fPIC -shared -ldl'
            cd unified-proxy
            go mod tidy
            go build -v -buildmode=c-shared -o libunified_proxy_$ARCH.so ./internal/jni
            cp libunified_proxy_$ARCH.so ../$OUTPUT_DIR/
        "

    echo "Built $OUTPUT_DIR/libunified_proxy_$ARCH.so"
done

echo "All architectures built:"
ls -la "$OUTPUT_DIR"/