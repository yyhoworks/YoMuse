package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMigrateLegacyDB(t *testing.T) {
	t.Run("migrates legacy yomovie db and wal sidecars", func(t *testing.T) {
		dir := t.TempDir()
		oldDB := filepath.Join(dir, "yomovie.db")
		_ = os.WriteFile(oldDB, []byte("sqlite-bytes"), 0o644)
		_ = os.WriteFile(oldDB+"-wal", []byte("wal-bytes"), 0o644)
		_ = os.WriteFile(oldDB+"-shm", []byte("shm-bytes"), 0o644)

		if err := migrateLegacyDB(dir); err != nil {
			t.Fatalf("migrateLegacyDB: %v", err)
		}
		newDB := filepath.Join(dir, "yomuse.db")
		for _, suffix := range []string{"", "-wal", "-shm"} {
			if _, err := os.Stat(newDB + suffix); err != nil {
				t.Fatalf("expected migrated file %s: %v", newDB+suffix, err)
			}
			if _, err := os.Stat(oldDB + suffix); !os.IsNotExist(err) {
				t.Fatalf("expected legacy file %s moved away", oldDB+suffix)
			}
		}
	})

	t.Run("keeps existing yomuse db untouched", func(t *testing.T) {
		dir := t.TempDir()
		oldDB := filepath.Join(dir, "yomovie.db")
		newDB := filepath.Join(dir, "yomuse.db")
		_ = os.WriteFile(oldDB, []byte("legacy"), 0o644)
		_ = os.WriteFile(newDB, []byte("current"), 0o644)

		if err := migrateLegacyDB(dir); err != nil {
			t.Fatalf("migrateLegacyDB: %v", err)
		}
		got, _ := os.ReadFile(newDB)
		if string(got) != "current" {
			t.Fatalf("expected yomuse.db untouched, got %q", string(got))
		}
	})
}
