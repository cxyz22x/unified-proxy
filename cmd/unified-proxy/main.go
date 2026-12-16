package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/cxyz22x/unified-proxy/internal/backend/cline"
	_ "github.com/cxyz22x/unified-proxy/internal/backend/copilot"
	_ "github.com/cxyz22x/unified-proxy/internal/backend/edgeone"
	_ "github.com/cxyz22x/unified-proxy/internal/backend/mistral"
	_ "github.com/cxyz22x/unified-proxy/internal/backend/opencode"
	_ "github.com/cxyz22x/unified-proxy/internal/backend/pplx"
	_ "github.com/cxyz22x/unified-proxy/internal/backend/venice"
	_ "github.com/cxyz22x/unified-proxy/internal/backend/v2tun"
	_ "github.com/cxyz22x/unified-proxy/internal/backend/vpn"

	"github.com/cxyz22x/unified-proxy/internal/backend"
	"github.com/cxyz22x/unified-proxy/internal/protocol"
)

var (
	port        = flag.Int("port", 8080, "HTTP server port")
	configFile  = flag.String("config", "config.json", "Configuration file")
	backendName = flag.String("backend", "opencode", "Backend to use (opencode, mistral, cline, venice, nvidia, copilot, pplx, edgeone, vpn, v2tun)")
)

func main() {
	flag.Parse()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Load config
	config := loadConfig(*configFile)

	// Initialize backend
	be, ok := backend.Get(*backendName)
	if !ok {
		log.Fatalf("Unknown backend: %s", *backendName)
	}

	if err := be.Init(ctx, config); err != nil {
		log.Fatalf("Failed to initialize backend %s: %v", *backendName, err)
	}
	defer be.Shutdown(ctx)

	// Setup HTTP server
	mux := http.NewServeMux()
	mux.HandleFunc("/health", healthHandler(be))
	mux.HandleFunc("/v1/models", modelsHandler(be))
	mux.HandleFunc("/v1/chat/completions", chatHandler(be))

	server := &http.Server{
		Addr:         fmt.Sprintf(":%d", *port),
		Handler:      mux,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 120 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Start server
	go func() {
		log.Printf("Starting unified proxy on port %d with backend %s", *port, *backendName)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server error: %v", err)
		}
	}()

	// Wait for shutdown signal
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	<-sigChan

	log.Println("Shutting down...")
	cancel()
	ctx, cancel = context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		log.Printf("Server shutdown error: %v", err)
	}
}

func loadConfig(path string) map[string]any {
	if path == "" {
		return map[string]any{}
	}

	data, err := os.ReadFile(path)
	if err != nil {
		log.Printf("Config file not found: %v", err)
		return map[string]any{}
	}

	var config map[string]any
	if err := json.Unmarshal(data, &config); err != nil {
		log.Printf("Invalid config: %v", err)
		return map[string]any{}
	}

	return config
}

func healthHandler(be backend.Backend) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if err := be.HealthCheck(ctx); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			json.NewEncoder(w).Encode(map[string]string{"status": "unhealthy", "error": err.Error()})
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"status": "healthy"})
	}
}

func modelsHandler(be backend.Backend) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		models, err := be.ListModels(ctx)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"object": "list",
			"data":   models,
		})
	}
}

func chatHandler(be backend.Backend) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}

		var req protocol.OpenAIRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}

		ctx := r.Context()

		if req.Stream != nil && *req.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Connection", "keep-alive")
			flusher, ok := w.(http.Flusher)
			if !ok {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}

			err := be.ChatCompletionStream(ctx, &req, func(resp *protocol.OpenAIResponse) error {
				data, _ := json.Marshal(resp)
				fmt.Fprintf(w, "data: %s\n\n", data)
				flusher.Flush()
				return nil
			})

			if err != nil {
				fmt.Fprintf(w, "data: {\"error\": \"%s\"}\n\n", err.Error())
			}
			fmt.Fprintf(w, "data: [DONE]\n\n")
			flusher.Flush()
			return
		}

		resp, err := be.ChatCompletion(ctx, &req)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}

		json.NewEncoder(w).Encode(resp)
	}
}