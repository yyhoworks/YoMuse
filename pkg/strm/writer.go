package strm

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// AtomicPublish writes content to dest via a temp file + rename only when missing or changed.
func AtomicPublish(dest string, content []byte) (created bool, changed bool, err error) {
	if existing, rerr := os.ReadFile(dest); rerr == nil {
		if bytes.Equal(existing, content) {
			return false, false, nil
		}
	} else if !os.IsNotExist(rerr) {
		return false, false, rerr
	} else {
		created = true
	}
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, false, err
	}
	tmp, err := os.CreateTemp(dir, ".yomovie-strm-*")
	if err != nil {
		return false, false, err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return false, false, err
	}
	if err := tmp.Close(); err != nil {
		return false, false, err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return false, false, err
	}
	cleanup = false
	return created, true, nil
}

// MigrateReport summarizes a batch STRM playback URL prefix migration.
type MigrateReport struct {
	Scanned int      `json:"scanned"`
	Matched int      `json:"matched"`
	Updated int      `json:"updated"`
	DryRun  bool     `json:"dry_run"`
	Samples []string `json:"samples,omitempty"`
}

// MigratePrefix rewrites STRM files under rootDir whose trimmed URL starts with oldPrefix.
func MigratePrefix(rootDir, oldPrefix, newPrefix string, dryRun bool) (MigrateReport, error) {
	rep := MigrateReport{DryRun: dryRun}
	oldPrefix = strings.TrimRight(strings.TrimSpace(oldPrefix), "/")
	newPrefix = strings.TrimRight(strings.TrimSpace(newPrefix), "/")
	if oldPrefix == "" || newPrefix == "" {
		return rep, errors.New("旧前缀和新前缀均不能为空")
	}
	if oldPrefix == newPrefix {
		return rep, nil
	}
	err := filepath.WalkDir(rootDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.EqualFold(filepath.Ext(d.Name()), ".strm") {
			return nil
		}
		rep.Scanned++
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		line := strings.TrimSpace(string(raw))
		if !strings.HasPrefix(line, oldPrefix) {
			return nil
		}
		rep.Matched++
		next := newPrefix + strings.TrimPrefix(line, oldPrefix) + "\n"
		if len(rep.Samples) < 20 {
			rel, _ := filepath.Rel(rootDir, p)
			rep.Samples = append(rep.Samples, filepath.ToSlash(rel))
		}
		if dryRun {
			return nil
		}
		if _, changed, err := AtomicPublish(p, []byte(next)); err != nil {
			return err
		} else if changed {
			rep.Updated++
		}
		return nil
	})
	return rep, err
}

// ExpectedFile represents one indexed STRM entry expected to exist on disk.
type ExpectedFile struct {
	MediaID  string `json:"media_id"`
	DestPath string `json:"dest_path"`
	Content  string `json:"content"`
}

// RepairReport summarizes missing or drifted STRM files repaired on disk.
type RepairReport struct {
	Checked  int      `json:"checked"`
	Missing  int      `json:"missing"`
	Drifted  int      `json:"drifted"`
	Repaired int      `json:"repaired"`
	DryRun   bool     `json:"dry_run"`
	Samples  []string `json:"samples,omitempty"`
}

// RepairMissing audits expected STRM entries and recreates any missing or drifted files.
func RepairMissing(expected []ExpectedFile, dryRun bool) (RepairReport, error) {
	rep := RepairReport{DryRun: dryRun}
	for _, item := range expected {
		rep.Checked++
		want := []byte(strings.TrimSpace(item.Content) + "\n")
		existing, err := os.ReadFile(item.DestPath)
		switch {
		case os.IsNotExist(err):
			rep.Missing++
		case err != nil:
			return rep, err
		case !bytes.Equal(bytes.TrimSpace(existing), bytes.TrimSpace(want)):
			rep.Drifted++
		default:
			continue
		}
		if len(rep.Samples) < 20 {
			rep.Samples = append(rep.Samples, filepath.ToSlash(item.DestPath))
		}
		if dryRun {
			continue
		}
		if _, changed, err := AtomicPublish(item.DestPath, want); err != nil {
			return rep, err
		} else if changed {
			rep.Repaired++
		}
	}
	return rep, nil
}
