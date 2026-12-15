package system

import (
	"fmt"
	"net/http"
	"time"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

func (s *Service) registerCompatRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/system/ping", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, map[string]any{"status": "ok"})
	})
	mux.HandleFunc("GET /api/v1/system/update/status", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, map[string]any{"updates": []any{}})
	})
	mux.HandleFunc("GET /api/v1/system/module-catalog", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, []any{})
	})
	mux.HandleFunc("GET /api/v1/system/setting/public/{key}", s.handleGetPublicSetting)
	mux.HandleFunc("GET /api/v1/plugin/", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, []any{})
	})
	mux.HandleFunc("GET /api/v1/plugin/remotes", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, []any{})
	})
	mux.HandleFunc("GET /api/v1/github/auth/status", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, map[string]any{"authorized": false})
	})
	mux.HandleFunc("GET /api/v1/message/webpush/public-key", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, map[string]any{"public_key": ""})
	})
	mux.HandleFunc("GET /api/v1/system/message", s.handleMessageStream)
}

var publicSettingAllowlist = map[string]bool{
	"RECOGNIZE_SOURCE": true,
	"SEARCH_SOURCE":    true,
	"APP_NAME":         true,
}

func (s *Service) handleGetPublicSetting(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if key == "IndexerSites" {
		httpx.OK(w, map[string]any{"value": []any{}})
		return
	}
	if !publicSettingAllowlist[key] {
		httpx.OK(w, map[string]any{"value": nil})
		return
	}
	s.handleGetSetting(w, r)
}

func (s *Service) handleMessageStream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	flusher, _ := w.(http.Flusher)
	_, _ = fmt.Fprint(w, ": connected\n\n")
	if flusher != nil {
		flusher.Flush()
	}
	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}
