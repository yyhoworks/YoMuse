package indexer

import (
	"context"
	"path/filepath"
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
