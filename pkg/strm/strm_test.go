package strm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yyhoworks/YoMuse/pkg/cloud"
	"github.com/yyhoworks/YoMuse/pkg/playback"
)

type fakeClouds struct {
	tree map[string][]cloud.Entry
}

func (f *fakeClouds) List(_ context.Context, _ string, parent string) ([]cloud.Entry, error) {
	return f.tree[parent], nil
}

func (f *fakeClouds) Resolve(_ context.Context, _ cloud.Media) (cloud.PlaybackTarget, error) {
	return cloud.PlaybackTarget{URL: "https://example.test/video.mkv", Mode: "302"}, nil
}

func (f *fakeClouds) Trash(_ context.Context, _ cloud.Media) error { return nil }

func TestGeneratorFullIncrementalDryRunRepairAndMigrate(t *testing.T) {
	outDir := t.TempDir()
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	acc := cloud.Account{ID: "acc1", Provider: "115", Root: "0"}
	clouds := &fakeClouds{
		tree: map[string][]cloud.Entry{
			"0": {
				{ID: "100", Name: "Drama", Dir: true},
				{ID: "200", Name: "Movie.2025.mkv", Size: 1024},
				{ID: "201", Name: "readme.txt", Size: 32},
			},
			"100": {
				{ID: "101", Name: "Show.S01E01.mp4", Size: 2048},
			},
		},
	}

	gen := NewGenerator(clouds)

	// 1. Dry-run should plan 2 video STRM files without creating anything on disk.
	dryRes, err := gen.Run(context.Background(), RunRequest{
		Account:     acc,
		OutputDir:   outDir,
		BasePlayURL: "http://192.168.1.10:8798",
		PlayKey:     key,
		Mode:        "full",
		DryRun:      true,
	})
	if err != nil {
		t.Fatalf("dry run failed: %v", err)
	}
	if dryRes.Created != 2 || len(dryRes.PlannedFiles) != 2 {
		t.Fatalf("unexpected dry run result: %+v", dryRes)
	}
	if _, err := os.Stat(filepath.Join(outDir, "Movie.2025.strm")); !os.IsNotExist(err) {
		t.Fatalf("dry run must not write files")
	}

	// 2. Full run creates both STRM files and invokes OnMedia.
	indexed := map[string]ExpectedFile{}
	existingSizes := map[string]int64{}
	fullRes, err := gen.Run(context.Background(), RunRequest{
		Account:     acc,
		OutputDir:   outDir,
		BasePlayURL: "http://192.168.1.10:8798",
		PlayKey:     key,
		Mode:        "full",
		OnMedia: func(m cloud.Media, destPath, strmURL string) error {
			indexed[m.ID] = ExpectedFile{MediaID: m.ID, DestPath: destPath, Content: strmURL}
			existingSizes[m.ID] = m.Size
			return nil
		},
	})
	if err != nil {
		t.Fatalf("full run failed: %v", err)
	}
	if fullRes.Created != 2 || fullRes.Errors != 0 {
		t.Fatalf("unexpected full run result: %+v", fullRes)
	}

	// Verify signed URL format matches YoLink's /play/{id}?k={sig}.
	movieStrm, err := os.ReadFile(filepath.Join(outDir, "Movie.2025.strm"))
	if err != nil {
		t.Fatalf("read strm: %v", err)
	}
	expectedID := playback.MediaID("acc1", "115", "", "200")
	expectedURL := playback.PlayURL("http://192.168.1.10:8798", expectedID, key)
	if strings.TrimSpace(string(movieStrm)) != expectedURL {
		t.Fatalf("got %q want %q", strings.TrimSpace(string(movieStrm)), expectedURL)
	}

	// 3. Incremental run skips unchanged entries.
	incRes, err := gen.Run(context.Background(), RunRequest{
		Account:     acc,
		OutputDir:   outDir,
		BasePlayURL: "http://192.168.1.10:8798",
		PlayKey:     key,
		Mode:        "incremental",
		Existing:    existingSizes,
	})
	if err != nil || incRes.Skipped != 2 || incRes.Created != 0 {
		t.Fatalf("incremental run unexpected: err=%v res=%+v", err, incRes)
	}

	// 4. Delete one STRM file and verify RepairMissing recreates it.
	_ = os.Remove(filepath.Join(outDir, "Drama", "Show.S01E01.strm"))
	expList := make([]ExpectedFile, 0, len(indexed))
	for _, v := range indexed {
		expList = append(expList, v)
	}
	rep, err := RepairMissing(expList, false)
	if err != nil || rep.Missing != 1 || rep.Repaired != 1 {
		t.Fatalf("repair unexpected: err=%v rep=%+v", err, rep)
	}

	// 5. Prefix migration updates both STRM files cleanly.
	mig, err := MigratePrefix(outDir, "http://192.168.1.10:8798", "https://media.example.test", false)
	if err != nil || mig.Updated != 2 {
		t.Fatalf("migrate unexpected: err=%v mig=%+v", err, mig)
	}
	updated, _ := os.ReadFile(filepath.Join(outDir, "Movie.2025.strm"))
	if !strings.HasPrefix(string(updated), "https://media.example.test/play/") {
		t.Fatalf("migrated URL mismatch: %q", string(updated))
	}
}

type nfoFakeClouds struct {
	tree    map[string][]cloud.Entry
	baseURL string
}

func (f *nfoFakeClouds) List(_ context.Context, _ string, parent string) ([]cloud.Entry, error) {
	return f.tree[parent], nil
}

func (f *nfoFakeClouds) Resolve(_ context.Context, m cloud.Media) (cloud.PlaybackTarget, error) {
	return cloud.PlaybackTarget{URL: f.baseURL + "/" + m.Name, Mode: "302"}, nil
}

func (f *nfoFakeClouds) Trash(_ context.Context, _ cloud.Media) error { return nil }

func TestGeneratorCopyNFOSidecars(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/Show.S01E01.nfo":
			_, _ = w.Write([]byte("<episodedetails><title>Ep1</title></episodedetails>"))
		case "/tvshow.nfo":
			_, _ = w.Write([]byte("<tvshow><title>Show</title></tvshow>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	key := make([]byte, 32)
	acc := cloud.Account{ID: "acc1", Provider: "115", Root: "0"}
	clouds := &nfoFakeClouds{
		baseURL: srv.URL,
		tree: map[string][]cloud.Entry{
			"0": {
				{ID: "1", Name: "Show.S01E01.mkv", Size: 2048},
				{ID: "2", Name: "Show.S01E01.nfo", Size: 64},
				{ID: "3", Name: "tvshow.nfo", Size: 64},
			},
		},
	}

	// CopyNFO = false must not download NFO files.
	outOff := t.TempDir()
	gen := &Generator{Clouds: clouds, MediaClient: srv.Client()}
	resOff, err := gen.Run(context.Background(), RunRequest{
		Account:     acc,
		OutputDir:   outOff,
		BasePlayURL: "http://192.168.1.10:8798",
		PlayKey:     key,
		Mode:        "full",
		CopyNFO:     false,
	})
	if err != nil || resOff.NFOs != 0 {
		t.Fatalf("expected 0 NFOs when CopyNFO=false, got err=%v res=%+v", err, resOff)
	}

	// CopyNFO = true downloads both matching episode NFO and directory-level tvshow.nfo.
	outOn := t.TempDir()
	resOn, err := gen.Run(context.Background(), RunRequest{
		Account:     acc,
		OutputDir:   outOn,
		BasePlayURL: "http://192.168.1.10:8798",
		PlayKey:     key,
		Mode:        "full",
		CopyNFO:     true,
	})
	if err != nil || resOn.NFOs != 2 {
		t.Fatalf("expected 2 NFOs when CopyNFO=true, got err=%v res=%+v", err, resOn)
	}
	if raw, err := os.ReadFile(filepath.Join(outOn, "Show.S01E01.nfo")); err != nil || !strings.Contains(string(raw), "Ep1") {
		t.Fatalf("missing episode NFO: err=%v raw=%q", err, string(raw))
	}
	if raw, err := os.ReadFile(filepath.Join(outOn, "tvshow.nfo")); err != nil || !strings.Contains(string(raw), "Show") {
		t.Fatalf("missing tvshow.nfo: err=%v raw=%q", err, string(raw))
	}
}
