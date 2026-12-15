package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
)

// migrateLegacyDB preserves existing YoMovie data volumes by renaming legacy yomovie.db
// (along with any SQLite WAL/SHM sidecars) to yomuse.db when yomuse.db does not yet exist.
func migrateLegacyDB(dataDir string) error {
	newPath := filepath.Join(dataDir, "yomuse.db")
	oldPath := filepath.Join(dataDir, "yomovie.db")

	if _, err := os.Stat(newPath); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("stat %s: %w", newPath, err)
	}
	if _, err := os.Stat(oldPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("stat %s: %w", oldPath, err)
	}

	if err := os.Rename(oldPath, newPath); err != nil {
		return fmt.Errorf("rename legacy db %s -> %s: %w", oldPath, newPath, err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		oldSide := oldPath + suffix
		newSide := newPath + suffix
		if _, err := os.Stat(oldSide); err == nil {
			if rerr := os.Rename(oldSide, newSide); rerr != nil {
				return fmt.Errorf("rename legacy db sidecar %s -> %s: %w", oldSide, newSide, rerr)
			}
		}
	}
	log.Printf("migrated legacy database %s -> %s", oldPath, newPath)
	return nil
}
