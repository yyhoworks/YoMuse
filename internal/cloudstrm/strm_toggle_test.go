package cloudstrm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yyhoworks/YoMuse/internal/store"
	"github.com/yyhoworks/YoMuse/pkg/cloud"
)

func TestStrmDisabledGuardsAndLocalLinkedDeleteContinuity(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(tmp, "yomuse.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	mc := &mockClouds{}
	svc := newWithClouds(st, mc, nil, make([]byte, 32), "http://192.168.1.10:8798")
	strmEnabled := false
	linkedDeleteEnabled := true
	svc.SetStrmEnabledCheck(func(context.Context) bool { return strmEnabled })
	svc.SetLinkedDeleteEnabledCheck(func(context.Context) bool { return linkedDeleteEnabled })

	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	// 1. Overview returns enabled=false cleanly; play & mutating STRM endpoints are blocked.
	recOv := httptest.NewRecorder()
	mux.ServeHTTP(recOv, httptest.NewRequest(http.MethodGet, "/api/v1/strm/overview", nil))
	if recOv.Code != http.StatusOK {
		t.Fatalf("overview when disabled expected 200, got %d", recOv.Code)
	}
	var ov struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(recOv.Body.Bytes(), &ov); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if ov.Data["enabled"] != false {
		t.Fatalf("expected overview enabled=false, got %+v", ov.Data["enabled"])
	}

	recGen := httptest.NewRecorder()
	mux.ServeHTTP(recGen, httptest.NewRequest(http.MethodPost, "/api/v1/strm/generate", strings.NewReader(`{}`)))
	if recGen.Code != http.StatusForbidden {
		t.Fatalf("POST /api/v1/strm/generate expected 403 when disabled, got %d", recGen.Code)
	}

	recPlay := httptest.NewRecorder()
	mux.ServeHTTP(recPlay, httptest.NewRequest(http.MethodGet, "/play/demo-id", nil))
	if recPlay.Code != http.StatusNotFound {
		t.Fatalf("GET /play/{id} expected 404 when disabled, got %d", recPlay.Code)
	}

	for _, ep := range []string{"/api/v1/strm/logs/clear", "/api/v1/strm/cancel"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, ep, nil))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("POST %s expected 403 when disabled, got %d", ep, rec.Code)
		}
	}

	// 2. When STRM is off, even >50 expired cloud linked-delete items MUST NOT starve local linked-delete.
	_ = st.SetSetting(ctx, "LINKED_DELETE_DELAY_SECONDS", "0")
	_ = st.SaveStrmRule(ctx, store.StrmRule{ID: "r1", AccountID: "a1", OutputDir: filepath.Join(tmp, "strm"), LinkedDelete: true, Enabled: true})
	_ = st.SaveCloudMedia(ctx, "r1", cloud.Media{ID: "m-cloud", Account: "a1", RemoteID: "r-cloud", Name: "Cloud.mkv"}, filepath.Join(tmp, "strm", "Cloud.strm"), "http://example.test/1")
	for i := 0; i < 55; i++ {
		_ = st.EnqueueLinkedDelete(ctx, store.LinkedDeleteItem{
			ID:           fmt.Sprintf("cloud-due-%02d", i),
			MediaID:      "m-cloud",
			AccountID:    "a1",
			RemoteID:     "r-cloud",
			Name:         "Cloud.mkv",
			Status:       "pending",
			CreatedAt:    time.Now().Unix() - 100,
			ExecuteAfter: time.Now().Unix() - 60 + int64(i),
		})
	}

	localDir := filepath.Join(tmp, "media", "Show (2025)", "Season 1")
	_ = os.MkdirAll(localDir, 0o755)
	localFile := filepath.Join(localDir, "Show - S01E01.mkv")
	_ = os.WriteFile(localFile, []byte("demo"), 0o644)
	_, _ = st.DB().ExecContext(ctx, `INSERT INTO transfer_history(src_path, dest_path, mode, media_type, title, status) VALUES ('/dl/s.mkv', ?, 'link', '电视剧', 'Show', 1)`, localFile)

	queued, err := svc.HandleEmbyDeletePath(ctx, localFile, "Show")
	if err != nil || len(queued) != 1 || queued[0].AccountID != "local" {
		t.Fatalf("expected local linked delete queued while STRM off, got %+v err=%v", queued, err)
	}
	done, err := svc.ProcessDueLinkedDeletes(ctx)
	if err != nil || done != 1 {
		t.Fatalf("expected only 1 local delete executed, done=%d err=%v", done, err)
	}
	if len(mc.trashed) != 0 {
		t.Fatalf("cloud trash MUST stay paused when STRM disabled, got %v", mc.trashed)
	}

	// 3. When linked_delete tool is disabled in Toolbox Manager, Emby webhook ignores delete events.
	linkedDeleteEnabled = false
	recWh := httptest.NewRecorder()
	mux.ServeHTTP(recWh, httptest.NewRequest(http.MethodPost, "/api/v1/webhook/emby", strings.NewReader(`{"Event":"library.deleted","Item":{"Path":"/media/x.mkv","Name":"x"}}`)))
	if recWh.Code != http.StatusOK || !strings.Contains(recWh.Body.String(), `"tool_disabled"`) {
		t.Fatalf("expected webhook ignored with tool_disabled, got %d %s", recWh.Code, recWh.Body.String())
	}
}
