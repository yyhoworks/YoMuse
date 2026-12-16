package dashboard

import (
	"context"
	"encoding/json"
	"math"
	"path"
	"sort"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/store"
)

// StorageVolume describes a single deduplicated storage volume.
type StorageVolume struct {
	Label   string  `json:"label"`
	Path    string  `json:"path"`
	Total   uint64  `json:"total"`
	Used    uint64  `json:"used"`
	Free    uint64  `json:"free"`
	Percent float64 `json:"percent"`
}

// StorageSummary aggregates real mounted data/media volumes without double-counting shared filesystems.
type StorageSummary struct {
	Total   uint64          `json:"total_storage"`
	Used    uint64          `json:"used_storage"`
	Free    uint64          `json:"free_storage"`
	Volumes []StorageVolume `json:"volumes"`
}

type volumeCandidate struct {
	FSKey      string
	Path       string
	Label      string
	Total      uint64
	Used       uint64
	Free       uint64
	Configured bool
}

type directoryConfigEntry struct {
	DownloadPath string `json:"download_path"`
	LibraryPath  string `json:"library_path"`
}

func parseConfiguredDirectoryPaths(ctx context.Context, st *store.Store) []string {
	if st == nil {
		return nil
	}
	raw, ok, err := st.GetSetting(ctx, "Directories")
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	var entries []directoryConfigEntry
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		return nil
	}
	seen := make(map[string]struct{}, len(entries)*2)
	out := make([]string, 0, len(entries)*2)
	for _, entry := range entries {
		for _, p := range []string{entry.DownloadPath, entry.LibraryPath} {
			clean := strings.TrimSpace(p)
			if clean == "" {
				continue
			}
			if _, exists := seen[clean]; exists {
				continue
			}
			seen[clean] = struct{}{}
			out = append(out, clean)
		}
	}
	return out
}

func volumeLabelFromPath(p string) string {
	clean := path.Clean(strings.ReplaceAll(strings.TrimSpace(p), "\\", "/"))
	if clean == "" || clean == "." || clean == "/" {
		return "root"
	}
	base := path.Base(clean)
	if base == "" || base == "." || base == "/" {
		return clean
	}
	return base
}

func aggregateVolumes(candidates []volumeCandidate, systemFSKeys map[string]struct{}) StorageSummary {
	if len(candidates) == 0 {
		return StorageSummary{Volumes: []StorageVolume{}}
	}

	isSystemFS := func(key string) bool {
		if key == "" || len(systemFSKeys) == 0 {
			return false
		}
		_, ok := systemFSKeys[key]
		return ok
	}

	hasNonSystem := false
	for _, c := range candidates {
		if c.Total == 0 || c.FSKey == "" {
			continue
		}
		if !isSystemFS(c.FSKey) {
			hasNonSystem = true
			break
		}
	}

	byKey := make(map[string]volumeCandidate, len(candidates))
	for _, c := range candidates {
		if c.Total == 0 || c.FSKey == "" {
			continue
		}
		// Skip container root/data filesystem (including shared Btrfs subvolumes on the same block device)
		// when dedicated media/download volumes exist, unless explicitly configured in Directories.
		if hasNonSystem && isSystemFS(c.FSKey) && !c.Configured {
			continue
		}
		if prev, exists := byKey[c.FSKey]; exists {
			if len(c.Path) < len(prev.Path) {
				c.Configured = c.Configured || prev.Configured
				byKey[c.FSKey] = c
			} else if c.Configured && !prev.Configured {
				prev.Configured = true
				byKey[c.FSKey] = prev
			}
			continue
		}
		byKey[c.FSKey] = c
	}

	if len(byKey) == 0 {
		for _, c := range candidates {
			if c.Total == 0 || c.FSKey == "" {
				continue
			}
			if _, exists := byKey[c.FSKey]; !exists {
				byKey[c.FSKey] = c
			}
		}
	}

	vols := make([]StorageVolume, 0, len(byKey))
	var totalSum, usedSum, freeSum uint64
	for _, c := range byKey {
		label := strings.TrimSpace(c.Label)
		if label == "" {
			label = volumeLabelFromPath(c.Path)
		}
		pct := 0.0
		if c.Total > 0 {
			pct = math.Round((float64(c.Used)/float64(c.Total))*1000) / 10
		}
		vols = append(vols, StorageVolume{
			Label:   label,
			Path:    c.Path,
			Total:   c.Total,
			Used:    c.Used,
			Free:    c.Free,
			Percent: pct,
		})
		totalSum += c.Total
		usedSum += c.Used
		freeSum += c.Free
	}

	sort.Slice(vols, func(i, j int) bool {
		li := strings.ToLower(vols[i].Label)
		lj := strings.ToLower(vols[j].Label)
		if li != lj {
			return li < lj
		}
		return vols[i].Path < vols[j].Path
	})

	return StorageSummary{
		Total:   totalSum,
		Used:    usedSum,
		Free:    freeSum,
		Volumes: vols,
	}
}
