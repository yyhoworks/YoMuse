package subscribe

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yyhoworks/YoMuse/internal/downloader"
	"github.com/yyhoworks/YoMuse/internal/indexer"
	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestGuardV2PreAirPauseResumeCompletionAndResurrect(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	svc := New(st, nil, nil)
	defer svc.Shutdown()

	var events []string
	svc.SetEventDispatcher(func(_ context.Context, name string, _ map[string]any) {
		events = append(events, name)
	})

	futureDate := time.Now().Add(20 * 24 * time.Hour).Format("2006-01-02")
	nearDate := time.Now().Format("2006-01-02")
	schedules := map[int]MediaSchedule{
		501: {MediaType: "电视剧", TmdbID: 501, Season: 2, ReleaseDate: futureDate, TotalEpisodes: 10},
		502: {MediaType: "电视剧", TmdbID: 502, Season: 1, ReleaseDate: "2024-01-01", TotalEpisodes: 12},
	}
	svc.SetScheduleProvider(func(_ context.Context, _ string, tmdbID, _ int) (MediaSchedule, error) {
		return schedules[tmdbID], nil
	})

	_, err = st.DB().ExecContext(ctx, `
		INSERT INTO subscriptions(id, media_type, tmdb_id, title, season, total_episode, lack_episode, best_version, promoted, state, updated_at)
		VALUES
			('sub-future', '电视剧', 501, 'FutureDrama', 2, 10, 10, 0, 0, 'R', CURRENT_TIMESTAMP),
			('sub-obs', '电视剧', 502, 'ObserveDrama', 1, 12, 0, 0, 0, 'R', CURRENT_TIMESTAMP)
	`)
	if err != nil {
		t.Fatalf("seed subs: %v", err)
	}

	// Enable auto-create wash to verify full completion -> wash pipeline.
	cfg := DefaultGuardConfig()
	cfg.AutoCreateWash = true
	cfg.ObserveDays = 3
	if _, err := svc.SaveGuardConfig(ctx, cfg); err != nil {
		t.Fatalf("SaveGuardConfig: %v", err)
	}

	// 1. Dry-run must NOT mutate DB state.
	dry, err := svc.DryRunGuard(ctx, nil)
	if err != nil {
		t.Fatalf("DryRunGuard: %v", err)
	}
	if !dry.DryRun || dry.Paused != 1 || dry.Pending != 1 {
		t.Fatalf("expected dry-run paused=1 pending=1, got %+v", dry)
	}
	if sub, _ := svc.GetByID(ctx, "sub-future"); sub.State != "R" {
		t.Fatalf("dry-run mutated sub-future state to %q", sub.State)
	}

	// 2. Live run pauses future show (S) and holds finished show in observe (P).
	rep, err := svc.RunGuardAnalysis(ctx, false, nil)
	if err != nil {
		t.Fatalf("RunGuardAnalysis live: %v", err)
	}
	if rep.Paused != 1 || rep.Pending != 1 {
		t.Fatalf("expected live paused=1 pending=1, got %+v", rep)
	}
	if sub, _ := svc.GetByID(ctx, "sub-future"); sub.State != "S" {
		t.Fatalf("expected sub-future state=S, got %q", sub.State)
	}
	if sub, _ := svc.GetByID(ctx, "sub-obs"); sub.State != "P" {
		t.Fatalf("expected sub-obs state=P, got %q", sub.State)
	}

	// 3. Move release date into window -> future show auto-resumes to R.
	schedules[501] = MediaSchedule{MediaType: "电视剧", TmdbID: 501, Season: 2, ReleaseDate: nearDate, TotalEpisodes: 10}
	// Fast-forward observe timer so ObserveDrama completes and spawns wash + completed snapshot.
	gs := svc.loadGuardState(ctx)
	obs := gs.SubStates["sub-obs"]
	obs.ObserveUntilUnix = time.Now().Add(-time.Hour).Unix()
	gs.SubStates["sub-obs"] = obs
	svc.saveGuardState(ctx, gs)

	rep2, err := svc.RunGuardAnalysis(ctx, false, nil)
	if err != nil {
		t.Fatalf("RunGuardAnalysis 2: %v", err)
	}
	if rep2.Resumed != 1 || rep2.WashCreated != 1 {
		t.Fatalf("expected resumed=1 washCreated=1, got %+v", rep2)
	}
	if sub, _ := svc.GetByID(ctx, "sub-future"); sub.State != "R" {
		t.Fatalf("expected sub-future resumed to R, got %q", sub.State)
	}
	if len(events) != 1 || events[0] != "subscribe.completed" {
		t.Fatalf("expected subscribe.completed event, got %v", events)
	}

	// 4. TMDB adds 2 bonus episodes -> snapshot auto-resurrects ObserveDrama back to R with lack=2.
	schedules[502] = MediaSchedule{MediaType: "电视剧", TmdbID: 502, Season: 1, ReleaseDate: "2024-01-01", TotalEpisodes: 14}
	gs = svc.loadGuardState(ctx)
	gs.CompletedSnapshots[0].LastCheckedAt = time.Now().Add(-48 * time.Hour).Unix()
	svc.saveGuardState(ctx, gs)

	rep3, err := svc.RunGuardAnalysis(ctx, false, nil)
	if err != nil {
		t.Fatalf("RunGuardAnalysis 3: %v", err)
	}
	if rep3.Resurrected != 1 {
		t.Fatalf("expected resurrected=1, got %+v", rep3)
	}
	resSub, _ := svc.GetByID(ctx, "sub-obs")
	if resSub.State != "R" || resSub.TotalEpisode != 14 || resSub.LackEpisode != 2 {
		t.Fatalf("expected resurrected sub-obs state=R total=14 lack=2, got %+v", resSub)
	}
}

func TestGuardV2StalledDeleteTagProtectionTrackerKeywordAndBlacklist(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	pool := newTestPool(t)

	var mu sync.Mutex
	var deletedHashes []string
	var addedURLs []string
	qbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			_ = json.NewEncoder(w).Encode([]downloader.Torrent{
				{Hash: "h-dead", Name: "DeadShow.S01E01.2160p-Bad", Progress: 0.2, DlSpeed: 100, AddedOn: time.Now().Unix(), Tags: "YOMUSE"},
				{Hash: "h-hr", Name: "HRShow.S01E01.2160p-Slow", Progress: 0.1, DlSpeed: 0, AddedOn: time.Now().Add(-20 * time.Hour).Unix(), Tags: "YOMUSE,H&R"},
			})
		case "/api/v2/torrents/trackers":
			if r.URL.Query().Get("hash") == "h-dead" {
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{"url": "https://tracker.example.test/announce", "status": 4, "msg": "Torrent unregistered by admin"},
				})
				return
			}
			_ = json.NewEncoder(w).Encode([]any{})
		case "/api/v2/torrents/delete":
			_ = r.ParseForm()
			mu.Lock()
			deletedHashes = append(deletedHashes, r.FormValue("hashes")+":"+r.FormValue("deleteFiles"))
			mu.Unlock()
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/add":
			_ = r.ParseForm()
			mu.Lock()
			addedURLs = append(addedURLs, r.FormValue("urls"))
			mu.Unlock()
			_, _ = w.Write([]byte("Ok."))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer qbSrv.Close()

	prowlarr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		if strings.Contains(q, "DeadShow") {
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"title": "DeadShow.S01E01.2160p-Bad", "indexer": "DemoPT-A", "downloadUrl": "https://example.test/bad.torrent"},
				{"title": "DeadShow.S01E01.2160p-Good", "indexer": "DemoPT-B", "downloadUrl": "https://example.test/good.torrent"},
			})
			return
		}
		_ = json.NewEncoder(w).Encode([]any{})
	}))
	defer prowlarr.Close()

	_ = st.SetSetting(ctx, "QB_HOST", qbSrv.URL)
	_ = st.SetSetting(ctx, "PROWLARR_HOST", prowlarr.URL)
	_ = st.SetSetting(ctx, "PROWLARR_API_KEY", "pk")

	svc := New(st, indexer.New(st, pool), downloader.New(st))
	defer svc.Shutdown()

	_, _ = st.DB().ExecContext(ctx, `
		INSERT INTO subscriptions(id, media_type, tmdb_id, title, season, total_episode, lack_episode, best_version, promoted, state, updated_at)
		VALUES
			('sub-dead', '电视剧', 601, 'DeadShow', 1, 10, 5, 0, 0, 'R', CURRENT_TIMESTAMP),
			('sub-hr', '电视剧', 602, 'HRShow', 1, 10, 5, 0, 0, 'R', CURRENT_TIMESTAMP)
	`)

	cfg := DefaultGuardConfig()
	cfg.AutoDeleteStalled = true
	cfg.DeleteStalledFiles = false
	cfg.DownloadPending = false
	_, _ = svc.SaveGuardConfig(ctx, cfg)

	rep, err := svc.RunGuardAnalysis(ctx, false, nil)
	if err != nil {
		t.Fatalf("RunGuardAnalysis: %v", err)
	}
	if rep.Deleted != 1 || rep.Blacklisted < 2 {
		t.Fatalf("expected 1 safe delete (h-dead only, h-hr protected) and >=2 blacklisted, got %+v", rep)
	}
	if len(deletedHashes) != 1 || deletedHashes[0] != "h-dead:false" {
		t.Fatalf("expected only h-dead deleted with deleteFiles=false, got %v", deletedHashes)
	}
	if len(addedURLs) != 1 || addedURLs[0] != "https://example.test/good.torrent" {
		t.Fatalf("expected blacklisted bad.torrent skipped and good.torrent pushed, got %v", addedURLs)
	}

	// Verify workbench HTTP status + remove_blacklist item-action.
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/toolbox/subscribe-guard/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("guard status HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var statusResp struct {
		Data GuardStatusResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &statusResp); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if statusResp.Data.Stats.BlacklistTotal < 1 {
		t.Fatalf("expected blacklist items in status, got %+v", statusResp.Data.Stats)
	}

	blKey := statusResp.Data.Blacklist[0].Key
	body, _ := json.Marshal(map[string]string{"action": "remove_blacklist", "blacklist_key": blKey})
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, httptest.NewRequest(http.MethodPost, "/api/v1/toolbox/subscribe-guard/item-action", bytes.NewReader(body)))
	if rec2.Code != http.StatusOK {
		t.Fatalf("item-action HTTP %d: %s", rec2.Code, rec2.Body.String())
	}
}

func TestGuardV2ProtectsUntaggedPersistedHRAndZeroEpisodeSchedule(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	// Persist an H&R record for hash "h-untagged-hr" even though qB tags lack any H&R tag.
	hrRecords := `{"h-untagged-hr":{"hash":"h-untagged-hr","title":"UntaggedHR.S01E01.2160p","explicit_hr":true,"detail_status":"hr"}}`
	if err := st.SetSetting(ctx, "ToolQBButlerHRRecords", hrRecords); err != nil {
		t.Fatalf("seed HR record: %v", err)
	}

	deleted := 0
	qbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			_ = json.NewEncoder(w).Encode([]downloader.Torrent{
				{Hash: "h-untagged-hr", Name: "UntaggedHR.S01E01.2160p", Progress: 0.1, DlSpeed: 0, AddedOn: time.Now().Add(-24 * time.Hour).Unix(), Tags: ""},
			})
		case "/api/v2/torrents/trackers":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"url": "https://tracker.example.test/announce", "status": 2, "msg": ""}})
		case "/api/v2/torrents/delete":
			deleted++
			_, _ = w.Write([]byte("Ok."))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer qbSrv.Close()
	_ = st.SetSetting(ctx, "QB_HOST", qbSrv.URL)

	svc := New(st, nil, downloader.New(st))
	defer svc.Shutdown()
	svc.SetScheduleProvider(func(_ context.Context, _ string, _ int, _ int) (MediaSchedule, error) {
		// Simulate missing season episode count (TotalEpisodes=0): must NOT start completion observation.
		return MediaSchedule{MediaType: "电视剧", TmdbID: 702, Season: 1, ReleaseDate: "2024-01-01", TotalEpisodes: 0}, nil
	})

	_, _ = st.DB().ExecContext(ctx, `
		INSERT INTO subscriptions(id, media_type, tmdb_id, title, season, total_episode, lack_episode, best_version, promoted, state, updated_at)
		VALUES
			('sub-hr-untagged', '电视剧', 701, 'UntaggedHR', 1, 10, 5, 0, 0, 'R', CURRENT_TIMESTAMP),
			('sub-zero-ep', '电视剧', 702, 'ZeroEpShow', 1, 10, 0, 0, 0, 'R', CURRENT_TIMESTAMP)
	`)
	cfg := DefaultGuardConfig()
	cfg.AutoDeleteStalled = true
	cfg.DownloadPending = false
	_, _ = svc.SaveGuardConfig(ctx, cfg)

	rep, err := svc.RunGuardAnalysis(ctx, false, nil)
	if err != nil {
		t.Fatalf("RunGuardAnalysis: %v", err)
	}
	if deleted != 0 || rep.Deleted != 0 {
		t.Fatalf("expected untagged persisted H&R torrent NOT deleted, deleted=%d rep=%+v", deleted, rep)
	}
	if sub, _ := svc.GetByID(ctx, "sub-zero-ep"); sub.State != "R" {
		t.Fatalf("expected sub-zero-ep NOT put into pending_observe when TotalEpisodes=0, got state=%q", sub.State)
	}
}
