package transfer

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/yyhoworks/YoMovie/internal/store"
)

func TestOrganizeHardlinkSubtitleAndOptionalNFO(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(tmp, "yomovie.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	srcDir := filepath.Join(tmp, "downloads")
	destRoot := filepath.Join(tmp, "library")
	_ = os.MkdirAll(srcDir, 0o755)

	srcVideo := filepath.Join(srcDir, "Demo.Show.S01E02.2025.mkv")
	srcSub := filepath.Join(srcDir, "Demo.Show.S01E02.2025.zh.ass")
	_ = os.WriteFile(srcVideo, []byte("video-bytes"), 0o644)
	_ = os.WriteFile(srcSub, []byte("sub-bytes"), 0o644)

	svc := New(st, nil, nil, nil)
	res, err := svc.Organize(ctx, ManualRequest{
		SrcPath:   srcVideo,
		DestRoot:  destRoot,
		Mode:      "link",
		MediaType: "电视剧",
		Category:  "国产剧",
		Title:     "示范剧集",
		Year:      "2025",
		TmdbID:    12345,
		Season:    1,
		Episode:   2,
		WriteNFO:  false,
	})
	if err != nil {
		t.Fatalf("organize failed: %v", err)
	}
	if res.Subtitles != 1 || res.NFOWrote {
		t.Fatalf("expected 1 subtitle and WriteNFO=false, got %+v", res)
	}
	wantDest := filepath.Join(destRoot, "国产剧", "示范剧集 (2025)", "Season 1", "示范剧集 - S01E02.mkv")
	if res.DestPath != wantDest {
		t.Fatalf("dest mismatch: got %q want %q", res.DestPath, wantDest)
	}
	if _, err := os.Stat(wantDest); err != nil {
		t.Fatalf("dest video missing: %v", err)
	}
	wantSub := filepath.Join(destRoot, "国产剧", "示范剧集 (2025)", "Season 1", "示范剧集 - S01E02.zh.ass")
	if _, err := os.Stat(wantSub); err != nil {
		t.Fatalf("dest subtitle missing: %v", err)
	}
}
