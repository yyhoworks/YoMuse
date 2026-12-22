package system

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestSyncRemoteIdentifiersPartitionedReplaceAndFormats(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	// Seed local hand-written words + stale remote section.
	initial := []string{
		"# my local note",
		"本地词A => LocalA",
		"#========以下识别词由 RemoteIdentifiers 插件添加========#",
		"已废弃远端词 => OldStale",
	}
	rawInit, _ := json.Marshal(initial)
	if err := st.SetSetting(ctx, "CustomIdentifiers", string(rawInit)); err != nil {
		t.Fatalf("seed CustomIdentifiers: %v", err)
	}

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv.txt":
			_, _ = w.Write([]byte("新剧A => ShowA\n\n新剧B => ShowB\n"))
		case "/etherpad/p/demo/export/txt":
			_, _ = w.Write([]byte("番剧C => AnimeC\n"))
		case "/sub.txt":
			_, _ = w.Write([]byte("索引词D => IndexD\n"))
		case "/index.json":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"扩展词表": srv.URL + "/sub.txt",
			})
		case "/bad.html":
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>404</body></html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := New(ctx, st, nil, "test", NewLogRing(50))
	_, err = svc.SaveRemoteIdentifiersConfig(ctx, RemoteIdentifiersConfig{
		Enabled:     true,
		Cron:        "30 4 * * *",
		FilterBlank: true,
		UseProxy:    false,
		RetryCount:  1,
		FileURLs: strings.Join([]string{
			srv.URL + "/tv.txt",
			srv.URL + "/etherpad/p/demo",
			srv.URL + "/index.json",
		}, "\n"),
	})
	if err != nil {
		t.Fatalf("save config: %v", err)
	}

	status, err := svc.SyncRemoteIdentifiersDetailed(ctx)
	if err != nil {
		t.Fatalf("sync failed: %v", err)
	}
	if status.LocalCount != 2 || status.RemoteCount != 4 {
		t.Fatalf("expected local=2 remote=4, got local=%d remote=%d", status.LocalCount, status.RemoteCount)
	}

	preview := svc.RemoteIdentifiersPreviewData(ctx)
	if len(preview.LocalWords) != 2 || preview.LocalWords[1] != "本地词A => LocalA" {
		t.Fatalf("local words altered unexpectedly: %#v", preview.LocalWords)
	}
	for _, w := range preview.RemoteWords {
		if strings.Contains(w, "OldStale") {
			t.Fatalf("stale remote word should have been replaced, got %#v", preview.RemoteWords)
		}
	}
	if len(preview.RemoteWords) != 4 {
		t.Fatalf("expected 4 remote words (blank lines filtered), got %#v", preview.RemoteWords)
	}

	// Fail-closed: when ALL sources return HTML / error, existing remote words must NOT be wiped.
	_, err = svc.SaveRemoteIdentifiersConfig(ctx, RemoteIdentifiersConfig{
		Enabled:     true,
		Cron:        "30 4 * * *",
		FilterBlank: true,
		UseProxy:    false,
		RetryCount:  1,
		FileURLs:    srv.URL + "/bad.html",
	})
	if err != nil {
		t.Fatalf("save bad config: %v", err)
	}
	if _, err := svc.SyncRemoteIdentifiersDetailed(ctx); err == nil {
		t.Fatalf("expected error on HTML response")
	}
	afterFail := svc.RemoteIdentifiersPreviewData(ctx)
	if len(afterFail.RemoteWords) != 4 {
		t.Fatalf("expected fail-closed preservation of 4 remote words, got %#v", afterFail.RemoteWords)
	}
}
