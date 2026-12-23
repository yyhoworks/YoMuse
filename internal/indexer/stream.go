package indexer

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

func writeSSE(w http.ResponseWriter, flusher http.Flusher, payload map[string]any) {
	b, err := json.Marshal(payload)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
	if flusher != nil {
		flusher.Flush()
	}
}

func (s *Service) serveSearchStream(w http.ResponseWriter, r *http.Request, query, mediaType string, tmdbID int, sitesParam string) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher, _ := w.(http.Flusher)

	if strings.TrimSpace(query) == "" {
		writeSSE(w, flusher, map[string]any{
			"type":   "done",
			"value":  100,
			"enable": false,
			"text":   "搜索完成",
			"items":  []any{},
		})
		return
	}

	writeSSE(w, flusher, map[string]any{
		"type":   "progress",
		"value":  5,
		"enable": true,
		"text":   fmt.Sprintf("正在检索「%s」...", query),
	})

	var writeMu sync.Mutex
	res, err := s.SearchAll(r.Context(), query, mediaType, tmdbID, sitesParam, func(siteName string, doneCount, totalCount int, batch []SearchResult) {
		pct := 10
		if totalCount > 0 {
			pct = 10 + (doneCount*80)/totalCount
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		filteredBatch, ferr := s.ApplySearchRules(r.Context(), batch)
		if ferr == nil && len(filteredBatch) > 0 {
			writeSSE(w, flusher, map[string]any{
				"type":   "append",
				"value":  pct,
				"enable": true,
				"text":   fmt.Sprintf("已完成 %s（%d/%d）", siteName, doneCount, totalCount),
				"items":  s.toContextCards(r.Context(), filteredBatch),
			})
		} else {
			writeSSE(w, flusher, map[string]any{
				"type":   "progress",
				"value":  pct,
				"enable": true,
				"text":   fmt.Sprintf("已完成 %s（%d/%d）", siteName, doneCount, totalCount),
			})
		}
	})
	if err != nil {
		writeSSE(w, flusher, map[string]any{
			"type":    "error",
			"value":   100,
			"enable":  false,
			"message": err.Error(),
		})
		return
	}
	res, err = s.ApplySearchRules(r.Context(), res)
	if err != nil {
		writeSSE(w, flusher, map[string]any{
			"type":    "error",
			"value":   100,
			"enable":  false,
			"message": err.Error(),
		})
		return
	}
	s.setLast(res)
	cards := s.toContextCards(r.Context(), res)
	writeSSE(w, flusher, map[string]any{
		"type":        "replace",
		"value":       100,
		"enable":      false,
		"text":        fmt.Sprintf("共找到 %d 条资源", len(cards)),
		"total_items": len(cards),
		"items":       cards,
	})
	writeSSE(w, flusher, map[string]any{
		"type":        "done",
		"value":       100,
		"enable":      false,
		"text":        fmt.Sprintf("共找到 %d 条资源", len(cards)),
		"total_items": len(cards),
		"items":       cards,
	})
}

func (s *Service) handleSearchTitleStream(w http.ResponseWriter, r *http.Request) {
	kw := strings.TrimSpace(r.URL.Query().Get("keyword"))
	mt := strings.TrimSpace(r.URL.Query().Get("mtype"))
	sites := strings.TrimSpace(r.URL.Query().Get("sites"))
	s.serveSearchStream(w, r, kw, mt, 0, sites)
}

func (s *Service) handleSearchMediaStream(w http.ResponseWriter, r *http.Request) {
	idStr := strings.TrimPrefix(r.PathValue("id"), "tmdb:")
	tmdbID, _ := strconv.Atoi(idStr)
	title := strings.TrimSpace(r.URL.Query().Get("title"))
	mt := strings.TrimSpace(r.URL.Query().Get("mtype"))
	sites := strings.TrimSpace(r.URL.Query().Get("sites"))
	if season := strings.TrimSpace(r.URL.Query().Get("season")); season != "" && season != "0" {
		if n, err := strconv.Atoi(season); err == nil && n > 0 {
			title = fmt.Sprintf("%s S%02d", title, n)
		}
	}
	s.serveSearchStream(w, r, title, mt, tmdbID, sites)
}
