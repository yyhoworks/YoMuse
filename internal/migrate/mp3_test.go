package migrate

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/yyhoworks/YoMovie/internal/store"
)

func TestImportSnapshotIdempotent(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomovie.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	snap := MP3Snapshot{
		CustomIdentifiers: []string{"DemoRaw => DemoClean", "OldTitle => NewTitle"},
		Directories:       []MP3Directory{{Name: "Movies", MediaType: "电影", SrcPath: "/downloads/movies", DestPath: "/media/movies", TransferType: "link"}},
		Subscriptions:     []MP3Subscription{{ID: "s1", Type: "电视剧", TmdbID: 999, Name: "DemoDrama", Year: "2025", Season: 1, State: "R"}},
		Sites:             []MP3Site{{ID: "pt1", Name: "DemoPT-1", Kind: "rss", RSS: "https://example.test/rss", HRHours: 72, Enabled: true}},
		PluginConfigs:     map[string]any{"QBAutoClean": map[string]any{"mponly": true}},
	}
	for i := 0; i < 2; i++ {
		rep, err := ImportSnapshot(ctx, st, snap)
		if err != nil {
			t.Fatalf("run %d import failed: %v", i, err)
		}
		if rep.Identifiers != 2 || rep.Directories != 1 || rep.Subscriptions != 1 || rep.Sites != 1 || rep.PluginConfigs != 1 {
			t.Fatalf("run %d unexpected report: %+v", i, rep)
		}
	}
}
