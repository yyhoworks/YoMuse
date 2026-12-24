package subscribe

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultRSSIntervalMin     = 30
	minRSSIntervalMin         = 5
	maxRSSIntervalMin         = 1440
	defaultSearchIntervalHour = 24
	minSearchIntervalHour     = 1
	maxSearchIntervalHour     = 168
	maxLocalScanFiles         = 5000
	maxLocalScanDepth         = 4
	localScanCacheTTL         = 60 * time.Second
)

var (
	reLocalSeasonEp  = regexp.MustCompile(`(?i)S(\d{1,2})E(\d{1,3})(?:[-~]E?(\d{1,3}))?`)
	reLocalYear      = regexp.MustCompile(`(?:^|[\s.(\[_-])((?:19|20)\d{2})(?:$|[\s.)\]_-])`)
	reLocalTitleStop = regexp.MustCompile(`(?i)(?:[\s._-]+(?:S\d{1,2}(?:E\d{1,3})?|(?:19|20)\d{2}|2160p|1080[pi]|720p|4K|UHD|Blu-?Ray|WEB-?DL|WEB-?RIP|REMUX|HDR|DV|H\.?26[45]|x26[45]|HEVC)|[\s._-]*[\(\[\{（【])`)
	localVideoExts   = map[string]bool{
		".mkv": true, ".mp4": true, ".avi": true, ".ts": true,
		".m2ts": true, ".mov": true, ".wmv": true, ".flv": true,
		".iso": true, ".strm": true,
	}
)

type localScannedFile struct {
	rel  string
	name string
}

type localScanSnapshot struct {
	key       string
	expiresAt time.Time
	files     []localScannedFile
}

var (
	localScanMu    sync.Mutex
	localScanCache = map[string]localScanSnapshot{}
)

func (s *Service) readSettingBool(ctx context.Context, key string, fallback bool) bool {
	if s.store == nil {
		return fallback
	}
	raw, ok, err := s.store.GetSetting(ctx, key)
	if err != nil || !ok {
		return fallback
	}
	v := strings.Trim(strings.TrimSpace(raw), `"`)
	if v == "" {
		return fallback
	}
	return strings.EqualFold(v, "true") || v == "1"
}

func (s *Service) readSettingInt(ctx context.Context, key string, fallback int) int {
	if s.store == nil {
		return fallback
	}
	raw, ok, err := s.store.GetSetting(ctx, key)
	if err != nil || !ok {
		return fallback
	}
	v := strings.Trim(strings.TrimSpace(raw), `"`)
	if n, err := strconv.Atoi(v); err == nil {
		return n
	}
	return fallback
}

func (s *Service) readSettingString(ctx context.Context, key, fallback string) string {
	if s.store == nil {
		return fallback
	}
	raw, ok, err := s.store.GetSetting(ctx, key)
	if err != nil || !ok {
		return fallback
	}
	v := strings.Trim(strings.TrimSpace(raw), `"`)
	if v == "" {
		return fallback
	}
	return v
}

// NextRSSPollRun computes the next RSS subscription poll time honoring SUBSCRIBE_MODE and SUBSCRIBE_RSS_INTERVAL.
func (s *Service) NextRSSPollRun(ctx context.Context, now time.Time) time.Time {
	mode := strings.ToLower(s.readSettingString(ctx, "SUBSCRIBE_MODE", "spider"))
	if mode == "off" || mode == "disabled" || mode == "manual" {
		return time.Time{}
	}
	mins := s.readSettingInt(ctx, "SUBSCRIBE_RSS_INTERVAL", defaultRSSIntervalMin)
	if mins < minRSSIntervalMin {
		mins = minRSSIntervalMin
	}
	if mins > maxRSSIntervalMin {
		mins = maxRSSIntervalMin
	}
	return now.Add(time.Duration(mins) * time.Minute)
}

// NextSubscribeSearchRun computes the next scheduled full-site subscription search run honoring
// SUBSCRIBE_SEARCH (enabled switch) and SUBSCRIBE_SEARCH_INTERVAL (hours).
func (s *Service) NextSubscribeSearchRun(ctx context.Context, now time.Time) time.Time {
	if !s.readSettingBool(ctx, "SUBSCRIBE_SEARCH", false) {
		return time.Time{}
	}
	hours := s.readSettingInt(ctx, "SUBSCRIBE_SEARCH_INTERVAL", defaultSearchIntervalHour)
	if hours < minSearchIntervalHour {
		hours = minSearchIntervalHour
	}
	if hours > maxSearchIntervalHour {
		hours = maxSearchIntervalHour
	}
	return now.Add(time.Duration(hours) * time.Hour)
}

// RunScheduledSearchAll searches all active subscriptions when SUBSCRIBE_SEARCH is enabled.
func (s *Service) RunScheduledSearchAll(ctx context.Context) error {
	if s.indexer == nil || !s.readSettingBool(ctx, "SUBSCRIBE_SEARCH", false) {
		return nil
	}
	subs, err := s.List(ctx)
	if err != nil {
		return err
	}
	var firstErr error
	for _, sub := range subs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if sub.State != "R" {
			continue
		}
		if _, _, serr := s.searchOne(ctx, sub, true); serr != nil && firstErr == nil {
			firstErr = serr
		}
	}
	return firstErr
}

func (s *Service) localLibraryRoots(ctx context.Context, sub Subscription) []string {
	seen := map[string]bool{}
	var roots []string
	add := func(raw string) {
		p := strings.TrimSpace(raw)
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		if seen[clean] {
			return
		}
		if info, err := os.Stat(clean); err == nil && info.IsDir() {
			seen[clean] = true
			roots = append(roots, clean)
		}
	}
	if s.store != nil {
		if raw, ok, _ := s.store.GetSetting(ctx, "Directories"); ok && strings.TrimSpace(raw) != "" {
			var parsed []map[string]any
			if json.Unmarshal([]byte(raw), &parsed) == nil {
				for _, item := range parsed {
					libSt, _ := item["library_storage"].(string)
					if libSt == "" {
						libSt, _ = item["storage"].(string)
					}
					if libSt == "" || libSt == "local" {
						if lp, _ := item["library_path"].(string); lp != "" {
							add(lp)
						}
					}
				}
			}
		}
		if dirs, err := s.store.ListEnabledDirectories(ctx); err == nil {
			for _, d := range dirs {
				add(d.DestPath)
			}
		}
	}
	add(sub.SavePath)
	return roots
}

func normalizeMediaMatchKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r >= 0x4e00 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func extractSegmentTitleAndYear(seg string) (titleKey string, year string) {
	base := strings.TrimSuffix(seg, filepath.Ext(seg))
	if m := reLocalYear.FindStringSubmatch(base); len(m) >= 2 {
		year = m[1]
	}
	titlePart := base
	if loc := reLocalTitleStop.FindStringIndex(base); loc != nil && loc[0] > 0 {
		titlePart = base[:loc[0]]
	}
	return normalizeMediaMatchKey(titlePart), year
}

func matchesLocalMediaEntry(relPath, fileName string, titleKey, wantYear string) bool {
	parts := strings.Split(filepath.ToSlash(relPath), "/")
	candidates := append([]string{fileName}, parts...)
	matchedTitle := false
	matchedYear := ""
	for _, seg := range candidates {
		seg = strings.TrimSpace(seg)
		if seg == "" || seg == "." {
			continue
		}
		tk, yr := extractSegmentTitleAndYear(seg)
		if tk == titleKey {
			matchedTitle = true
			if yr != "" {
				matchedYear = yr
			}
		}
	}
	if !matchedTitle {
		return false
	}
	if wantYear != "" && matchedYear != "" && matchedYear != wantYear {
		return false
	}
	if wantYear != "" && matchedYear == "" {
		// If the matched segment didn't carry a year, check whether another year token is present on the file/parent.
		if m := reLocalYear.FindStringSubmatch(relPath); len(m) >= 2 && m[1] != wantYear {
			return false
		}
	}
	return true
}

func listLocalVideosCached(ctx context.Context, roots []string) ([]localScannedFile, error) {
	cacheKey := strings.Join(roots, "\x00")
	now := time.Now()

	localScanMu.Lock()
	if snap, ok := localScanCache[cacheKey]; ok && now.Before(snap.expiresAt) {
		files := snap.files
		localScanMu.Unlock()
		return files, nil
	}
	localScanMu.Unlock()

	var files []localScannedFile
	scanned := 0
	for _, root := range roots {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		rootSepCount := strings.Count(root, string(filepath.Separator))
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, werr error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if werr != nil {
				return nil
			}
			depth := strings.Count(p, string(filepath.Separator)) - rootSepCount
			if d.IsDir() {
				if depth > maxLocalScanDepth {
					return filepath.SkipDir
				}
				return nil
			}
			scanned++
			if scanned > maxLocalScanFiles {
				return fs.SkipAll
			}
			if !localVideoExts[strings.ToLower(filepath.Ext(d.Name()))] {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			files = append(files, localScannedFile{rel: rel, name: d.Name()})
			return nil
		})
		if err != nil && err != fs.SkipAll {
			return nil, err
		}
	}

	localScanMu.Lock()
	if len(localScanCache) > 32 {
		localScanCache = map[string]localScanSnapshot{}
	}
	localScanCache[cacheKey] = localScanSnapshot{
		key:       cacheKey,
		expiresAt: time.Now().Add(localScanCacheTTL),
		files:     files,
	}
	localScanMu.Unlock()
	return files, nil
}

// scanLocalExistingMedia checks configured local library directories when LOCAL_EXISTS_SEARCH is enabled
// to detect already-existing movies or TV episodes and avoid duplicate downloads.
func (s *Service) scanLocalExistingMedia(ctx context.Context, sub Subscription) (movieExists bool, existingEps map[int]bool) {
	if !s.readSettingBool(ctx, "LOCAL_EXISTS_SEARCH", false) {
		return false, nil
	}
	titleKey := normalizeMediaMatchKey(sub.Name)
	if len([]rune(titleKey)) < 2 {
		return false, nil
	}
	roots := s.localLibraryRoots(ctx, sub)
	if len(roots) == 0 {
		return false, nil
	}
	files, err := listLocalVideosCached(ctx, roots)
	if err != nil {
		if ctx.Err() == nil {
			s.emitLog("WARN", "本地媒体目录扫描失败: "+err.Error())
		}
		return false, nil
	}
	existingEps = map[int]bool{}
	wantYear := ""
	if sub.Type == "电影" {
		wantYear = strings.TrimSpace(sub.Year)
	}
	for _, f := range files {
		if !matchesLocalMediaEntry(f.rel, f.name, titleKey, wantYear) {
			continue
		}
		if sub.Type == "电影" {
			return true, nil
		}
		if m := reLocalSeasonEp.FindStringSubmatch(f.name); len(m) >= 3 {
			sn, _ := strconv.Atoi(m[1])
			epStart, _ := strconv.Atoi(m[2])
			epEnd := epStart
			if m[3] != "" {
				if endN, perr := strconv.Atoi(m[3]); perr == nil && endN >= epStart {
					epEnd = endN
				}
			}
			if sub.Season <= 0 || sn == sub.Season {
				for ep := epStart; ep <= epEnd && ep <= epStart+100; ep++ {
					if ep > 0 {
						existingEps[ep] = true
					}
				}
			}
		}
	}
	return false, existingEps
}
