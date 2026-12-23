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
