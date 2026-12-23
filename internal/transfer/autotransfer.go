package transfer

import (
	"context"
	"encoding/json"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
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

// AutoTransferCompleted scans finished torrents across configured downloaders (qBittorrent + Transmission)
// as well as local directory-monitor rules, resolves TMDB/LLM metadata, applies category.yaml, and organizes files.
func (s *Service) AutoTransferCompleted(ctx context.Context) (AutoTransferReport, error) {
	var rep AutoTransferReport
	s.autoMu.Lock()
	defer s.autoMu.Unlock()

	rules := s.loadDirectoryRules(ctx)
	if len(rules) == 0 {
		return rep, nil
	}

	processedPaths := map[string]bool{}
	processVideo := func(videoPath, savePath, qbCategory string) {
		if processedPaths[videoPath] {
			return
		}
		processedPaths[videoPath] = true
		rep.ScannedFiles++
		if s.hasSucceededTransfer(ctx, videoPath) {
			rep.Skipped++
			return
		}
		req, ok := s.buildAutoRequest(ctx, rules, savePath, qbCategory, videoPath)
		if !ok {
			rep.Skipped++
			return
		}
		res, oerr := s.Organize(ctx, req)
		if oerr != nil {
			rep.Failed++
			return
		}
		if res.Skipped {
			rep.Skipped++
			return
		}
		rep.Transferred++
		rep.Destinations = append(rep.Destinations, res.DestPath)
	}

	if s.torrents != nil {
		var torrents []downloader.Torrent
		var err error
		if allLister, ok := s.torrents.(allTorrentLister); ok {
			torrents, err = allLister.ListAllTorrents(ctx)
		} else {
			torrents, err = s.torrents.ListTorrents(ctx)
		}
		if err != nil {
			return rep, err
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
			files, ferr := collectVideoFiles(srcRoot)
			if ferr != nil || len(files) == 0 {
				continue
			}
			for _, videoPath := range files {
				processVideo(videoPath, tr.SavePath, tr.Category)
			}
		}
	}

	// Also scan local watch-folder rules (monitor_type = directory / folder / dir / compatibility / fast).
	for _, r := range rules {
		if ctx.Err() != nil {
			return rep, ctx.Err()
		}
		if !isDirectoryMonitorType(r.MonitorType) {
			continue
		}
		files, ferr := collectVideoFiles(r.SrcPath)
		if ferr != nil || len(files) == 0 {
			continue
		}
		for _, videoPath := range files {
			processVideo(videoPath, r.SrcPath, r.Category)
		}
	}
	return rep, nil
}

func isDirectoryMonitorType(mt string) bool {
	switch strings.ToLower(strings.TrimSpace(mt)) {
	case "directory", "folder", "dir", "compatibility", "fast":
		return true
	default:
		return false
	}
}

func (s *Service) buildAutoRequest(ctx context.Context, rules []DirectoryRule, savePath, qbCategory, videoPath string) (ManualRequest, bool) {
	if s.matchesTransferExcludeWords(ctx, videoPath) {
		log.Printf("transfer exclude word matched, skipping: %s", filepath.Base(videoPath))
		return ManualRequest{}, false
	}
	var mediaType, title, enTitle, year string
	var videoFormat, videoCodec, audioCodec, resourceTeam string
	var season, episode, hintTmdbID int
	if s.pool != nil {
		if meta, err := s.pool.ParseMetaPath(ctx, videoPath); err == nil {
			if meta.CNName != "" {
				title = meta.CNName
			} else {
				title = meta.ENName
			}
			enTitle = meta.ENName
			year = meta.Year
			mediaType = meta.MediaType
			if meta.BeginSeason != nil {
				season = int(*meta.BeginSeason)
			}
			if meta.BeginEpisode != nil {
				episode = int(*meta.BeginEpisode)
			}
			if meta.TMDBID != nil && *meta.TMDBID > 0 {
				hintTmdbID = int(*meta.TMDBID)
			}
			videoFormat = meta.ResourcePix
			videoCodec = meta.VideoEncode
			audioCodec = meta.AudioEncode
			resourceTeam = meta.ResourceTeam
		}
	}

	// Resolve real TMDB / LLM metadata BEFORE secondary categorization so genre_ids/origin_country/language are genuine.
	var rec RecognizedInfo
	if s.recognizeFn != nil {
		if matched, err := s.recognizeFn(ctx, filepath.Base(videoPath), title, enTitle, year, mediaType, hintTmdbID); err == nil && matched.TmdbID > 0 {
			rec = matched
			if rec.Title != "" {
				title = rec.Title
			}
			if rec.Year != "" {
				year = rec.Year
			}
			if rec.MediaType != "" {
				mediaType = rec.MediaType
			}
		}
	}

	rule, matched := matchDirectoryRule(rules, videoPath, savePath, mediaType)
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
	catMeta := CategoryMeta{
		GenreIDs:         rec.GenreIDs,
		OriginCountries:  rec.OriginCountries,
		OriginalLanguage: rec.OriginalLanguage,
		Year:             year,
		Haystack:         strings.ToLower(title + " " + rec.OriginalTitle + " " + filepath.Base(videoPath) + " " + qbCategory),
	}
	category := s.resolveSecondaryCategory(ctx, rule, mediaType, title, videoPath, qbCategory, catMeta)
	return ManualRequest{
		SrcPath:          videoPath,
		DestRoot:         rule.DestPath,
		Mode:             mode,
		MediaType:        mediaType,
		Category:         category,
		Title:            title,
		OriginalTitle:    rec.OriginalTitle,
		Year:             year,
		ReleaseDate:      rec.ReleaseDate,
		TmdbID:           rec.TmdbID,
		IMDbID:           rec.IMDbID,
		Season:           season,
		Episode:          episode,
		Overview:         rec.Overview,
		PosterPath:       rec.PosterPath,
		BackdropPath:     rec.BackdropPath,
		VoteAverage:      rec.VoteAverage,
		Runtime:          rec.Runtime,
		GenreIDs:         rec.GenreIDs,
		Genres:           rec.Genres,
		Studios:          rec.Studios,
		OriginCountries:  rec.OriginCountries,
		OriginalLanguage: rec.OriginalLanguage,
		Directors:        rec.Directors,
		Actors:           rec.Actors,
		VideoFormat:      videoFormat,
		VideoCodec:       videoCodec,
		AudioCodec:       audioCodec,
		ResourceTeam:     resourceTeam,
		WriteNFO:         rule.WriteNFO,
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

var sampleTokenRe = regexp.MustCompile(`(?i)(?:^|[.\-_ \[\(])sample(?:[.\-_ \]\)]|$)`)

const sampleMaxVideoBytes int64 = 250 << 20 // Real feature videos (>= 250 MiB) are never samples

func isSampleMediaFile(name, fullPath string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	if strings.HasPrefix(low, "._") {
		return true
	}
	// Dedicated Sample/ subdirectories always hold release sample clips regardless of bitrate/size
	// (matching collectVideoFiles SkipDir); size threshold applies only to filename-based matches.
	normFull := strings.ToLower(strings.ReplaceAll(fullPath, "\\", "/"))
	if strings.Contains(normFull, "/sample/") {
		return true
	}
	stem := strings.TrimSuffix(low, filepath.Ext(low))
	if !sampleTokenRe.MatchString(stem) {
		return false
	}
	if fullPath != "" {
		if info, err := os.Stat(fullPath); err == nil && info.Size() >= sampleMaxVideoBytes {
			return false
		}
	}
	return true
}

func (s *Service) matchesTransferExcludeWords(ctx context.Context, videoPath string) bool {
	if s.store == nil || strings.TrimSpace(videoPath) == "" {
		return false
	}
	raw, ok, _ := s.store.GetSetting(ctx, "TransferExcludeWords")
	raw = strings.TrimSpace(raw)
	if !ok || raw == "" || raw == "[]" || raw == "null" {
		return false
	}
	var patterns []string
	var list []string
	if json.Unmarshal([]byte(raw), &list) == nil {
		patterns = list
	} else {
		var single string
		if json.Unmarshal([]byte(raw), &single) == nil {
			raw = single
		}
		patterns = strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	}
	base := filepath.Base(videoPath)
	lowBase := strings.ToLower(base)
	lowPath := strings.ToLower(videoPath)
	for _, p := range patterns {
		pat := strings.TrimSpace(p)
		if pat == "" || strings.HasPrefix(pat, "#") {
			continue
		}
		if re, err := regexp.Compile("(?i)" + pat); err == nil {
			if re.MatchString(base) || re.MatchString(videoPath) {
				return true
			}
			continue
		}
		lp := strings.ToLower(pat)
		if strings.Contains(lowBase, lp) || strings.Contains(lowPath, lp) {
			return true
		}
	}
	return false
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
	var curSize int64
	if info, err := os.Stat(srcPath); err == nil {
		curSize = info.Size()
	}
	var exists int
	err := s.store.DB().QueryRowContext(ctx, `
		SELECT 1 FROM transfer_history
		WHERE src_path = ? AND (mode = 'deleted' OR (status = 1 AND (file_size = 0 OR file_size = ?)))
		LIMIT 1
	`, srcPath, curSize).Scan(&exists)
	return err == nil && exists == 1
}
