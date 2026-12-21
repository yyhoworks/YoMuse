package downloader

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

func normalizeTransferMatch(raw string) string {
	s := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/")))
	return strings.TrimRight(s, "/")
}

func isSymlinkMode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "softlink", "symlink", "sym":
		return true
	default:
		return false
	}
}

func isTorrentMediaFile(name string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(name))) {
	case ".mkv", ".mp4", ".avi", ".ts", ".m2ts", ".mov", ".wmv", ".flv", ".iso", ".rmvb", ".webm", ".mpg", ".mpeg", ".m4v", ".strm":
		return true
	default:
		return false
	}
}

func buildValidTransferIndex(records []TransferRecord, deleteFiles, verifyDestExists bool) map[string]TransferRecord {
	idx := make(map[string]TransferRecord, len(records))
	for _, rec := range records {
		src := normalizeTransferMatch(rec.SrcPath)
		if src == "" {
			continue
		}
		if deleteFiles {
			if isSymlinkMode(rec.Mode) {
				continue
			}
			destNorm := normalizeTransferMatch(rec.DestPath)
			if destNorm == "" || destNorm == src {
				continue
			}
			if verifyDestExists {
				info, err := os.Lstat(strings.TrimSpace(rec.DestPath))
				if err != nil || info.Mode()&os.ModeSymlink != 0 {
					continue
				}
			}
		}
		idx[src] = rec
	}
	return idx
}

func isTorrentTransferred(tr Torrent, validTransfers map[string]TransferRecord) bool {
	if len(validTransfers) == 0 {
		return false
	}
	if len(tr.Files) > 0 {
		var selectedMedia, selectedAny []TorrentFile
		for _, f := range tr.Files {
			if f.Priority <= 0 {
				continue
			}
			selectedAny = append(selectedAny, f)
			if isTorrentMediaFile(f.Name) {
				selectedMedia = append(selectedMedia, f)
			}
		}
		required := selectedMedia
		if len(required) == 0 {
			required = selectedAny
		}
		if len(required) == 0 {
			return false
		}
		contentNorm := normalizeTransferMatch(tr.ContentPath)
		for _, f := range required {
			exact := normalizeTransferMatch(filepath.Join(tr.SavePath, f.Name))
			if exact != "" {
				if _, ok := validTransfers[exact]; ok {
					continue
				}
			}
			if len(required) == 1 && contentNorm != "" {
				if _, ok := validTransfers[contentNorm]; ok {
					continue
				}
			}
			return false
		}
		return true
	}
	contentPath := normalizeTransferMatch(tr.ContentPath)
	if contentPath == "" {
		return false
	}
	_, ok := validTransfers[contentPath]
	return ok
}

func (s *Service) loadTransferredRecords(ctx context.Context) []TransferRecord {
	if s.store == nil {
		return nil
	}
	rows, err := s.store.DB().QueryContext(ctx, `SELECT src_path, dest_path, mode FROM transfer_history WHERE status = 1`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []TransferRecord
	for rows.Next() {
		var rec TransferRecord
		if rows.Scan(&rec.SrcPath, &rec.DestPath, &rec.Mode) == nil {
			if normalizeTransferMatch(rec.SrcPath) != "" {
				out = append(out, rec)
			}
		}
	}
	return out
}
