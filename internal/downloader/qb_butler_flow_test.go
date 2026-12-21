package downloader

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yyhoworks/YoMuse/internal/store"
)

type stubSiteProvider struct {
	entries []SiteDirectoryEntry
	creds   map[string]*SiteCreds
}

func (p *stubSiteProvider) ListDirectoryEntries(_ context.Context) ([]SiteDirectoryEntry, error) {
	return p.entries, nil
}

func (p *stubSiteProvider) ResolveSiteCreds(_ context.Context, domain, name string) (*SiteCreds, bool) {
	if c, ok := p.creds[strings.ToLower(strings.TrimSpace(domain))]; ok {
		return c, true
	}
	if c, ok := p.creds[strings.ToLower(strings.TrimSpace(name))]; ok {
		return c, true
	}
	return nil, false
}

func TestButlerEndToEndCleanTagsAndSiteVerify(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	var mu sync.Mutex
	deletedHashes := []string{}
	addedTags := map[string]string{}
	deletedGlobalTags := []string{}

	nowUnix := time.Now().Unix()
	torrents := []Torrent{
		{
			Hash:         "aaa111",
			Name:         "Normal.Movie.2026",
			State:        "uploading",
			Progress:     1,
			SeedingTime:  40 * 60,
			CompletionOn: nowUnix - 40*60,
			Tags:         "YoMuse",
			Tracker:      "https://tracker.demo-normal.example.test/announce",
		},
		{
			Hash:         "bbb222",
			Name:         "HR.Protected.Show",
			State:        "uploading",
			Progress:     1,
			SeedingTime:  10 * 3600,
			CompletionOn: nowUnix - 10*3600,
			Tags:         "YoMuse",
			Tracker:      "https://tracker.demo-hr.example.test/announce",
		},
		{
			Hash:         "ccc333",
			Name:         "HR.Matured.SiteBlocked",
			State:        "uploading",
			Progress:     1,
			SeedingTime:  200 * 3600,
			CompletionOn: nowUnix - 200*3600,
			Tags:         "YoMuse,H&R",
			Tracker:      "https://tracker.demo-hr.example.test/announce",
		},
	}

	qbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			_ = json.NewEncoder(w).Encode(torrents)
		case "/api/v2/torrents/trackers":
			h := r.URL.Query().Get("hash")
			for _, tr := range torrents {
				if tr.Hash == h {
					_ = json.NewEncoder(w).Encode([]qbTrackerItem{{URL: tr.Tracker}})
					return
				}
			}
			_ = json.NewEncoder(w).Encode([]qbTrackerItem{})
		case "/api/v2/torrents/addTags":
			_ = r.ParseForm()
			addedTags[r.FormValue("hashes")] = r.FormValue("tags")
			w.WriteHeader(http.StatusOK)
		case "/api/v2/torrents/delete":
			_ = r.ParseForm()
			deletedHashes = append(deletedHashes, strings.Split(r.FormValue("hashes"), "|")...)
			w.WriteHeader(http.StatusOK)
		case "/api/v2/torrents/tags":
			_ = json.NewEncoder(w).Encode([]string{"YoMuse", "H&R", "OrphanOldSite"})
		case "/api/v2/torrents/deleteTags":
			_ = r.ParseForm()
			deletedGlobalTags = append(deletedGlobalTags, strings.Split(r.FormValue("tags"), ",")...)
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer qbSrv.Close()

	_ = st.SetSetting(ctx, "QB_HOST", qbSrv.URL)
	_ = st.SetSetting(ctx, "QB_USER", "demo")
	_ = st.SetSetting(ctx, "QB_PASSWORD", "demo")

	svc := New(st)
	svc.SetSiteProvider(&stubSiteProvider{
		entries: []SiteDirectoryEntry{
			{ID: "1", Name: "DemoHR", Domain: "demo-hr.example.test", URL: "https://demo-hr.example.test", IsNexusPHP: true, HasCookie: true, IsActive: true},
			{ID: "2", Name: "DemoNormal", Domain: "demo-normal.example.test", URL: "https://demo-normal.example.test", IsNexusPHP: true, HasCookie: true, IsActive: true},
		},
		creds: map[string]*SiteCreds{
			"demo-hr.example.test": {Domain: "demo-hr.example.test", Name: "DemoHR", URL: "https://demo-hr.example.test", Cookie: "sid=demo"},
		},
	})
	// Seed HR record for ccc333 so VerifyBeforeClean can check torrent_id #5555.
	svc.saveHRRecordsUnlocked(ctx, map[string]HRRecord{
		"ccc333": {Key: "ccc333", Hash: "ccc333", TorrentID: "5555", SiteDomain: "demo-hr.example.test", SiteName: "DemoHR", HRPageMode: "myhr"},
	})
	// Stub site HTTP response: torrent #5555 is still inspecting on site myhr.php.
	svc.siteVerifier().httpGet = func(_ context.Context, targetURL string, _ *SiteCreds) (int, string, string, error) {
		if strings.Contains(targetURL, "hrtype=1") {
			return 200, "", padHTML(`<table id="outer"><tr><th>HR编号</th><th>种子名称</th></tr><tr><td>1</td><td><a href="details.php?id=5555">Still Inspecting</a></td></tr></table>`), nil
		}
		return 200, "", padHTML(`<table id="outer"><tr><th>HR编号</th><th>种子名称</th></tr></table>`), nil
	}

	hrOn := true
	autoTagOn := true
	pol := AutoCleanPolicy{
		Enabled:                 true,
		MPOnly:                  true,
		SkipPaused:              true,
		RequireTransferred:      false,
		ExcludeTags:             []string{"keep"},
		MaxDeletePerRun:         50,
		AfterCompleteMinutes:    30,
		HREnabled:               &hrOn,
		HRAutoTag:               &autoTagOn,
		HRTags:                  []string{"H&R", "HR"},
		DefaultHRHours:          168,
		HRBufferHours:           6,
		HRSiteRules:             "demo-hr.example.test | 72h",
		SiteTagEnabled:          true,
		SiteTagPrefix:           "PT-",
		CleanUnusedTags:         true,
		HRSiteVerifyBeforeClean: true,
		DryRun:                  false,
	}

	rep, err := svc.RunAutoClean(ctx, pol)
	if err != nil {
		t.Fatalf("RunAutoClean failed: %v", err)
	}
	// Only aaa111 (normal) should be deleted; bbb222 is seeding HR; ccc333 is blocked by site myhr.php!
	if rep.Deleted != 1 || len(deletedHashes) != 1 || deletedHashes[0] != "aaa111" {
		t.Fatalf("expected only aaa111 deleted, got rep=%+v deleted=%v", rep, deletedHashes)
	}
	if rep.SiteBlocked != 1 {
		t.Fatalf("expected 1 site-blocked HR candidate, got %d", rep.SiteBlocked)
	}
	// bbb222 should receive H&R auto-tag + PT-DemoHR site tag; aaa111 (to be deleted) must not be tagged.
	if addedTags["bbb222"] == "" {
		t.Fatalf("expected backfill tags on bbb222, got %+v", addedTags)
	}
	if _, taggedDeleted := addedTags["aaa111"]; taggedDeleted {
		t.Fatalf("must not wastefully tag candidate queued for deletion")
	}
	// OrphanOldSite should be cleaned up while YoMuse and H&R are preserved.
	if rep.UnusedTagsRemoved != 1 || len(deletedGlobalTags) != 1 || deletedGlobalTags[0] != "OrphanOldSite" {
		t.Fatalf("expected OrphanOldSite cleaned, got removed=%d tags=%v", rep.UnusedTagsRemoved, deletedGlobalTags)
	}
	// Verify watchlist and clean history persisted.
	wl := svc.loadWatchlist(ctx)
	if wl.Total != 2 {
		t.Fatalf("expected 2 watchlist items (bbb222 seeding + ccc333 site_block), got %d (%+v)", wl.Total, wl.Items)
	}
	if wl.Items[0].StatusKey != "site_block" {
		t.Fatalf("expected site_block item sorted first, got %+v", wl.Items[0])
	}
	hist := svc.loadCleanHistory(ctx)
	if len(hist) != 1 || hist[0].Name != "Normal.Movie.2026" {
		t.Fatalf("expected 1 real clean history entry, got %+v", hist)
	}

	// Verify GET /api/v1/download/butler/status endpoint contract.
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/download/butler/status", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status endpoint returned %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"site_blocked_count":1`) || !strings.Contains(rec.Body.String(), `"recent_cleaned_count":1`) {
		t.Fatalf("unexpected status payload: %s", rec.Body.String())
	}
}

func TestDetailVerifyHookOutcomes(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "detail.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	svc := New(st)
	svc.SetSiteProvider(&stubSiteProvider{
		creds: map[string]*SiteCreds{
			"demo-a.example.test": {Domain: "demo-a.example.test", Name: "DemoPT-A", URL: "https://demo-a.example.test", Cookie: "sid=ok"},
		},
	})

	htmlByURL := map[string]string{
		"https://demo-a.example.test/details.php?id=101": padHTML(`<table id="outer"><tr><td><h1>Movie <span class="circle-text">H3</span></h1><table><tr><td class="rowhead">下载</td><td class="rowfollow"><a href="download.php?id=101">a.torrent</a></td></tr></table></td></tr></table>`),
		"https://demo-a.example.test/details.php?id=102": padHTML(`<table id="outer"><tr><td><h1>Clean Movie</h1><table><tr><td class="rowhead">下载</td><td class="rowfollow"><a href="download.php?id=102">b.torrent</a></td></tr></table></td></tr></table>`),
		"https://demo-a.example.test/details.php?id=103": padHTML(`<title>Just a moment...</title><div class="cf-browser-verification">Checking</div>`),
	}
	svc.siteVerifier().httpGet = func(_ context.Context, targetURL string, _ *SiteCreds) (int, string, string, error) {
		return 200, "", htmlByURL[targetURL], nil
	}

	autoTagOff := false
	pol := AutoCleanPolicy{HRDetailVerifyEnabled: true, HRAutoTag: &autoTagOff}

	// 1. H3 -> persisted with 72h requirement & DetailVerifying cleared.
	k1 := "pending:demo-a.example.test:101"
	r1 := HRRecord{Key: k1, TorrentID: "101", PageURL: "https://demo-a.example.test/details.php?id=101", SiteDomain: "demo-a.example.test", SiteName: "DemoPT-A", DetailVerifying: true}
	svc.saveHRRecordsUnlocked(ctx, map[string]HRRecord{k1: r1})
	svc.runAsyncDetailVerify(ctx, k1, r1, pol)
	recs := svc.loadHRRecordsUnlocked(ctx)
	if got, ok := recs[k1]; !ok || got.DetailStatus != "hr" || got.DetailVerifying || got.RequiredSeedHours == nil || *got.RequiredSeedHours != 72 {
		t.Fatalf("expected hr 72h record persisted, got %+v", recs)
	}

	// 2. Clean non_hr (ExplicitHR=false) -> temporary protection lock removed completely.
	k2 := "pending:demo-a.example.test:102"
	r2 := HRRecord{Key: k2, TorrentID: "102", PageURL: "https://demo-a.example.test/details.php?id=102", SiteDomain: "demo-a.example.test", SiteName: "DemoPT-A", DetailVerifying: true, ExplicitHR: false}
	svc.saveHRRecordsUnlocked(ctx, map[string]HRRecord{k2: r2})
	svc.runAsyncDetailVerify(ctx, k2, r2, pol)
	recs2 := svc.loadHRRecordsUnlocked(ctx)
	if _, stillExists := recs2[k2]; stillExists {
		t.Fatalf("expected verified non_hr record to be cleared, got %+v", recs2)
	}

	// 3. CF challenge error -> fail-closed protective record retained!
	k3 := "pending:demo-a.example.test:103"
	r3 := HRRecord{Key: k3, TorrentID: "103", PageURL: "https://demo-a.example.test/details.php?id=103", SiteDomain: "demo-a.example.test", SiteName: "DemoPT-A", DetailVerifying: true}
	svc.saveHRRecordsUnlocked(ctx, map[string]HRRecord{k3: r3})
	svc.runAsyncDetailVerify(ctx, k3, r3, pol)
	recs3 := svc.loadHRRecordsUnlocked(ctx)
	if got, ok := recs3[k3]; !ok || got.DetailStatus != "error" || got.DetailVerifying {
		t.Fatalf("expected fail-closed error record retained, got %+v", recs3)
	}
}

func TestMatchPendingRecordToTorrentFailClosedGuards(t *testing.T) {
	now := int64(1_700_000_000)
	torrents := []Torrent{
		{Hash: "aaa111", Name: "Dune.Part.Two.2024.2160p", Tracker: "https://demo-a.example.test/announce", Tags: "YOMUSE,DemoPT-A", AddedOn: now + 5},
		{Hash: "bbb222", Name: "Dune.Part.Two.2024.2160p", Tracker: "https://demo-a.example.test/announce", Tags: "YOMUSE,DemoPT-A", AddedOn: now + 8},
		{Hash: "ccc333", Name: "Unique.Show.S01E01.2160p", Tracker: "https://demo-a.example.test/announce", Tags: "YOMUSE,DemoPT-A", AddedOn: now + 10},
	}

	// Missing title must NEVER bind purely by site domain.
	if got := matchPendingRecordToTorrent(HRRecord{SiteDomain: "demo-a.example.test", SiteName: "DemoPT-A", AddedAt: now}, torrents); got != "" {
		t.Fatalf("expected empty hash when title is missing, got %q", got)
	}

	// Tied/ambiguous candidates on the same site must fail closed and stay pending.
	if got := matchPendingRecordToTorrent(HRRecord{Title: "Dune.Part.Two.2024.2160p", SiteDomain: "demo-a.example.test", SiteName: "DemoPT-A", AddedAt: now}, torrents); got != "" {
		t.Fatalf("expected empty hash on tied candidates, got %q", got)
	}

	// Explicit tracker mismatch must not bind even if title matches.
	if got := matchPendingRecordToTorrent(HRRecord{Title: "Unique.Show.S01E01.2160p", SiteDomain: "other-site.example.test", AddedAt: now}, torrents); got != "" {
		t.Fatalf("expected empty hash on tracker domain mismatch, got %q", got)
	}

	// Unique candidate matching site + title binds cleanly.
	if got := matchPendingRecordToTorrent(HRRecord{Title: "Unique.Show.S01E01.2160p", SiteDomain: "demo-a.example.test", SiteName: "DemoPT-A", AddedAt: now}, torrents); got != "ccc333" {
		t.Fatalf("expected ccc333 for unique match, got %q", got)
	}
}
