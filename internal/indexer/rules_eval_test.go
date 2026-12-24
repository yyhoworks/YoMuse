package indexer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/mpcore"
	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestCustomFilterRulesArrayAndRuleGroupExpansion(t *testing.T) {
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

	// Store custom rule using standard MP3 array schema (not in built-in map) + rule group referencing it.
	_ = st.SetSetting(ctx, "CustomFilterRules", `[{"id":"MYTEAM","name":"自定制作组","include":"UniqueDemoGrp"}]`)
	_ = st.SetSetting(ctx, "FilterRuleGroups", `[{"name":"我的优选组","rule_string":"MYTEAM"}]`)

	svc := New(st, pool)
	candidates := []SearchResult{
		{Title: "Demo.Movie.2025.1080p.WEB-DL-OtherGrp", Size: 2e9, Seeders: 100},
		{Title: "Demo.Movie.2025.1080p.WEB-DL-UniqueDemoGrp", Size: 2e9, Seeders: 10},
	}
	filtered, err := svc.FilterWithWASM(ctx, candidates, []string{"我的优选组"})
	if err != nil {
		t.Fatalf("FilterWithWASM failed: %v", err)
	}
	if len(filtered) != 1 || filtered[0].Title != candidates[1].Title {
		t.Fatalf("expected only UniqueDemoGrp matched via CustomFilterRules array + FilterRuleGroups expansion, got %+v", filtered)
	}
}

func TestSortByPriorityKeysTorrentUsesRulePriorityNotRawSize(t *testing.T) {
	items := []SearchResult{
		{Title: "HugePaidLowSeed.1700GB", Size: 1872450000000, DownloadVolume: 1.0, Seeders: 10, PriOrder: 10},
		{Title: "NormalFreeHighSeed.40GB", Size: 40000000000, DownloadVolume: 0.0, Seeders: 120, PriOrder: 10},
		{Title: "PreferredRule.25GB", Size: 25000000000, DownloadVolume: 1.0, Seeders: 20, PriOrder: 50},
	}
	sorted := SortByPriorityKeys(items, []string{"torrent", "upload", "seeder"})
	if sorted[0].Title != "PreferredRule.25GB" {
		t.Fatalf("expected highest WASM PriOrder first, got %+v", sorted)
	}
	if sorted[1].Title != "NormalFreeHighSeed.40GB" {
		t.Fatalf("expected tied PriOrder to fall through to upload(Free) & seeder instead of raw size, got %+v", sorted)
	}
	if sorted[2].Title != "HugePaidLowSeed.1700GB" {
		t.Fatalf("expected paid low-seed giant last, got %+v", sorted)
	}
}

func TestManualSearchAppliesSearchFilterRuleGroupsAndRssSites(t *testing.T) {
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

	_ = st.SetSetting(ctx, "FilterRuleGroups", `[{"name":"仅4K","rule_string":"4K"}]`)
	_ = st.SetSetting(ctx, "SearchFilterRuleGroups", `["仅4K"]`)
	_ = st.SetSetting(ctx, "TorrentsPriority", `["seeder"]`)

	svc := New(st, pool)
	out, err := svc.ApplySearchRules(ctx, []SearchResult{
		{Title: "Demo.2026.1080p.WEB-DL-Grp", Seeders: 999},
		{Title: "Demo.2026.2160p.WEB-DL-GrpA", Seeders: 10},
		{Title: "Demo.2026.2160p.WEB-DL-GrpB", Seeders: 80},
	})
	if err != nil {
		t.Fatalf("ApplySearchRules: %v", err)
	}
	if len(out) != 2 || out[0].Title != "Demo.2026.2160p.WEB-DL-GrpB" {
		t.Fatalf("H3: expected manual search to filter via SearchFilterRuleGroups and sort by seeder, got %+v", out)
	}
	// When SearchFilterRuleGroups is configured but WASM pool is unavailable, ApplySearchRules must fail closed.
	noPoolSvc := New(st, nil)
	if _, err := noPoolSvc.ApplySearchRules(ctx, []SearchResult{{Title: "Demo.2026.1080p"}}); err == nil {
		t.Fatal("H3: expected ApplySearchRules with configured rules and nil WASM pool to fail closed")
	}

	// H4: RssSites restricts FetchDirectRSS to selected sites.
	rssA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<rss version="2.0"><channel><item><title>FromSiteA.2026.2160p</title><enclosure url="http://example.test/a.torrent"/></item></channel></rss>`))
	}))
	defer rssA.Close()
	rssB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<rss version="2.0"><channel><item><title>FromSiteB.2026.2160p</title><enclosure url="http://example.test/b.torrent"/></item></channel></rss>`))
	}))
	defer rssB.Close()

	_, _ = st.DB().ExecContext(ctx, `INSERT INTO sites(id, name, rss_url, enabled) VALUES ('site-a', 'DemoPT-A', ?, 1), ('site-b', 'DemoPT-B', ?, 1)`, rssA.URL, rssB.URL)
	_ = st.SetSetting(ctx, "RssSites", `["site-b"]`)

	rssItems, err := svc.FetchDirectRSS(ctx)
	if err != nil {
		t.Fatalf("FetchDirectRSS: %v", err)
	}
	if len(rssItems) != 1 || !strings.Contains(rssItems[0].Title, "FromSiteB") || rssItems[0].SiteID != "site-b" {
		t.Fatalf("H4: expected RssSites to limit RSS fetch to site-b only, got %+v", rssItems)
	}
}

func TestFilterWithWASMBuiltinsAndUnknownRuleFailClosed(t *testing.T) {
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

	var logged []string
	svc := New(st, pool)
	svc.SetLogger(func(level, module, msg string) {
		logged = append(logged, level+":"+module+":"+msg)
	})

	candidates := []SearchResult{
		{Title: "Demo.2026.2160p.UHD.BluRay.HEVC.TrueHD-TeamBD", Description: "中字原盘"},
		{Title: "Demo.2026.2160p.WEB-DL.H265.Dolby.Vision-TeamWeb", Description: "简繁中字"},
	}

	// Frontend built-in tokens BLU / !BLU / CNSUB / WEBDL / DOLBY must work out of the box.
	gotBlu, err := svc.FilterWithWASM(ctx, candidates, []string{"BLU & CNSUB"})
	if err != nil || len(gotBlu) != 1 || gotBlu[0].Title != candidates[0].Title {
		t.Fatalf("expected BLU & CNSUB to match Blu-ray only, got %+v err=%v", gotBlu, err)
	}
	gotNotBlu, err := svc.FilterWithWASM(ctx, candidates, []string{"!BLU & WEBDL & DOLBY"})
	if err != nil || len(gotNotBlu) != 1 || gotNotBlu[0].Title != candidates[1].Title {
		t.Fatalf("expected !BLU & WEBDL & DOLBY to match WEB-DL DV only, got %+v err=%v", gotNotBlu, err)
	}

	// Unknown negated rule (!NONEXISTENT) MUST fail closed (0 results + explicit error + WARN log),
	// never silently evaluate !false == true and pass all torrents.
	gotUnknown, err := svc.FilterWithWASM(ctx, candidates, []string{"!NONEXISTENT"})
	if err == nil || !strings.Contains(err.Error(), "NONEXISTENT") {
		t.Fatalf("expected explicit error for !NONEXISTENT, got res=%+v err=%v", gotUnknown, err)
	}
	if len(gotUnknown) != 0 {
		t.Fatalf("expected 0 results on unknown rule fail-closed, got %+v", gotUnknown)
	}
	if len(logged) == 0 || !strings.Contains(logged[len(logged)-1], "NONEXISTENT") {
		t.Fatalf("expected WARN log mentioning NONEXISTENT, got %v", logged)
	}
}
