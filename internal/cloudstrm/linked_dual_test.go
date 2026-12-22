package cloudstrm

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/downloader"
	"github.com/yyhoworks/YoMuse/internal/store"
)

type fakeTorrentCleaner struct {
	hrProtected bool
	hrReason    string
	handledSrcs []string
	action      downloader.LinkedTorrentActionResult
}

func (f *fakeTorrentCleaner) ListConfiguredDownloaders(context.Context) []downloader.DownloaderEndpoint {
	return []downloader.DownloaderEndpoint{
		{Name: "MainQB", Type: "qbittorrent", Default: true},
		{Name: "MainTR", Type: "transmission"},
	}
}

func (f *fakeTorrentCleaner) InspectLinkedFileHRProtection(context.Context, string) (bool, string) {
	return f.hrProtected, f.hrReason
}

func (f *fakeTorrentCleaner) HandleLinkedFileDeleted(_ context.Context, srcPath string, _ bool) downloader.LinkedTorrentActionResult {
	f.handledSrcs = append(f.handledSrcs, srcPath)
	return f.action
}

func TestDualTrackLinkedDeleteMappingExcludeHRAndSourceCleanup(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(tmp, "dual.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	svc := newWithClouds(st, &mockClouds{}, nil, make([]byte, 32), "http://192.168.1.10:8798")

	libRoot := filepath.Join(tmp, "vol1", "movies")
	dlRoot := filepath.Join(tmp, "downloads")
	_ = os.MkdirAll(filepath.Join(libRoot, "Demo (2025)"), 0o755)
	_ = os.MkdirAll(filepath.Join(dlRoot, "Demo"), 0o755)

	destPath := filepath.Join(libRoot, "Demo (2025)", "Demo.mkv")
	srcPath := filepath.Join(dlRoot, "Demo", "Demo.mkv")
	_ = os.WriteFile(destPath, []byte("dest"), 0o644)
	_ = os.WriteFile(srcPath, []byte("src"), 0o644)

	_, err = st.DB().ExecContext(ctx, `
		INSERT INTO transfer_history(src_path, dest_path, mode, media_type, title, status)
		VALUES (?, ?, 'link', '电影', 'Demo', 1)
	`, srcPath, destPath)
	if err != nil {
		t.Fatalf("seed transfer_history: %v", err)
	}

	// Configure path mapping (/emby/movies -> libRoot) + exclude path (/emby/keep) + del_source + respect_hr.
	_, err = svc.SaveLinkedDeleteConfig(ctx, LinkedDeleteConfig{
		Local: LocalLinkedDeleteConfig{
			Enabled:        true,
			DelSource:      true,
			LinkDownloader: true,
			RespectHR:      true,
			AntiReorg:      true,
			Notify:         false,
			DelaySeconds:   0,
			PathMappings:   []LinkedPathMapping{{EmbyPath: "/emby/movies", LocalPath: filepath.ToSlash(libRoot)}},
			ExcludePaths:   []string{"/emby/keep"},
		},
		Cloud: CloudLinkedDeleteConfig{Enabled: true, DelaySeconds: 600, Notify: false},
	}, "")
	if err != nil {
		t.Fatalf("SaveLinkedDeleteConfig: %v", err)
	}

	// 1. Excluded path must be ignored.
	excl, err := svc.HandleEmbyDeletePath(ctx, "/emby/keep/Demo.mkv", "Demo")
	if err != nil || len(excl) != 0 {
		t.Fatalf("expected excluded path ignored, got len=%d err=%v", len(excl), err)
	}

	// 2. Anti-reorg guard at delay=0: if destPath STILL exists on disk when DelSource=true,
	// BOTH destPath and srcPath and transfer_history MUST stay untouched!
	cleaner := &fakeTorrentCleaner{hrProtected: false}
	svc.SetTorrentCleaner(cleaner)
	queuedReorg, err := svc.HandleEmbyDeletePath(ctx, "/emby/movies/Demo (2025)/Demo.mkv", "Demo")
	if err != nil || len(queuedReorg) != 1 {
		t.Fatalf("expected 1 mapped local item queued, got len=%d err=%v", len(queuedReorg), err)
	}
	if _, err := svc.ProcessDueLinkedDeletes(ctx); err != nil {
		t.Fatalf("ProcessDueLinkedDeletes anti-reorg: %v", err)
	}
	if _, err := os.Stat(destPath); err != nil {
		t.Fatalf("expected anti-reorg to preserve destPath when still present on disk, err=%v", err)
	}
	if _, err := os.Stat(srcPath); err != nil {
		t.Fatalf("expected anti-reorg to preserve srcPath, err=%v", err)
	}

	// Simulate real Emby deletion (Emby deletes destPath before emitting library.deleted).
	_ = os.Remove(destPath)

	// 3. H&R protected torrent: source file preserved, downloader cleaner NOT invoked.
	cleaner.hrProtected = true
	cleaner.hrReason = "H&R 剩余 30h"
	queued, err := svc.HandleEmbyDeletePath(ctx, "/emby/movies/Demo (2025)/Demo.mkv", "Demo")
	if err != nil || len(queued) != 1 {
		t.Fatalf("expected 1 mapped local item queued, got len=%d err=%v", len(queued), err)
	}
	if _, err := svc.ProcessDueLinkedDeletes(ctx); err != nil {
		t.Fatalf("ProcessDueLinkedDeletes HR: %v", err)
	}
	if _, err := os.Stat(srcPath); err != nil {
		t.Fatalf("expected H&R-protected source file preserved, stat err=%v", err)
	}
	if len(cleaner.handledSrcs) != 0 {
		t.Fatalf("expected downloader delete NOT invoked when H&R protected")
	}

	// 4. Non-H&R torrent (after Emby deleted destPath): source deleted, downloader cleaner invoked!
	_, _ = st.DB().ExecContext(ctx, `UPDATE transfer_history SET status = 1 WHERE dest_path = ?`, destPath)
	cleaner.hrProtected = false
	cleaner.action = downloader.LinkedTorrentActionResult{Downloader: "MainTR", DownloaderType: "transmission", DeletedHashes: []string{"tr1"}}
	if _, err := svc.HandleEmbyDeletePath(ctx, "/emby/movies/Demo (2025)/Demo.mkv", "Demo"); err != nil {
		t.Fatalf("HandleEmbyDeletePath 2: %v", err)
	}
	if _, err := svc.ProcessDueLinkedDeletes(ctx); err != nil {
		t.Fatalf("ProcessDueLinkedDeletes 2: %v", err)
	}
	if _, err := os.Stat(srcPath); !os.IsNotExist(err) {
		t.Fatalf("expected non-HR source file deleted, stat err=%v", err)
	}
	if len(cleaner.handledSrcs) != 1 {
		t.Fatalf("expected downloader cleaner invoked once, got %v", cleaner.handledSrcs)
	}
}
