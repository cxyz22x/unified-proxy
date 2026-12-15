package jni

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"unsafe"

	"github.com/cxyz22x/unified-proxy/internal/backend"
	"github.com/cxyz22x/unified-proxy/internal/protocol"
)

var (
	mu       sync.Mutex
	backends = make(map[string]backend.Backend)
)

/*
#cgo LDFLAGS: -ldl
#include <stdlib.h>
#include <string.h>

typedef struct {
	char* data;
	int len;
} GoString;

extern char* go_init(const char* backend, const char* config_json);
extern char* go_chat_completion(const char* request_json);
extern char* go_list_models(void);
extern char* go_health_check(void);
extern char* go_shutdown(void);
extern void go_free_string(char* ptr);
*/
import "C"

//export go_init
func go_init(cBackend *C.char, cConfig *C.char) *C.char {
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

//export go_chat_completion
func go_chat_completion(cRequest *C.char) *C.char {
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

//export go_chat_completion_stream
func go_chat_completion_stream(cRequest *C.char, cCallback uintptr) *C.char {
	// Streaming not yet implemented in JNI
	return C.CString(`{"error": "streaming not implemented in JNI"}`)
}

//export go_list_models
func go_list_models() *C.char {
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

//export go_health_check
func go_health_check() *C.char {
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

//export go_shutdown
func go_shutdown() *C.char {
	mu.Lock()
	defer mu.Unlock()

	for name, be := range backends {
		ctx := context.Background()
		_ = be.Shutdown(ctx)
		delete(backends, name)
	}

	return C.CString(`{"success": true}`)
}

//export go_free_string
func go_free_string(ptr *C.char) {
	C.free(unsafe.Pointer(ptr))
}