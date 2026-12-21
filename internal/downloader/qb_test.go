package downloader

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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

func TestBuildPushTorrentTagsPolicy(t *testing.T) {
	on, off := true, false
	tags, cat := buildPushTorrentTags(AutoCleanPolicy{
		BaseTag:        "YOMUSE, 自定义",
		SiteTagEnabled: true,
		SiteTagPrefix:  "PT-",
		AddMediaTag:    &on,
		HRAutoTag:      &on,
		HRTags:         []string{"H&R", "HR"},
		SetCategory:    &on,
	}, "电视剧", "DemoPT-A", "电视剧", true)
	if got := strings.Join(tags, ","); got != "YOMUSE,自定义,PT-DemoPT-A,电视剧,H&R" {
		t.Fatalf("unexpected HR push tags: %s", got)
	}
	if cat != "电视剧" {
		t.Fatalf("expected category 电视剧, got %q", cat)
	}

	tagsNoHR, _ := buildPushTorrentTags(AutoCleanPolicy{
		BaseTag:        "YOMUSE",
		SiteTagEnabled: true,
		AddMediaTag:    &on,
		HRAutoTag:      &on,
		HRTags:         []string{"H&R"},
		SetCategory:    &on,
	}, "电影", "DemoPT-A", "电影", false)
	if got := strings.Join(tagsNoHR, ","); got != "YOMUSE,DemoPT-A,电影" {
		t.Fatalf("non-HR torrent should not include HR tag, got: %s", got)
	}

	tagsMinimal, catOff := buildPushTorrentTags(AutoCleanPolicy{
		BaseTag:        "YOMUSE",
		SiteTagEnabled: false,
		AddMediaTag:    &off,
		HRAutoTag:      &off,
		SetCategory:    &off,
	}, "电影", "DemoPT-A", "电影", true)
	if got := strings.Join(tagsMinimal, ","); got != "YOMUSE" || catOff != "" {
		t.Fatalf("minimal push policy should only emit base_tag and no category, got %q %q", got, catOff)
	}
}

func TestEvaluateAutoCleanDualTrackHRAnd30Min(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	transferred := []TransferRecord{
		{SrcPath: "/downloads/movie.a.2026.mkv", DestPath: "/media/Movie.A.2026.mkv", Mode: "link"},
		{SrcPath: "/downloads/hr.done.ratio.mkv", DestPath: "/media/HR.Done.Ratio.mkv", Mode: "link"},
		{SrcPath: "/downloads/hr.still.active.mkv", DestPath: "/media/HR.Still.Active.mkv", Mode: "link"},
		{SrcPath: "/downloads/movie.fresh.2026.mkv", DestPath: "/media/Movie.Fresh.2026.mkv", Mode: "link"},
	}
	torrents := []Torrent{
		{
			Hash: "normal-fresh-20m", Name: "Movie.Fresh.2026.mkv", ContentPath: "/downloads/Movie.Fresh.2026.mkv",
			Progress: 1.0, State: "stalledUP", Tags: "YoMuse,DemoPT", CompletionOn: now.Add(-20 * time.Minute).Unix(),
			SeedingTime: 20 * 60, Ratio: 0.1,
		},
		{
			Hash: "normal-untransferred-45m", Name: "Movie.Unorganized.2026.mkv", ContentPath: "/downloads/Movie.Unorganized.2026.mkv",
			Progress: 1.0, State: "stalledUP", Tags: "YoMuse,DemoPT", CompletionOn: now.Add(-45 * time.Minute).Unix(),
			SeedingTime: 45 * 60, Ratio: 0.1,
		},
		{
			Hash: "normal-ready-45m", Name: "Movie.A.2026.mkv", ContentPath: "/downloads/Movie.A.2026.mkv",
			Progress: 1.0, State: "stalledUP", Tags: "YoMuse,DemoPT", CompletionOn: now.Add(-45 * time.Minute).Unix(),
			SeedingTime: 45 * 60, Ratio: 0.1,
		},
		{
			Hash: "hr-active", Name: "HR.Still.Active.mkv", ContentPath: "/downloads/HR.Still.Active.mkv",
			Progress: 1.0, State: "stalledUP", Tags: "YoMuse,DemoPT,HR", CompletionOn: now.Add(-10 * time.Hour).Unix(),
			SeedingTime: 10 * 3600, Ratio: 0.3,
		},
		{
			Hash: "hr-done-ratio", Name: "HR.Done.Ratio.mkv", ContentPath: "/downloads/HR.Done.Ratio.mkv",
			Progress: 1.0, State: "stalledUP", Tags: "YoMuse,DemoPT,HR", CompletionOn: now.Add(-20 * time.Hour).Unix(),
			SeedingTime: 20 * 3600, Ratio: 1.25,
		},
	}

	pol := AutoCleanPolicy{
		MPOnly:               true,
		SkipPaused:           true,
		RequireTransferred:   true,
		AfterCompleteMinutes: 30,
		HRTag:                "HR",
		DefaultHRHours:       72,
		DefaultHRRatio:       1.0,
		HRMode:               "any",
		MaxDeletePerRun:      10,
		DryRun:               true,
	}
	rep := EvaluateAutoCleanAt(torrents, nil, transferred, pol, now)
	if rep.SkippedHR != 1 {
		t.Fatalf("expected 1 HR protected, got %d (%+v)", rep.SkippedHR, rep)
	}
	if rep.SkippedUntransferred != 1 {
		t.Fatalf("expected 1 untransferred skipped, got %d", rep.SkippedUntransferred)
	}
	if len(rep.NormalCandidates) != 1 || rep.NormalCandidates[0].Hash != "normal-ready-45m" {
		t.Fatalf("unexpected normal candidates: %+v", rep.NormalCandidates)
	}
	if len(rep.HRReleased) != 1 || rep.HRReleased[0].Hash != "hr-done-ratio" {
		t.Fatalf("unexpected HR released candidates: %+v", rep.HRReleased)
	}

	// Strict HR mode ("all") requires BOTH 72h AND ratio 1.0 -> hr-done-ratio (20h) must stay protected.
	pol.HRMode = "all"
	repStrict := EvaluateAutoCleanAt(torrents, nil, transferred, pol, now)
	if repStrict.SkippedHR != 2 || len(repStrict.HRReleased) != 0 {
		t.Fatalf("strict HR mode should keep hr-done-ratio protected, got skipped=%d released=%+v", repStrict.SkippedHR, repStrict.HRReleased)
	}
}

func TestEvaluateAutoCleanRegressionGuards(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	transferred := []TransferRecord{
		// Only episode 1 of a 2-episode season pack is organized.
		{SrcPath: "/downloads/Show.S01/Show.S01E01.mkv", DestPath: "/media/Show/Season 1/S01E01.mkv", Mode: "link"},
		// Symlink-only transfer must never allow delete_files=true.
		{SrcPath: "/downloads/SymlinkMovie.mkv", DestPath: "/media/SymlinkMovie.mkv", Mode: "softlink"},
		// Fully organized custom-tagged single file.
		{SrcPath: "/downloads/CustomTagged.mkv", DestPath: "/media/CustomTagged.mkv", Mode: "link"},
		// Authoritative site rule (120h only) + HR tag.
		{SrcPath: "/downloads/Site120h.mkv", DestPath: "/media/Site120h.mkv", Mode: "link"},
	}
	torrents := []Torrent{
		{
			Hash: "partial-pack", Name: "Show.S01", SavePath: "/downloads", ContentPath: "/downloads/Show.S01",
			Progress: 1.0, State: "stalledUP", Tags: "YoMuse", CompletionOn: now.Add(-60 * time.Minute).Unix(),
			Files: []TorrentFile{
				{Name: "Show.S01/Show.S01E01.mkv", Priority: 1},
				{Name: "Show.S01/Show.S01E02.mkv", Priority: 1},
			},
		},
		{
			Hash: "symlink-only", Name: "SymlinkMovie.mkv", SavePath: "/downloads", ContentPath: "/downloads/SymlinkMovie.mkv",
			Progress: 1.0, State: "stalledUP", Tags: "YoMuse", CompletionOn: now.Add(-60 * time.Minute).Unix(),
		},
		{
			Hash: "custom-hr", Name: "CustomTagged.mkv", SavePath: "/downloads", ContentPath: "/downloads/CustomTagged.mkv",
			Progress: 1.0, State: "stalledUP", Tags: "MyBase,H&R", CompletionOn: now.Add(-60 * time.Minute).Unix(),
			SeedingTime: 2 * 3600, Ratio: 0.1,
		},
		{
			Hash: "site-120h-tagged", Name: "Site120h.mkv", SavePath: "/downloads", ContentPath: "/downloads/Site120h.mkv",
			Progress: 1.0, State: "stalledUP", Tags: "YoMuse,StrictSite,HR", CompletionOn: now.Add(-48 * time.Hour).Unix(),
			SeedingTime: 48 * 3600, Ratio: 5.0,
		},
	}
	siteRules := map[string]SiteHRRule{
		"StrictSite": {HRHours: 120, MinRatio: 0},
	}
	pol := AutoCleanPolicy{
		MPOnly:               true,
		SkipPaused:           true,
		RequireTransferred:   true,
		DeleteFiles:          true,
		AfterCompleteMinutes: 30,
		HRTag:                "HR",
		DefaultHRHours:       72,
		DefaultHRRatio:       1.0,
		HRMode:               "any",
		ManagedTags:          []string{"MyBase"},
		ExtraHRTags:          []string{"H&R"},
		MaxDeletePerRun:      10,
		DryRun:               true,
	}
	rep := EvaluateAutoCleanAt(torrents, siteRules, transferred, pol, now)
	if len(rep.Candidates) != 0 {
		t.Fatalf("expected 0 deletion candidates across partial pack, symlink, custom H&R, and strict 120h site, got %v", rep.Candidates)
	}
	if rep.SkippedUntransferred != 2 {
		t.Fatalf("expected 2 untransferred skips (partial-pack + symlink-only), got %d", rep.SkippedUntransferred)
	}
	if rep.SkippedHR != 2 {
		t.Fatalf("expected 2 HR-protected skips (custom-hr + site-120h-tagged), got %d", rep.SkippedHR)
	}
}
