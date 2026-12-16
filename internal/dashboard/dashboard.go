package dashboard

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/store"
	"github.com/yyhoworks/YoMuse/internal/system"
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
	mux.HandleFunc("GET /api/v1/dashboard/schedule/{id}/progress", s.handleScheduleProgress)
	mux.HandleFunc("GET /api/v1/dashboard/processes", s.handleProcesses)
	mux.HandleFunc("GET /api/v1/dashboard/recent_imports", s.handleRecentImports)
	mux.HandleFunc("GET /api/v1/dashboard/system", s.handleSystemInfo)
	mux.HandleFunc("GET /api/v1/dashboard/transfer", s.handleTransferTrend)
}

func (s *Service) handleStatistic(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var movieCnt, tvCnt, epCnt, movieMonth, tvMonth, epMonth, activeSubCnt, totalSubCnt, pausedSubCnt, failedTransferCnt, todayImportCnt int
	_ = s.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM transfer_history WHERE status = 1 AND media_type = '电影'`).Scan(&movieCnt)
	_ = s.store.DB().QueryRowContext(ctx, `SELECT COUNT(DISTINCT tmdb_id) FROM transfer_history WHERE status = 1 AND media_type = '电视剧'`).Scan(&tvCnt)
	_ = s.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM transfer_history WHERE status = 1 AND media_type = '电视剧'`).Scan(&epCnt)
	monthAgo := time.Now().AddDate(0, 0, -30).Format("2006-01-02")
	_ = s.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM transfer_history WHERE status = 1 AND media_type = '电影' AND created_at >= ?`, monthAgo).Scan(&movieMonth)
	_ = s.store.DB().QueryRowContext(ctx, `SELECT COUNT(DISTINCT tmdb_id) FROM transfer_history WHERE status = 1 AND media_type = '电视剧' AND created_at >= ?`, monthAgo).Scan(&tvMonth)
	_ = s.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM transfer_history WHERE status = 1 AND media_type = '电视剧' AND created_at >= ?`, monthAgo).Scan(&epMonth)
	_ = s.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM subscriptions WHERE state = 'R'`).Scan(&activeSubCnt)
	_ = s.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM subscriptions`).Scan(&totalSubCnt)
	_ = s.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM subscriptions WHERE state IN ('P', 'S')`).Scan(&pausedSubCnt)
	_ = s.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM transfer_history WHERE status = 0`).Scan(&failedTransferCnt)
	todayPrefix := time.Now().Format("2006-01-02") + "%"
	_ = s.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM transfer_history WHERE status = 1 AND created_at LIKE ?`, todayPrefix).Scan(&todayImportCnt)
	strmCnt, _ := s.store.CountCloudMedia(ctx)
	userCnt := 1
	if s.sys != nil {
		if embyStat, ok := s.sys.FetchMediaServerStatistic(ctx); ok {
			movieCnt = embyStat.MovieCount
			tvCnt = embyStat.TVCount
			epCnt = embyStat.EpisodeCount
			if embyStat.UserCount > 0 {
				userCnt = embyStat.UserCount
			}
		}
	}
	httpx.OK(w, map[string]any{
		"movie_count":            movieCnt,
		"tv_count":               tvCnt,
		"episode_count":          epCnt,
		"movie_count_month":      movieMonth,
		"tv_count_month":         tvMonth,
		"episode_count_month":    epMonth,
		"user_count":             userCnt,
		"strm_count":             strmCnt,
		"active_subscribe_count": activeSubCnt,
		"total_subscribe_count":  totalSubCnt,
		"paused_subscribe_count": pausedSubCnt,
		"failed_transfer_count":  failedTransferCnt,
		"today_import_count":     todayImportCnt,
	})
}

func (s *Service) handleStorage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	strmCnt, _ := s.store.CountCloudMedia(ctx)
	configuredPaths := parseConfiguredDirectoryPaths(ctx, s.store)
	summary := readStorageSummary(configuredPaths, s.store.DataDir())
	httpx.OK(w, map[string]any{
		"total_storage": summary.Total,
		"used_storage":  summary.Used,
		"free_storage":  summary.Free,
		"volumes":       summary.Volumes,
		"strm_count":    strmCnt,
	})
}

func (s *Service) handleDownloader(w http.ResponseWriter, r *http.Request) {
	var stats DownloaderStats
	if s.downloaderStats != nil {
		stats = s.downloaderStats(r.Context())
	}
	httpx.OK(w, stats)
}

func (s *Service) handleCPU(w http.ResponseWriter, _ *http.Request) {
	httpx.OK(w, readHostCPU())
}

func (s *Service) handleMemory(w http.ResponseWriter, _ *http.Request) {
	total, used, cached, available, usage := readHostMemory()
	httpx.OK(w, map[string]any{
		"used":      used,
		"cached":    cached,
		"available": available,
		"total":     total,
		"usage":     usage,
		"percent":   usage,
	})
}

func (s *Service) handleNetwork(w http.ResponseWriter, r *http.Request) {
	var stats DownloaderStats
	if s.downloaderStats != nil {
		stats = s.downloaderStats(r.Context())
	}
	httpx.OK(w, []int64{stats.UploadSpeed, stats.DownloadSpeed})
}

func (s *Service) handleSchedule(w http.ResponseWriter, _ *http.Request) {
	if s.sys == nil {
		httpx.OK(w, []any{})
		return
	}
	httpx.OK(w, s.sys.ListJobs())
}

func (s *Service) handleProcesses(w http.ResponseWriter, _ *http.Request) {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	httpx.OK(w, []map[string]any{
		{
			"pid":         1,
			"name":        "yomuse",
			"create_time": s.startedAt.Unix(),
			"run_time":    int64(time.Since(s.startedAt).Seconds()),
			"memory":      float64(m.Alloc) / (1024 * 1024),
			"goroutines":  runtime.NumGoroutine(),
		},
	})
}

func (s *Service) handleScheduleProgress(w http.ResponseWriter, _ *http.Request) {
	httpx.OK(w, map[string]any{
		"enable": false,
		"value":  0,
		"text":   "",
	})
}

func (s *Service) handleSystemInfo(w http.ResponseWriter, _ *http.Request) {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	hostname, _ := os.Hostname()
	if strings.TrimSpace(hostname) == "" {
		hostname = "yomuse"
	}
	ver := "v0.2.3"
	if s.sys != nil && strings.TrimSpace(s.sys.Version()) != "" {
		ver = strings.TrimSpace(s.sys.Version())
	}
	uptime := int64(time.Since(s.startedAt).Seconds())
	if uptime < 0 {
		uptime = 0
	}
	httpx.OK(w, map[string]any{
		"hostname":         hostname,
		"operating_system": readHostOS(),
		"runtime":          uptime,
		"version":          ver,
		"os":               runtime.GOOS,
		"arch":             runtime.GOARCH,
		"go_version":       runtime.Version(),
		"uptime":           uptime,
		"memory_mb":        float64(m.Alloc) / (1024 * 1024),
		"goroutines":       runtime.NumGoroutine(),
	})
}

func (s *Service) handleTransferTrend(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	days := make([]string, 7)
	for i := 0; i < 7; i++ {
		days[i] = now.AddDate(0, 0, i-6).Format("2006-01-02")
	}
	rows, err := s.store.DB().QueryContext(r.Context(), `
		SELECT substr(created_at, 1, 10) AS day, COUNT(*) FROM transfer_history
		WHERE status = 1 AND substr(created_at, 1, 10) >= ?
		GROUP BY day
	`, days[0])
	if err != nil {
		httpx.OK(w, make([]int, 7))
		return
	}
	defer rows.Close()
	byDay := make(map[string]int, 7)
	for rows.Next() {
		var day string
		var cnt int
		if rows.Scan(&day, &cnt) == nil {
			byDay[day] = cnt
		}
	}
	counts := make([]int, 7)
	for i, day := range days {
		counts[i] = byDay[day]
	}
	httpx.OK(w, counts)
}

func (s *Service) handleRecentImports(w http.ResponseWriter, r *http.Request) {
	rows, err := s.store.DB().QueryContext(r.Context(), `
		SELECT id, title, year, media_type, season, episode, mode, dest_path, status,
		       image, src_storage, dest_storage, file_size, category, created_at
		FROM transfer_history ORDER BY created_at DESC, id DESC LIMIT 24
	`)
	if err != nil {
		httpx.OK(w, []any{})
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, season, ep, status int
		var fileSize int64
		var title, year, mtype, mode, dest, image, srcSt, destSt, cat, created string
		if err := rows.Scan(&id, &title, &year, &mtype, &season, &ep, &mode, &dest, &status, &image, &srcSt, &destSt, &fileSize, &cat, &created); err != nil {
			continue
		}
		seasonStr, epStr := "", ""
		if season > 0 {
			seasonStr = fmt.Sprintf("S%02d", season)
		}
		if ep > 0 {
			epStr = fmt.Sprintf("E%02d", ep)
		}
		if destSt == "" {
			destSt = "local"
		}
		out = append(out, map[string]any{
			"id":           id,
			"title":        title,
			"year":         year,
			"type":         mtype,
			"season":       seasonStr,
			"episode":      epStr,
			"mode":         mode,
			"dest":         dest,
			"src_storage":  srcSt,
			"dest_storage": destSt,
			"file_size":    fileSize,
			"category":     cat,
			"status":       status == 1,
			"image":        image,
			"poster_path":  image,
			"created_at":   strings.Replace(strings.TrimSuffix(created, "Z"), "T", " ", 1),
		})
	}
	httpx.OK(w, out)
}
