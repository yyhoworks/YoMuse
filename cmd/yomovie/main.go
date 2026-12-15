package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/yyhoworks/YoMovie/internal/mpcore"
	"github.com/yyhoworks/YoMovie/internal/store"
)

const Version = "0.1.0-dev"

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	addr := envOr("YOMOVIE_ADDR", ":8798")
	dataDir := envOr("YOMOVIE_DATA_DIR", "./data")
	wasmPath := envOr("YOMOVIE_WASM_PATH", filepath.Join("dist", "mp_core_wasm.wasm"))

	st, err := store.Open(ctx, filepath.Join(dataDir, "yomovie.db"))
	if err != nil {
		log.Fatalf("open sqlite store: %v", err)
	}
	defer st.Close()

	var pool *mpcore.Pool
	if _, err := os.Stat(wasmPath); err == nil {
		pool, err = mpcore.NewPoolFromFile(ctx, wasmPath, 4)
		if err != nil {
			log.Fatalf("init mpcore wasm pool: %v", err)
		}
		defer pool.Close(context.Background())
		log.Printf("mpcore wasm pool ready (4 workers, %s)", wasmPath)
	} else {
		log.Printf("warning: wasm binary not found at %s (run scripts/build-wasm.ps1)", wasmPath)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":          true,
			"version":     Version,
			"wasm_loaded": pool != nil,
		})
	})

	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()

	log.Printf("YoMovie %s listening on %s", Version, addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("http server: %v", err)
	}
}
