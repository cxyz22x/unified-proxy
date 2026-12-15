# Unified Proxy

A single Go library that unifies multiple LLM proxy backends behind a single OpenAI-compatible API, with Android JNI support.

## Backends

| Backend | Type | Description |
|---------|------|-------------|
| `opencode` | HTTP Proxy | OpenCode upstream via OpenAI API |
| `mistral` | HTTP Proxy | Mistral AI API |
| `cline` | HTTP Proxy | Cline API |
| `venice` | HTTP Proxy | Venice AI API |
| `nvidia` | Local Inference | libnvidia_pg.so (C/CGO) |
| `copilot` | HTTP Proxy | GitHub Copilot Chat |
| `pplx` | HTTP Proxy | Perplexity API |
| `edgeone` | HTTP Proxy | EdgeOne (oc2api) API |

## Architecture

```
┌─────────────────────────────────────────────────────────────┐
│                    Android App (Kotlin)                     │
│  ┌─────────────┐  ┌─────────────┐  ┌─────────────────────┐  │
│  │  Gateway    │  │  Inference  │  │  Unified JNI Bridge │  │
│  │  Service    │  │  Service    │  │  (NativeBridge)     │  │
│  └──────┬──────┘  └──────┬──────┘  └──────────┬──────────┘  │
└─────────┼────────────────┼─────────────────────┼─────────────┘
          │                │                     │
          ▼                ▼                     ▼
┌─────────────────────────────────────────────────────────────┐
│              libunified_proxy.so (Go/CGO)                   │
│  ┌─────────────────────────────────────────────────────┐   │
│  │                   JNI Exports                        │   │
│  │  init(backend, config)  │  chat_completion(req)     │   │
│  │  list_models()          │  health_check()           │   │
│  │  shutdown()             │  free_string(ptr)         │   │
│  └─────────────────────────────────────────────────────┘   │
│  ┌─────────────────────────────────────────────────────┐   │
│  │              Backend Registry                        │   │
│  │  opencode │ mistral │ cline │ venice │ nvidia ...   │   │
│  └─────────────────────────────────────────────────────┘   │
│  ┌─────────────────────────────────────────────────────┐   │
│  │              Protocol Layer                          │   │
│  │  OpenAI Request/Response Types (streaming + non)    │   │
│  └─────────────────────────────────────────────────────┘   │
└─────────────────────────────────────────────────────────────┘
```

## Building

### Desktop (Linux/macOS/Windows)

```bash
go build -o unified-proxy ./cmd/unified-proxy
./unified-proxy -backend=opencode -port=8080
```

### Android .so (4 architectures)

Requires Docker and NDK r26d:

```bash
./build_android.sh
# Output: ./android-libs/libunified_proxy_{arm64-v8a,armeabi-v7a,x86,x86_64}.so
```

Or use GitHub Actions (`.github/workflows/android-so.yml`).

### JNI Exports

The `internal/jni` package exports these C functions:

```c
// Initialize a backend with JSON config
char* go_init(const char* backend_name, const char* config_json);

// Non-streaming chat completion
char* go_chat_completion(const char* request_json);

// Streaming chat completion (callback-based)
char* go_chat_completion_stream(const char* request_json, uintptr_t callback);

// List available models
char* go_list_models(void);

// Health check
char* go_health_check(void);

// Shutdown all backends
char* go_shutdown(void);

// Free string returned by above functions
void go_free_string(char* ptr);
```

All returned strings must be freed with `go_free_string()`.

## Configuration

Each backend accepts a JSON config:

```json
{
  "opencode": {
    "upstream_url": "https://api.opencode.com",
    "api_key": ""
  },
  "mistral": {
    "api_key": "YOUR_KEY",
    "base_url": "https://api.mistral.ai"
  },
  "nvidia": {
    "lib_path": "libnvidia_pg.so"
  },
  "copilot": {
    "upstream_url": "https://api.githubcopilot.com",
    "api_key": "YOUR_TOKEN"
  },
  "pplx": {
    "api_key": "YOUR_KEY",
    "base_url": "https://api.perplexity.ai"
  },
  "edgeone": {
    "upstream_url": "https://api.edgeone.ai"
  }
}
```

## Android Integration

### 1. Copy .so files to `app/src/main/jniLibs/<arch>/`

```
app/src/main/jniLibs/
├── arm64-v8a/
│   └── libunified_proxy.so
├── armeabi-v7a/
│   └── libunified_proxy.so
├── x86/
│   └── libunified_proxy.so
└── x86_64/
    └── libunified_proxy.so
```

### 2. Load in Application class

```kotlin
class ProxyApp : Application() {
    override fun onCreate() {
        super.onCreate()
        System.loadLibrary("unified_proxy")
    }
}
```

### 3. JNI Bridge (Kotlin)

```kotlin
class NativeBridge {
    companion object {
        @JvmStatic
        external fun init(backend: String, configJson: String): String
        
        @JvmStatic
        external fun chatCompletion(requestJson: String): String
        
        @JvmStatic
        external fun listModels(): String
        
        @JvmStatic
        external fun healthCheck(): String
        
        @JvmStatic
        external fun shutdown(): String
        
        @JvmStatic
        external fun freeString(ptr: Long)
    }
}
```

### 4. Usage

```kotlin
// Initialize backend
val config = JSONObject().put("api_key", "sk-...").toString()
val result = NativeBridge.init("opencode", config)

// List models
val modelsJson = NativeBridge.listModels()

// Chat completion
val request = JSONObject()
    .put("model", "gpt-4")
    .put("messages", JSONArray().put(
        JSONObject().put("role", "user").put("content", "Hello")
    ))
    .put("stream", false)
val responseJson = NativeBridge.chatCompletion(request.toString())

// Cleanup
NativeBridge.shutdown()
```

## API Endpoints (HTTP Server Mode)

```
GET  /health                    # Health check
GET  /v1/models                 # List models
POST /v1/chat/completions       # Chat completion (streaming + non-streaming)
```

All endpoints are OpenAI-compatible.

## Adding New Backends

1. Create `internal/backend/<name>/backend.go`
2. Implement `backend.Backend` interface
3. Register in `init()`: `backend.Register("<name>", New)`
4. Import in `cmd/unified-proxy/main.go` (blank import)
5. Rebuild

## Requirements

- Go 1.23+
- Android NDK r26d (for .so builds)
- CGO enabled

## License

MIT