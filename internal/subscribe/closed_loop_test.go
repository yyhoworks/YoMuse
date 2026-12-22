package subscribe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/downloader"
	"github.com/yyhoworks/YoMuse/internal/indexer"
	"github.com/yyhoworks/YoMuse/internal/mpcore"
	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestSubscribeClosedLoopFilterPlusSortMultiEpAndLackClosure(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	wasmPath := filepath.Join("..", "..", "dist", "mp_core_wasm.wasm")
	pool, err := mpcore.NewPoolFromFile(ctx, wasmPath, 2)
	if err != nil {
		t.Fatalf("load wasm pool: %v", err)
	}
	defer pool.Close(ctx)

	// Configure BOTH a WASM filter rule AND TorrentsPriority ("seeder") — previously mutually exclusive!
	_ = st.SetSetting(ctx, "CustomFilterRules", `[{"id":"4K","name":"4K","include":"2160p"}]`)
	_ = st.SetSetting(ctx, "SubscribeFilterRules", `["4K"]`)
	_ = st.SetSetting(ctx, "TorrentsPriority", `["seeder"]`)

	var queriedKeywords []string
	prowlarr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		queriedKeywords = append(queriedKeywords, q)
		switch {
		case strings.Contains(q, "Three Body"):
			// Return multiple episodes + competing E01 seeders + a 1080p torrent that MUST be filtered out.
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"title": "Three.Body.S01E01.1080p.WEB-DL", "guid": "g0", "downloadUrl": "https://example.test/e01-1080.torrent", "indexer": "DemoPT", "size": 2e9, "seeders": 999},
				{"title": "Three.Body.S01E01.2160p.LowSeed", "guid": "g1", "downloadUrl": "https://example.test/e01-low.torrent", "indexer": "DemoPT", "size": 5e9, "seeders": 10},
				{"title": "Three.Body.S01E01.2160p.HighSeed", "guid": "g2", "downloadUrl": "https://example.test/e01-high.torrent", "indexer": "DemoPT", "size": 5e9, "seeders": 250},
				{"title": "Three.Body.S01E02.2160p.WEB-DL", "guid": "g3", "downloadUrl": "https://example.test/e02.torrent", "indexer": "DemoPT", "size": 5e9, "seeders": 120},
			})
		default:
			_ = json.NewEncoder(w).Encode([]any{})
		}
	}))
	defer prowlarr.Close()
	_ = st.SetSetting(ctx, "PROWLARR_HOST", prowlarr.URL)
	_ = st.SetSetting(ctx, "PROWLARR_API_KEY", "pk")

	var pushedURLs []string
	qbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			_ = json.NewEncoder(w).Encode([]any{})
		case "/api/v2/torrents/add":
			_ = r.ParseForm()
			pushedURLs = append(pushedURLs, r.FormValue("urls"))
			_, _ = w.Write([]byte("Ok."))
		default:
			http.NotFound(w, r)
		}
	}))
	defer qbSrv.Close()
	_ = st.SetSetting(ctx, "QB_HOST", qbSrv.URL)

	idxSvc := indexer.New(st, pool)
	dlSvc := downloader.New(st)
	subSvc := New(st, idxSvc, dlSvc)
	subSvc.SetAltTitleProvider(func(_ context.Context, _ string, tmdbID int) (string, string) {
		if tmdbID == 9988 {
			return "Three Body", "tt13016388"
		}
		return "", ""
	})

	// Create TV subscription (S01, total=2, lack=2, best_version=1 for wash promotion test).
	sub := Subscription{
		ID:           "sub-threebody-s1",
		Type:         "电视剧",
		TmdbID:       9988,
		Name:         "三体",
		Year:         "2024",
		Season:       1,
		TotalEpisode: 2,
		LackEpisode:  2,
		BestVersion:  1,
		State:        "R",
	}
	if _, err := subSvc.Save(ctx, sub); err != nil {
		t.Fatalf("Save subscription: %v", err)
	}

	// 1. SearchOne searches Chinese name + English original title + IMDb ID, filters 1080p out,
	//    sorts E01 by seeder (HighSeed before LowSeed), and pushes BOTH E01 and E02 in ONE cycle!
	_, pushed, err := subSvc.SearchOne(ctx, sub)
	if err != nil {
		t.Fatalf("SearchOne: %v", err)
	}
	if pushed != 2 {
		t.Fatalf("expected 2 non-overlapping episodes pushed in one cycle, got %d (urls=%v)", pushed, pushedURLs)
	}
	if pushedURLs[0] != "https://example.test/e01-high.torrent" || pushedURLs[1] != "https://example.test/e02.torrent" {
		t.Fatalf("expected E01 HighSeed + E02 (filter+sort BOTH active), got %v", pushedURLs)
	}
	if len(queriedKeywords) < 3 {
		t.Fatalf("expected primary + original title + IMDb queries, got %v", queriedKeywords)
	}

	// 2. Simulate Episode 1 and Episode 2 organized into transfer_history -> lack_episode closes 2 -> 1 -> 0!
	_, _ = st.DB().ExecContext(ctx, `INSERT INTO transfer_history(src_path, dest_path, mode, media_type, title, year, tmdb_id, season, episode, status) VALUES ('/dl/e1.mkv','/lib/e1.mkv','link','电视剧','三体','2024',9988,1,1,1)`)
	subSvc.SyncLackEpisodesOnTransfer(ctx, 9988, "电视剧", 1, 1, "三体")
	afterEp1, _ := subSvc.GetByID(ctx, sub.ID)
	if afterEp1.LackEpisode != 1 {
		t.Fatalf("expected lack_episode=1 after E01 transfer, got %d", afterEp1.LackEpisode)
	}

	_, _ = st.DB().ExecContext(ctx, `INSERT INTO transfer_history(src_path, dest_path, mode, media_type, title, year, tmdb_id, season, episode, status) VALUES ('/dl/e2.mkv','/lib/e2.mkv','link','电视剧','三体','2024',9988,1,2,1)`)
	subSvc.SyncLackEpisodesOnTransfer(ctx, 9988, "电视剧", 1, 2, "三体")
	afterEp2, _ := subSvc.GetByID(ctx, sub.ID)
	if afterEp2.LackEpisode != 0 {
		t.Fatalf("expected lack_episode=0 after E02 transfer, got %d", afterEp2.LackEpisode)
	}

	// 3. Subscribe Guard v2 now sees lack_episode == 0 and automatically promotes to full-season wash!
	summary, err := subSvc.RunGuardAnalysis(ctx, false, nil)
	if err != nil {
		t.Fatalf("RunGuardAnalysis: %v", err)
	}
	if summary.Promoted != 1 {
		t.Fatalf("expected guard v2 to auto-promote full season once lack_episode==0, got %+v", summary)
	}
	finalSub, _ := subSvc.GetByID(ctx, sub.ID)
	if !finalSub.Promoted {
		t.Fatalf("expected subscription promoted=true in DB")
	}

	// 4. Short title RSS matching must reject unrelated substring false-positives.
	shortSub := Subscription{Name: "Up", Type: "电影"}
	if matchesSubscriptionRSS(shortSub, indexer.SearchResult{Title: "Startup.S01E01.1080p.mkv"}, mpcore.MetaResult{ENName: "Startup"}, true) {
		t.Fatalf("short title 'Up' must NOT match 'Startup'")
	}
	shortCN := Subscription{Name: "风", Type: "电影"}
	if matchesSubscriptionRSS(shortCN, indexer.SearchResult{Title: "风暴.2025.2160p.mkv"}, mpcore.MetaResult{CNName: "风暴"}, true) {
		t.Fatalf("short title '风' must NOT match '风暴'")
	}
	if !matchesSubscriptionRSS(shortSub, indexer.SearchResult{Title: "Up.2009.2160p.UHD.BluRay.mkv"}, mpcore.MetaResult{ENName: "Up"}, true) {
		t.Fatalf("exact title 'Up' should match 'Up.2009.2160p'")
	}

	// 5. Partially overlapping episode packs (E01-E03 + E03-E04) must NOT both be selected in one cycle.
	overlapBatch := subSvc.selectNonOverlappingBatch(ctx, Subscription{Type: "电视剧", TotalEpisode: 10, LackEpisode: 10}, []indexer.SearchResult{
		{Title: "DemoShow.S01E01-E03.2160p", Enclosure: "https://example.test/1-3.torrent"},
		{Title: "DemoShow.S01E03-E04.2160p", Enclosure: "https://example.test/3-4.torrent"},
		{Title: "DemoShow.S01E05.2160p", Enclosure: "https://example.test/5.torrent"},
	}, 10)
	if len(overlapBatch) != 2 || overlapBatch[0].Title != "DemoShow.S01E01-E03.2160p" || overlapBatch[1].Title != "DemoShow.S01E05.2160p" {
		t.Fatalf("expected overlapping E03-E04 pack skipped, got %+v", overlapBatch)
	}
}
