package dashboard

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/yyhoworks/YoMuse/internal/store"
	"github.com/yyhoworks/YoMuse/internal/system"
)

func TestDashboardSystemInfoAndScheduleProgress(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	sysSvc := system.New(t.Context(), st, nil, "v0.2.2", nil)
	svc := New(st, sysSvc, nil)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/system", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Success bool `json:"success"`
		Data    struct {
			Hostname        string `json:"hostname"`
			OperatingSystem string `json:"operating_system"`
			Runtime         *int64 `json:"runtime"`
			Version         string `json:"version"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !env.Success || env.Data.Hostname == "" || env.Data.OperatingSystem == "" || env.Data.Runtime == nil || *env.Data.Runtime < 0 || env.Data.Version != "v0.2.2" {
		t.Fatalf("unexpected system info payload: %+v", env)
	}

	progRec := httptest.NewRecorder()
	mux.ServeHTTP(progRec, httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/schedule/rss_poll/progress", nil))
	if progRec.Code != http.StatusOK {
		t.Fatalf("schedule progress expected 200, got %d", progRec.Code)
	}
}

func TestAggregateVolumesDeduplicatesAndExcludesUnconfiguredRoot(t *testing.T) {
	const gb = uint64(1024 * 1024 * 1024)
	sysKeys := map[string]struct{}{"src:/dev/mapper/cachedev_1": {}}
	summary := aggregateVolumes([]volumeCandidate{
		{FSKey: "src:/dev/mapper/cachedev_1", Path: "/data", Label: "data", Total: 47 * gb, Used: 30 * gb, Free: 17 * gb, Configured: false},
		{FSKey: "src:/dev/mapper/cachedev_1", Path: "/ssd", Label: "ssd", Total: 47 * gb, Used: 30 * gb, Free: 17 * gb, Configured: false},
		{FSKey: "src:/dev/mapper/cachedev_1", Path: "/CloudNAS", Label: "CloudNAS", Total: 47 * gb, Used: 30 * gb, Free: 17 * gb, Configured: false},
		{FSKey: "src:/dev/mapper/cachedev_5", Path: "/sata1", Label: "sata1", Total: 12000 * gb, Used: 9600 * gb, Free: 2400 * gb, Configured: false},
		{FSKey: "src:/dev/mapper/cachedev_5", Path: "/sata1/Video/Movies", Label: "Movies", Total: 12000 * gb, Used: 9600 * gb, Free: 2400 * gb, Configured: true},
		{FSKey: "src:/dev/mapper/cachedev_4", Path: "/sata2", Label: "sata2", Total: 2000 * gb, Used: 1400 * gb, Free: 600 * gb, Configured: true},
		{FSKey: "src:/dev/mapper/cachedev_2", Path: "/sata4", Label: "sata4", Total: 900 * gb, Used: 700 * gb, Free: 200 * gb, Configured: false},
	}, sysKeys)

	if len(summary.Volumes) != 3 {
		t.Fatalf("expected 3 deduplicated media volumes, got %d: %+v", len(summary.Volumes), summary.Volumes)
	}
	if summary.Volumes[0].Label != "sata1" || summary.Volumes[1].Label != "sata2" || summary.Volumes[2].Label != "sata4" {
		t.Fatalf("unexpected volume order/labels: %+v", summary.Volumes)
	}
	if summary.Total != (12000+2000+900)*gb {
		t.Fatalf("expected total=%d, got %d", (12000+2000+900)*gb, summary.Total)
	}
	if summary.Free != (2400+600+200)*gb {
		t.Fatalf("expected free=%d, got %d", (2400+600+200)*gb, summary.Free)
	}
}

func TestAggregateVolumesFallsBackToSingleRootVolume(t *testing.T) {
	const gb = uint64(1024 * 1024 * 1024)
	sysKeys := map[string]struct{}{"src:/dev/mapper/cachedev_1": {}}
	summary := aggregateVolumes([]volumeCandidate{
		{FSKey: "src:/dev/mapper/cachedev_1", Path: "/data", Label: "data", Total: 100 * gb, Used: 40 * gb, Free: 60 * gb, Configured: false},
	}, sysKeys)

	if len(summary.Volumes) != 1 || summary.Total != 100*gb || summary.Free != 60*gb {
		t.Fatalf("expected single root fallback volume, got %+v", summary)
	}
}

func TestDashboardTransferTrendReturnsChronologicalSevenDays(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	today := time.Now().Format("2006-01-02") + " 12:00:00"
	twoDaysAgo := time.Now().AddDate(0, 0, -2).Format("2006-01-02") + " 08:30:00"
	_, err = st.DB().ExecContext(t.Context(), `
		INSERT INTO transfer_history (src_path, dest_path, mode, media_type, title, year, status, created_at)
		VALUES
			('/a/1.mkv', '/b/1.mkv', 'link', '电影', 'Demo1', '2026', 1, ?),
			('/a/2.mkv', '/b/2.mkv', 'link', '电影', 'Demo2', '2026', 1, ?),
			('/a/3.mkv', '/b/3.mkv', 'link', '电影', 'Demo3', '2026', 1, ?),
			('/a/4.mkv', '/b/4.mkv', 'link', '电影', 'Fail1', '2026', 0, ?)
	`, today, today, twoDaysAgo, today)
	if err != nil {
		t.Fatal(err)
	}

	svc := New(st, nil, nil)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/dashboard/transfer", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Success bool  `json:"success"`
		Data    []int `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(env.Data) != 7 {
		t.Fatalf("expected 7 daily counts, got %v", env.Data)
	}
	if env.Data[6] != 2 || env.Data[4] != 1 || env.Data[5] != 0 {
		t.Fatalf("expected [.., 1, 0, 2], got %v", env.Data)
	}
}

func TestAutoMountFilterRejectsTinyReadOnlyAndVirtualMounts(t *testing.T) {
	// M3: 4MB 100%-full mount, ro mounts, erofs/vfat/fuse.*, loop devices, /snap, /efi must all be skipped.
	if !shouldSkipAutoMount("/dev/vdb", "/metadata", "ext4", "rw", 4<<20) {
		t.Fatal("M3: expected 4MB auto-discovered mount to be skipped")
	}
	if !shouldSkipAutoMount("/dev/vdc", "/mnt/rodata", "ext4", "ro,relatime", 10<<30) {
		t.Fatal("M3: expected read-only mount to be skipped")
	}
	if !shouldSkipAutoMount("/dev/sda1", "/efi", "vfat", "rw", 512<<20) {
		t.Fatal("M3: expected vfat /efi mount to be skipped")
	}
	if !shouldSkipAutoMount("/dev/loop0", "/snap/core", "erofs", "ro", 512<<20) {
		t.Fatal("M3: expected loop/erofs /snap mount to be skipped")
	}
	if !shouldSkipAutoMount("remote", "/mnt/cloud", "fuse.mycustomfs", "rw", 10<<40) {
		t.Fatal("M3: expected generic fuse.* mount to be skipped")
	}
	if shouldSkipAutoMount("/dev/mapper/vg-vol1", "/volume1", "btrfs", "rw,relatime", 4<<40) {
		t.Fatal("M3: expected real 4TB writable btrfs /volume1 to be kept")
	}
}
