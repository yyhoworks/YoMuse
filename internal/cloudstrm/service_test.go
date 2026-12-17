package cloudstrm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yyhoworks/YoMuse/pkg/cloud"
	"github.com/yyhoworks/YoMuse/pkg/playback"
	"github.com/yyhoworks/YoMuse/internal/store"
)

type mockClouds struct {
	tree    map[string][]cloud.Entry
	trashed []string
}

func (m *mockClouds) List(_ context.Context, _ string, parent string) ([]cloud.Entry, error) {
	return m.tree[parent], nil
}

func (m *mockClouds) Resolve(_ context.Context, med cloud.Media) (cloud.PlaybackTarget, error) {
	return cloud.PlaybackTarget{URL: "https://cdn.example.test/" + med.RemoteID, Mode: "302"}, nil
}

func (m *mockClouds) Trash(_ context.Context, med cloud.Media) error {
	m.trashed = append(m.trashed, med.RemoteID)
	return nil
}

func TestCloudStrmEndToEndGeneratePlayRepairAndLinkedDelete(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(tmp, "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	acc := cloud.Account{
		ID:       "acc-115",
		Provider: "115",
		Name:     "Demo115",
		Root:     "0",
		Secrets:  map[string]string{"cookie": "UID=1; CID=2; SEID=3"},
	}
	if err := st.SaveAccount(acc); err != nil {
		t.Fatalf("save account: %v", err)
	}
	outDir := filepath.Join(tmp, "strm")
	rule := store.StrmRule{
		ID:            "rule-1",
		AccountID:     acc.ID,
		Name:          "4K Movies",
		RemoteDir:     "0",
		RemotePath:    "/Movies",
		OutputDir:     outDir,
		SyncSubtitles: false,
		LinkedDelete:  true,
		Enabled:       true,
	}
	if err := st.SaveStrmRule(ctx, rule); err != nil {
		t.Fatalf("save rule: %v", err)
	}

	mc := &mockClouds{
		tree: map[string][]cloud.Entry{
			"0": {
				{ID: "10", Name: "SubDir", Dir: true},
				{ID: "20", Name: "Inception.2010.mkv", Size: 4096},
			},
			"10": {
				{ID: "11", Name: "Show.S01E01.mp4", Size: 2048},
			},
		},
	}
	playKey := make([]byte, 32)
	for i := range playKey {
		playKey[i] = byte(i + 7)
	}
	svc := newWithClouds(st, mc, nil, playKey, "http://192.168.1.10:8798")

	// 1. Directory-scoped STRM generation for SubDir only.
	job, res, err := svc.StartGenerate(ctx, GenerateRequest{
		RuleID:      rule.ID,
		Mode:        "dir",
		SubFolderID: "10",
		SubRelPath:  "SubDir",
		SyncWait:    true,
	})
	if err != nil || job.Status != "completed" || res.Created != 1 {
		t.Fatalf("dir generate failed: err=%v job=%+v res=%+v", err, job, res)
	}

	// 2. Full STRM generation creates the remaining root movie and skips unchanged SubDir file.
	job, res, err = svc.StartGenerate(ctx, GenerateRequest{
		RuleID:   rule.ID,
		Mode:     "full",
		SyncWait: true,
	})
	if err != nil || res.Created != 1 || res.Skipped != 1 {
		t.Fatalf("full generate unexpected: err=%v res=%+v", err, res)
	}

	// 3. Play signed STRM URL via HTTP mux and verify 302 redirect.
	strmContent, err := os.ReadFile(filepath.Join(outDir, "Inception.2010.strm"))
	if err != nil {
		t.Fatalf("read strm: %v", err)
	}
	u := strings.TrimSpace(string(strmContent))
	playPath := strings.TrimPrefix(u, "http://192.168.1.10:8798")
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, playPath, nil))
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "https://cdn.example.test/20" {
		t.Fatalf("expected 302 to cdn, got %d %q", rec.Code, rec.Header().Get("Location"))
	}

	// 4. Linked-delete moves cloud file to recycle bin and removes local STRM.
	mid := playback.MediaID(acc.ID, acc.Provider, acc.Drive, "20")
	item := store.LinkedDeleteItem{
		ID:        "ld-1",
		MediaID:   mid,
		AccountID: acc.ID,
		RemoteID:  "20",
		Name:      "Inception.2010.mkv",
		DestPath:  filepath.Join(outDir, "Inception.2010.strm"),
		Status:    "pending",
	}
	if err := st.EnqueueLinkedDelete(ctx, item); err != nil {
		t.Fatalf("enqueue linked delete failed: %v", err)
	}
	if err := svc.ExecuteLinkedDelete(ctx, item); err != nil {
		t.Fatalf("linked delete failed: %v", err)
	}
	if len(mc.trashed) != 1 || mc.trashed[0] != "20" {
		t.Fatalf("expected cloud trash of 20, got %v", mc.trashed)
	}
	if _, err := os.Stat(item.DestPath); !os.IsNotExist(err) {
		t.Fatalf("expected local strm removed after linked delete")
	}

	// 5. Overview includes per-rule counts and GET /api/v1/strm/logs exposes generation logs.
	ovRec := httptest.NewRecorder()
	mux.ServeHTTP(ovRec, httptest.NewRequest(http.MethodGet, "/api/v1/strm/overview", nil))
	if ovRec.Code != http.StatusOK || !strings.Contains(ovRec.Body.String(), `"rule_counts"`) {
		t.Fatalf("expected overview rule_counts, got %d %s", ovRec.Code, ovRec.Body.String())
	}

	logsRec := httptest.NewRecorder()
	mux.ServeHTTP(logsRec, httptest.NewRequest(http.MethodGet, "/api/v1/strm/logs", nil))
	if logsRec.Code != http.StatusOK || !strings.Contains(logsRec.Body.String(), "新增 STRM") || !strings.Contains(logsRec.Body.String(), "任务完成") || !strings.Contains(logsRec.Body.String(), `"redirected"`) {
		t.Fatalf("expected generation & playback logs in /api/v1/strm/logs, got %d %s", logsRec.Code, logsRec.Body.String())
	}
	clearRec := httptest.NewRecorder()
	mux.ServeHTTP(clearRec, httptest.NewRequest(http.MethodPost, "/api/v1/strm/logs/clear", nil))
	if clearRec.Code != http.StatusOK || len(svc.Logs("", "", 50)) != 0 {
		t.Fatalf("expected logs cleared, got %d remaining=%d", clearRec.Code, len(svc.Logs("", "", 50)))
	}

	delRec := httptest.NewRecorder()
	mux.ServeHTTP(delRec, httptest.NewRequest(http.MethodDelete, "/api/v1/strm/rules/rule-1", nil))
	if delRec.Code != http.StatusOK {
		t.Fatalf("expected 200 deleting rule-1, got %d %s", delRec.Code, delRec.Body.String())
	}
	remainingRules, err := st.ListStrmRules(ctx)
	if err != nil || len(remainingRules) != 0 {
		t.Fatalf("expected 0 remaining rules, got %d err=%v", len(remainingRules), err)
	}
}
