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
	"sync/atomic"
	"testing"
	"time"

	"github.com/yyhoworks/YoMuse/internal/downloader"
	"github.com/yyhoworks/YoMuse/internal/indexer"
	"github.com/yyhoworks/YoMuse/internal/mpcore"
	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestMatchesSubscribedSeasonBlocksMultiSeasonPacks(t *testing.T) {
	sub := Subscription{Type: "电视剧", Name: "Breaking Bad", Season: 1}
	s0 := int64(0)
	s1 := int64(1)
	s2 := int64(2)
	s5 := int64(5)
	e2 := int64(2)

	cases := []struct {
		name  string
		meta  mpcore.MetaResult
		hasM  bool
		title string
		want  bool
	}{
		{
			name:  "reject multi-season boxset via EndSeason and title",
			meta:  mpcore.MetaResult{BeginSeason: &s1, EndSeason: &s5},
			hasM:  true,
			title: "Breaking.Bad.S01-S05.2160p.WEB-DL.5xRus.Ukr.Eng.TrollUHD-ULTRAHDCLUB",
			want:  false,
		},
		{
			name:  "reject multi-season boxset even when EndSeason omitted",
			meta:  mpcore.MetaResult{BeginSeason: &s1},
			hasM:  true,
			title: "Breaking.Bad.S01-S05.2160p.WEB-DL",
			want:  false,
		},
		{
			name:  "reject abbreviated S01-05 multi-season pack without episode",
			meta:  mpcore.MetaResult{BeginSeason: &s1},
			hasM:  true,
			title: "Breaking.Bad.S01-05.2160p.WEB-DL",
			want:  false,
		},
		{
			name:  "allow S01-02 when WASM explicitly parsed episode number",
			meta:  mpcore.MetaResult{BeginSeason: &s1, BeginEpisode: &e2},
			hasM:  true,
			title: "AnimeShow.S01-02.2160p.WEB-DL",
			want:  true,
		},
		{
			name:  "reject S00 special via BeginSeason=0",
			meta:  mpcore.MetaResult{BeginSeason: &s0},
			hasM:  true,
			title: "Breaking.Bad.Special.2160p.WEB-DL",
			want:  false,
		},
		{
			name:  "reject S00 special via title fallback",
			hasM:  false,
			title: "Breaking.Bad.S00E01.2160p.WEB-DL",
			want:  false,
		},
		{
			name:  "reject multi-season via EndSeason alone",
			meta:  mpcore.MetaResult{BeginSeason: &s1, EndSeason: &s2},
			hasM:  true,
			title: "Breaking.Bad.Collection.2160p",
			want:  false,
		},
		{
			name:  "reject Season 1-5 word pattern",
			hasM:  false,
			title: "Breaking.Bad.Season.1-5.2160p.WEB-DL",
			want:  false,
		},
		{
			name:  "reject Chinese multi-season range",
			hasM:  false,
			title: "绝命毒师.第1-5季.2160p.WEB-DL",
			want:  false,
		},
		{
			name:  "reject Complete Series boxset",
			hasM:  false,
			title: "Breaking.Bad.Complete.Series.2160p.BluRay",
			want:  false,
		},
		{
			name:  "reject 全5季 boxset",
			hasM:  false,
			title: "绝命毒师 全5季 2160p",
			want:  false,
		},
		{
			name:  "allow single season complete pack",
			meta:  mpcore.MetaResult{BeginSeason: &s1, EndSeason: &s1},
			hasM:  true,
			title: "Breaking.Bad.S01.2160p.WEB-DL.H265",
			want:  true,
		},
		{
			name:  "allow single season episode range S01E01-S01E07",
			meta:  mpcore.MetaResult{BeginSeason: &s1},
			hasM:  true,
			title: "Breaking.Bad.S01E01-S01E07.2160p.WEB-DL",
			want:  true,
		},
		{
			name:  "allow single season episode range S01E01-E07",
			meta:  mpcore.MetaResult{BeginSeason: &s1},
			hasM:  true,
			title: "Breaking.Bad.S01E01-E07.2160p.WEB-DL",
			want:  true,
		},
		{
			name:  "reject wrong single season S02",
			meta:  mpcore.MetaResult{BeginSeason: &s2},
			hasM:  true,
			title: "Breaking.Bad.S02.2160p.WEB-DL",
			want:  false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := matchesSubscribedSeason(sub, tc.meta, tc.hasM, tc.title); got != tc.want {
				t.Fatalf("matchesSubscribedSeason(%q) = %v, want %v", tc.title, got, tc.want)
			}
		})
	}
}

func TestSingleSeasonRejectsMultiSeasonPackAndTorrentPriorityDoesNotSortByRawSize(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	pool := newTestPool(t)

	// Production TorrentsPriority: ["torrent","upload","seeder"] with no FilterRuleGroups.
	// Previously "torrent" sorted by largest raw byte size, pushing 1.703 TiB packs first!
	_ = st.SetSetting(ctx, "TorrentsPriority", `["torrent","upload","seeder"]`)

	prowlarr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{
				"title":       "Breaking.Bad.S01-S05.2160p.WEB-DL.5xRus.Ukr.Eng.TrollUHD-ULTRAHDCLUB",
				"indexer":     "DemoPT",
				"downloadUrl": "https://example.test/bb-s01-s05-1700gb.torrent",
				"size":        1872450000000, // 1.703 TiB
				"seeders":     123,
			},
			{
				"title":       "Breaking.Bad.S01.2160p.WEB-DL.H265-LowSeedGiant",
				"indexer":     "DemoPT",
				"downloadUrl": "https://example.test/bb-s01-huge-lowseed.torrent",
				"size":        250000000000, // 250 GB, fewer seeders
				"seeders":     5,
			},
			{
				"title":       "Breaking.Bad.S01.2160p.WEB-DL.H265-NormalHighSeed",
				"indexer":     "DemoPT",
				"downloadUrl": "https://example.test/bb-s01-normal-highseed.torrent",
				"size":        45000000000, // 45 GB, many seeders
				"seeders":     90,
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
	defer svc.Shutdown()

	sub := Subscription{
		ID:           "sub-bb-s1",
		Type:         "电视剧",
		TmdbID:       1396,
		Name:         "Breaking Bad",
		Season:       1,
		TotalEpisode: 7,
		LackEpisode:  7,
		State:        "R",
	}
	if _, err := svc.Save(ctx, sub); err != nil {
		t.Fatalf("save sub: %v", err)
	}

	_, pushed, err := svc.SearchOne(ctx, sub)
	if err != nil {
		t.Fatalf("SearchOne: %v", err)
	}
	if pushed != 1 || len(qbState.added) != 1 {
		t.Fatalf("expected exactly 1 push, got pushed=%d added=%v", pushed, qbState.added)
	}
	if qbState.added[0] != "https://example.test/bb-s01-normal-highseed.torrent" {
		t.Fatalf("expected S01-S05 rejected and high-seeder S01 picked (not largest byte size), got %v", qbState.added)
	}

	// Verify RSS path also rejects S01-S05 complete boxset for a single-season S01 subscription.
	rssSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>DemoPT</title>
  <item>
    <title>Breaking.Bad.S01-S05.2160p.WEB-DL.5xRus.Ukr.Eng.TrollUHD-ULTRAHDCLUB</title>
    <link>https://example.test/t/box</link>
    <enclosure url="https://example.test/dl/box.torrent" length="1872450000000"/>
  </item>
</channel></rss>`)
	}))
	defer rssSrv.Close()
	_, _ = st.DB().ExecContext(ctx, `INSERT INTO sites(id, name, kind, rss_url, enabled) VALUES ('site-rss', 'DemoPT', 'rss', ?, 1)`, rssSrv.URL)

	rssPushed, err := svc.RunRSSMatchCycle(ctx)
	if err != nil {
		t.Fatalf("RunRSSMatchCycle: %v", err)
	}
	if rssPushed != 0 {
		t.Fatalf("expected RSS to reject S01-S05 boxset for S01 sub, got pushed=%d added=%v", rssPushed, qbState.added)
	}
}

func TestDeleteMidInitialSearchCancelsAndLeavesNoTorrentOrOrphanRow(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	pool := newTestPool(t)

	searchStarted := make(chan struct{}, 1)
	reqCanceledCh := make(chan struct{}, 1)
	releaseSearch := make(chan struct{})
	var reqCanceled atomic.Bool

	prowlarr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case searchStarted <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
			reqCanceled.Store(true)
			select {
			case reqCanceledCh <- struct{}{}:
			default:
			}
			return
		case <-releaseSearch:
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{
				"title":       "Breaking.Bad.S01.2160p.WEB-DL",
				"indexer":     "DemoPT",
				"downloadUrl": "https://example.test/should-never-push.torrent",
				"size":        45000000000,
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

	createBody := bytes.NewBufferString(`{"id":"sub-ephemeral-1396","type":"电视剧","tmdbid":1396,"name":"Breaking Bad","season":1,"state":"R"}`)
	createRec := httptest.NewRecorder()
	mux.ServeHTTP(createRec, httptest.NewRequest(http.MethodPost, "/api/v1/subscribe/", createBody))
	if createRec.Code != http.StatusOK {
		t.Fatalf("create HTTP %d: %s", createRec.Code, createRec.Body.String())
	}

	select {
	case <-searchStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for async initial search to start")
	}

	// Delete subscription while initial search is in-flight.
	delRec := httptest.NewRecorder()
	mux.ServeHTTP(delRec, httptest.NewRequest(http.MethodDelete, "/api/v1/subscribe/sub-ephemeral-1396", nil))
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete HTTP %d: %s", delRec.Code, delRec.Body.String())
	}
	select {
	case <-reqCanceledCh:
	case <-time.After(3 * time.Second):
	}
	close(releaseSearch)
	svc.Shutdown()

	if !reqCanceled.Load() {
		t.Fatalf("expected in-flight indexer request context to be canceled on delete")
	}
	if len(qbState.added) != 0 {
		t.Fatalf("deleted subscription must NEVER push torrents, got %v", qbState.added)
	}
	var orphanCount int
	if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM sub_torrents WHERE sub_id = 'sub-ephemeral-1396'`).Scan(&orphanCount); err != nil {
		t.Fatalf("count sub_torrents: %v", err)
	}
	if orphanCount != 0 {
		t.Fatalf("expected 0 orphan sub_torrents rows, got %d", orphanCount)
	}
}

func TestPauseMidInitialSearchPreventsPushAndOffModeSkipsInitialSearch(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	pool := newTestPool(t)

	searchStarted := make(chan struct{}, 1)
	releaseSearch := make(chan struct{})
	var searchHits atomic.Int32
	prowlarr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		searchHits.Add(1)
		select {
		case searchStarted <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
			return
		case <-releaseSearch:
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{
				"title":       "PausedShow.S01.2160p.WEB-DL",
				"indexer":     "DemoPT",
				"downloadUrl": "https://example.test/paused-should-not-push.torrent",
				"size":        20000000000,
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

	createRec := httptest.NewRecorder()
	mux.ServeHTTP(createRec, httptest.NewRequest(http.MethodPost, "/api/v1/subscribe/",
		bytes.NewBufferString(`{"id":"sub-pause-race","type":"电视剧","name":"PausedShow","season":1,"state":"R"}`)))
	if createRec.Code != http.StatusOK {
		t.Fatalf("create HTTP %d", createRec.Code)
	}
	select {
	case <-searchStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for initial search")
	}

	pauseRec := httptest.NewRecorder()
	mux.ServeHTTP(pauseRec, httptest.NewRequest(http.MethodPut, "/api/v1/subscribe/status/sub-pause-race?state=S", nil))
	if pauseRec.Code != http.StatusOK {
		t.Fatalf("pause HTTP %d: %s", pauseRec.Code, pauseRec.Body.String())
	}
	close(releaseSearch)

	// Also verify SUBSCRIBE_MODE=off prevents initial search on brand new active subscription.
	_ = st.SetSetting(ctx, "SUBSCRIBE_MODE", "off")
	hitsBeforeOff := searchHits.Load()
	offRec := httptest.NewRecorder()
	mux.ServeHTTP(offRec, httptest.NewRequest(http.MethodPost, "/api/v1/subscribe/",
		bytes.NewBufferString(`{"id":"sub-mode-off","type":"电影","name":"OffModeFilm","state":"R"}`)))
	if offRec.Code != http.StatusOK {
		t.Fatalf("create off-mode HTTP %d", offRec.Code)
	}
	time.Sleep(100 * time.Millisecond)
	svc.Shutdown()

	if len(qbState.added) != 0 {
		t.Fatalf("paused subscription must not push torrents, got %v", qbState.added)
	}
	if searchHits.Load() != hitsBeforeOff {
		t.Fatalf("SUBSCRIBE_MODE=off must skip async initial search, got extra hits %d -> %d", hitsBeforeOff, searchHits.Load())
	}

	// Also verify direct SearchOne refuses to push when subscription is paused ("S").
	_, pushedWhilePaused, err := svc.SearchOne(ctx, Subscription{ID: "sub-pause-race", Type: "电视剧", Name: "PausedShow", Season: 1, State: "S"})
	if err != nil {
		t.Fatalf("SearchOne on paused sub: %v", err)
	}
	if pushedWhilePaused != 0 {
		t.Fatalf("SearchOne must not push for paused (state=S) subscription, got %d", pushedWhilePaused)
	}

	// Verify recordSubmittedTorrent refuses orphan inserts for non-existent subscriptions.
	svc.recordSubmittedTorrent(ctx, "sub-deleted-ghost", "Ghost.S01.2160p", "https://example.test/ghost.torrent")
	var ghostCount int
	_ = st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM sub_torrents WHERE sub_id = 'sub-deleted-ghost'`).Scan(&ghostCount)
	if ghostCount != 0 {
		t.Fatalf("recordSubmittedTorrent must refuse orphan insert for missing sub, got %d", ghostCount)
	}
	_ = strings.TrimSpace("")
}
