//go:build linux

package jni

/*
#cgo LDFLAGS: -ldl
#include <stdlib.h>
#include <string.h>

extern char* unified_proxy_init(char* backend, char* config_json);
extern char* unified_proxy_chat_completion(char* request_json);
extern char* unified_proxy_list_models(void);
extern char* unified_proxy_health_check(void);
extern char* unified_proxy_shutdown(void);
extern void unified_proxy_free_string(char* ptr);

// V2-TUN exports
extern char* v2tun_setup(int mtu, char* addresses, char* dns, char* allowed, char* blocked);
extern char* v2tun_configure_proxy(char* proxy_json);
extern char* v2tun_get_stats(void);
extern char* v2tun_stop(void);
*/
import "C"
import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"unsafe"

	"github.com/cxyz22x/unified-proxy/internal/backend"
	"github.com/cxyz22x/unified-proxy/internal/backend/v2tun"
	"github.com/cxyz22x/unified-proxy/internal/protocol"
)

var (
	mu       sync.Mutex
	backends = make(map[string]backend.Backend)
)

//export unified_proxy_init
func unified_proxy_init(cBackend *C.char, cConfig *C.char) *C.char {
	backendName := C.GoString(cBackend)
	configJSON := C.GoString(cConfig)

	var config map[string]any
	if configJSON != "" {
		if err := json.Unmarshal([]byte(configJSON), &config); err != nil {
			return C.CString(fmt.Sprintf(`{"error": "%s"}`, err.Error()))
		}
	}

	mu.Lock()
	defer mu.Unlock()

	be, ok := backend.Get(backendName)
	if !ok {
		return C.CString(fmt.Sprintf(`{"error": "unknown backend: %s"}`, backendName))
	}

	ctx := context.Background()
	if err := be.Init(ctx, config); err != nil {
		return C.CString(fmt.Sprintf(`{"error": "%s"}`, err.Error()))
	}

	backends[backendName] = be

	result := map[string]any{
		"success": true,
		"backend": backendName,
	}
	data, _ := json.Marshal(result)
	return C.CString(string(data))
}

//export unified_proxy_chat_completion
func unified_proxy_chat_completion(cRequest *C.char) *C.char {
	requestJSON := C.GoString(cRequest)

	var req protocol.OpenAIRequest
	if err := json.Unmarshal([]byte(requestJSON), &req); err != nil {
		return C.CString(fmt.Sprintf(`{"error": "%s"}`, err.Error()))
	}

	mu.Lock()
	if len(backends) == 0 {
		mu.Unlock()
		return C.CString(`{"error": "no backend initialized"}`)
	}
	// Use first backend for now
	var be backend.Backend
	for _, b := range backends {
		be = b
		break
	}
	mu.Unlock()

	ctx := context.Background()
	resp, err := be.ChatCompletion(ctx, &req)
	if err != nil {
		return C.CString(fmt.Sprintf(`{"error": "%s"}`, err.Error()))
	}

	data, _ := json.Marshal(resp)
	return C.CString(string(data))
}

//export unified_proxy_chat_completion_stream
func unified_proxy_chat_completion_stream(cRequest *C.char, cCallback uintptr) *C.char {
	// Streaming not yet implemented in JNI
	return C.CString(`{"error": "streaming not implemented in JNI"}`)
}

//export unified_proxy_list_models
func unified_proxy_list_models() *C.char {
	mu.Lock()
	if len(backends) == 0 {
		mu.Unlock()
		return C.CString(`{"error": "no backend initialized"}`)
	}
	var be backend.Backend
	for _, b := range backends {
		be = b
		break
	}
	mu.Unlock()

	ctx := context.Background()
	models, err := be.ListModels(ctx)
	if err != nil {
		return C.CString(fmt.Sprintf(`{"error": "%s"}`, err.Error()))
	}

	data, _ := json.Marshal(models)
	return C.CString(string(data))
}

//export unified_proxy_health_check
func unified_proxy_health_check() *C.char {
	mu.Lock()
	if len(backends) == 0 {
		mu.Unlock()
		return C.CString(`{"error": "no backend initialized"}`)
	}
	var be backend.Backend
	for _, b := range backends {
		be = b
		break
	}
	mu.Unlock()

	ctx := context.Background()
	if err := be.HealthCheck(ctx); err != nil {
		return C.CString(fmt.Sprintf(`{"error": "%s"}`, err.Error()))
	}

	return C.CString(`{"healthy": true}`)
}

//export unified_proxy_shutdown
func unified_proxy_shutdown() *C.char {
	mu.Lock()
	defer mu.Unlock()

	for name, be := range backends {
		ctx := context.Background()
		_ = be.Shutdown(ctx)
		delete(backends, name)
	}

	return C.CString(`{"success": true}`)
}

//export unified_proxy_free_string
func unified_proxy_free_string(ptr *C.char) {
	C.free(unsafe.Pointer(ptr))
}

// ========================================================================
// V2-TUN JNI Exports
// ========================================================================

//export v2tun_setup
func v2tun_setup(cMtu C.int, cAddresses *C.char, cDns *C.char, cAllowed *C.char, cBlocked *C.char) *C.char {
	mtu := int(cMtu)
	addresses := C.GoString(cAddresses)
	dns := C.GoString(cDns)
	allowed := C.GoString(cAllowed)
	blocked := C.GoString(cBlocked)

	// Delegate to V2-TUN backend
	be, ok := backend.Get("v2tun")
	if !ok {
		return C.CString(`{"error": "v2tun backend not registered"}`)
	}

	v2tunBe, ok := be.(*v2tun.V2TUNBackend)
	if !ok {
		return C.CString(`{"error": "backend is not v2tun type"}`)
	}

	ctx := context.Background()
	result, err := v2tunBe.Setup(ctx, mtu, addresses, dns, allowed, blocked)
	if err != nil {
		return C.CString(fmt.Sprintf(`{"error": "%s"}`, err.Error()))
	}

	return C.CString(result)
}

//export v2tun_configure_proxy
func v2tun_configure_proxy(cProxyJson *C.char) *C.char {
	proxyJSON := C.GoString(cProxyJson)

	be, ok := backend.Get("v2tun")
	if !ok {
		return C.CString(`{"error": "v2tun backend not registered"}`)
	}

	v2tunBe, ok := be.(*v2tun.V2TUNBackend)
	if !ok {
		return C.CString(`{"error": "backend is not v2tun type"}`)
	}

	ctx := context.Background()
	result, err := v2tunBe.ConfigureProxy(ctx, proxyJSON)
	if err != nil {
		return C.CString(fmt.Sprintf(`{"error": "%s"}`, err.Error()))
	}

	return C.CString(result)
}

//export v2tun_get_stats
func v2tun_get_stats() *C.char {
	be, ok := backend.Get("v2tun")
	if !ok {
		return C.CString(`{"error": "v2tun backend not registered"}`)
	}

	v2tunBe, ok := be.(*v2tun.V2TUNBackend)
	if !ok {
		return C.CString(`{"error": "backend is not v2tun type"}`)
	}

	ctx := context.Background()
	stats, err := v2tunBe.GetStats(ctx)
	if err != nil {
		return C.CString(fmt.Sprintf(`{"error": "%s"}`, err.Error()))
	}

	return C.CString(stats)
}

//export v2tun_stop
func v2tun_stop() *C.char {
	be, ok := backend.Get("v2tun")
	if !ok {
		return C.CString(`{"error": "v2tun backend not registered"}`)
	}

	v2tunBe, ok := be.(*v2tun.V2TUNBackend)
	if !ok {
		return C.CString(`{"error": "backend is not v2tun type"}`)
	}

	ctx := context.Background()
	result, err := v2tunBe.StopVPN(ctx)
	if err != nil {
		return C.CString(fmt.Sprintf(`{"error": "%s"}`, err.Error()))
	}

	return C.CString(result)
}