package transfer

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestTransferQueueReviewPreviewAndScrapeRoutes(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(tmp, "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	svc := New(st, nil, nil, nil)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	// Seed 1 success + 2 failed history rows
	svc.recordHistory(ctx, ManualRequest{SrcPath: "/dl/ok.mkv", Title: "OK"}, "/lib/ok.mkv", 100, 1, "")
	svc.recordHistory(ctx, ManualRequest{SrcPath: "/dl/fail1.mkv", Title: "Fail1"}, "", 100, 0, "err1")
	svc.recordHistory(ctx, ManualRequest{SrcPath: "/dl/fail2.mkv", Title: "Fail2"}, "", 100, 0, "err2")

	// DELETE /api/v1/history/transfer/all clears only status=1, preserving status=0
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/history/transfer/all", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("clear history failed: %d %s", rec.Code, rec.Body.String())
	}
	var cnt int
	_ = st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM transfer_history WHERE status = 0`).Scan(&cnt)
	if cnt != 2 {
		t.Fatalf("expected 2 failed rows preserved, got %d", cnt)
	}

	// Manual review applied resolves row 2; discard removes row 3
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/transfer/tasks/history-2/manual-review",
		bytes.NewBufferString(`{"decision":"applied","reason":"verified"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("manual review apply failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/transfer/tasks/history-3/manual-review/discard",
		bytes.NewBufferString(`{"reason":"ignore"}`)))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"discarded":true`)) {
		t.Fatalf("manual review discard failed: %d %s", rec.Code, rec.Body.String())
	}

	// Episode format recommend
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/transfer/episode-format/recommend",
		bytes.NewBufferString(`{"fileitem":{"name":"Demo.Show.S01E05.1080p.mkv"}}`)))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`S01E{ep}`)) {
		t.Fatalf("episode format recommend failed: %d %s", rec.Code, rec.Body.String())
	}

	// Name preview
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/transfer/name/preview?title=Demo.Movie.2025.mkv&mtype=%E7%94%B5%E5%BD%B1", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"full_path"`)) {
		t.Fatalf("name preview failed: %d %s", rec.Code, rec.Body.String())
	}

	// Local media scrape writes NFO next to media file
	mediaPath := filepath.Join(tmp, "Demo.Film.2025.mkv")
	_ = os.WriteFile(mediaPath, []byte("video"), 0o644)
	body, _ := json.Marshal(map[string]any{"path": mediaPath, "type": "file"})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/media/scrape/local?mtype=%E7%94%B5%E5%BD%B1", bytes.NewReader(body)))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"nfo_wrote":true`)) {
		t.Fatalf("scrape failed: %d %s", rec.Code, rec.Body.String())
	}
}

func TestOrganizeRespectsCancelledContext(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(t.Context(), filepath.Join(tmp, "cancel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	src := filepath.Join(tmp, "src", "Demo.Movie.2025.mkv")
	_ = os.MkdirAll(filepath.Dir(src), 0o755)
	_ = os.WriteFile(src, []byte("video"), 0o644)

	svc := New(st, nil, nil, nil)
	doneCalled := false
	svc.SetOnTransferDone(func(context.Context, Result, ManualRequest) {
		doneCalled = true
	})

	cctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err = svc.Organize(cctx, ManualRequest{
		SrcPath:   src,
		DestRoot:  filepath.Join(tmp, "dest"),
		Mode:      "link",
		MediaType: "电影",
		Title:     "Demo Movie",
		Year:      "2025",
	})
	if err == nil {
		t.Fatal("expected cancelled context to return error")
	}
	if doneCalled {
		t.Fatal("onTransferDone must not run when task context is cancelled")
	}
	var okCount int
	_ = st.DB().QueryRowContext(t.Context(), `SELECT COUNT(*) FROM transfer_history WHERE status = 1`).Scan(&okCount)
	if okCount != 0 {
		t.Fatalf("expected no status=1 history row on cancelled organize, got %d", okCount)
	}
}
