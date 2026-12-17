package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestStrmActivityRuleFilterAndPlaybackAggregation(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	base := int64(1790000000000)
	events := []StrmActivityEvent{
		{SourceKey: "k1", Kind: "generation", Event: "incremental", Outcome: "created", TimeMs: base, RuleID: "r1", AccountID: "a1", Name: "MovieA.mkv"},
		{SourceKey: "k2", Kind: "generation", Event: "incremental", Outcome: "failed", TimeMs: base + 1000, RuleID: "r2", AccountID: "a1", Name: "MovieB.mkv", Message: "permission denied"},
		{SourceKey: "k3", Kind: "playback", Event: "play", Outcome: "redirected", TimeMs: base + 2000, MediaID: "m1", AccountID: "a1", ClientIP: "192.168.1.10", CacheHit: false, Millis: 120},
		{SourceKey: "k4", Kind: "playback", Event: "play", Outcome: "redirected", TimeMs: base + 5000, MediaID: "m1", AccountID: "a1", ClientIP: "192.168.1.10", CacheHit: true, Millis: 8},
		{SourceKey: "k5", Kind: "playback", Event: "play", Outcome: "redirected", TimeMs: base + 120000, MediaID: "m1", AccountID: "a1", ClientIP: "192.168.1.10", CacheHit: true, Millis: 6},
	}
	n, err := st.BatchInsertStrmActivityEvents(ctx, events)
	if err != nil || n != 5 {
		t.Fatalf("expected 5 inserted, got %d err=%v", n, err)
	}

	// Rule filter returns only r2.
	genR2, total, err := st.ListStrmActivityEvents(ctx, StrmActivityFilter{Kind: "generation", RuleID: "r2", Limit: 20})
	if err != nil || total != 1 || len(genR2) != 1 || genR2[0].Name != "MovieB.mkv" {
		t.Fatalf("unexpected r2 filter result: total=%d len=%d err=%v", total, len(genR2), err)
	}

	// Playback aggregation merges k4+k3 (3s apart) into 1 row, keeps k5 (115s later) separate.
	playRaw, _, err := st.ListStrmActivityEvents(ctx, StrmActivityFilter{Kind: "playback", Limit: 20})
	if err != nil || len(playRaw) != 3 {
		t.Fatalf("expected 3 raw playback events, got %d err=%v", len(playRaw), err)
	}
	agg := AggregatePlaybackEvents(playRaw)
	if len(agg) != 2 {
		t.Fatalf("expected 2 aggregated playback rows, got %d", len(agg))
	}
	if agg[0].RequestCount != 1 || agg[1].RequestCount != 2 || agg[1].CacheHits != 1 || agg[1].ResolveCount != 1 {
		t.Fatalf("unexpected aggregation counts: row0=%+v row1=%+v", agg[0], agg[1])
	}
}
