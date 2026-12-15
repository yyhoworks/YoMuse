package migrate

import (
	"path/filepath"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestMP3ReimportPreservesCloudStorageWhenLegacySnapshotOmitsIt(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	first := MP3Snapshot{
		TransferHistory: []MP3TransferHistory{
			{
				SrcPath:     "/dl/demo.mkv",
				DestPath:    "/cloud/Demo (2025)/Demo.mkv",
				SrcStorage:  "local",
				DestStorage: "u115",
				FileSize:    123456789,
				Date:        "2026-12-15 19:37:43",
				Mode:        "move",
				MediaType:   "电影",
				Title:       "Demo",
				Year:        "2025",
				Status:      true,
			},
		},
	}
	if _, err := ImportSnapshot(t.Context(), st, first); err != nil {
		t.Fatal(err)
	}

	// Legacy re-import omits SrcStorage/DestStorage/FileSize/Date but adds Image.
	legacy := MP3Snapshot{
		TransferHistory: []MP3TransferHistory{
			{
				SrcPath:  "/dl/demo.mkv",
				DestPath: "/cloud/Demo (2025)/Demo.mkv",
				Image:    "https://image.tmdb.org/t/p/w500/demo12345678901234567890.jpg",
				Status:   true,
			},
		},
	}
	if _, err := ImportSnapshot(t.Context(), st, legacy); err != nil {
		t.Fatal(err)
	}

	var srcSt, destSt, img string
	var sz int64
	if err := st.DB().QueryRowContext(t.Context(),
		`SELECT src_storage, dest_storage, file_size, image FROM transfer_history WHERE src_path = '/dl/demo.mkv'`,
	).Scan(&srcSt, &destSt, &sz, &img); err != nil {
		t.Fatal(err)
	}
	if srcSt != "local" || destSt != "u115" || sz != 123456789 || img == "" {
		t.Fatalf("expected cloud dest_storage=u115 and size preserved with image backfilled, got src=%q dest=%q size=%d img=%q", srcSt, destSt, sz, img)
	}
}
