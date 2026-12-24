package mpcore

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestFrontendInnerFilterRulesContract asserts every built-in rule token exposed in
// web/src/api/constants.ts::innerFilterRules has a matching definition in BuiltinRuleSpecs().
// This prevents frontend/backend drift where positive rules return 0 matches and !RULE silently passes.
func TestFrontendInnerFilterRulesContract(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "api", "constants.ts"))
	if err != nil {
		t.Fatalf("read web/src/api/constants.ts: %v", err)
	}
	content := string(raw)
	start := strings.Index(content, "export const innerFilterRules = [")
	if start < 0 {
		t.Fatal("innerFilterRules block not found in web/src/api/constants.ts")
	}
	end := strings.Index(content[start:], "\n]")
	if end < 0 {
		t.Fatal("innerFilterRules closing bracket not found")
	}
	block := content[start : start+end]
	rx := regexp.MustCompile(`value:\s*'([^']+)'`)
	matches := rx.FindAllStringSubmatch(block, -1)
	if len(matches) < 30 {
		t.Fatalf("expected >= 30 innerFilterRules entries, got %d", len(matches))
	}

	specs := BuiltinRuleSpecs()
	for _, m := range matches {
		token := strings.TrimPrefix(strings.TrimSpace(m[1]), "!")
		if _, ok := specs[token]; !ok {
			t.Errorf("frontend innerFilterRules token %q (raw %q) is missing from mpcore.BuiltinRuleSpecs()", token, m[1])
		}
	}
}

func TestValidateRuleTokensAndExpressionFailClosed(t *testing.T) {
	specs := LoadEffectiveRuleSpecs(`[{"id":"MYCUSTOM","name":"自定义","include":"DemoTeam"}]`, "")

	if err := ValidateRuleExpression("4K & CNSUB & !BLU & MYCUSTOM > 1080P & WEBDL & !DOLBY", specs); err != nil {
		t.Fatalf("expected valid expression with builtin+custom rules, got %v", err)
	}
	if err := ValidateRuleExpression("CHINESE & DV & 2160P & FULLSEASON", specs); err != nil {
		t.Fatalf("expected legacy alias rules accepted, got %v", err)
	}
	if err := ValidateRuleTokens([]string{"4K & NO_SUCH_RULE"}, specs); err == nil || !strings.Contains(err.Error(), "NO_SUCH_RULE") {
		t.Fatalf("expected unknown positive rule error, got %v", err)
	}
	if err := ValidateRuleTokens([]string{"!NO_SUCH_RULE"}, specs); err == nil || !strings.Contains(err.Error(), "NO_SUCH_RULE") {
		t.Fatalf("expected unknown negated !RULE error to prevent silent pass-through, got %v", err)
	}
	if err := ValidateRuleExpression("4K > ", specs); err == nil {
		t.Fatal("expected empty priority tier rejected")
	}
	if err := ValidateRuleExpression("(4K & CNSUB", specs); err == nil {
		t.Fatal("expected unbalanced parentheses rejected")
	}
	for _, bad := range []string{"4K && 1080P", "4K 1080P", "4K &", "| 4K", "!", "()", "4K !1080P"} {
		if err := ValidateRuleExpression(bad, specs); err == nil {
			t.Fatalf("expected malformed boolean expression %q rejected", bad)
		}
	}
	if err := ValidateRuleExpression("!(4K | 1080P) & !!CNSUB", specs); err != nil {
		t.Fatalf("expected valid grouped/double-negated expression accepted, got %v", err)
	}
}

func TestBuiltinRulesEvaluateAccuratelyInWASM(t *testing.T) {
	ctx := context.Background()
	wasmPath := filepath.Join("..", "..", "dist", "mp_core_wasm.wasm")
	pool, err := NewPoolFromFile(ctx, wasmPath, 1)
	if err != nil {
		t.Skipf("wasm unavailable: %v", err)
	}
	defer pool.Close(ctx)

	specs := BuiltinRuleSpecs()
	zero := 0.0
	one := 1.0
	torrents := []TorrentInput{
		{Title: "Dune.2024.2160p.UHD.BluRay.HEVC.TrueHD.7.1.Atmos-DemoBD", Description: "蓝光原盘 中字 特效字幕", Labels: []string{"官方"}, DownloadVolumeFactor: &zero},
		{Title: "Dune.2024.2160p.WEB-DL.H265.DV.DDP5.1.Atmos-DemoWeb", Description: "杜比视界 简繁中字 国语配音", DownloadVolumeFactor: &one},
		{Title: "Dune.2024.1080p.REMUX.AVC.DTS-HD.MA-DemoRemux", Description: "粤语配音 60fps SDR 官种", DownloadVolumeFactor: &zero},
	}

	cases := []struct {
		rule string
		want []int
	}{
		{"BLU", []int{0}},
		{"!BLU", []int{1, 2}},
		{"WEBDL", []int{1}},
		{"!WEBDL", []int{0, 2}},
		{"DOLBY", []int{1}},
		{"!DOLBY", []int{0, 2}},
		{"CNSUB", []int{0, 1}},
		{"SPECSUB", []int{0}},
		{"CNVOI", []int{1}},
		{"HKVOI", []int{2}},
		{"ATMOS", []int{0, 1}},
		{"60FPS & SDR", []int{2}},
		{"GZ & FREE", []int{0, 2}}, // index 0 matches via Labels, index 2 matches via empty-Labels fallback to Description
		{"REMUX & 1080P", []int{2}},
		{"CHINESE & DV", []int{1}}, // legacy alias compatibility
	}
	for _, tc := range cases {
		res, err := pool.FilterTorrents(ctx, []FilterGroup{{Name: "t", RuleString: tc.rule}}, specs, torrents, nil, false)
		if err != nil {
			t.Fatalf("rule %q failed: %v", tc.rule, err)
		}
		if len(res.Matches) != len(tc.want) {
			t.Fatalf("rule %q: expected %v, got %+v", tc.rule, tc.want, res.Matches)
		}
		for i, w := range tc.want {
			if res.Matches[i].Index != w {
				t.Fatalf("rule %q: match[%d] expected index %d, got %+v", tc.rule, i, w, res.Matches)
			}
		}
	}
}

func TestDefaultReleaseGroupsRecognizeCommonTeamsInWASM(t *testing.T) {
	ctx := context.Background()
	wasmPath := filepath.Join("..", "..", "dist", "mp_core_wasm.wasm")
	pool, err := NewPoolFromFile(ctx, wasmPath, 1)
	if err != nil {
		t.Skipf("wasm unavailable: %v", err)
	}
	defer pool.Close(ctx)

	opts := MetaOptions{
		ReleaseGroups: BuildEffectiveReleaseGroups(nil),
	}
	if err := pool.WarmupOptions(ctx, "default-groups-test", opts); err != nil {
		t.Fatalf("WarmupOptions: %v", err)
	}

	samples := []struct {
		title string
		want  string
	}{
		{"Special.Ops.Lioness.S01E01.2160p.WEB-DL.DDP5.1.H.265-NTb.mkv", "NTb"},
		{"Demo.Movie.2025.2160p.WEB-DL.H265.AAC-CMCTV.mkv", "CMCTV"},
		{"Demo.Movie.2024.1080p.BluRay.x264-WiKi.mkv", "WiKi"},
		{"Demo.Movie.2024.1080p.BluRay.x265.10bit-FRDS.mkv", "FRDS"},
		{"Demo.Show.S02E03.1080p.WEB-DL.DDP5.1.H.264-FLUX.mkv", "FLUX"},
		{"Demo.Show.S01E05.2160p.WEB-DL.H265-ADWeb.mkv", "ADWeb"},
		{"Demo.Movie.2025.2160p.WEB-DL.H265-HHWEB.mkv", "HHWEB"},
	}
	items := make([]MetaItem, len(samples))
	for i, s := range samples {
		items[i] = MetaItem{Title: s.title, IsFile: true}
	}
	metas, err := pool.ParseMetaBatch(ctx, items)
	if err != nil {
		t.Fatalf("ParseMetaBatch: %v", err)
	}
	for i, s := range samples {
		if !strings.EqualFold(metas[i].ResourceTeam, s.want) {
			t.Errorf("sample %q: expected ResourceTeam=%q, got %q", s.title, s.want, metas[i].ResourceTeam)
		}
	}
}
