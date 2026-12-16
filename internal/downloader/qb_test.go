package downloader

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEvaluateAutoCleanSafetyGuards(t *testing.T) {
	torrents := []Torrent{
		{Hash: "h-downloading", Progress: 0.5, State: "downloading", Tags: "YoMuse", SeedingTime: 999999, Ratio: 5},
		{Hash: "h-paused-v4", Progress: 1.0, State: "pausedUP", Tags: "YoMuse", SeedingTime: 999999, Ratio: 5},
		{Hash: "h-stopped-v5", Progress: 1.0, State: "stoppedUP", Tags: "YoMuse", SeedingTime: 999999, Ratio: 5},
		{Hash: "h-non-mp", Progress: 1.0, State: "stalledUP", Tags: "manual", SeedingTime: 999999, Ratio: 5},
		{Hash: "h-excluded", Progress: 1.0, State: "stalledUP", Tags: "YoMuse,keep", SeedingTime: 999999, Ratio: 5},
		{Hash: "h-hr-hours", Progress: 1.0, State: "stalledUP", Tags: "YoMuse,DemoPT-A", SeedingTime: 24 * 3600, Ratio: 5},
		{Hash: "h-hr-ratio", Progress: 1.0, State: "stalledUP", Tags: "YoMuse,DemoPT-B", SeedingTime: 100 * 3600, Ratio: 0.5},
		{Hash: "h-ok-1", Progress: 1.0, State: "stalledUP", Tags: "YoMuse,DemoPT-A", SeedingTime: 100 * 3600, Ratio: 2.0},
		{Hash: "h-ok-2", Progress: 1.0, State: "stalledUP", Tags: "YoMovie", SeedingTime: 100 * 3600, Ratio: 2.0},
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

func TestDecodeQBMaindataServerStateLargePayload(t *testing.T) {
	// Simulate a >5 MiB torrents payload preceding server_state.
	pad := strings.Repeat("x", 5<<20)
	payload := `{"rid":1,"torrents":{"h1":{"name":"` + pad + `"}},"server_state":{"dl_info_speed":1024,"up_info_speed":2048,"alltime_dl":99999,"alltime_ul":88888,"free_space_on_disk":4294967296}}`
	stats, ok := decodeQBMaindataServerState(strings.NewReader(payload))
	if !ok {
		t.Fatal("expected streaming maindata decode to succeed on >5 MiB payload")
	}
	if stats.FreeSpace != 4294967296 || stats.DownloadSize != 99999 || stats.UploadSpeed != 2048 {
		t.Fatalf("unexpected decoded stats: %+v", stats)
	}
}
