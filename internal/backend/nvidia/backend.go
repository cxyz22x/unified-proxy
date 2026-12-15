//go:build nvidia

package nvidia

/*
#cgo LDFLAGS: -lnvidia_pg
#include <stdlib.h>

typedef const char* (*npg_js_eval_fn)(const char* script);

extern void NvidiaPG_RegisterJSBridge(npg_js_eval_fn cb);
extern int NvidiaPG_Ping(void);
extern int NvidiaPG_ModelCount(void);
extern char* NvidiaPG_ListModelsJSON(void);
extern void NvidiaPG_Free(char* ptr);

// Forward declaration for Go callback
extern char* goJSEval(char* script);
*/
import "C"
import (
	"context"
	"encoding/json"
	"fmt"
	"time"
	"unsafe"

	"github.com/cxyz22x/unified-proxy/internal/backend"
	"github.com/cxyz22x/unified-proxy/internal/protocol"
)

func init() {
	backend.Register("nvidia", New)
}

// NvidiaBackend uses the libnvidia_pg.so C library for local inference
type NvidiaBackend struct {
	libPath     string
	modelCount  int
	models      []protocol.Model
	jsBridge    func(script string) string
}

func New() backend.Backend {
	return &NvidiaBackend{}
}

func (b *NvidiaBackend) Name() string { return "nvidia" }

func (b *NvidiaBackend) Init(ctx context.Context, config map[string]any) error {
	if v, ok := config["lib_path"].(string); ok && v != "" {
		b.libPath = v
	} else {
		b.libPath = "libnvidia_pg.so"
	}
	
	// Load the shared library
	if err := b.loadLibrary(); err != nil {
		return err
	}
	
	// Register JS bridge for tool calling
	RegisterJSBridge(b.jsBridge)
	
	// Get model list
	count := ModelCount()
	b.modelCount = count
	b.models = b.parseModelsJSON(ListModelsJSON())
	
	return nil
}

func (b *NvidiaBackend) loadLibrary() error {
	// In CGO, the library is linked at build time
	// This is a placeholder for dlopen if needed
	return nil
}

func (b *NvidiaBackend) ChatCompletion(ctx context.Context, req *protocol.OpenAIRequest) (*protocol.OpenAIResponse, error) {
	// Convert OpenAI request to NVIDIA format
	// This would call the NVIDIA inference engine via CGO
	// For now, return a placeholder
	
	if b.modelCount == 0 {
		return nil, fmt.Errorf("no models loaded")
	}
	
	model := req.Model
	if model == "" && len(b.models) > 0 {
		model = b.models[0].ID
	}
	
	// Build prompt from messages
	_ = buildPrompt(req.Messages)
	
	// Call NVIDIA inference (via CGO)
	// result := NvidiaPG_Generate(prompt, ...) 
	
	// Placeholder response
	return &protocol.OpenAIResponse{
		ID:      "nvidia-" + fmt.Sprintf("%d", time.Now().UnixNano()),
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   model,
		Choices: []protocol.Choice{
			{
				Index: 0,
				Message: protocol.Message{
					Role:    "assistant",
					Content: "[NVIDIA inference response]",
				},
				FinishReason: "stop",
			},
		},
		Usage: &protocol.Usage{
			PromptTokens:     0,
			CompletionTokens: 0,
			TotalTokens:      0,
		},
	}, nil
}

func (b *NvidiaBackend) ChatCompletionStream(ctx context.Context, req *protocol.OpenAIRequest, callback func(*protocol.OpenAIResponse) error) error {
	// Streaming not yet implemented for NVIDIA backend
	_, err := b.ChatCompletion(ctx, req) // Simplified
	return err
}

func (b *NvidiaBackend) ListModels(ctx context.Context) ([]protocol.Model, error) {
	return b.models, nil
}

func (b *NvidiaBackend) HealthCheck(ctx context.Context) error {
	if Ping() != 0 {
		return fmt.Errorf("NVIDIA ping failed")
	}
	return nil
}

func (b *NvidiaBackend) Shutdown(ctx context.Context) error {
	// Cleanup if needed
	return nil
}

func (b *NvidiaBackend) SetHTTPClient(client backend.HTTPClient) {}

func (b *NvidiaBackend) SetJSBridge(bridge func(string) string) {
	b.jsBridge = bridge
}

func buildPrompt(messages []protocol.Message) string {
	var prompt string
	for _, m := range messages {
		prompt += m.Role + ": " + fmt.Sprintf("%v", m.Content) + "\n"
	}
	prompt += "assistant: "
	return prompt
}

func (b *NvidiaBackend) parseModelsJSON(jsonStr string) []protocol.Model {
	var models []protocol.Model
	if err := json.Unmarshal([]byte(jsonStr), &models); err != nil {
		return nil
	}
	return models
}

// CGO declarations for libnvidia_pg.so
// These match the C API from libnvidia_pg.h

var jsBridgeCallback func(string) string

//export goJSEval
func goJSEval(script *C.char) *C.char {
	if jsBridgeCallback == nil {
		return nil
	}
	result := jsBridgeCallback(C.GoString(script))
	return C.CString(result)
}

func RegisterJSBridge(cb func(string) string) {
	jsBridgeCallback = cb
	C.NvidiaPG_RegisterJSBridge((C.npg_js_eval_fn)(unsafe.Pointer(C.goJSEval)))
}

func Ping() int {
	return int(C.NvidiaPG_Ping())
}

func ModelCount() int {
	return int(C.NvidiaPG_ModelCount())
}

func ListModelsJSON() string {
	cstr := C.NvidiaPG_ListModelsJSON()
	if cstr == nil {
		return "[]"
	}
	defer C.NvidiaPG_Free(cstr)
	return C.GoString(cstr)
}

