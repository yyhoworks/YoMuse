package system

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestSSELiveMessageStreamAndRealCompatEndpoints(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(tmp, "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	// Seed real records in SQLite & backups directory.
	_, _ = st.DB().ExecContext(ctx, `INSERT INTO subscriptions(id, media_type, tmdb_id, title, year, season, total_episode, lack_episode, state) VALUES ('sub-1','电视剧',100,'DemoShow','2025',1,10,5,'R')`)
	_, _ = st.DB().ExecContext(ctx, `INSERT INTO sub_torrents(sub_id, title, enclosure, state, created_at) VALUES ('sub-1','DemoShow.S01E01.2160p','https://example.test/1.torrent','active',1735000000)`)
	_, _ = st.DB().ExecContext(ctx, `INSERT INTO transfer_history(src_path, dest_path, mode, media_type, title, year, tmdb_id, season, episode, status, errmsg) VALUES ('/dl/bad.mkv','','link','电影','BadFile','2025',0,0,0,0,'无法识别')`)
	backupDir := filepath.Join(tmp, "backups")
	_ = os.MkdirAll(backupDir, 0o755)
	_ = os.WriteFile(filepath.Join(backupDir, "yomuse-2026.db.bak"), []byte("sqlite-backup"), 0o644)

	svc := New(ctx, st, nil, "v0.6.1", NewLogRing(100))
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	// 1. Live SSE stream delivers published system messages (not just ping).
	ts := httptest.NewServer(mux)
	defer ts.Close()

	sseCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, ts.URL+"/api/v1/system/message", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("connect SSE: %v", err)
	}
	defer resp.Body.Close()

	reader := bufio.NewReader(resp.Body)
	firstLine, _ := reader.ReadString('\n')
	if !strings.Contains(firstLine, ": connected") {
		t.Fatalf("expected SSE connected header, got %q", firstLine)
	}
	svc.PublishSystemMessage("transfer.completed", "媒体整理完成", "DemoShow S01E01")
	var gotData string
	for i := 0; i < 6; i++ {
		line, rerr := reader.ReadString('\n')
		if rerr != nil {
			break
		}
		if strings.HasPrefix(line, "data: ") {
			gotData = strings.TrimSpace(strings.TrimPrefix(line, "data: "))
			break
		}
	}
	if !strings.Contains(gotData, "媒体整理完成") || !strings.Contains(gotData, "DemoShow S01E01") {
		t.Fatalf("expected live SSE JSON message, got %q", gotData)
	}

	// 2. Real download history, manual reviews, database backups, and usage statistics.
	checkJSON := func(path string, target any) {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status=%d body=%s", path, rec.Code, rec.Body.String())
		}
		var env struct {
			Success bool            `json:"success"`
			Data    json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || !env.Success {
			t.Fatalf("decode envelope %s: err=%v body=%s", path, err, rec.Body.String())
		}
		if err := json.Unmarshal(env.Data, target); err != nil {
			t.Fatalf("decode data %s: %v", path, err)
		}
	}

	var dlHist []map[string]any
	checkJSON("/api/v1/history/download", &dlHist)
	if len(dlHist) != 1 || dlHist[0]["title"] != "DemoShow.S01E01.2160p" {
		t.Fatalf("unexpected download history: %+v", dlHist)
	}

	var reviewsPage struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}
	checkJSON("/api/v1/transfer/tasks/manual-reviews?state=manual_review&page=1&page_size=20", &reviewsPage)
	step, _ := reviewsPage.Items[0]["step"].(map[string]any)
	src, _ := reviewsPage.Items[0]["source"].(map[string]any)
	if reviewsPage.Total != 1 || len(reviewsPage.Items) != 1 ||
		reviewsPage.Items[0]["task_id"] != "history-1" ||
		reviewsPage.Items[0]["state"] != "manual_review" ||
		src["storage"] != "local" || src["path"] != "/dl/bad.mkv" ||
		step["kind"] != "legacy_execution_review" || step["error"] != "无法识别" {
		t.Fatalf("unexpected manual reviews page: %+v", reviewsPage)
	}

	var backups []map[string]any
	checkJSON("/api/v1/system/database/backups", &backups)
	if len(backups) != 1 || backups[0]["name"] != "yomuse-2026.db.bak" {
		t.Fatalf("unexpected database backups: %+v", backups)
	}

	var stats map[string]any
	checkJSON("/api/v1/system/usage/statistic", &stats)
	if stats["subscriptions"] != float64(1) || stats["transfers_failed"] != float64(1) {
		t.Fatalf("unexpected usage stats: %+v", stats)
	}
}
