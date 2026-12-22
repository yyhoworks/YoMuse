package subscribe

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestSubscribeExactRootLockAndActions(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	svc := New(st, nil, nil)
	defer svc.Shutdown()
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	// Unmatched subpaths under /api/v1/subscribe/ MUST NOT be swallowed by POST /api/v1/subscribe/ (returns 404, never 400).
	req := httptest.NewRequest(http.MethodPost, "/api/v1/subscribe/nonexistent/sub/path", bytes.NewBufferString(`{}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unmatched subpath, got %d %s", rec.Code, rec.Body.String())
	}

	// Create completed subscription and test history / files / activity / reset
	sub, err := svc.Save(ctx, Subscription{
		ID: "sub-act-1", Type: "电视剧", TmdbID: 700, Name: "示例剧集", Year: "2025",
		Season: 1, TotalEpisode: 12, LackEpisode: 0, State: "S",
	})
	if err != nil {
		t.Fatalf("save sub: %v", err)
	}
	svc.recordSubmittedTorrent(ctx, sub.ID, "Demo.Show.S01E01.1080p", "https://example.test/1.torrent")

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/subscribe/history/tv?page=1&count=10", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("sub-act-1")) {
		t.Fatalf("history list failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/subscribe/files/sub-act-1", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("Demo.Show.S01E01.1080p")) {
		t.Fatalf("files failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/subscribe/sub-act-1/activity", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"kind":"download"`)) {
		t.Fatalf("activity failed: %d %s", rec.Code, rec.Body.String())
	}

	// Reset transitions state S -> R and restores lack_episode
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/subscribe/reset/sub-act-1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("reset failed: %d %s", rec.Code, rec.Body.String())
	}
	fresh, _ := svc.GetByID(ctx, "sub-act-1")
	if fresh.State != "R" || fresh.LackEpisode != 12 {
		t.Fatalf("expected reset state=R lack=12, got state=%s lack=%d", fresh.State, fresh.LackEpisode)
	}

	// Search all returns SubscriptionSearchSubmission shape
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/subscribe/search?type=tv", nil))
	var sr struct {
		Data struct {
			TargetCount int `json:"target_count"`
		} `json:"data"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &sr) != nil || sr.Data.TargetCount != 1 {
		t.Fatalf("search all failed: %d %s", rec.Code, rec.Body.String())
	}
}
