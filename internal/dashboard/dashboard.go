package dashboard

import (
	"context"
	"encoding/json"
	"net/http"
	"runtime"
	"time"

	"github.com/yyhoworks/YoMovie/internal/store"
	"github.com/yyhoworks/YoMovie/internal/system"
)

// DownloaderStats captures live download client throughput for the Speed dashboard card.
type DownloaderStats struct {
	DownloadSpeed int64 `json:"download_speed"`
	UploadSpeed   int64 `json:"upload_speed"`
	DownloadSize  int64 `json:"download_size"`
	UploadSize    int64 `json:"upload_size"`
	FreeSpace     int64 `json:"free_space"`
}

// Service serves /api/v1/dashboard/* cards for the GridStack dashboard.
type Service struct {
	store           *store.Store
	sys             *system.Service
	startedAt       time.Time
	downloaderStats func(context.Context) DownloaderStats
}

func New(st *store.Store, sys *system.Service, dlStats func(context.Context) DownloaderStats) *Service {
	return &Service{
		store:           st,
		sys:             sys,
		startedAt:       time.Now(),
		downloaderStats: dlStats,
	}
}

func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/dashboard/statistic", s.handleStatistic)
	mux.HandleFunc("GET /api/v1/dashboard/storage", s.handleStorage)
	mux.HandleFunc("GET /api/v1/dashboard/downloader", s.handleDownloader)
	mux.HandleFunc("GET /api/v1/dashboard/cpu", s.handleCPU)
	mux.HandleFunc("GET /api/v1/dashboard/memory", s.handleMemory)
	mux.HandleFunc("GET /api/v1/dashboard/network", s.handleNetwork)
	mux.HandleFunc("GET /api/v1/dashboard/schedule", s.handleSchedule)
	mux.HandleFunc("GET /api/v1/dashboard/processes", s.handleProcesses)
	mux.HandleFunc("GET /api/v1/dashboard/recent_imports", s.handleRecentImports)
}

func (s *Service) handleStatistic(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var movieCnt, tvCnt, epCnt int
	_ = s.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM transfer_history WHERE status = 1 AND media_type = '电影'`).Scan(&movieCnt)
	_ = s.store.DB().QueryRowContext(ctx, `SELECT COUNT(DISTINCT tmdb_id) FROM transfer_history WHERE status = 1 AND media_type = '电视剧'`).Scan(&tvCnt)
	_ = s.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM transfer_history WHERE status = 1 AND media_type = '电视剧'`).Scan(&epCnt)
	strmCnt, _ := s.store.CountCloudMedia(ctx)
	writeJSON(w, http.StatusOK, map[string]any{
		"movie_count":   movieCnt,
		"tv_count":      tvCnt,
		"episode_count": epCnt,
		"user_count":    1,
		"strm_count":    strmCnt,
	})
}

func (s *Service) handleStorage(w http.ResponseWriter, r *http.Request) {
	strmCnt, _ := s.store.CountCloudMedia(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"total_storage": 0,
		"used_storage":  0,
		"strm_count":    strmCnt,
	})
}

func (s *Service) handleDownloader(w http.ResponseWriter, r *http.Request) {
	var stats DownloaderStats
	if s.downloaderStats != nil {
		stats = s.downloaderStats(r.Context())
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Service) handleCPU(w http.ResponseWriter, _ *http.Request) {
	// Return normalized single-process goroutine load percentage (0-100) without CGO/psutil bloat.
	load := float64(runtime.NumGoroutine()) / float64(max(1, runtime.NumCPU()*4)) * 10
	if load > 100 {
		load = 100
	}
	writeJSON(w, http.StatusOK, load)
}

func (s *Service) handleMemory(w http.ResponseWriter, _ *http.Request) {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	usedMB := float64(m.Alloc) / (1024 * 1024)
	sysMB := float64(m.Sys) / (1024 * 1024)
	pct := 0.0
	if sysMB > 0 {
		pct = (usedMB / sysMB) * 100
	}
	writeJSON(w, http.StatusOK, []any{usedMB, pct})
}

func (s *Service) handleNetwork(w http.ResponseWriter, r *http.Request) {
	var stats DownloaderStats
	if s.downloaderStats != nil {
		stats = s.downloaderStats(r.Context())
	}
	writeJSON(w, http.StatusOK, []int64{stats.UploadSpeed, stats.DownloadSpeed})
}

func (s *Service) handleSchedule(w http.ResponseWriter, _ *http.Request) {
	if s.sys == nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	writeJSON(w, http.StatusOK, s.sys.ListJobs())
}

func (s *Service) handleProcesses(w http.ResponseWriter, _ *http.Request) {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	writeJSON(w, http.StatusOK, []map[string]any{
		{
			"pid":         1,
			"name":        "yomovie",
			"create_time": s.startedAt.Unix(),
			"run_time":    int64(time.Since(s.startedAt).Seconds()),
			"memory":      float64(m.Alloc) / (1024 * 1024),
			"goroutines":  runtime.NumGoroutine(),
		},
	})
}

func (s *Service) handleRecentImports(w http.ResponseWriter, r *http.Request) {
	rows, err := s.store.DB().QueryContext(r.Context(), `
		SELECT id, title, year, media_type, season, episode, mode, dest_path, status, created_at
		FROM transfer_history ORDER BY id DESC LIMIT 12
	`)
	if err != nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, season, ep, status int
		var title, year, mtype, mode, dest, created string
		if err := rows.Scan(&id, &title, &year, &mtype, &season, &ep, &mode, &dest, &status, &created); err != nil {
			continue
		}
		out = append(out, map[string]any{
			"id":         id,
			"title":      title,
			"year":       year,
			"type":       mtype,
			"season":     season,
			"episode":    ep,
			"mode":       mode,
			"dest":       dest,
			"status":     status == 1,
			"created_at": created,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
