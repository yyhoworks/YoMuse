package transfer

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yyhoworks/YoMuse/internal/downloader"
	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestAutoTransferCompletedTorrentsAndEmbyRefresh(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(tmp, "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	dlMovies := filepath.Join(tmp, "downloads", "movies")
	dlTV := filepath.Join(tmp, "downloads", "tv")
	libMovies := filepath.Join(tmp, "library", "movies")
	libTV := filepath.Join(tmp, "library", "tv")
	_ = os.MkdirAll(dlMovies, 0o755)
	_ = os.MkdirAll(filepath.Join(dlTV, "Demo.Show.S01"), 0o755)
	_ = os.MkdirAll(filepath.Join(dlTV, "Demo.Show.S01", "sample"), 0o755)

	movieFile := filepath.Join(dlMovies, "Arrival.2016.2160p.mkv")
	ep1 := filepath.Join(dlTV, "Demo.Show.S01", "Demo.Show.S01E01.mkv")
	ep1Sub := filepath.Join(dlTV, "Demo.Show.S01", "Demo.Show.S01E01.zh.ass")
	sampleFile := filepath.Join(dlTV, "Demo.Show.S01", "sample", "sample.mkv")
	downloadingFile := filepath.Join(dlMovies, "Incomplete.2026.mkv")
	for _, f := range []string{movieFile, ep1, ep1Sub, sampleFile, downloadingFile} {
		_ = os.WriteFile(f, []byte("media"), 0o644)
	}

	// Configure Directories and secondary category rule via category.yaml.
	dirsJSON, _ := json.Marshal([]map[string]any{
		{
			"name":          "电影整理",
			"media_type":    "电影",
			"download_path": dlMovies,
			"library_path":  libMovies,
			"transfer_type": "link",
			"monitor_type":  "downloader",
			"scraping":      true,
		},
		{
			"name":           "剧集整理",
			"media_type":     "电视剧",
			"media_category": "国剧",
			"download_path":  dlTV,
			"library_path":   libTV,
			"transfer_type":  "copy",
			"monitor_type":   "downloader",
			"scraping":       false,
		},
	})
	_ = st.SetSetting(ctx, "Directories", string(dirsJSON))
	_ = st.SetSetting(ctx, "category.yaml", "movie:\n  科幻电影:\n    keywords: arrival\n")

	// Mock Emby server recording targeted refresh paths and fallback calls.
	var updatedPaths []string
	var fullRefreshes int
	failTargeted := false
	embySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/emby/Library/Media/Updated":
			if failTargeted {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			body, _ := io.ReadAll(r.Body)
			var payload struct {
				Updates []struct {
					Path string `json:"Path"`
				} `json:"Updates"`
			}
			_ = json.Unmarshal(body, &payload)
			for _, u := range payload.Updates {
				updatedPaths = append(updatedPaths, u.Path)
			}
			w.WriteHeader(http.StatusNoContent)
		case "/emby/Library/Refresh":
			fullRefreshes++
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer embySrv.Close()
	_ = st.SetSetting(ctx, "EMBY_HOST", embySrv.URL)
	_ = st.SetSetting(ctx, "EMBY_API_KEY", "emby-secret")

	// Mock qBittorrent HTTP server returning 2 finished torrents + 1 incomplete torrent.
	qbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			_ = json.NewEncoder(w).Encode([]downloader.Torrent{
				{
					Hash:        "h-done-movie",
					Name:        "Arrival.2016.2160p.mkv",
					State:       "stalledUP",
					Progress:    1.0,
					SavePath:    dlMovies,
					ContentPath: movieFile,
				},
				{
					Hash:        "h-done-tv",
					Name:        "Demo.Show.S01",
					State:       "uploading",
					Progress:    1.0,
					SavePath:    dlTV,
					ContentPath: filepath.Join(dlTV, "Demo.Show.S01"),
				},
				{
					Hash:        "h-active",
					Name:        "Incomplete.2026.mkv",
					State:       "downloading",
					Progress:    0.45,
					SavePath:    dlMovies,
					ContentPath: downloadingFile,
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer qbSrv.Close()
	_ = st.SetSetting(ctx, "QB_HOST", qbSrv.URL)
	_ = st.SetSetting(ctx, "QB_USER", "demo_user")
	_ = st.SetSetting(ctx, "QB_PASSWORD", "pass")

	dlSvc := downloader.New(st)
	svc := New(st, nil, nil, nil)
	svc.SetTorrentLister(dlSvc)

	rep, err := svc.AutoTransferCompleted(ctx)
	if err != nil {
		t.Fatalf("AutoTransferCompleted: %v", err)
	}
	if rep.ScannedTorrents != 2 || rep.ScannedFiles != 2 || rep.Transferred != 2 || rep.Failed != 0 {
		t.Fatalf("unexpected report: %+v", rep)
	}
	if len(updatedPaths) != 2 {
		t.Fatalf("expected 2 targeted Emby refresh calls, got %v", updatedPaths)
	}
	// Movie went into secondary category folder "科幻电影" + wrote NFO.
	if !strings.Contains(rep.Destinations[0], filepath.Join("科幻电影", "Arrival.2016.2160p")) {
		t.Fatalf("expected movie in 科幻电影 category, got %s", rep.Destinations[0])
	}
	if _, err := os.Stat(strings.TrimSuffix(rep.Destinations[0], ".mkv") + ".nfo"); err != nil {
		t.Fatalf("expected movie NFO written: %v", err)
	}
	// TV episode went into "国剧" category and pulled its .zh.ass subtitle.
	if !strings.Contains(rep.Destinations[1], "国剧") {
		t.Fatalf("expected TV show in 国剧 category, got %s", rep.Destinations[1])
	}
	if _, err := os.Stat(strings.TrimSuffix(rep.Destinations[1], ".mkv") + ".zh.ass"); err != nil {
		t.Fatalf("expected subtitle copied: %v", err)
	}

	// Second cycle MUST skip both already-transferred files without re-transferring or hitting Emby again.
	rep2, err := svc.AutoTransferCompleted(ctx)
	if err != nil {
		t.Fatalf("second AutoTransferCompleted: %v", err)
	}
	if rep2.Transferred != 0 || rep2.Skipped != 2 || len(updatedPaths) != 2 {
		t.Fatalf("expected idempotent skip on rerun, got rep2=%+v updatedPaths=%d", rep2, len(updatedPaths))
	}

	// Fallback check: when /Library/Media/Updated fails, RefreshEmbyPath hits /Library/Refresh.
	failTargeted = true
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	svc.RefreshEmbyPath(cctx, rep.Destinations[0])
	if fullRefreshes != 1 {
		t.Fatalf("expected fallback /Library/Refresh count=1, got %d", fullRefreshes)
	}
}

func TestAutoTransferSkipsIncompleteStatesAndEmbyDeletedSources(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(tmp, "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	dlMovies := filepath.Join(tmp, "downloads")
	libMovies := filepath.Join(tmp, "library")
	_ = os.MkdirAll(dlMovies, 0o755)
	_ = os.MkdirAll(libMovies, 0o755)

	nearlyDone := filepath.Join(dlMovies, "Almost.2026.mkv")
	movingFile := filepath.Join(dlMovies, "Moving.2026.mkv")
	embyDeleted := filepath.Join(dlMovies, "DeletedByEmby.2026.mkv")
	for _, f := range []string{nearlyDone, movingFile, embyDeleted} {
		_ = os.WriteFile(f, []byte("media"), 0o644)
	}

	dirsJSON, _ := json.Marshal([]map[string]any{
		{
			"name":          "电影整理",
			"media_type":    "电影",
			"download_path": dlMovies,
			"library_path":  libMovies,
			"transfer_type": "link",
			"monitor_type":  "downloader",
		},
	})
	_ = st.SetSetting(ctx, "Directories", string(dirsJSON))
	// Seed Emby linked-delete tombstone in transfer_history.
	_, _ = st.DB().ExecContext(ctx, `
		INSERT INTO transfer_history(src_path, dest_path, mode, media_type, title, status, errmsg)
		VALUES (?, '/library/DeletedByEmby.2026.mkv', 'deleted', '电影', 'DeletedByEmby', 0, 'Emby 联动删除')
	`, embyDeleted)

	qbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			_ = json.NewEncoder(w).Encode([]downloader.Torrent{
				{Hash: "h1", Name: "Almost.2026.mkv", State: "downloading", Progress: 0.999, SavePath: dlMovies, ContentPath: nearlyDone},
				{Hash: "h2", Name: "Moving.2026.mkv", State: "moving", Progress: 1.0, SavePath: dlMovies, ContentPath: movingFile},
				{Hash: "h3", Name: "DeletedByEmby.2026.mkv", State: "stalledUP", Progress: 1.0, SavePath: dlMovies, ContentPath: embyDeleted},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer qbSrv.Close()
	_ = st.SetSetting(ctx, "QB_HOST", qbSrv.URL)

	svc := New(st, nil, nil, nil)
	svc.SetTorrentLister(downloader.New(st))
	rep, err := svc.AutoTransferCompleted(ctx)
	if err != nil {
		t.Fatalf("AutoTransferCompleted: %v", err)
	}
	if rep.ScannedTorrents != 1 || rep.Transferred != 0 || rep.Skipped != 1 {
		t.Fatalf("expected only completed tombstone torrent scanned & skipped, got %+v", rep)
	}
}

func TestSampleFileBoundaryAndTransferExcludeWordsAndScrapingSwitchs(t *testing.T) {
	// M5: Release group names starting with SAMPLE (e.g. -SAMPLEX) must NOT be skipped as sample files.
	if isSampleMediaFile("Demo.Movie.2026.1080p.WEB-DL-SAMPLEX.mkv", "/downloads/Demo.Movie.2026.1080p.WEB-DL-SAMPLEX.mkv") {
		t.Fatal("M5: falsely classified -SAMPLEX release group as sample")
	}
	if isSampleMediaFile("MySampleMovie.2026.mkv", "/downloads/MySampleMovie.2026.mkv") {
		t.Fatal("M5: falsely classified MySampleMovie as sample")
	}
	for _, shouldSkip := range []struct{ name, path string }{
		{"Demo.2026.sample.mkv", "/downloads/Demo.2026.sample.mkv"},
		{"Demo.2026-sample.mkv", "/downloads/Demo.2026-sample.mkv"},
		{"clip.mkv", "/downloads/Demo/Sample/clip.mkv"},
		{"._Demo.2026.mkv", "/downloads/._Demo.2026.mkv"},
	} {
		if !isSampleMediaFile(shouldSkip.name, shouldSkip.path) {
			t.Fatalf("expected %s (%s) to be classified as sample", shouldSkip.name, shouldSkip.path)
		}
	}

	// H4: TransferExcludeWords skips matching files in AutoTransferCompleted; ScrapingSwitchs honors movie_nfo=skip.
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(tmp, "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	dlDir := filepath.Join(tmp, "dl")
	libDir := filepath.Join(tmp, "lib")
	_ = os.MkdirAll(dlDir, 0o755)
	_ = os.MkdirAll(libDir, 0o755)

	excludedFile := filepath.Join(dlDir, "Promo.Trailer.2026.mkv")
	keptFile := filepath.Join(dlDir, "RealMovie.2026.1080p-SAMPLEX.mkv")
	_ = os.WriteFile(excludedFile, []byte("promo"), 0o644)
	_ = os.WriteFile(keptFile, []byte("real"), 0o644)

	dirsJSON, _ := json.Marshal([]map[string]any{{
		"name": "目录监控", "media_type": "电影", "download_path": dlDir, "library_path": libDir,
		"transfer_type": "copy", "monitor_type": "directory", "scraping": true,
	}})
	_ = st.SetSetting(ctx, "Directories", string(dirsJSON))
	_ = st.SetSetting(ctx, "TransferExcludeWords", `["Trailer","预告"]`)
	_ = st.SetSetting(ctx, "ScrapingSwitchs", `{"movie_nfo":"skip"}`)

	svc := New(st, nil, nil, nil)
	rep, err := svc.AutoTransferCompleted(ctx)
	if err != nil {
		t.Fatalf("AutoTransferCompleted: %v", err)
	}
	if rep.Transferred != 1 || rep.Skipped != 1 {
		t.Fatalf("H4/M5: expected 1 transferred (-SAMPLEX kept) and 1 skipped (Trailer excluded), got %+v", rep)
	}
	nfoPath := strings.TrimSuffix(rep.Destinations[0], filepath.Ext(rep.Destinations[0])) + ".nfo"
	if _, err := os.Stat(nfoPath); !os.IsNotExist(err) {
		t.Fatalf("H4: expected ScrapingSwitchs movie_nfo=skip to suppress NFO, found %s", nfoPath)
	}
}
