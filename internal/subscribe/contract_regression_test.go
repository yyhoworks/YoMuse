package subscribe

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yyhoworks/YoMuse/internal/auth"
	"github.com/yyhoworks/YoMuse/internal/downloader"
	"github.com/yyhoworks/YoMuse/internal/indexer"
	"github.com/yyhoworks/YoMuse/internal/mpcore"
	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestSubscribeEditBoolFieldsAnd15ExtendedFieldsRoundTrip(t *testing.T) {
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

	// H1 + H2: Simulate exact SubscribeEditDialog.vue PUT payload (boolean flags + 15+ extended fields).
	editPayload := `{
		"id": "sub-edit-1",
		"name": "测试剧集",
		"year": "2026",
		"type": "电视剧",
		"tmdbid": 8888,
		"season": 1,
		"total_episode": 12,
		"lack_episode": 4,
		"best_version": true,
		"best_version_full": false,
		"search_imdbid": true,
		"keyword": "Demo Show Alias",
		"include": "2160p|4K",
		"exclude": "CAM|TS",
		"quality": "WEB-DL",
		"resolution": "2160p",
		"effect": "HDR",
		"sites": [1, "site-2"],
		"downloader": "QB-Main",
		"custom_words": "WrongTitle => DemoShow",
		"media_category": "国漫",
		"filter_groups": ["4K优选组"],
		"episode_group": "epgrp-99",
		"start_episode": 3,
		"manual_total_episode": 16,
		"search_interval": 12,
		"save_path": "/media/tv",
		"state": "R"
	}`
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/v1/subscribe/", strings.NewReader(editPayload)))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on boolean edit payload, got %d: %s", rec.Code, rec.Body.String())
	}

	// Read back via GET and verify every extended field survived round-trip.
	getRec := httptest.NewRecorder()
	mux.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "/api/v1/subscribe/sub-edit-1", nil))
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET subscribe failed: %d %s", getRec.Code, getRec.Body.String())
	}
	var env struct {
		Success bool         `json:"success"`
		Data    Subscription `json:"data"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode GET response: %v", err)
	}
	got := env.Data
	if got.BestVersion != 1 || got.BestVersionFull != 0 || got.SearchIMDbID != 1 {
		t.Fatalf("unexpected bool/int flags: best=%d full=%d imdb=%d", got.BestVersion, got.BestVersionFull, got.SearchIMDbID)
	}
	if got.Keyword != "Demo Show Alias" || got.Include != "2160p|4K" || got.Exclude != "CAM|TS" ||
		got.Quality != "WEB-DL" || got.Resolution != "2160p" || got.Effect != "HDR" ||
		got.Downloader != "QB-Main" || got.CustomWords != "WrongTitle => DemoShow" ||
		got.MediaCategory != "国漫" || got.EpisodeGroup != "epgrp-99" ||
		got.StartEpisode != 3 || got.ManualTotalEpisode != 16 ||
		got.SearchInterval == nil || *got.SearchInterval != 12 ||
		len(got.FilterGroups) != 1 || got.FilterGroups[0] != "4K优选组" ||
		len(got.Sites) != 2 {
		t.Fatalf("extended fields lost on round-trip: %+v", got)
	}

	// H1: Malformed JSON must report format error, NOT "订阅标题不能为空".
	badRec := httptest.NewRecorder()
	mux.ServeHTTP(badRec, httptest.NewRequest(http.MethodPut, "/api/v1/subscribe/", strings.NewReader(`{"name":"X","tmdbid":"not-a-num"}`)))
	if badRec.Code != http.StatusBadRequest || strings.Contains(badRec.Body.String(), "订阅标题不能为空") {
		t.Fatalf("expected specific decode error, got %d: %s", badRec.Code, badRec.Body.String())
	}

	// Resetting a subscription with start_episode=3 and manual_total_episode=16 sets lack_episode=14 (16-3+1).
	resetRec := httptest.NewRecorder()
	mux.ServeHTTP(resetRec, httptest.NewRequest(http.MethodPost, "/api/v1/subscribe/reset/sub-edit-1", nil))
	if resetRec.Code != http.StatusOK {
		t.Fatalf("reset failed: %d %s", resetRec.Code, resetRec.Body.String())
	}
	afterReset, _ := svc.GetByID(ctx, "sub-edit-1")
	if afterReset.LackEpisode != 14 {
		t.Fatalf("expected lack_episode=14 after reset with start_episode=3 & manual_total=16, got %d", afterReset.LackEpisode)
	}
}

func TestMovieSeasonSerializesNullNotZero(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	svc := New(st, nil, nil)
	defer svc.Shutdown()
	movie, err := svc.Save(ctx, Subscription{ID: "sub-mov-1", Type: "电影", Name: "Demo Movie", TmdbID: 101, State: "R"})
	if err != nil {
		t.Fatalf("save movie: %v", err)
	}
	rawMovie, _ := json.Marshal(movie)
	if !bytes.Contains(rawMovie, []byte(`"season":null`)) {
		t.Fatalf("M2: expected movie season serialized as null, got: %s", string(rawMovie))
	}

	tvSpec, err := svc.Save(ctx, Subscription{ID: "sub-tv-s0", Type: "电视剧", Name: "Demo Special", TmdbID: 102, Season: 0, State: "R"})
	if err != nil {
		t.Fatalf("save tv special: %v", err)
	}
	rawTV, _ := json.Marshal(tvSpec)
	if !bytes.Contains(rawTV, []byte(`"season":0`)) {
		t.Fatalf("expected TV specials season serialized as 0, got: %s", string(rawTV))
	}
}

func TestCalendarContractWithAndWithoutTMDB(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	svc := New(st, nil, nil)
	defer svc.Shutdown()
	_, _ = svc.Save(ctx, Subscription{ID: "sub-cal-tv", Type: "电视剧", Name: "CalShow", TmdbID: 555, Season: 1, TotalEpisode: 10, State: "R"})

	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	// 1. Without TMDB schedule provider: must STILL return items[].{subscribe, date, episodes: []}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/subscribe/calendar", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("calendar offline failed: %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			Total int `json:"total"`
			Items []struct {
				Date      string `json:"date"`
				Subscribe struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"subscribe"`
				Episodes []struct {
					EpisodeNumber int    `json:"episode_number"`
					Name          string `json:"name"`
				} `json:"episodes"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode calendar: %v", err)
	}
	if resp.Data.Total != 1 || len(resp.Data.Items) != 1 || resp.Data.Items[0].Subscribe.ID != "sub-cal-tv" || resp.Data.Items[0].Episodes == nil {
		t.Fatalf("H5: unexpected offline calendar shape: %s", rec.Body.String())
	}

	// 2. With TMDB schedule provider: episodes grouped by air date and window filtered.
	svc.SetScheduleProvider(func(_ context.Context, _ string, _ int, _ int) (MediaSchedule, error) {
		return MediaSchedule{
			MediaType: "电视剧", TmdbID: 555, Season: 1, TotalEpisodes: 2,
			Episodes: []ScheduleEpisode{
				{EpisodeNumber: 1, Name: "Pilot", AirDate: "2026-12-20", Runtime: 48},
				{EpisodeNumber: 2, Name: "Second", AirDate: "2026-12-20", Runtime: 45},
				{EpisodeNumber: 3, Name: "OutOfWindow", AirDate: "2027-02-01", Runtime: 45},
			},
		}, nil
	})
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/api/v1/subscribe/calendar?start=2026-12-01&end=2026-12-31&page=1&count=50", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("calendar TMDB failed: %d %s", rec2.Code, rec2.Body.String())
	}
	resp.Data.Items = nil
	if err := json.Unmarshal(rec2.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode calendar TMDB: %v", err)
	}
	if resp.Data.Total != 1 || len(resp.Data.Items) != 1 || resp.Data.Items[0].Date != "2026-12-20" || len(resp.Data.Items[0].Episodes) != 2 {
		t.Fatalf("H5: expected 1 grouped day with 2 episodes in window, got: %s", rec2.Body.String())
	}
}

func TestSubscribeFilterRuleGroupsKeyAndConstraints(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	wasmPath := filepath.Join("..", "..", "dist", "mp_core_wasm.wasm")
	pool, err := mpcore.NewPoolFromFile(ctx, wasmPath, 1)
	if err != nil {
		t.Skipf("wasm unavailable: %v", err)
	}
	defer pool.Close(ctx)

	// H3: WebUI writes SubscribeFilterRuleGroups (NOT SubscribeFilterRules).
	_ = st.SetSetting(ctx, "FilterRuleGroups", `[{"name":"4K组","rule_string":"4K"}]`)
	_ = st.SetSetting(ctx, "SubscribeFilterRuleGroups", `["4K组"]`)

	idx := indexer.New(st, pool)
	svc := New(st, idx, nil)
	defer svc.Shutdown()

	sub := Subscription{
		ID:      "sub-rule-1",
		Type:    "电影",
		Name:    "DemoFilm",
		State:   "R",
		Exclude: "CAM",
		Effect:  "HDR",
	}
	candidates := []indexer.SearchResult{
		{Title: "DemoFilm.2026.1080p.WEB-DL.HDR-DemoGrp", Size: 4e9},
		{Title: "DemoFilm.2026.2160p.WEB-DL.CAM.HDR-DemoGrp", Size: 10e9},
		{Title: "DemoFilm.2026.2160p.WEB-DL.HDR-DemoGrp", Size: 12e9},
	}
	got, err := svc.filterAndSortCandidates(ctx, sub, candidates)
	if err != nil {
		t.Fatalf("filterAndSortCandidates: %v", err)
	}
	if len(got) != 1 || got[0].Title != candidates[2].Title {
		t.Fatalf("H3: expected only 2160p HDR non-CAM via SubscribeFilterRuleGroups, got %+v", got)
	}
}

func TestSubscribeRefreshNonOverlappingSingleFlight(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	var rssHits atomic.Int32
	fetched := make(chan struct{}, 1)
	gate := make(chan struct{})
	rssSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if rssHits.Add(1) == 1 {
			fetched <- struct{}{}
		}
		<-gate
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<rss version="2.0"><channel></channel></rss>`))
	}))
	defer rssSrv.Close()

	_, _ = st.DB().ExecContext(ctx, `INSERT INTO sites(id, name, rss_url, enabled) VALUES ('site-1', 'DemoRSS', ?, 1)`, rssSrv.URL)

	idx := indexer.New(st, nil)
	dl := downloader.New(st)
	svc := New(st, idx, dl)
	defer svc.Shutdown()
	_, _ = svc.Save(ctx, Subscription{ID: "sub-rf-1", Type: "电影", Name: "OverlapFilm", State: "R"})

	authSvc, err := auth.New(ctx, st)
	if err != nil {
		t.Fatalf("auth.New: %v", err)
	}
	token := authSvc.IssueToken("admin")

	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)
	handler := authSvc.Middleware(mux)

	var wg sync.WaitGroup
	var startedCount atomic.Int32
	var skippedCount atomic.Int32
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/subscribe/refresh", nil)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Errorf("refresh returned %d: %s", rec.Code, rec.Body.String())
				return
			}
			if strings.Contains(rec.Body.String(), `"started":true`) {
				startedCount.Add(1)
			}
			if strings.Contains(rec.Body.String(), `"skipped":true`) {
				skippedCount.Add(1)
			}
		}()
	}
	wg.Wait()
	select {
	case <-fetched:
	case <-time.After(3 * time.Second):
		t.Fatal("M1: timed out waiting for background RSS refresh to start")
	}
	close(gate)
	svc.Shutdown()

	if startedCount.Load() != 1 || skippedCount.Load() != 5 {
		t.Fatalf("M1: expected 1 started + 5 skipped across 6 concurrent refreshes, got started=%d skipped=%d", startedCount.Load(), skippedCount.Load())
	}
	if rssHits.Load() != 1 {
		t.Fatalf("M1: expected exactly 1 RSS fetch across 6 concurrent refreshes, got %d", rssHits.Load())
	}
	_ = time.Second
}

func TestSubscribeScheduleIntervalsAndLocalExistsSearch(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(tmp, "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	svc := New(st, nil, nil)
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	// 1. SUBSCRIBE_RSS_INTERVAL & SUBSCRIBE_MODE control NextRSSPollRun.
	_ = st.SetSetting(ctx, "SUBSCRIBE_MODE", "rss")
	_ = st.SetSetting(ctx, "SUBSCRIBE_RSS_INTERVAL", "45")
	if got := svc.NextRSSPollRun(ctx, now); !got.Equal(now.Add(45 * time.Minute)) {
		t.Fatalf("expected 45m RSS interval, got %v", got.Sub(now))
	}
	_ = st.SetSetting(ctx, "SUBSCRIBE_MODE", "off")
	if got := svc.NextRSSPollRun(ctx, now); !got.IsZero() {
		t.Fatalf("expected disabled RSS poll when SUBSCRIBE_MODE=off, got %v", got)
	}

	// 2. SUBSCRIBE_SEARCH & SUBSCRIBE_SEARCH_INTERVAL control NextSubscribeSearchRun.
	if got := svc.NextSubscribeSearchRun(ctx, now); !got.IsZero() {
		t.Fatalf("expected subscribe_search disabled by default, got %v", got)
	}
	_ = st.SetSetting(ctx, "SUBSCRIBE_SEARCH", "true")
	_ = st.SetSetting(ctx, "SUBSCRIBE_SEARCH_INTERVAL", "72")
	if got := svc.NextSubscribeSearchRun(ctx, now); !got.Equal(now.Add(72 * time.Hour)) {
		t.Fatalf("expected 72h search interval, got %v", got.Sub(now))
	}

	// 3. LOCAL_EXISTS_SEARCH detects existing local movies and TV episodes.
	libDir := filepath.Join(tmp, "library")
	tvDir := filepath.Join(libDir, "三体 (2024)", "Season 01")
	movieDir := filepath.Join(libDir, "流浪地球 (2019)")
	if err := os.MkdirAll(tvDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(movieDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tvDir, "三体.S01E01.2160p.mkv"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(movieDir, "流浪地球.2019.2160p.mkv"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	dirsJSON, _ := json.Marshal([]map[string]any{
		{"name": "Lib", "storage": "local", "library_storage": "local", "library_path": libDir},
	})
	_ = st.SetSetting(ctx, "Directories", string(dirsJSON))

	// When disabled, scan returns nothing.
	if mExists, eps := svc.scanLocalExistingMedia(ctx, Subscription{Type: "电影", Name: "流浪地球", Year: "2019"}); mExists || len(eps) != 0 {
		t.Fatalf("expected scan skipped when LOCAL_EXISTS_SEARCH=false")
	}
	// When enabled, detects both movie and TV S01E01, and does NOT confuse "Alien" with "Alien 3".
	alien3Dir := filepath.Join(libDir, "Alien 3 (1992)")
	if err := os.MkdirAll(alien3Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(alien3Dir, "Alien.3.1992.2160p.mkv"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	localScanMu.Lock()
	localScanCache = map[string]localScanSnapshot{}
	localScanMu.Unlock()

	_ = st.SetSetting(ctx, "LOCAL_EXISTS_SEARCH", "true")
	if mExists, _ := svc.scanLocalExistingMedia(ctx, Subscription{Type: "电影", Name: "流浪地球", Year: "2019"}); !mExists {
		t.Fatalf("expected local movie detected when LOCAL_EXISTS_SEARCH=true")
	}
	if mExists, _ := svc.scanLocalExistingMedia(ctx, Subscription{Type: "电影", Name: "Alien", Year: ""}); mExists {
		t.Fatalf("expected Alien NOT falsely matched by Alien 3")
	}
	if _, eps := svc.scanLocalExistingMedia(ctx, Subscription{Type: "电视剧", Name: "三体", Season: 1}); !eps[1] {
		t.Fatalf("expected local TV S01E01 detected, got %+v", eps)
	}
}

func TestNewTVSubscriptionAutoBackfillsTotalEpisode(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	svc := New(st, nil, nil)
	svc.SetScheduleProvider(func(_ context.Context, mediaType string, tmdbID, season int) (MediaSchedule, error) {
		if mediaType == "电视剧" && tmdbID == 4242 && season == 1 {
			return MediaSchedule{TotalEpisodes: 16}, nil
		}
		return MediaSchedule{}, nil
	})
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	body := `{"name":"AutoFillShow","type":"电视剧","tmdbid":4242,"season":1}`
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/subscribe/", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST subscribe failed: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"total_episode":16`) || !strings.Contains(rec.Body.String(), `"lack_episode":16`) {
		t.Fatalf("expected auto-backfilled total_episode=16 & lack_episode=16, got %s", rec.Body.String())
	}
}
