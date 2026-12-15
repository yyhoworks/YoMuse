package downloader

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEvaluateAutoCleanSafetyGuards(t *testing.T) {
	torrents := []Torrent{
		{Hash: "h-downloading", Progress: 0.5, State: "downloading", Tags: "YoMovie", SeedingTime: 999999, Ratio: 5},
		{Hash: "h-paused-v4", Progress: 1.0, State: "pausedUP", Tags: "YoMovie", SeedingTime: 999999, Ratio: 5},
		{Hash: "h-stopped-v5", Progress: 1.0, State: "stoppedUP", Tags: "YoMovie", SeedingTime: 999999, Ratio: 5},
		{Hash: "h-non-mp", Progress: 1.0, State: "stalledUP", Tags: "manual", SeedingTime: 999999, Ratio: 5},
		{Hash: "h-excluded", Progress: 1.0, State: "stalledUP", Tags: "YoMovie,keep", SeedingTime: 999999, Ratio: 5},
		{Hash: "h-hr-hours", Progress: 1.0, State: "stalledUP", Tags: "YoMovie,DemoPT-A", SeedingTime: 24 * 3600, Ratio: 5},
		{Hash: "h-hr-ratio", Progress: 1.0, State: "stalledUP", Tags: "YoMovie,DemoPT-B", SeedingTime: 100 * 3600, Ratio: 0.5},
		{Hash: "h-ok-1", Progress: 1.0, State: "stalledUP", Tags: "YoMovie,DemoPT-A", SeedingTime: 100 * 3600, Ratio: 2.0},
		{Hash: "h-ok-2", Progress: 1.0, State: "stalledUP", Tags: "MoviePilot", SeedingTime: 100 * 3600, Ratio: 2.0},
	}
	siteRules := map[string]SiteHRRule{
		"DemoPT-A": {HRHours: 72},
		"DemoPT-B": {MinRatio: 1.5},
	}
	rep := EvaluateAutoClean(torrents, siteRules, AutoCleanPolicy{
		MPOnly:          true,
		SkipPaused:      true,
		ExcludeTags:     []string{"keep"},
		MaxDeletePerRun: 1,
		MinSeedingHours: 48,
		MinRatio:        1.0,
		DryRun:          true,
	})
	if rep.SkippedHR != 2 {
		t.Fatalf("expected 2 HR/ratio-locked skips, got %d", rep.SkippedHR)
	}
	if len(rep.Candidates) != 1 || rep.Candidates[0] != "h-ok-1" {
		t.Fatalf("expected max_delete_per_run=1 candidate [h-ok-1], got %v", rep.Candidates)
	}
}

func TestCleanSeedingRejectsMalformedOrUnrestrictedPolicy(t *testing.T) {
	svc := New(nil)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	for _, body := range []string{"", "{bad json", "{}"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/download/clean-seeding", bytes.NewBufferString(body))
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %q expected 400, got %d %s", body, rec.Code, rec.Body.String())
		}
	}
}
