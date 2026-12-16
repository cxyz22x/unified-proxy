#!/bin/bash
set -e

echo "=== Testing all backends on Linux ==="

# Build test binary
go build -tags nvidia -o test_backends ./cmd/unified-proxy 2>&1 | tail -20

# Test each backend (nvidia requires v8go which needs special CI setup)
for backend in opencode mistral cline venice copilot pplx edgeone vpn v2tun; do
    echo ""
    echo "=== Testing $backend ==="
    timeout 30 ./test_backends -backend=$backend -port=0 &
    PID=$!
    sleep 3
    
    # Test ListModels
    echo "Testing /v1/models..."
    curl -s http://localhost:8080/v1/models | jq '.data | length' || echo "Failed"
    
    # Test ChatCompletion
    echo "Testing /v1/chat/completions..."
    curl -s -X POST http://localhost:8080/v1/chat/completions \
        -H "Content-Type: application/json" \
        -d '{"model": "test", "messages": [{"role": "user", "content": "Hello"}]}' | jq '.choices[0].message.content' || echo "Failed"
    
    kill $PID 2>/dev/null || true
    wait $PID 2>/dev/null || true
done

echo ""
echo "=== All backend tests completed ==="