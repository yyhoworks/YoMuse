package transfer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestMatchCategoryYAMLStrictMetadataPrevents2160pAnimeBug(t *testing.T) {
	standardYAML := `
movie:
  动画电影:
    genre_ids: '16'
  华语电影:
    original_language: 'zh,cn,bo,za'
  欧美电影:
    origin_country: 'US,GB,FR'
  其他电影:
tv:
  国漫:
    genre_ids: '16'
    origin_country: 'CN,TW,HK'
  日番:
    genre_ids: '16'
    origin_country: 'JP'
  国产剧:
    origin_country: 'CN,TW,HK'
  未分类:
`
	// Regression: a 2160p live-action sci-fi movie MUST NOT match genre_ids: '16' ("2160p" contains "16").
	got := matchCategoryYAML(standardYAML, "电影", CategoryMeta{
		GenreIDs:         []int{28, 878},
		OriginCountries:  []string{"US"},
		OriginalLanguage: "en",
		Year:             "2016",
		Haystack:         "arrival.2016.2160p.hdr.mkv",
	})
	if got != "欧美电影" {
		t.Fatalf("expected 欧美电影 (NOT 动画电影), got %q", got)
	}

	// Real animation with genre 16 + JP must match 日番 (AND across genre_ids + origin_country).
	gotJP := matchCategoryYAML(standardYAML, "电视剧", CategoryMeta{
		GenreIDs:        []int{16, 10759},
		OriginCountries: []string{"JP"},
		Haystack:        "frieren.s01e01.1080p.mkv",
	})
	if gotJP != "日番" {
		t.Fatalf("expected 日番, got %q", gotJP)
	}

	// Real animation with genre 16 + CN must match 国漫.
	gotCN := matchCategoryYAML(standardYAML, "电视剧", CategoryMeta{
		GenreIDs:        []int{16},
		OriginCountries: []string{"CN"},
		Haystack:        "fanren.s01e01.2160p.mkv",
	})
	if gotCN != "国漫" {
		t.Fatalf("expected 国漫, got %q", gotCN)
	}

	// Unmatched movie falls through to empty catch-all "其他电影".
	gotFallback := matchCategoryYAML(standardYAML, "电影", CategoryMeta{
		GenreIDs:         []int{99},
		OriginCountries:  []string{"KR"},
		OriginalLanguage: "ko",
		Haystack:         "doc.2160p.mkv",
	})
	if gotFallback != "其他电影" {
		t.Fatalf("expected catch-all 其他电影, got %q", gotFallback)
	}

	// Unknown/typo YAML rule keys MUST fail closed instead of matching every item.
	typoYAML := "movie:\n  误配分类:\n    genr_id_typo: '16'\n  兜底:\n"
	if gotTypo := matchCategoryYAML(typoYAML, "电影", CategoryMeta{GenreIDs: []int{28}}); gotTypo != "兜底" {
		t.Fatalf("unknown category.yaml key must fail closed, got %q", gotTypo)
	}
}

func TestOverwritePoliciesRichTemplateNFOAndWatchFolder(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(tmp, "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	posterSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("fake-jpeg-bytes"))
	}))
	defer posterSrv.Close()

	watchDir := filepath.Join(tmp, "watch")
	libDir := filepath.Join(tmp, "library")
	_ = os.MkdirAll(watchDir, 0o755)
	_ = os.MkdirAll(libDir, 0o755)

	smallSrc := filepath.Join(watchDir, "Arrival.2016.2160p.mkv")
	largeSrc := filepath.Join(tmp, "Arrival.2016.2160p.REMUX.mkv")
	_ = os.WriteFile(smallSrc, []byte("small-1080p"), 0o644)
	_ = os.WriteFile(largeSrc, []byte("much-larger-2160p-remux-payload"), 0o644)

	dirsJSON, _ := json.Marshal([]map[string]any{{
		"name":          "本地监控目录",
		"media_type":    "电影",
		"download_path": watchDir,
		"library_path":  libDir,
		"transfer_type": "copy",
		"monitor_type":  "directory",
		"scraping":      true,
	}})
	_ = st.SetSetting(ctx, "Directories", string(dirsJSON))
	_ = st.SetSetting(ctx, "category.yaml", "movie:\n  动画电影:\n    genre_ids: '16'\n  欧美电影:\n    origin_country: 'US'\n")
	_ = st.SetSetting(ctx, "MOVIE_RENAME_FORMAT", "{title}.{year}.{tmdbid}{fileExt}")

	svc := New(st, nil, nil, nil)
	svc.SetRecognizer(func(_ context.Context, _, _, _, _, _ string, _ int) (RecognizedInfo, error) {
		return RecognizedInfo{
			TmdbID:           329865,
			Title:            "降临",
			OriginalTitle:    "Arrival",
			Year:             "2016",
			MediaType:        "电影",
			Overview:         "First contact.",
			PosterPath:       posterSrv.URL + "/poster.jpg",
			VoteAverage:      7.6,
			GenreIDs:         []int{18, 878},
			OriginCountries:  []string{"US"},
			OriginalLanguage: "en",
			IMDbID:           "tt2543164",
		}, nil
	})

	// 1. Watch-folder AutoTransferCompleted organizes without qBittorrent, populates real tmdb_id,
	//    routes to 欧美电影 (not 动画电影), writes rich NFO + poster.jpg, and applies custom template.
	rep, err := svc.AutoTransferCompleted(ctx)
	if err != nil {
		t.Fatalf("AutoTransferCompleted: %v", err)
	}
	if rep.Transferred != 1 || len(rep.Destinations) != 1 {
		t.Fatalf("expected 1 watch-folder transfer, got %+v", rep)
	}
	dest := rep.Destinations[0]
	if !strings.Contains(dest, filepath.Join("欧美电影", "降临 (2016)", "降临.2016.329865.mkv")) {
		t.Fatalf("unexpected dest path: %s", dest)
	}
	nfoRaw, err := os.ReadFile(strings.TrimSuffix(dest, ".mkv") + ".nfo")
	if err != nil || !strings.Contains(string(nfoRaw), "<originaltitle>Arrival</originaltitle>") || !strings.Contains(string(nfoRaw), "tt2543164") {
		t.Fatalf("expected rich NFO with originaltitle & imdb, got err=%v raw=%s", err, string(nfoRaw))
	}
	if posterBytes, err := os.ReadFile(filepath.Join(filepath.Dir(dest), "poster.jpg")); err != nil || string(posterBytes) != "fake-jpeg-bytes" {
		t.Fatalf("expected poster.jpg scraped, got err=%v", err)
	}
	var savedTmdb int
	if err := st.DB().QueryRowContext(ctx, `SELECT tmdb_id FROM transfer_history WHERE status = 1 ORDER BY id DESC LIMIT 1`).Scan(&savedTmdb); err != nil || savedTmdb != 329865 {
		t.Fatalf("expected transfer_history.tmdb_id=329865, got %d err=%v", savedTmdb, err)
	}

	// 2. OverwriteMode "never" protects existing file from being overwritten by larger file.
	resNever, err := svc.Organize(ctx, ManualRequest{
		SrcPath:       largeSrc,
		DestRoot:      libDir,
		Category:      "欧美电影",
		Mode:          "copy",
		OverwriteMode: "never",
		MediaType:     "电影",
		Title:         "降临",
		Year:          "2016",
		TmdbID:        329865,
		Template:      "{title}.{year}.{tmdbid}{fileExt}",
	})
	if err != nil || !resNever.Skipped {
		t.Fatalf("expected never mode to skip existing dest, got res=%+v err=%v", resNever, err)
	}
	if cur, _ := os.ReadFile(dest); string(cur) != "small-1080p" {
		t.Fatalf("never mode overwrote existing dest: %q", string(cur))
	}

	// 3. OverwriteMode "size" upgrades when incoming file is strictly larger, then skips smaller/equal.
	resSize, err := svc.Organize(ctx, ManualRequest{
		SrcPath:       largeSrc,
		DestRoot:      libDir,
		Category:      "欧美电影",
		Mode:          "copy",
		OverwriteMode: "size",
		MediaType:     "电影",
		Title:         "降临",
		Year:          "2016",
		TmdbID:        329865,
		Template:      "{title}.{year}.{tmdbid}{fileExt}",
	})
	if err != nil || resSize.Skipped {
		t.Fatalf("expected size mode to overwrite smaller file with larger REMUX, got res=%+v err=%v", resSize, err)
	}
	if cur, _ := os.ReadFile(dest); string(cur) != "much-larger-2160p-remux-payload" {
		t.Fatalf("size mode did not upgrade file: %q", string(cur))
	}
	resSmaller, err := svc.Organize(ctx, ManualRequest{
		SrcPath:       smallSrc,
		DestRoot:      libDir,
		Category:      "欧美电影",
		Mode:          "copy",
		OverwriteMode: "size",
		MediaType:     "电影",
		Title:         "降临",
		Year:          "2016",
		TmdbID:        329865,
		Template:      "{title}.{year}.{tmdbid}{fileExt}",
	})
	if err != nil || !resSmaller.Skipped {
		t.Fatalf("expected size mode to protect larger file from smaller overwrite, got res=%+v err=%v", resSmaller, err)
	}
}
