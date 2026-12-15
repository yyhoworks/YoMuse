package transfer

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/yyhoworks/YoMuse/pkg/strm"
	"github.com/yyhoworks/YoMuse/internal/downloader"
	"github.com/yyhoworks/YoMuse/internal/httpx"
)

// DirectoryRule represents one enabled download -> library transfer mapping.
type DirectoryRule struct {
	Name          string
	MediaType     string
	Category      string
	CategoryDir   bool
	SrcPath       string
	DestPath      string
	TransferMode  string
	MonitorType   string
	WriteNFO      bool
	Notify        bool
}

// AutoTransferReport summarizes one completed-torrent scan pass.
type AutoTransferReport struct {
	ScannedTorrents int      `json:"scanned_torrents"`
	ScannedFiles    int      `json:"scanned_files"`
	Transferred     int      `json:"transferred"`
	Skipped         int      `json:"skipped"`
	Failed          int      `json:"failed"`
	Destinations    []string `json:"destinations,omitempty"`
}

// HandleAutoTransfer triggers an on-demand completed-torrent scan via HTTP.
func (s *Service) RegisterAutoRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/transfer/auto", func(w http.ResponseWriter, r *http.Request) {
		rep, err := s.AutoTransferCompleted(r.Context())
		if err != nil {
			httpx.Fail(w, http.StatusBadGateway, err.Error())
			return
		}
		httpx.OK(w, rep)
	})
}

// AutoTransferCompleted scans qBittorrent finished torrents, organizes new media files into
// configured library directories (hardlink/move/copy/symlink + subtitles + NFO + category),
// and relies on Organize to trigger targeted Emby refresh.
func (s *Service) AutoTransferCompleted(ctx context.Context) (AutoTransferReport, error) {
	var rep AutoTransferReport
	if s.torrents == nil {
		return rep, nil
	}
	s.autoMu.Lock()
	defer s.autoMu.Unlock()

	torrents, err := s.torrents.ListTorrents(ctx)
	if err != nil {
		return rep, err
	}
	rules := s.loadDirectoryRules(ctx)
	if len(rules) == 0 {
		return rep, nil
	}

	for _, tr := range torrents {
		if ctx.Err() != nil {
			return rep, ctx.Err()
		}
		if !isCompletedTorrent(tr) {
			continue
		}
		rep.ScannedTorrents++

		srcRoot := resolveTorrentSourcePath(tr)
		if srcRoot == "" {
			continue
		}
		files, err := collectVideoFiles(srcRoot)
		if err != nil || len(files) == 0 {
			continue
		}

		for _, videoPath := range files {
			rep.ScannedFiles++
			if s.hasSucceededTransfer(ctx, videoPath) {
				rep.Skipped++
				continue
			}

			req, ok := s.buildAutoRequest(ctx, rules, tr, videoPath)
			if !ok {
				rep.Skipped++
				continue
			}
			res, oerr := s.Organize(ctx, req)
			if oerr != nil {
				rep.Failed++
				continue
			}
			rep.Transferred++
			rep.Destinations = append(rep.Destinations, res.DestPath)
		}
	}
	return rep, nil
}

func (s *Service) buildAutoRequest(ctx context.Context, rules []DirectoryRule, tr downloader.Torrent, videoPath string) (ManualRequest, bool) {
	var mediaType, title, year string
	var season, episode int
	if s.pool != nil {
		if meta, err := s.pool.ParseMetaPath(ctx, videoPath); err == nil {
			if meta.CNName != "" {
				title = meta.CNName
			} else {
				title = meta.ENName
			}
			year = meta.Year
			mediaType = meta.MediaType
			if meta.BeginSeason != nil {
				season = int(*meta.BeginSeason)
			}
			if meta.BeginEpisode != nil {
				episode = int(*meta.BeginEpisode)
			}
		}
	}

	rule, matched := matchDirectoryRule(rules, videoPath, tr.SavePath, mediaType)
	if !matched {
		return ManualRequest{}, false
	}
	if mediaType == "" {
		mediaType = rule.MediaType
	}
	mode := rule.TransferMode
	if mode == "" {
		mode = "link"
	}
	category := s.resolveSecondaryCategory(ctx, rule, mediaType, title, videoPath, tr.Category)
	return ManualRequest{
		SrcPath:   videoPath,
		DestRoot:  rule.DestPath,
		Mode:      mode,
		MediaType: mediaType,
		Category:  category,
		Title:     title,
		Year:      year,
		Season:    season,
		Episode:   episode,
		WriteNFO:  rule.WriteNFO,
	}, true
}

func (s *Service) loadDirectoryRules(ctx context.Context) []DirectoryRule {
	var out []DirectoryRule
	seen := map[string]bool{}
	addRule := func(r DirectoryRule) {
		r.SrcPath = strings.TrimSpace(r.SrcPath)
		r.DestPath = strings.TrimSpace(r.DestPath)
		if r.SrcPath == "" || r.DestPath == "" || strings.EqualFold(r.MonitorType, "None") {
			return
		}
		key := filepath.Clean(r.SrcPath) + "=>" + filepath.Clean(r.DestPath)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, r)
	}

	if raw, ok, _ := s.store.GetSetting(ctx, "Directories"); ok && strings.TrimSpace(raw) != "" {
		var list []struct {
			Name                  string `json:"name"`
			MediaType             string `json:"media_type"`
			MediaCategory         string `json:"media_category"`
			DownloadPath          string `json:"download_path"`
			LibraryPath           string `json:"library_path"`
			TransferType          string `json:"transfer_type"`
			MonitorType           string `json:"monitor_type"`
			Scraping              bool   `json:"scraping"`
			LibraryCategoryFolder *bool  `json:"library_category_folder"`
			Notify                bool   `json:"notify"`
			Storage               string `json:"storage"`
		}
		if json.Unmarshal([]byte(raw), &list) == nil {
			for _, d := range list {
				if d.Storage != "" && d.Storage != "local" {
					continue
				}
				catDir := d.LibraryCategoryFolder == nil || *d.LibraryCategoryFolder
				addRule(DirectoryRule{
					Name:         d.Name,
					MediaType:    d.MediaType,
					Category:     d.MediaCategory,
					CategoryDir:  catDir,
					SrcPath:      d.DownloadPath,
					DestPath:     d.LibraryPath,
					TransferMode: d.TransferType,
					MonitorType:  d.MonitorType,
					WriteNFO:     d.Scraping,
					Notify:       d.Notify,
				})
			}
		}
	}

	rows, err := s.store.DB().QueryContext(ctx, `
		SELECT name, media_type, src_path, dest_path, transfer_mode, write_nfo, notify
		FROM directories WHERE enabled = 1 ORDER BY name ASC
	`)
	if err == nil {
		var dbRules []DirectoryRule
		for rows.Next() {
			var r DirectoryRule
			var nfo, notify int
			if rows.Scan(&r.Name, &r.MediaType, &r.SrcPath, &r.DestPath, &r.TransferMode, &nfo, &notify) == nil {
				r.WriteNFO = nfo == 1
				r.Notify = notify == 1
				r.CategoryDir = true
				dbRules = append(dbRules, r)
			}
		}
		_ = rows.Close()
		for _, r := range dbRules {
			addRule(r)
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		return len(filepath.Clean(out[i].SrcPath)) > len(filepath.Clean(out[j].SrcPath))
	})
	return out
}

func matchDirectoryRule(rules []DirectoryRule, videoPath, savePath, detectedType string) (DirectoryRule, bool) {
	bestIdx := -1
	bestScore := -1
	for i, r := range rules {
		if !pathWithin(r.SrcPath, videoPath) && !pathWithin(r.SrcPath, savePath) {
			continue
		}
		score := len(filepath.Clean(r.SrcPath))
		if r.MediaType == "" || strings.EqualFold(r.MediaType, "全部") {
			score += 10
		} else if detectedType != "" && r.MediaType == detectedType {
			score += 100
		} else if detectedType != "" && r.MediaType != detectedType {
			continue
		}
		if score > bestScore {
			bestScore = score
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return DirectoryRule{}, false
	}
	return rules[bestIdx], true
}

func pathWithin(base, target string) bool {
	if strings.TrimSpace(base) == "" || strings.TrimSpace(target) == "" {
		return false
	}
	absBase, err1 := filepath.Abs(base)
	absTarget, err2 := filepath.Abs(target)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(absBase, absTarget)
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel))
}

func resolveTorrentSourcePath(tr downloader.Torrent) string {
	if p := strings.TrimSpace(tr.ContentPath); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if strings.TrimSpace(tr.SavePath) != "" && strings.TrimSpace(tr.Name) != "" {
		candidate := filepath.Join(tr.SavePath, tr.Name)
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	if p := strings.TrimSpace(tr.SavePath); p != "" {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}

func collectVideoFiles(root string) ([]string, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		if strm.IsVideoExt(root) && !isSampleMediaFile(filepath.Base(root), root) {
			return []string{root}, nil
		}
		return nil, nil
	}
	var files []string
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			low := strings.ToLower(name)
			if low == "@eadir" || low == "sample" || low == "extras" || strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if strm.IsVideoExt(name) && !isSampleMediaFile(name, p) {
			files = append(files, p)
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}

func isSampleMediaFile(name, fullPath string) bool {
	low := strings.ToLower(name)
	if strings.HasPrefix(low, "._") || strings.Contains(low, "sample.") || strings.Contains(low, "-sample") {
		return true
	}
	return strings.Contains(strings.ToLower(fullPath), string(filepath.Separator)+"sample"+string(filepath.Separator))
}

// isCompletedTorrent requires full download completion (progress >= 1.0) and a settled seeding/pausedUP state,
// rejecting active downloading, moving, checking, allocating, or errored torrents.
func isCompletedTorrent(tr downloader.Torrent) bool {
	if tr.Progress < 1.0 {
		return false
	}
	low := strings.ToLower(strings.TrimSpace(tr.State))
	switch low {
	case "uploading", "stalledup", "queuedup", "forcedup", "pausedup", "stoppedup", "":
		return true
	default:
		return false
	}
}

func (s *Service) hasSucceededTransfer(ctx context.Context, srcPath string) bool {
	var exists int
	err := s.store.DB().QueryRowContext(ctx, `SELECT 1 FROM transfer_history WHERE src_path = ? AND (status = 1 OR mode = 'deleted') LIMIT 1`, srcPath).Scan(&exists)
	return err == nil && exists == 1
}

// resolveSecondaryCategory supports explicit rule categories, qB categories, and simple category.yaml / Classification matching.
func (s *Service) resolveSecondaryCategory(ctx context.Context, rule DirectoryRule, mediaType, title, srcPath, qbCategory string) string {
	if !rule.CategoryDir {
		return ""
	}
	if c := sanitizeSegment(rule.Category); c != "" {
		return c
	}
	haystack := strings.ToLower(title + " " + filepath.Base(srcPath) + " " + qbCategory)
	if rawYAML, ok, _ := s.store.GetSetting(ctx, "category.yaml"); ok && strings.TrimSpace(rawYAML) != "" {
		if matched := matchCategoryYAML(rawYAML, mediaType, haystack); matched != "" {
			return matched
		}
	}
	if rawCls, ok, _ := s.store.GetSetting(ctx, "Classification"); ok && strings.TrimSpace(rawCls) != "" {
		var rules []struct {
			Name      string `json:"name"`
			Category  string `json:"category"`
			MediaType string `json:"media_type"`
			Keywords  string `json:"keywords"`
		}
		if json.Unmarshal([]byte(rawCls), &rules) == nil {
			for _, cr := range rules {
				if cr.MediaType != "" && mediaType != "" && cr.MediaType != mediaType {
					continue
				}
				for _, kw := range strings.Split(cr.Keywords, ",") {
					kw = strings.ToLower(strings.TrimSpace(kw))
					if kw != "" && strings.Contains(haystack, kw) {
						cat := cr.Category
						if cat == "" {
							cat = cr.Name
						}
						return sanitizeSegment(cat)
					}
				}
			}
		}
	}
	if cat := sanitizeSegment(qbCategory); cat != "" && cat != mediaType {
		return cat
	}
	return ""
}

func matchCategoryYAML(raw, mediaType, haystack string) string {
	section := ""
	subCat := ""
	isTV := mediaType == "电视剧"
	lines := strings.Split(raw, "\n")
	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(rawLine) - len(strings.TrimLeft(rawLine, " \t"))
		if indent == 0 && strings.HasSuffix(trimmed, ":") {
			section = strings.ToLower(strings.TrimSuffix(trimmed, ":"))
			subCat = ""
			continue
		}
		if (section == "movie" && isTV) || (section == "tv" && !isTV && mediaType != "") {
			continue
		}
		if indent > 0 && indent <= 4 && strings.HasSuffix(trimmed, ":") {
			subCat = strings.TrimSpace(strings.TrimSuffix(trimmed, ":"))
			continue
		}
		if subCat != "" && strings.Contains(trimmed, ":") {
			parts := strings.SplitN(trimmed, ":", 2)
			key := strings.TrimSpace(parts[0])
			vals := strings.Trim(strings.TrimSpace(parts[1]), "'\"")
			if key == "keywords" || key == "original_language" || key == "origin_country" || key == "genre_ids" {
				for _, token := range strings.Split(vals, ",") {
					tok := strings.ToLower(strings.TrimSpace(token))
					if tok != "" && strings.Contains(haystack, tok) {
						return sanitizeSegment(subCat)
					}
				}
			}
		}
	}
	return ""
}
