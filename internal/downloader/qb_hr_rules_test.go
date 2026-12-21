package downloader

import (
	"encoding/json"
	"testing"
)

func TestParseHRRulesAndFailClosedInvalid(t *testing.T) {
	raw := `
# comment line
demo-a.example.test | 7d | 1.5 | or
demo-b.example.test | 72h | 2.0 | and
DemoPT-C = 48h
demo-bad.example.test | invalid_dur
malformed line without separator
`
	rules, invalidPats, warns, hasUnscoped := ParseHRRules(raw, "or")
	if len(rules) != 3 {
		t.Fatalf("expected 3 valid rules, got %d (%+v)", len(rules), rules)
	}
	if rules[0].MinSeedHours != 168 || rules[0].Mode != "or" || rules[0].TargetRatio == nil || *rules[0].TargetRatio != 1.5 {
		t.Fatalf("unexpected rule[0]: %+v", rules[0])
	}
	if rules[1].MinSeedHours != 72 || rules[1].Mode != "and" {
		t.Fatalf("unexpected rule[1]: %+v", rules[1])
	}
	if rules[2].Pattern != "demopt-c" || rules[2].MinSeedHours != 48 || rules[2].Mode != "time" {
		t.Fatalf("unexpected rule[2]: %+v", rules[2])
	}
	if len(invalidPats) != 1 || invalidPats[0] != "demo-bad.example.test" {
		t.Fatalf("expected scoped invalid pattern demo-bad.example.test, got %v", invalidPats)
	}
	if !hasUnscoped {
		t.Fatalf("expected unscoped invalid flag for space-separated malformed line")
	}
	if len(warns) < 2 {
		t.Fatalf("expected warnings for invalid rules, got %v", warns)
	}
}

func TestEvaluateHRStatusGuardsAndBuffer(t *testing.T) {
	ratio15 := 1.5
	baseCfg := HRConfig{
		Enabled:                true,
		AutoTag:                true,
		Tags:                   []string{"H&R", "HR"},
		DefaultSeedHours:       72,
		BufferHours:            6,
		DefaultRatio:           1.0,
		RatioMode:              "or",
		UnknownSitePolicy:      "default_rule",
		RatioMinSeedingSeconds: 900,
		SiteRules: []HRRule{
			{Pattern: "demo-a.example.test", MinSeedHours: 72, TargetRatio: &ratio15, Mode: "or"},
		},
	}

	// 1. Buffer hours enforced: 72h seeded is NOT enough when buffer=6h (needs 78h).
	dec := EvaluateHRStatus(HREvalInput{
		Torrent:      Torrent{Hash: "h1", SeedingTime: 72 * 3600, Ratio: 0.5},
		Tags:         map[string]bool{"hr": true},
		TagsKnown:    true,
		TrackerURLs:  []string{"https://tracker.demo-a.example.test/announce"},
		TrackerHosts: []string{"tracker.demo-a.example.test"},
		TrackerKnown: true,
		Config:       baseCfg,
	})
	if !dec.IsHR || dec.AllowDelete || dec.Status != "seeding" {
		t.Fatalf("expected seeding protection due to 6h buffer, got %+v", dec)
	}

	// 2. Ratio reached but seeding_time < ratio_min_seeding_seconds (900s) -> wait for tracker announce!
	decRatioWait := EvaluateHRStatus(HREvalInput{
		Torrent:      Torrent{Hash: "h2", SeedingTime: 300, Ratio: 2.5},
		Tags:         map[string]bool{"hr": true},
		TagsKnown:    true,
		TrackerURLs:  []string{"https://tracker.demo-a.example.test/announce"},
		TrackerHosts: []string{"tracker.demo-a.example.test"},
		TrackerKnown: true,
		Config:       baseCfg,
	})
	if decRatioWait.AllowDelete || decRatioWait.Status != "seeding" {
		t.Fatalf("expected ratio announce floor guard, got %+v", decRatioWait)
	}

	// 3. Ratio reached AND seeding_time >= 900s -> allowed!
	decRatioPass := EvaluateHRStatus(HREvalInput{
		Torrent:      Torrent{Hash: "h3", SeedingTime: 1200, Ratio: 2.0},
		Tags:         map[string]bool{"hr": true},
		TagsKnown:    true,
		TrackerURLs:  []string{"https://tracker.demo-a.example.test/announce"},
		TrackerHosts: []string{"tracker.demo-a.example.test"},
		TrackerKnown: true,
		Config:       baseCfg,
	})
	if !decRatioPass.AllowDelete || decRatioPass.PassedBy != "ratio" {
		t.Fatalf("expected ratio release after announce floor, got %+v", decRatioPass)
	}

	// 4. Missing tags -> fail-closed.
	decMissingTags := EvaluateHRStatus(HREvalInput{
		Torrent:      Torrent{Hash: "h4", SeedingTime: 500 * 3600, Ratio: 5.0},
		TagsKnown:    false,
		TrackerKnown: true,
		TrackerHosts: []string{"other.example.test"},
		Config:       baseCfg,
	})
	if decMissingTags.AllowDelete || decMissingTags.Status != "blocked_unknown_tags" {
		t.Fatalf("expected fail-closed blocked_unknown_tags, got %+v", decMissingTags)
	}

	// 5. Missing seeding_time -> fail-closed even with high ratio.
	decNoSeed := EvaluateHRStatus(HREvalInput{
		Torrent:      Torrent{Hash: "h5", SeedingTimeMissing: true, Ratio: 10.0},
		Tags:         map[string]bool{"hr": true},
		TagsKnown:    true,
		TrackerKnown: true,
		TrackerHosts: []string{"demo-a.example.test"},
		Config:       baseCfg,
	})
	if decNoSeed.AllowDelete || decNoSeed.Status != "blocked_no_seeding_time" {
		t.Fatalf("expected fail-closed blocked_no_seeding_time, got %+v", decNoSeed)
	}

	// 6. Detail verifying lock -> fail-closed.
	decVerifying := EvaluateHRStatus(HREvalInput{
		Torrent:      Torrent{Hash: "h6", SeedingTime: 500 * 3600, Ratio: 5.0},
		TagsKnown:    true,
		TrackerKnown: true,
		TrackerHosts: []string{"other.example.test"},
		HRRecord:     &HRRecord{DetailVerifying: true, SiteName: "DemoPT-X"},
		Config:       baseCfg,
	})
	if decVerifying.AllowDelete || decVerifying.Status != "blocked_detail_verifying" {
		t.Fatalf("expected blocked_detail_verifying, got %+v", decVerifying)
	}

	// 7. Per-torrent detail required_seed_hours (120h + 6h buffer) intersects with site rule (72h + 6h).
	req120 := 120.0
	decPerTorrent := EvaluateHRStatus(HREvalInput{
		Torrent:      Torrent{Hash: "h7", SeedingTime: 100 * 3600, Ratio: 3.0},
		Tags:         map[string]bool{"hr": true},
		TagsKnown:    true,
		TrackerKnown: true,
		TrackerHosts: []string{"demo-a.example.test"},
		HRRecord:     &HRRecord{DetailStatus: "hr", RequiredSeedHours: &req120, SiteDomain: "demo-a.example.test"},
		Config:       baseCfg,
	})
	if decPerTorrent.AllowDelete {
		t.Fatalf("expected per-torrent 120h+6h requirement to keep protecting at 100h, got %+v", decPerTorrent)
	}

	// 8. Unknown site policy = never_delete blocks HR torrent without site rule.
	neverCfg := baseCfg
	neverCfg.UnknownSitePolicy = "never_delete"
	decUnknown := EvaluateHRStatus(HREvalInput{
		Torrent:      Torrent{Hash: "h8", SeedingTime: 500 * 3600, Ratio: 5.0},
		Tags:         map[string]bool{"hr": true},
		TagsKnown:    true,
		TrackerKnown: true,
		TrackerHosts: []string{"unconfigured.example.test"},
		Config:       neverCfg,
	})
	if decUnknown.AllowDelete || decUnknown.Status != "blocked_unknown_site" {
		t.Fatalf("expected blocked_unknown_site, got %+v", decUnknown)
	}

	// 9. HR cleanup disabled keeps HR torrent protected forever.
	disCfg := baseCfg
	disCfg.Enabled = false
	decDisabled := EvaluateHRStatus(HREvalInput{
		Torrent:      Torrent{Hash: "h9", SeedingTime: 500 * 3600, Ratio: 5.0},
		Tags:         map[string]bool{"hr": true},
		TagsKnown:    true,
		TrackerKnown: true,
		TrackerHosts: []string{"demo-a.example.test"},
		Config:       disCfg,
	})
	if decDisabled.AllowDelete || decDisabled.Status != "blocked_hr_cleanup_disabled" {
		t.Fatalf("expected blocked_hr_cleanup_disabled, got %+v", decDisabled)
	}

	// 10. Unknown tracker with site rules must fail-closed.
	decNoTracker := EvaluateHRStatus(HREvalInput{
		Torrent:      Torrent{Hash: "h10", SeedingTime: 500 * 3600, Ratio: 5.0},
		TagsKnown:    true,
		TrackerKnown: false,
		Config:       baseCfg,
	})
	if decNoTracker.AllowDelete || decNoTracker.Status != "blocked_unknown_tracker" {
		t.Fatalf("expected fail-closed blocked_unknown_tracker, got %+v", decNoTracker)
	}
}

func TestTorrentUnmarshalJSONMissingFields(t *testing.T) {
	var tr Torrent
	if err := json.Unmarshal([]byte(`{"hash":"abc","name":"Demo","progress":1}`), &tr); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if !tr.TagsMissing || !tr.SeedingTimeMissing || !tr.RatioMissing {
		t.Fatalf("expected missing flags true, got tags=%v seed=%v ratio=%v", tr.TagsMissing, tr.SeedingTimeMissing, tr.RatioMissing)
	}

	var tr2 Torrent
	if err := json.Unmarshal([]byte(`{"hash":"def","tags":"","seeding_time":0,"ratio":0}`), &tr2); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if tr2.TagsMissing || tr2.SeedingTimeMissing || tr2.RatioMissing {
		t.Fatalf("expected explicit zero/empty fields to be marked known, got tags=%v seed=%v ratio=%v", tr2.TagsMissing, tr2.SeedingTimeMissing, tr2.RatioMissing)
	}
}

func TestComputeUnusedTagsAndOverlaps(t *testing.T) {
	unused := ComputeUnusedTags(
		[]string{"YoMuse", "H&R", "DemoPT-A", "OrphanTag", "keep", "ActiveSite"},
		[]string{"ActiveSite"},
		[]string{"DemoPT-A"},
	)
	if len(unused) != 1 || unused[0] != "OrphanTag" {
		t.Fatalf("expected only OrphanTag unused, got %v", unused)
	}

	warns := FindConfigOverlaps(
		[]string{"HR", "保留"},
		[]string{"demo-a.example.test"},
		HRConfig{
			Tags:      []string{"H&R", "HR"},
			SiteRules: []HRRule{{Pattern: "demo-a.example.test", MinSeedHours: 72}},
		},
	)
	if len(warns) != 2 {
		t.Fatalf("expected 2 overlap warnings, got %v", warns)
	}
}
