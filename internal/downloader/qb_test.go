package downloader

import "testing"

func TestEvaluateAutoCleanSafetyGuards(t *testing.T) {
	torrents := []Torrent{
		{Hash: "h-downloading", Progress: 0.5, State: "downloading", Tags: "YoMovie", SeedingTime: 999999, Ratio: 5},
		{Hash: "h-paused", Progress: 1.0, State: "pausedUP", Tags: "YoMovie", SeedingTime: 999999, Ratio: 5},
		{Hash: "h-non-mp", Progress: 1.0, State: "stalledUP", Tags: "manual", SeedingTime: 999999, Ratio: 5},
		{Hash: "h-excluded", Progress: 1.0, State: "stalledUP", Tags: "YoMovie,keep", SeedingTime: 999999, Ratio: 5},
		{Hash: "h-hr-locked", Progress: 1.0, State: "stalledUP", Tags: "YoMovie,DemoPT-A", SeedingTime: 24 * 3600, Ratio: 5},
		{Hash: "h-ok-1", Progress: 1.0, State: "stalledUP", Tags: "YoMovie,DemoPT-A", SeedingTime: 100 * 3600, Ratio: 2.0},
		{Hash: "h-ok-2", Progress: 1.0, State: "stalledUP", Tags: "MoviePilot", SeedingTime: 100 * 3600, Ratio: 2.0},
	}
	hrMap := map[string]int{"DemoPT-A": 72}
	rep := EvaluateAutoClean(torrents, hrMap, AutoCleanPolicy{
		MPOnly:          true,
		SkipPaused:      true,
		ExcludeTags:     []string{"keep"},
		MaxDeletePerRun: 1,
		MinSeedingHours: 48,
		MinRatio:        1.0,
		DryRun:          true,
	})
	if rep.SkippedHR != 1 {
		t.Fatalf("expected 1 HR-locked skip, got %d", rep.SkippedHR)
	}
	if len(rep.Candidates) != 1 || rep.Candidates[0] != "h-ok-1" {
		t.Fatalf("expected max_delete_per_run=1 candidate [h-ok-1], got %v", rep.Candidates)
	}
}
