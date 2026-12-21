package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/yyhoworks/YoMuse/internal/auth"
	"github.com/yyhoworks/YoMuse/internal/cloudstrm"
	"github.com/yyhoworks/YoMuse/internal/dashboard"
	"github.com/yyhoworks/YoMuse/internal/discover"
	"github.com/yyhoworks/YoMuse/internal/downloader"
	"github.com/yyhoworks/YoMuse/internal/filemgr"
	"github.com/yyhoworks/YoMuse/internal/indexer"
	"github.com/yyhoworks/YoMuse/internal/migrate"
	"github.com/yyhoworks/YoMuse/internal/mpcore"
	"github.com/yyhoworks/YoMuse/internal/notify"
	"github.com/yyhoworks/YoMuse/internal/site"
	"github.com/yyhoworks/YoMuse/internal/store"
	"github.com/yyhoworks/YoMuse/internal/subscribe"
	"github.com/yyhoworks/YoMuse/internal/system"
	"github.com/yyhoworks/YoMuse/internal/toolbox"
	"github.com/yyhoworks/YoMuse/internal/transfer"
)

var Version = "v0.4.0"

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

type statusCaptureWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusCaptureWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusCaptureWriter) Flush() {
	if fl, ok := w.ResponseWriter.(http.Flusher); ok {
		fl.Flush()
	}
}

func logErrorResponses(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusCaptureWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		if sw.status >= 400 && sw.status != http.StatusUnauthorized {
			log.Printf("http %d %s %s", sw.status, r.Method, r.URL.Path)
		}
	})
}

func spaHandler(distDir string) http.Handler {
	absDist, _ := filepath.Abs(distDir)
	fs := http.FileServer(http.Dir(absDist))
	indexPath := filepath.Join(absDist, "index.html")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		clean := filepath.Clean(strings.TrimPrefix(r.URL.Path, "/"))
		if clean == "." || clean == "" || strings.HasPrefix(clean, "..") {
			w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
			http.ServeFile(w, r, indexPath)
			return
		}
		target := filepath.Join(absDist, clean)
		if rel, err := filepath.Rel(absDist, target); err == nil && !strings.HasPrefix(rel, "..") {
			if info, err := os.Stat(target); err == nil && !info.IsDir() {
				switch filepath.Base(clean) {
				case "index.html", "service-worker.js", "manifest.webmanifest":
					w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
				default:
					if strings.HasPrefix(filepath.ToSlash(clean), "assets/") {
						w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
					}
				}
				fs.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
		http.ServeFile(w, r, indexPath)
	})
}

func runImportMP3(ctx context.Context, dataDir string, args []string) {
	fs := flag.NewFlagSet("import-mp3", flag.ExitOnError)
	snapshotPath := fs.String("snapshot", "", "Path to exported MoviePilot V3 JSON snapshot")
	_ = fs.Parse(args)
	if *snapshotPath == "" {
		log.Fatalf("usage: yomuse import-mp3 -snapshot <path/to/mp3_snapshot.json>")
	}
	if err := migrateLegacyDB(dataDir); err != nil {
		log.Fatalf("migrate legacy sqlite db: %v", err)
	}
	st, err := store.Open(ctx, filepath.Join(dataDir, "yomuse.db"))
	if err != nil {
		log.Fatalf("open sqlite store: %v", err)
	}
	defer st.Close()
	rep, err := migrate.ImportSnapshotFile(ctx, st, *snapshotPath)
	if err != nil {
		log.Fatalf("import-mp3 failed: %v", err)
	}
	out, _ := json.MarshalIndent(rep, "", "  ")
	log.Printf("import-mp3 completed:\n%s", string(out))
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dataDir := envOr("YOMUSE_DATA_DIR", "./data")
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "import-mp3":
			runImportMP3(ctx, dataDir, os.Args[2:])
			return
		case "import-yolink":
			runImportYoLink(ctx, dataDir, os.Args[2:])
			return
		case "import-muvyo":
			runImportMuvyo(ctx, dataDir, os.Args[2:])
			return
		}
	}

	addr := envOr("YOMUSE_ADDR", ":8798")
	wasmPath := envOr("YOMUSE_WASM_PATH", filepath.Join("dist", "mp_core_wasm.wasm"))
	webDist := envOr("YOMUSE_WEB_DIST", filepath.Join("web", "dist"))

	if err := migrateLegacyDB(dataDir); err != nil {
		log.Fatalf("migrate legacy sqlite db: %v", err)
	}
	st, err := store.Open(ctx, filepath.Join(dataDir, "yomuse.db"))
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

	logs := system.NewLogRing(1000)
	authSvc, err := auth.New(ctx, st)
	if err != nil {
		log.Fatalf("init auth: %v", err)
	}
	if pw := authSvc.BootstrapPassword(); pw != "" {
		log.Printf("initial admin credentials generated (change via settings): user=admin password=%s", pw)
	}
	log.SetOutput(io.MultiWriter(os.Stderr, logs))
	logs.Add("INFO", "yomuse", fmt.Sprintf("YOMUSE %s 启动完成，实时日志流已就绪", Version))

	sysSvc := system.New(ctx, st, pool, Version, logs)
	notifySvc := notify.New(st)
	dlSvc := downloader.New(st)
	dlSvc.SetBaseContext(ctx)
	siteSvc := site.New(st)
	dlSvc.SetSiteProvider(siteSvc)
	sysSvc.SetOnSettingSaved(func(key string) {
		if key == "ToolQBAutoClean" {
			dlSvc.ClearSiteVerifyCache()
		}
	})
	defer dlSvc.Wait()
	idxSvc := indexer.New(st, pool)
	discSvc := discover.New(st, pool, sysSvc.CacheKey, func(c context.Context, raw string) (string, string, int, error) {
		return transfer.FallbackRecognize(c, st, raw)
	})
	subSvc := subscribe.New(st, idxSvc, dlSvc)
	trSvc := transfer.New(st, pool, notifySvc, sysSvc.CacheKey)
	trSvc.SetTorrentLister(dlSvc)
	cloudSvc, err := cloudstrm.New(st, envOr("YOMUSE_BASE_URL", "http://127.0.0.1:8798"))
	if err != nil {
		log.Fatalf("init cloudstrm service: %v", err)
	}
	tbSvc := toolbox.New(st, sysSvc)
	tbSvc.SetBaseContext(ctx)
	tbSvc.SetScriptDeps(toolbox.ScriptDeps{
		Version:     sysSvc.Version,
		StrmEnabled: sysSvc.StrmEnabled,
		SendNotify: func(c context.Context, title, text string) error {
			return notifySvc.Send(c, notify.Event{Type: "Manual", Title: title, Text: text})
		},
		ListTorrents: func(c context.Context) ([]toolbox.TorrentBrief, error) {
			list, err := dlSvc.ListTorrents(c)
			if err != nil {
				return nil, err
			}
			out := make([]toolbox.TorrentBrief, 0, len(list))
			for _, t := range list {
				out = append(out, toolbox.TorrentBrief{
					Hash:         t.Hash,
					Name:         t.Name,
					State:        t.State,
					Category:     t.Category,
					Tags:         t.Tags,
					Tracker:      t.Tracker,
					Ratio:        t.Ratio,
					Size:         t.Size,
					Progress:     t.Progress,
					SeedingTime:  t.SeedingTime,
					AddedOn:      t.AddedOn,
					CompletionOn: t.CompletionOn,
				})
			}
			return out, nil
		},
		ListSubscribes: func(c context.Context) ([]toolbox.SubscribeBrief, error) {
			list, err := subSvc.List(c)
			if err != nil {
				return nil, err
			}
			out := make([]toolbox.SubscribeBrief, 0, len(list))
			for _, sub := range list {
				out = append(out, toolbox.SubscribeBrief{
					ID:           sub.ID,
					Name:         sub.Name,
					Year:         sub.Year,
					Type:         sub.Type,
					TMDBID:       sub.TmdbID,
					Season:       sub.Season,
					State:        sub.State,
					TotalEpisode: sub.TotalEpisode,
					LackEpisode:  sub.LackEpisode,
					LastUpdate:   sub.UpdatedAt,
				})
			}
			return out, nil
		},
		EmbyStats: func(c context.Context) toolbox.MediaStatsBrief {
			st, _ := sysSvc.FetchMediaServerStatistic(c)
			return toolbox.MediaStatsBrief{
				MovieCount:   st.MovieCount,
				TVCount:      st.TVCount,
				EpisodeCount: st.EpisodeCount,
				UserCount:    st.UserCount,
			}
		},
		EmbyGet: sysSvc.QueryMediaServerJSON,
	})
	sysSvc.SetJobEnabledCheck(tbSvc.IsJobEnabled)
	sysSvc.SetOnStrmToggled(func(enabled bool) {
		if !enabled {
			cloudSvc.CancelActive()
		}
	})
	cloudSvc.SetStrmEnabledCheck(sysSvc.StrmEnabled)
	cloudSvc.SetLinkedDeleteEnabledCheck(func(c context.Context) bool {
		return tbSvc.IsToolEnabled(c, "linked_delete")
	})
	fmSvc := filemgr.New(st, cloudSvc)
	dashSvc := dashboard.New(st, sysSvc, dlSvc.Stats)

	// Register built-in scheduled jobs replacing MP3 plugins & cron services.
	sysSvc.RegisterJob(system.JobSpec{
		ID: "rss_poll", Name: "直连 RSS 订阅轮询与自动推种", Provider: "YOMUSE", Interval: 15 * time.Minute,
		Run: func(c context.Context) error { _, err := subSvc.RunRSSMatchCycle(c); return err },
	})
	sysSvc.RegisterJob(system.JobSpec{
		ID: "auto_transfer", Name: "下载完成自动整理与 Emby 刷新", Provider: "YOMUSE", Interval: 2 * time.Minute,
		Run: func(c context.Context) error { _, err := trSvc.AutoTransferCompleted(c); return err },
	})
	sysSvc.RegisterJob(system.JobSpec{
		ID: "linked_delete_queue", Name: "延迟回收站联动删除巡检", Provider: "YOMUSE", Interval: 1 * time.Minute,
		Run: func(c context.Context) error { _, err := cloudSvc.ProcessDueLinkedDeletes(c); return err },
	})
	sysSvc.RegisterJob(system.JobSpec{
		ID: "subscribe_guards", Name: "追剧订阅巡检与换源保护", Provider: "YOMUSE", Interval: 30 * time.Minute,
		Run: subSvc.RunGuardCycle,
	})
	sysSvc.RegisterJob(system.JobSpec{
		ID: "site_signin", Name: "标准 NexusPHP 自动签到", Provider: "YOMUSE", Interval: 12 * time.Hour,
		Run: func(c context.Context) error { _, err := siteSvc.AutoSignIn(c); return err },
	})
	sysSvc.RegisterJob(system.JobSpec{
		ID: "remote_identifiers", Name: "远程识别词同步", Provider: "YOMUSE", Interval: 24 * time.Hour,
		Run: sysSvc.SyncRemoteIdentifiers,
	})
	sysSvc.RegisterJob(system.JobSpec{
		ID: "qb_auto_clean", Name: "QB 任务管家安全巡检", Provider: "YOMUSE", Interval: 10 * time.Minute,
		Run: dlSvc.RunScheduledAutoClean,
	})
	sysSvc.StartScheduler(ctx)
	tbSvc.StartScheduler(ctx)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":          true,
			"version":     Version,
			"wasm_loaded": pool != nil,
		})
	})

	authSvc.RegisterRoutes(mux)
	sysSvc.RegisterRoutes(mux)
	dashSvc.RegisterRoutes(mux)
	discSvc.RegisterRoutes(mux)
	idxSvc.RegisterRoutes(mux)
	siteSvc.RegisterRoutes(mux)
	subSvc.RegisterRoutes(mux)
	dlSvc.RegisterRoutes(mux)
	trSvc.RegisterRoutes(mux)
	trSvc.RegisterAutoRoutes(mux)
	fmSvc.RegisterRoutes(mux)
	cloudSvc.RegisterRoutes(mux)
	tbSvc.RegisterRoutes(mux)
	migrate.NewService(st, cloudSvc.BaseURL, cloudSvc.PlayKey, cloudSvc.ReloadPlayKey, func(c context.Context) {
		sysSvc.ReloadIdentifiers(c)
	}).RegisterRoutes(mux)

	if _, err := os.Stat(filepath.Join(webDist, "index.html")); err == nil {
		mux.Handle("/", spaHandler(webDist))
		log.Printf("serving web SPA from %s", webDist)
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           logErrorResponses(authSvc.Middleware(mux)),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       5 * time.Minute,
	}

	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()

	log.Printf("YoMuse %s listening on %s", Version, addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("http server: %v", err)
	}
	stop()
	<-shutdownDone
	subSvc.Shutdown()
	cloudSvc.Shutdown()
	tbSvc.Shutdown()
	sysSvc.WaitJobs()
}
