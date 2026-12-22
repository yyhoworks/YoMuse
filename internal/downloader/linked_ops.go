package downloader

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// LinkedTorrentActionResult summarizes downloader-side stop/remove/HR protection actions
// triggered by Emby local linked media deletion across both qBittorrent and Transmission.
type LinkedTorrentActionResult struct {
	Matched        int      `json:"matched"`
	ProtectedHR    bool     `json:"protected_hr"`
	HRReason       string   `json:"hr_reason,omitempty"`
	StoppedHashes  []string `json:"stopped_hashes,omitempty"`
	DeletedHashes  []string `json:"deleted_hashes,omitempty"`
	Downloader     string   `json:"downloader,omitempty"`
	DownloaderType string   `json:"downloader_type,omitempty"`
	Errors         []string `json:"errors,omitempty"`
}

var linkedMediaExts = map[string]bool{
	".mkv": true, ".mp4": true, ".avi": true, ".rmvb": true, ".wmv": true,
	".mov": true, ".flv": true, ".ts": true, ".m2ts": true, ".webm": true,
	".iso": true, ".mpg": true, ".mpeg": true,
}

func isMediaFilePath(p string) bool {
	return linkedMediaExts[strings.ToLower(filepath.Ext(strings.TrimSpace(p)))]
}

func exactTorrentFilePathMatch(fullCandidate, targetSrc string) bool {
	c := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(fullCandidate), "\\", "/"), "/")
	t := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(targetSrc), "\\", "/"), "/")
	return c != "" && t != "" && strings.EqualFold(c, t)
}

func suffixTorrentFilePathMatch(fullCandidate, targetSrc string) bool {
	c := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(fullCandidate), "\\", "/"), "/")
	t := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(targetSrc), "\\", "/"), "/")
	if c == "" || t == "" {
		return false
	}
	lc, lt := strings.ToLower(c), strings.ToLower(t)
	if strings.Count(lc, "/") < 1 || strings.Count(lt, "/") < 1 {
		return false
	}
	baseParentC := pathLastTwo(lc)
	baseParentT := pathLastTwo(lt)
	return baseParentC != "" && baseParentC == baseParentT
}

func matchTorrentFilePath(fullCandidate, targetSrc string) bool {
	return exactTorrentFilePathMatch(fullCandidate, targetSrc) || suffixTorrentFilePathMatch(fullCandidate, targetSrc)
}

func pathLastTwo(p string) string {
	parts := strings.Split(strings.Trim(p, "/"), "/")
	if len(parts) < 2 {
		return ""
	}
	return parts[len(parts)-2] + "/" + parts[len(parts)-1]
}

// loadProtectedHRHashes reads persisted QB Butler H&R records + watchlist so Emby linked delete
// never deletes source files or torrents currently under H&R protection.
func (s *Service) loadProtectedHRHashes(ctx context.Context) (map[string]string, []string) {
	hashes := map[string]string{}
	var hrTags []string
	if s.store == nil {
		return hashes, hrTags
	}
	if raw, ok, _ := s.store.GetSetting(ctx, settingKeyHRRecords); ok && strings.TrimSpace(raw) != "" {
		var recs map[string]map[string]any
		if json.Unmarshal([]byte(raw), &recs) == nil {
			for h := range recs {
				if lh := strings.ToLower(strings.TrimSpace(h)); lh != "" {
					hashes[lh] = "命中 QB 任务管家 H&R 持久化记录"
				}
			}
		}
	}
	if raw, ok, _ := s.store.GetSetting(ctx, settingKeyWatchlist); ok && strings.TrimSpace(raw) != "" {
		var wl ButlerWatchlist
		if json.Unmarshal([]byte(raw), &wl) == nil {
			for _, it := range wl.Items {
				if it.StatusKey == "seeding" || it.StatusKey == "site_block" || it.StatusKey == "downloading" || it.StatusKey == "error" {
					if lh := strings.ToLower(strings.TrimSpace(it.Hash)); lh != "" {
						reason := strings.TrimSpace(it.Reason)
						if reason == "" {
							reason = "命中 H&R 守护队列（" + it.StatusLabel + "）"
						}
						hashes[lh] = reason
					}
				}
			}
		}
	}
	pol := s.LoadAutoCleanPolicy(ctx)
	for _, t := range pol.HRTags {
		if tt := strings.ToLower(strings.TrimSpace(t)); tt != "" {
			hrTags = append(hrTags, tt)
		}
	}
	if tt := strings.ToLower(strings.TrimSpace(pol.HRTag)); tt != "" {
		hrTags = append(hrTags, tt)
	}
	return hashes, hrTags
}

func tagsContainAny(tagList []string, needles []string) string {
	for _, raw := range tagList {
		t := strings.ToLower(strings.TrimSpace(raw))
		for _, n := range needles {
			if n != "" && t == n {
				return raw
			}
		}
	}
	return ""
}

// InspectLinkedFileHRProtection checks across all enabled QB + TR downloaders whether deleting srcPath
// would affect any H&R-protected torrent. Fails CLOSED if any configured downloader cannot be queried.
func (s *Service) InspectLinkedFileHRProtection(ctx context.Context, srcPath string) (bool, string) {
	if strings.TrimSpace(srcPath) == "" {
		return false, ""
	}
	hrHashes, hrTags := s.loadProtectedHRHashes(ctx)
	endpoints := s.ListConfiguredDownloaders(ctx)
	for _, ep := range endpoints {
		switch ep.Type {
		case "qbittorrent":
			qc := newQBEndpointClient(ep, s.client.Transport)
			if err := qc.login(ctx); err != nil {
				return true, fmt.Sprintf("下载器 %s 登录失败，H&R 安全模式已拦截删源: %v", ep.Name, err)
			}
			torrents, err := qc.listTorrents(ctx)
			if err != nil {
				return true, fmt.Sprintf("下载器 %s 列表查询失败，H&R 安全模式已拦截删源: %v", ep.Name, err)
			}
			matched := selectMatchingQBTorrents(ctx, qc, torrents, srcPath)
			for _, tr := range matched {
				if reason, ok := hrHashes[strings.ToLower(tr.Hash)]; ok {
					return true, fmt.Sprintf("%s (%s): %s", ep.Name, tr.Name, reason)
				}
				if hit := tagsContainAny(strings.Split(tr.Tags, ","), hrTags); hit != "" {
					return true, fmt.Sprintf("%s (%s): 命中 H&R 标签 [%s]", ep.Name, tr.Name, hit)
				}
			}
		case "transmission":
			tc := newTRClient(ep, s.client.Transport)
			torrents, err := tc.listTorrents(ctx, true)
			if err != nil {
				return true, fmt.Sprintf("下载器 %s RPC 失败，H&R 安全模式已拦截删源: %v", ep.Name, err)
			}
			matched := selectMatchingTRTorrents(torrents, srcPath)
			for _, tr := range matched {
				if reason, ok := hrHashes[strings.ToLower(tr.HashString)]; ok {
					return true, fmt.Sprintf("%s (%s): %s", ep.Name, tr.Name, reason)
				}
				if hit := tagsContainAny(tr.Labels, hrTags); hit != "" {
					return true, fmt.Sprintf("%s (%s): 命中 H&R 标签 [%s]", ep.Name, tr.Name, hit)
				}
			}
		}
	}
	return false, ""
}

// selectMatchingQBTorrents prefers exact full-path matches; only falls back to suffix matches
// when all suffix-matched torrents share a consistent torrent name (preventing cross-show collisions).
func selectMatchingQBTorrents(ctx context.Context, qc *qbEndpointClient, torrents []Torrent, srcPath string) []Torrent {
	var exact, suffix []Torrent
	for _, tr := range torrents {
		tier := qbTorrentMatchTier(ctx, qc, tr, srcPath)
		if tier == 1 {
			exact = append(exact, tr)
		} else if tier == 2 {
			suffix = append(suffix, tr)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	if len(suffix) <= 1 {
		return suffix
	}
	// Allow multiple cross-seeded torrents with identical torrent name; fail closed on distinct names.
	first := strings.ToLower(strings.TrimSpace(suffix[0].Name))
	for _, tr := range suffix[1:] {
		if strings.ToLower(strings.TrimSpace(tr.Name)) != first {
			return nil
		}
	}
	return suffix
}

func selectMatchingTRTorrents(torrents []trTorrent, srcPath string) []trTorrent {
	var exact, suffix []trTorrent
	for _, tr := range torrents {
		tier := trTorrentMatchTier(tr, srcPath)
		if tier == 1 {
			exact = append(exact, tr)
		} else if tier == 2 {
			suffix = append(suffix, tr)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	if len(suffix) <= 1 {
		return suffix
	}
	first := strings.ToLower(strings.TrimSpace(suffix[0].Name))
	for _, tr := range suffix[1:] {
		if strings.ToLower(strings.TrimSpace(tr.Name)) != first {
			return nil
		}
	}
	return suffix
}

func qbTorrentMatchTier(ctx context.Context, qc *qbEndpointClient, tr Torrent, srcPath string) int {
	if exactTorrentFilePathMatch(tr.ContentPath, srcPath) {
		return 1
	}
	baseName := strings.ToLower(filepath.Base(strings.ReplaceAll(srcPath, "\\", "/")))
	if baseName == "" {
		return 0
	}
	saveSlash := strings.ToLower(strings.ReplaceAll(tr.SavePath, "\\", "/"))
	srcSlash := strings.ToLower(strings.ReplaceAll(srcPath, "\\", "/"))
	if saveSlash != "" && !strings.HasPrefix(srcSlash, strings.TrimRight(saveSlash, "/")+"/") &&
		!strings.Contains(strings.ToLower(tr.Name), strings.TrimSuffix(baseName, filepath.Ext(baseName))) {
		parentName := strings.ToLower(filepath.Base(filepath.Dir(strings.ReplaceAll(srcPath, "\\", "/"))))
		if parentName == "" || !strings.EqualFold(parentName, tr.Name) {
			if suffixTorrentFilePathMatch(tr.ContentPath, srcPath) {
				return 2
			}
			return 0
		}
	}
	files, err := qc.listFiles(ctx, tr.Hash)
	if err != nil {
		if suffixTorrentFilePathMatch(tr.ContentPath, srcPath) {
			return 2
		}
		return 0
	}
	tier := 0
	for _, f := range files {
		full := joinCleanSlash(tr.SavePath, f.Name)
		if exactTorrentFilePathMatch(full, srcPath) {
			return 1
		}
		if suffixTorrentFilePathMatch(full, srcPath) {
			tier = 2
		}
	}
	return tier
}

func trTorrentMatchTier(tr trTorrent, srcPath string) int {
	tier := 0
	for _, f := range tr.Files {
		full := joinCleanSlash(tr.DownloadDir, f.Name)
		if exactTorrentFilePathMatch(full, srcPath) {
			return 1
		}
		if suffixTorrentFilePathMatch(full, srcPath) {
			tier = 2
		}
	}
	return tier
}

// HandleLinkedFileDeleted locates all matching torrents (including cross-seeds) across enabled QB & TR
// instances after srcPath has been deleted: stops partially-deleted torrents and removes fully-deleted ones.
func (s *Service) HandleLinkedFileDeleted(ctx context.Context, srcPath string, respectHR bool) LinkedTorrentActionResult {
	var res LinkedTorrentActionResult
	if strings.TrimSpace(srcPath) == "" {
		return res
	}
	hrHashes, hrTags := s.loadProtectedHRHashes(ctx)
	endpoints := s.ListConfiguredDownloaders(ctx)

	for _, ep := range endpoints {
		switch ep.Type {
		case "qbittorrent":
			s.handleLinkedDeleteOnQB(ctx, ep, srcPath, respectHR, hrHashes, hrTags, &res)
		case "transmission":
			s.handleLinkedDeleteOnTR(ctx, ep, srcPath, respectHR, hrHashes, hrTags, &res)
		}
	}
	return res
}

func (s *Service) handleLinkedDeleteOnQB(ctx context.Context, ep DownloaderEndpoint, srcPath string, respectHR bool, hrHashes map[string]string, hrTags []string, res *LinkedTorrentActionResult) {
	qc := newQBEndpointClient(ep, s.client.Transport)
	if err := qc.login(ctx); err != nil {
		res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", ep.Name, err))
		return
	}
	torrents, err := qc.listTorrents(ctx)
	if err != nil {
		res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", ep.Name, err))
		return
	}
	var toStop, toDelete []string
	for _, tr := range selectMatchingQBTorrents(ctx, qc, torrents, srcPath) {
		res.Matched++
		if res.Downloader == "" {
			res.Downloader = ep.Name
			res.DownloaderType = "qbittorrent"
		}
		if respectHR {
			if reason, ok := hrHashes[strings.ToLower(tr.Hash)]; ok {
				res.ProtectedHR = true
				res.HRReason = reason
				continue
			}
			if hit := tagsContainAny(strings.Split(tr.Tags, ","), hrTags); hit != "" {
				res.ProtectedHR = true
				res.HRReason = fmt.Sprintf("命中 H&R 标签 [%s]", hit)
				continue
			}
		}
		files, ferr := qc.listFiles(ctx, tr.Hash)
		if ferr != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s 查文件列表失败 (%s): %v", ep.Name, tr.Name, ferr))
			continue
		}
		if countRemainingMediaFiles(tr.SavePath, filesToNamesQB(files), srcPath) > 0 {
			toStop = append(toStop, tr.Hash)
		} else {
			toDelete = append(toDelete, tr.Hash)
		}
	}
	if len(toStop) > 0 {
		if err := qc.pauseTorrents(ctx, toStop); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s 停种失败: %v", ep.Name, err))
		} else {
			res.StoppedHashes = append(res.StoppedHashes, toStop...)
		}
	}
	if len(toDelete) > 0 {
		if err := qc.deleteTorrents(ctx, toDelete, false); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s 删种失败: %v", ep.Name, err))
		} else {
			res.DeletedHashes = append(res.DeletedHashes, toDelete...)
		}
	}
}

func (s *Service) handleLinkedDeleteOnTR(ctx context.Context, ep DownloaderEndpoint, srcPath string, respectHR bool, hrHashes map[string]string, hrTags []string, res *LinkedTorrentActionResult) {
	tc := newTRClient(ep, s.client.Transport)
	torrents, err := tc.listTorrents(ctx, true)
	if err != nil {
		res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", ep.Name, err))
		return
	}
	var toStop, toDelete []string
	for _, tr := range selectMatchingTRTorrents(torrents, srcPath) {
		res.Matched++
		if res.Downloader == "" {
			res.Downloader = ep.Name
			res.DownloaderType = "transmission"
		}
		if respectHR {
			if reason, ok := hrHashes[strings.ToLower(tr.HashString)]; ok {
				res.ProtectedHR = true
				res.HRReason = reason
				continue
			}
			if hit := tagsContainAny(tr.Labels, hrTags); hit != "" {
				res.ProtectedHR = true
				res.HRReason = fmt.Sprintf("命中 H&R 标签 [%s]", hit)
				continue
			}
		}
		if countRemainingMediaFiles(tr.DownloadDir, filesToNamesTR(tr.Files), srcPath) > 0 {
			toStop = append(toStop, tr.HashString)
		} else {
			toDelete = append(toDelete, tr.HashString)
		}
	}
	if len(toStop) > 0 {
		if err := tc.stopTorrents(ctx, toStop); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s 停种失败: %v", ep.Name, err))
		} else {
			res.StoppedHashes = append(res.StoppedHashes, toStop...)
		}
	}
	if len(toDelete) > 0 {
		if err := tc.removeTorrents(ctx, toDelete, false); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s 删种失败: %v", ep.Name, err))
		} else {
			res.DeletedHashes = append(res.DeletedHashes, toDelete...)
		}
	}
}

func filesToNamesQB(files []qbFileEntry) []string {
	out := make([]string, 0, len(files))
	for _, f := range files {
		out = append(out, f.Name)
	}
	return out
}

func filesToNamesTR(files []trFile) []string {
	out := make([]string, 0, len(files))
	for _, f := range files {
		out = append(out, f.Name)
	}
	return out
}

// countRemainingMediaFiles counts how many other video files of the same torrent still exist on disk
// (resolving relative to srcPath's actual host directory when container mount prefixes differ).
func countRemainingMediaFiles(saveDir string, relFiles []string, deletedSrcPath string) int {
	deletedDir := filepath.Dir(deletedSrcPath)
	remaining := 0
	for _, rel := range relFiles {
		full := joinCleanSlash(saveDir, rel)
		if matchTorrentFilePath(full, deletedSrcPath) {
			continue
		}
		if !isMediaFilePath(rel) {
			continue
		}
		if _, err := os.Stat(full); err == nil {
			remaining++
			continue
		}
		// Fallback check in the same local directory as deletedSrcPath (when QB/TR save_path differs from container path).
		alt := filepath.Join(deletedDir, filepath.Base(rel))
		if !matchTorrentFilePath(alt, deletedSrcPath) {
			if _, err := os.Stat(alt); err == nil {
				remaining++
			}
		}
	}
	return remaining
}
