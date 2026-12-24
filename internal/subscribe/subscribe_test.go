package subscribe

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yyhoworks/YoMuse/internal/downloader"
	"github.com/yyhoworks/YoMuse/internal/indexer"
	"github.com/yyhoworks/YoMuse/internal/mpcore"
	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestEvaluateAssistantGuards(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	subs := []Subscription{
		{ID: "idle-sub", Type: "电视剧", Name: "IdleShow", State: "R", UpdatedAt: now.Add(-60 * 24 * time.Hour).Format("2006-01-02 15:04:05")},
		{ID: "wash-sub", Type: "电视剧", Name: "WashShow", State: "R", BestVersion: 1, TotalEpisode: 12, LackEpisode: 0, UpdatedAt: now.Add(-2 * time.Hour).Format("2006-01-02 15:04:05")},
		{ID: "stall-sub", Type: "电影", Name: "StalledMovie", State: "R", UpdatedAt: now.Add(-2 * time.Hour).Format("2006-01-02 15:04:05")},
	}
	torrents := []downloader.Torrent{
		{Hash: "h1", Name: "StalledMovie.2026.2160p", Progress: 0.2, DlSpeed: 0, AddedOn: now.Add(-24 * time.Hour).Unix()},
	}
	decisions := EvaluateAssistantGuards(subs, torrents, now, 45, 12)
	got := map[string]string{}
	for _, d := range decisions {
		got[d.SubID] = d.Action
	}
	if got["idle-sub"] != "sleep" {
		t.Fatalf("expected idle-sub sleep, got %v", got)
	}
	if got["wash-sub"] != "promote_full_season" {
		t.Fatalf("expected wash-sub promote_full_season, got %v", got)
	}
	if got["stall-sub"] != "re_search" {
		t.Fatalf("expected stall-sub re_search, got %v", got)
	}
}

func newTestPool(t *testing.T) *mpcore.Pool {
	t.Helper()
	pool, err := mpcore.NewPoolFromFile(context.Background(), filepath.Join("..", "..", "dist", "mp_core_wasm.wasm"), 1)
	if err != nil {
		t.Fatalf("load wasm pool: %v", err)
	}
	t.Cleanup(func() { _ = pool.Close(context.Background()) })
	return pool
}

type mockQBState struct {
	mu       sync.Mutex
	torrents []downloader.Torrent
	added    []string
}

func startMockQBServer(t *testing.T, state *mockQBState) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			state.mu.Lock()
			cp := append([]downloader.Torrent(nil), state.torrents...)
			state.mu.Unlock()
			_ = json.NewEncoder(w).Encode(cp)
		case "/api/v2/torrents/add":
			_ = r.ParseForm()
			u := r.FormValue("urls")
			state.mu.Lock()
			state.added = append(state.added, u)
			if strings.Contains(u, "deleted-repack") {
				state.torrents = append(state.torrents, downloader.Torrent{
					Hash:     "h-repack",
					Name:     "DeletedShow.S01E02.2160p.RePack",
					State:    "downloading",
					Progress: 0.3,
					DlSpeed:  1024,
					AddedOn:  time.Now().Unix(),
				})
			}
			state.mu.Unlock()
			_, _ = w.Write([]byte("Ok."))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRunRSSMatchCycleWithWASMAndDeduplication(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	pool := newTestPool(t)

	rssSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>DemoPT</title>
  <item>
    <title>Three.Body.S01E15.2024.1080p.WEB-DL</title>
    <link>https://example.test/t/1080</link>
    <enclosure url="https://example.test/dl/1080.torrent" length="2000000"/>
  </item>
  <item>
    <title>Three.Body.S01E15.2024.2160p.WEB-DL.H265</title>
    <link>https://example.test/t/2160</link>
    <enclosure url="https://example.test/dl/2160.torrent" length="6000000"/>
  </item>
  <item>
    <title>Three.Body.S02E01.2026.2160p</title>
    <link>https://example.test/t/s2</link>
    <enclosure url="https://example.test/dl/s2.torrent" length="6000000"/>
  </item>
  <item>
    <title>Unrelated.Show.S01E01.2160p</title>
    <link>https://example.test/t/other</link>
    <enclosure url="https://example.test/dl/other.torrent" length="4000000"/>
  </item>
</channel></rss>`)
	}))
	defer rssSrv.Close()

	_, err = st.DB().ExecContext(ctx, `INSERT INTO sites(id, name, kind, rss_url, enabled) VALUES ('site-1', 'DemoPT-A', 'rss', ?, 1)`, rssSrv.URL)
	if err != nil {
		t.Fatalf("insert site: %v", err)
	}
	_ = st.SetSetting(ctx, "TorrentsPriority", `["4K > 1080P"]`)

	qbState := &mockQBState{}
	qbSrv := startMockQBServer(t, qbState)
	_ = st.SetSetting(ctx, "QB_HOST", qbSrv.URL)

	idxSvc := indexer.New(st, pool)
	dlSvc := downloader.New(st)
	svc := New(st, idxSvc, dlSvc)
	defer svc.Shutdown()

	if _, err := svc.Save(ctx, Subscription{
		ID:     "sub-3body",
		Type:   "电视剧",
		Name:   "Three Body",
		Season: 1,
		State:  "R",
	}); err != nil {
		t.Fatalf("save sub: %v", err)
	}

	pushed, err := svc.RunRSSMatchCycle(ctx)
	if err != nil {
		t.Fatalf("RunRSSMatchCycle: %v", err)
	}
	if pushed != 1 || len(qbState.added) != 1 || qbState.added[0] != "https://example.test/dl/2160.torrent" {
		t.Fatalf("expected 4K priority push, got pushed=%d added=%v", pushed, qbState.added)
	}

	// Second RSS poll skips the already-pushed item via rss_seen persistence.
	pushed2, err := svc.RunRSSMatchCycle(ctx)
	if err != nil {
		t.Fatalf("second RunRSSMatchCycle: %v", err)
	}
	if pushed2 != 0 || len(qbState.added) != 1 {
		t.Fatalf("expected second poll skip, got pushed2=%d added=%v", pushed2, qbState.added)
	}
}

func TestNewSubscriptionTriggersAsyncInitialSearch(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	pool := newTestPool(t)

	prowlarr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{
				"title":       "Dune.Part.Two.2024.2160p",
				"indexer":     "DemoPT-A",
				"downloadUrl": "https://example.test/dune.torrent",
				"size":        8000000,
			},
		})
	}))
	defer prowlarr.Close()
	_ = st.SetSetting(ctx, "PROWLARR_HOST", prowlarr.URL)
	_ = st.SetSetting(ctx, "PROWLARR_API_KEY", "pk")

	qbState := &mockQBState{}
	qbSrv := startMockQBServer(t, qbState)
	_ = st.SetSetting(ctx, "QB_HOST", qbSrv.URL)

	svc := New(st, indexer.New(st, pool), downloader.New(st))
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	body := bytes.NewBufferString(`{"type":"电影","name":"Dune Part Two","year":"2024","state":"R"}`)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/subscribe/", body))
	if rec.Code != http.StatusOK {
		t.Fatalf("save HTTP %d: %s", rec.Code, rec.Body.String())
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		qbState.mu.Lock()
		n := len(qbState.added)
		qbState.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	svc.Shutdown() // Clean shutdown after async initial search completes.
	if len(qbState.added) != 1 || qbState.added[0] != "https://example.test/dune.torrent" {
		t.Fatalf("expected async initial search push, got added=%v", qbState.added)
	}
}

func TestRunGuardCycleAllFourStrategies(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	pool := newTestPool(t)

	var searchedQueries []string
	prowlarr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		searchedQueries = append(searchedQueries, q)
		switch {
		case strings.Contains(q, "WashShow"):
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"title": "WashShow.S01E03.2160p", "indexer": "DemoPT-A", "downloadUrl": "https://example.test/wash-single.torrent"},
				{"title": "WashShow.S01.Complete.2160p.REMUX", "indexer": "DemoPT-A", "downloadUrl": "https://example.test/wash-season.torrent"},
			})
		case strings.Contains(q, "DeletedShow"):
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"title": "DeletedShow.S01E02.2160p.RePack", "indexer": "DemoPT-B", "downloadUrl": "https://example.test/deleted-repack.torrent"},
			})
		default:
			_ = json.NewEncoder(w).Encode([]any{})
		}
	}))
	defer prowlarr.Close()
	_ = st.SetSetting(ctx, "PROWLARR_HOST", prowlarr.URL)
	_ = st.SetSetting(ctx, "PROWLARR_API_KEY", "pk")

	qbState := &mockQBState{}
	qbSrv := startMockQBServer(t, qbState)
	_ = st.SetSetting(ctx, "QB_HOST", qbSrv.URL)

	svc := New(st, indexer.New(st, pool), downloader.New(st))
	defer svc.Shutdown()

	// Seed 3 subscriptions: idle (60d old RFC3339), wash-ready full season, and deleted-torrent active sub.
	oldTS := time.Now().UTC().Add(-60 * 24 * time.Hour).Format(time.RFC3339)
	_, err = st.DB().ExecContext(ctx, `
		INSERT INTO subscriptions(id, media_type, tmdb_id, title, season, total_episode, lack_episode, best_version, promoted, state, updated_at)
		VALUES
			('sub-idle', '电视剧', 101, 'IdleShow', 1, 10, 2, 0, 0, 'R', ?),
			('sub-wash', '电视剧', 102, 'WashShow', 1, 12, 0, 1, 0, 'R', CURRENT_TIMESTAMP),
			('sub-del', '电视剧', 103, 'DeletedShow', 1, 10, 4, 0, 0, 'R', CURRENT_TIMESTAMP)
	`, oldTS)
	if err != nil {
		t.Fatalf("seed subs: %v", err)
	}
	svc.recordSubmittedTorrent(ctx, "sub-del", "DeletedShow.S01E02.2160p", "https://example.test/orig.torrent")

	if err := svc.RunGuardCycle(ctx); err != nil {
		t.Fatalf("RunGuardCycle: %v", err)
	}

	// Verify idle sleep persisted.
	idleSub, err := svc.GetByID(ctx, "sub-idle")
	if err != nil || idleSub.State != "S" {
		t.Fatalf("expected sub-idle state='S', got %+v err=%v", idleSub, err)
	}
	// Verify wash promotion persisted and pushed full-season pack (not single episode).
	washSub, err := svc.GetByID(ctx, "sub-wash")
	if err != nil || !washSub.Promoted {
		t.Fatalf("expected sub-wash promoted=true, got %+v err=%v", washSub, err)
	}
	addedJoined := strings.Join(qbState.added, ",")
	if !strings.Contains(addedJoined, "wash-season.torrent") || strings.Contains(addedJoined, "wash-single.torrent") {
		t.Fatalf("expected full-season pack pushed instead of single episode, got %v", qbState.added)
	}
	// Verify deleted torrent triggered re-search & replacement push.
	if !strings.Contains(addedJoined, "deleted-repack.torrent") {
		t.Fatalf("expected deleted-torrent replacement pushed, got %v (queries=%v)", qbState.added, searchedQueries)
	}

	// Second RunGuardCycle must NOT re-promote wash-sub or re-trigger deleted sub again.
	prevLen := len(qbState.added)
	if err := svc.RunGuardCycle(ctx); err != nil {
		t.Fatalf("second RunGuardCycle: %v", err)
	}
	if len(qbState.added) != prevLen {
		t.Fatalf("expected no duplicate guard pushes on rerun, got before=%d after=%d", prevLen, len(qbState.added))
	}
}

func TestTorrentsPrioritySortKeysAndGuardEdgeCases(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	pool := newTestPool(t)

	// 1. UI TorrentsPriority sort keys (["site","torrent","seeder","upload"]) must sort, not yield 0 matches.
	_ = st.SetSetting(ctx, "TorrentsPriority", `["seeder","upload","torrent"]`)
	prowlarr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		switch {
		case strings.Contains(q, "SortMovie"):
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"title": "SortMovie.2025.1080p", "indexer": "SiteA", "downloadUrl": "https://example.test/low-seed.torrent", "seeders": 3, "size": 2000000},
				{"title": "SortMovie.2025.2160p", "indexer": "SiteB", "downloadUrl": "https://example.test/high-seed.torrent", "seeders": 80, "size": 5000000},
			})
		case strings.Contains(q, "StallShow"):
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"title": "StallShow.S01E01.2160p.GroupA", "indexer": "SiteA", "downloadUrl": "https://example.test/stall-orig.torrent", "seeders": 1},
				{"title": "StallShow.S01E01.2160p.GroupB", "indexer": "SiteB", "downloadUrl": "https://example.test/stall-alt.torrent", "seeders": 50},
			})
		case strings.Contains(q, "RangeShow"):
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"title": "RangeShow.S01E01-E02.2160p", "indexer": "SiteA", "downloadUrl": "https://example.test/range-partial.torrent", "seeders": 100},
				{"title": "RangeShow.S01.Complete.2160p", "indexer": "SiteA", "downloadUrl": "https://example.test/range-full.torrent", "seeders": 50},
			})
		default:
			_ = json.NewEncoder(w).Encode([]any{})
		}
	}))
	defer prowlarr.Close()
	_ = st.SetSetting(ctx, "PROWLARR_HOST", prowlarr.URL)
	_ = st.SetSetting(ctx, "PROWLARR_API_KEY", "pk")

	qbFail := false
	qbState := &mockQBState{}
	qbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if qbFail && r.URL.Path == "/api/v2/torrents/info" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			qbState.mu.Lock()
			list := append([]downloader.Torrent(nil), qbState.torrents...)
			qbState.mu.Unlock()
			_ = json.NewEncoder(w).Encode(list)
		case "/api/v2/torrents/add":
			_ = r.ParseForm()
			qbState.mu.Lock()
			qbState.added = append(qbState.added, r.FormValue("urls"))
			qbState.mu.Unlock()
			_, _ = w.Write([]byte("Ok."))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer qbSrv.Close()
	_ = st.SetSetting(ctx, "QB_HOST", qbSrv.URL)

	svc := New(st, indexer.New(st, pool), downloader.New(st))
	defer svc.Shutdown()

	sortSub := Subscription{ID: "sub-sort", Type: "电影", Name: "SortMovie", State: "R"}
	if _, err := svc.Save(ctx, sortSub); err != nil {
		t.Fatalf("save sub-sort: %v", err)
	}
	_, pushed, err := svc.SearchOne(ctx, sortSub)
	if err != nil || pushed != 1 || len(qbState.added) != 1 || qbState.added[0] != "https://example.test/high-seed.torrent" {
		t.Fatalf("expected high-seed movie pushed with UI sort keys, pushed=%d added=%v err=%v", pushed, qbState.added, err)
	}

	// 2. Partial multi-episode pack (E01-E02) is NOT treated as full-season during promote_full_season.
	rangeSub := Subscription{
		ID: "sub-range", Type: "电视剧", Name: "RangeShow", Season: 1,
		TotalEpisode: 10, LackEpisode: 0, BestVersion: 1, Promoted: true, State: "R",
	}
	if _, err := svc.Save(ctx, rangeSub); err != nil {
		t.Fatalf("save sub-range: %v", err)
	}
	_, pushedRange, err := svc.SearchOne(ctx, rangeSub)
	if err != nil || pushedRange != 1 || qbState.added[len(qbState.added)-1] != "https://example.test/range-full.torrent" {
		t.Fatalf("expected full season pack instead of E01-E02 partial pack, pushed=%d added=%v err=%v", pushedRange, qbState.added, err)
	}

	// 3. Stalled torrent re_search marks stalled row and pushes alternative release (not blocked by self-dedup).
	_, _ = svc.Save(ctx, Subscription{ID: "sub-stall", Type: "电视剧", Name: "StallShow", Season: 1, TotalEpisode: 8, LackEpisode: 8, State: "R"})
	svc.recordSubmittedTorrent(ctx, "sub-stall", "StallShow.S01E01.2160p.GroupA", "https://example.test/stall-orig.torrent")
	qbState.torrents = []downloader.Torrent{{
		Hash:     "h-stall",
		Name:     "StallShow.S01E01.2160p.GroupA",
		Progress: 0.12,
		DlSpeed:  0,
		AddedOn:  time.Now().Add(-20 * time.Hour).Unix(),
	}}
	if err := svc.RunGuardCycle(ctx); err != nil {
		t.Fatalf("RunGuardCycle stall: %v", err)
	}
	if !strings.Contains(strings.Join(qbState.added, ","), "stall-alt.torrent") {
		t.Fatalf("expected alternative release pushed on stalled re_search, got %v", qbState.added)
	}

	// 4. Transient qB outage must NOT mark active sub_torrents rows as deleted.
	svc.recordSubmittedTorrent(ctx, "sub-stall", "StallShow.S01E02.2160p.GroupB", "https://example.test/e02.torrent")
	qbFail = true
	if err := svc.RunGuardCycle(ctx); err != nil {
		t.Fatalf("RunGuardCycle during qB outage: %v", err)
	}
	var e02State string
	_ = st.DB().QueryRowContext(ctx, `SELECT state FROM sub_torrents WHERE title = 'StallShow.S01E02.2160p.GroupB'`).Scan(&e02State)
	if e02State != "active" {
		t.Fatalf("expected sub_torrents row to stay 'active' during qB outage, got %q", e02State)
	}
}
