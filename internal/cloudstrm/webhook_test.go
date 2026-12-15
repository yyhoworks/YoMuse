package cloudstrm

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yyhoworks/YoMuse/pkg/cloud"
	"github.com/yyhoworks/YoMuse/internal/auth"
	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestEmbyWebhookDelayedLinkedDeleteUndoAndRecycleBin(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(tmp, "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	_ = st.SetSetting(ctx, "WEBHOOK_SECRET", "emby-hook-secret")
	_ = st.SetSetting(ctx, "LINKED_DELETE_DELAY_SECONDS", "60")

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
	ruleOn := store.StrmRule{
		ID:           "rule-linked-on",
		AccountID:    acc.ID,
		Name:         "LinkedMovies",
		RemoteDir:    "dir-on",
		RemotePath:   "/Movies",
		OutputDir:    outDir,
		LinkedDelete: true,
		Enabled:      true,
	}
	ruleOff := store.StrmRule{
		ID:           "rule-linked-off",
		AccountID:    acc.ID,
		Name:         "ReadOnlyMovies",
		RemoteDir:    "dir-off",
		RemotePath:   "/Archive",
		OutputDir:    filepath.Join(tmp, "strm-ro"),
		LinkedDelete: false,
		Enabled:      true,
	}
	_ = st.SaveStrmRule(ctx, ruleOn)
	_ = st.SaveStrmRule(ctx, ruleOff)

	mc := &mockClouds{
		tree: map[string][]cloud.Entry{
			"dir-on": {
				{ID: "m1", Name: "Movie.One.2025.mkv", Size: 4096},
			},
			"dir-off": {
				{ID: "m2", Name: "Movie.Two.2025.mkv", Size: 4096},
			},
		},
	}
	playKey := make([]byte, 32)
	svc := newWithClouds(st, mc, nil, playKey, "http://192.168.1.10:8798")

	if _, _, err := svc.StartGenerate(ctx, GenerateRequest{RuleID: ruleOn.ID, Mode: "full", SyncWait: true}); err != nil {
		t.Fatalf("generate on: %v", err)
	}
	if _, _, err := svc.StartGenerate(ctx, GenerateRequest{RuleID: ruleOff.ID, Mode: "full", SyncWait: true}); err != nil {
		t.Fatalf("generate off: %v", err)
	}

	strmPath1 := filepath.Join(outDir, "Movie.One.2025.strm")
	nfoPath1 := filepath.Join(outDir, "Movie.One.2025.nfo")
	subPath1 := filepath.Join(outDir, "Movie.One.2025.zh.ass")
	_ = os.WriteFile(nfoPath1, []byte("<movie/>"), 0o644)
	_ = os.WriteFile(subPath1, []byte("sub"), 0o644)

	authSvc, err := auth.New(ctx, st)
	if err != nil {
		t.Fatalf("auth.New: %v", err)
	}
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)
	protected := authSvc.Middleware(mux)

	// 1. Unauthenticated webhook call MUST be rejected cleanly.
	unauthReq := httptest.NewRequest(http.MethodPost, "/api/v1/webhook/emby", bytes.NewBufferString(`{"Event":"library.deleted","Item":{"Path":"`+filepath.ToSlash(strmPath1)+`"}}`))
	unauthRec := httptest.NewRecorder()
	protected.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without webhook secret, got %d", unauthRec.Code)
	}

	// 2. Valid webhook on LinkedDelete=false rule ignores / queues nothing.
	roStrm := filepath.Join(ruleOff.OutputDir, "Movie.Two.2025.strm")
	reqOff := httptest.NewRequest(http.MethodPost, "/api/v1/webhook/emby?secret=emby-hook-secret", bytes.NewBufferString(`{"Event":"library.deleted","Item":{"Path":"`+filepath.ToSlash(roStrm)+`"}}`))
	recOff := httptest.NewRecorder()
	protected.ServeHTTP(recOff, reqOff)
	if recOff.Code != http.StatusOK {
		t.Fatalf("expected 200 on linked-off webhook, got %d: %s", recOff.Code, recOff.Body.String())
	}
	var offResp struct {
		Data struct {
			Queued int `json:"queued"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recOff.Body.Bytes(), &offResp)
	if offResp.Data.Queued != 0 {
		t.Fatalf("expected 0 queued for LinkedDelete=false rule, got %s", recOff.Body.String())
	}

	// 3. Valid webhook on LinkedDelete=true queues delayed delete (cannot execute immediately due to delay).
	reqOn := httptest.NewRequest(http.MethodPost, "/api/v1/strm/webhook/emby", bytes.NewBufferString(`{"Event":"item.deleted","Item":{"Name":"Movie.One.2025","Path":"/emby-prefix/strm/Movie.One.2025.strm"}}`))
	reqOn.Header.Set("X-Webhook-Secret", "emby-hook-secret")
	recOn := httptest.NewRecorder()
	protected.ServeHTTP(recOn, reqOn)
	if recOn.Code != http.StatusOK {
		t.Fatalf("expected 200 on linked-on webhook, got %d: %s", recOn.Code, recOn.Body.String())
	}
	var hookResp struct {
		Data struct {
			Queued int                      `json:"queued"`
			Items  []store.LinkedDeleteItem `json:"items"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recOn.Body.Bytes(), &hookResp)
	if hookResp.Data.Queued != 1 || len(hookResp.Data.Items) != 1 {
		t.Fatalf("expected 1 queued delete item, got %s", recOn.Body.String())
	}
	queuedItem := hookResp.Data.Items[0]

	// Immediate ProcessDueLinkedDeletes runs nothing because 60s grace delay has not elapsed.
	doneCount, err := svc.ProcessDueLinkedDeletes(ctx)
	if err != nil || doneCount != 0 || len(mc.trashed) != 0 {
		t.Fatalf("expected delayed item to stay pending, done=%d trashed=%v err=%v", doneCount, mc.trashed, err)
	}

	// Undo removes pending item cleanly so even after deadline it never executes.
	undone, err := st.UndoLinkedDelete(ctx, queuedItem.ID)
	if err != nil || !undone {
		t.Fatalf("UndoLinkedDelete failed: undone=%v err=%v", undone, err)
	}
	_, _ = st.DB().ExecContext(ctx, `UPDATE linked_delete_queue SET execute_after = ? WHERE id = ?`, time.Now().Unix()-10, queuedItem.ID)
	doneAfterUndo, _ := svc.ProcessDueLinkedDeletes(ctx)
	if doneAfterUndo != 0 || len(mc.trashed) != 0 {
		t.Fatalf("undone item MUST NOT execute cloud Trash, done=%d trashed=%v", doneAfterUndo, mc.trashed)
	}

	// 4. Fire again with delay=0 -> executes cloud recycle bin Trash + deletes local STRM & companion NFO/subtitle.
	_ = st.SetSetting(ctx, "LINKED_DELETE_DELAY_SECONDS", "0")
	itemsDue, err := svc.HandleEmbyDeletePath(ctx, strmPath1, "Movie.One.2025")
	if err != nil || len(itemsDue) != 1 {
		t.Fatalf("HandleEmbyDeletePath failed: len=%d err=%v", len(itemsDue), err)
	}
	doneNow, err := svc.ProcessDueLinkedDeletes(ctx)
	if err != nil || doneNow != 1 {
		t.Fatalf("ProcessDueLinkedDeletes expected 1, got %d err=%v", doneNow, err)
	}
	if len(mc.trashed) != 1 || mc.trashed[0] != "m1" {
		t.Fatalf("expected m1 sent to cloud recycle bin, got %v", mc.trashed)
	}
	for _, p := range []string{strmPath1, nfoPath1, subPath1} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("expected local file %s deleted by LinkedMediaDel", p)
		}
	}

	// 5. Local non-STRM organized file LinkedMediaDel cleanup.
	localMediaDir := filepath.Join(tmp, "library", "LocalShow (2025)", "Season 1")
	_ = os.MkdirAll(localMediaDir, 0o755)
	localMedia := filepath.Join(localMediaDir, "LocalShow - S01E01.mkv")
	localNFO := filepath.Join(localMediaDir, "LocalShow - S01E01.nfo")
	_ = os.WriteFile(localMedia, []byte("local-video"), 0o644)
	_ = os.WriteFile(localNFO, []byte("<episodedetails/>"), 0o644)
	_, err = st.DB().ExecContext(ctx, `INSERT INTO transfer_history(src_path, dest_path, mode, media_type, title, status) VALUES ('/dl/a.mkv', ?, 'link', '电视剧', 'LocalShow', 1)`, localMedia)
	if err != nil {
		t.Fatalf("seed transfer_history: %v", err)
	}
	localQueued, err := svc.HandleEmbyDeletePath(ctx, localMedia, "LocalShow")
	if err != nil || len(localQueued) != 1 {
		t.Fatalf("expected local linked delete queued, len=%d err=%v", len(localQueued), err)
	}
	doneLocal, err := svc.ProcessDueLinkedDeletes(ctx)
	if err != nil || doneLocal != 1 {
		t.Fatalf("ProcessDueLinkedDeletes local expected 1, got %d err=%v", doneLocal, err)
	}
	if _, err := os.Stat(localNFO); !os.IsNotExist(err) {
		t.Fatalf("expected local companion NFO removed")
	}
	if _, err := os.Stat(localMediaDir); !os.IsNotExist(err) {
		t.Fatalf("expected empty Season 1 dir cleaned up")
	}
	// Local transfer_history row must be tombstoned (mode='deleted', status=0) rather than erased.
	var thMode string
	var thStatus int
	if err := st.DB().QueryRowContext(ctx, `SELECT mode, status FROM transfer_history WHERE dest_path = ?`, localMedia).Scan(&thMode, &thStatus); err != nil {
		t.Fatalf("expected tombstoned transfer_history row: %v", err)
	}
	if thMode != "deleted" || thStatus != 0 {
		t.Fatalf("expected mode='deleted' status=0, got mode=%q status=%d", thMode, thStatus)
	}
}

func TestLinkedDeleteSafetyAmbiguousPathRaceAndRootBoundary(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(tmp, "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	// 1. Ambiguous fallback match across two libraries MUST fail closed.
	_ = st.SaveStrmRule(ctx, store.StrmRule{ID: "r1", AccountID: "a1", OutputDir: filepath.Join(tmp, "libA", "movies"), LinkedDelete: true, Enabled: true})
	_ = st.SaveStrmRule(ctx, store.StrmRule{ID: "r2", AccountID: "a2", OutputDir: filepath.Join(tmp, "libB", "movies"), LinkedDelete: true, Enabled: true})
	_ = st.SaveCloudMedia(ctx, "r1", cloud.Media{ID: "m-a", Account: "a1", RemoteID: "ra", Name: "Dup.mkv"}, filepath.Join(tmp, "libA", "movies", "Dup.strm"), "http://example.test/1")
	_ = st.SaveCloudMedia(ctx, "r2", cloud.Media{ID: "m-b", Account: "a2", RemoteID: "rb", Name: "Dup.mkv"}, filepath.Join(tmp, "libB", "movies", "Dup.strm"), "http://example.test/2")

	ambiguous, err := st.FindCloudMediaByPath(ctx, "/emby/movies/Dup.strm")
	if err != nil {
		t.Fatalf("FindCloudMediaByPath: %v", err)
	}
	if len(ambiguous) != 0 {
		t.Fatalf("expected ambiguous fallback match to fail closed (0 results), got %d", len(ambiguous))
	}

	// 2. Undo before ExecuteLinkedDelete prevents cloud Trash even if caller holds a stale 'pending' snapshot.
	mc := &mockClouds{}
	svc := newWithClouds(st, mc, nil, make([]byte, 32), "http://192.168.1.10:8798")
	staleSnap := store.LinkedDeleteItem{
		ID:        "race-1",
		MediaID:   "m-a",
		AccountID: "a1",
		RemoteID:  "ra",
		Name:      "Dup.mkv",
		Status:    "pending",
	}
	if err := st.EnqueueLinkedDelete(ctx, staleSnap); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if undone, err := st.UndoLinkedDelete(ctx, staleSnap.ID); err != nil || !undone {
		t.Fatalf("undo: undone=%v err=%v", undone, err)
	}
	if err := svc.ExecuteLinkedDelete(ctx, staleSnap); err != nil {
		t.Fatalf("ExecuteLinkedDelete after undo: %v", err)
	}
	if len(mc.trashed) != 0 {
		t.Fatalf("expected undone item never trashed, got %v", mc.trashed)
	}
	var statusAfter string
	_ = st.DB().QueryRowContext(ctx, `SELECT status FROM linked_delete_queue WHERE id = ?`, staleSnap.ID).Scan(&statusAfter)
	if statusAfter != "undone" {
		t.Fatalf("expected status to remain 'undone', got %q", statusAfter)
	}

	// 3. cleanupLinkedSidecars enforces rootBoundary BEFORE deleting sidecars.
	outsideDir := filepath.Join(tmp, "outside")
	safeRoot := filepath.Join(tmp, "safe-root")
	_ = os.MkdirAll(outsideDir, 0o755)
	_ = os.MkdirAll(safeRoot, 0o755)
	outsideNFO := filepath.Join(outsideDir, "Movie.nfo")
	_ = os.WriteFile(outsideNFO, []byte("<movie/>"), 0o644)
	cleanupLinkedSidecars(filepath.Join(outsideDir, "Movie.strm"), safeRoot)
	cleanupLinkedSidecars(filepath.Join(outsideDir, "Movie.strm"), "")
	if _, err := os.Stat(outsideNFO); err != nil {
		t.Fatalf("expected sidecar outside rootBoundary to be preserved: %v", err)
	}
}
