package transfer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yyhoworks/YoMovie/internal/store"
)

func TestOrganizeHardlinkSubtitleSameFileAndPathContainment(t *testing.T) {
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
		Title:     "示范 & 剧集",
		Year:      "2025",
		TmdbID:    12345,
		Season:    1,
		Episode:   2,
		WriteNFO:  true,
	})
	if err != nil {
		t.Fatalf("organize failed: %v", err)
	}
	if res.Subtitles != 1 || !res.NFOWrote {
		t.Fatalf("expected 1 subtitle and WriteNFO=true, got %+v", res)
	}
	// Verify XML-escaped episodedetails NFO.
	nfoBytes, err := os.ReadFile(strings.TrimSuffix(res.DestPath, ".mkv") + ".nfo")
	if err != nil || !strings.Contains(string(nfoBytes), "<episodedetails>") || !strings.Contains(string(nfoBytes), "&amp;") {
		t.Fatalf("invalid NFO output: err=%v content=%q", err, string(nfoBytes))
	}

	// Same-file reorganization MUST NOT delete the only copy.
	if _, err := svc.Organize(ctx, ManualRequest{
		SrcPath:   res.DestPath,
		DestRoot:  destRoot,
		Mode:      "move",
		MediaType: "电视剧",
		Category:  "国产剧",
		Title:     "示范 & 剧集",
		Year:      "2025",
		Season:    1,
		Episode:   2,
	}); err != nil {
		t.Fatalf("same-file reorganize failed: %v", err)
	}
	if data, err := os.ReadFile(res.DestPath); err != nil || string(data) != "video-bytes" {
		t.Fatalf("same-file reorganize destroyed file: err=%v data=%q", err, string(data))
	}

	// Path traversal inputs in Year/Title/Template must NEVER escape DestRoot.
	dest, err := RenderDestination(ManualRequest{
		SrcPath:  srcVideo,
		DestRoot: destRoot,
		Title:    "../../escape",
		Year:     "../etc",
		Template: "../../../pwn{{fileExt}}",
	})
	if err == nil {
		absRoot, _ := filepath.Abs(destRoot)
		rel, rerr := filepath.Rel(absRoot, dest)
		if rerr != nil || strings.HasPrefix(rel, "..") {
			t.Fatalf("destination escaped DestRoot: %q (rel=%q)", dest, rel)
		}
	}
}
