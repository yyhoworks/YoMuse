package transfer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/yyhoworks/YoMuse/internal/downloader"
	"github.com/yyhoworks/YoMuse/internal/mpcore"
	"github.com/yyhoworks/YoMuse/internal/notify"
	"github.com/yyhoworks/YoMuse/internal/store"
	"github.com/yyhoworks/YoMuse/pkg/strm"
)

// RecognizedInfo carries scored TMDB/LLM metadata used by transfer naming, categorization, and MP3-aligned NFO/artwork scraping.
type RecognizedInfo struct {
	TmdbID           int
	Title            string
	OriginalTitle    string
	Year             string
	ReleaseDate      string
	MediaType        string
	Overview         string
	PosterPath       string
	BackdropPath     string
	VoteAverage      float64
	Runtime          int
	GenreIDs         []int
	Genres           []string
	Studios          []string
	OriginCountries  []string
	OriginalLanguage string
	IMDbID           string
	Directors        []CreditPerson
	Actors           []CreditPerson
}

// MediaRecognizer resolves parsed title/year/type/tmdb hints via TMDB + optional LLM fallback.
type MediaRecognizer func(ctx context.Context, rawTitle, hintTitle, hintEN, hintYear, hintType string, hintTmdbID int) (RecognizedInfo, error)

// ManualRequest configures a local file organization action (link/copy/move/softlink).
type ManualRequest struct {
	SrcPath          string         `json:"src_path"`
	DestRoot         string         `json:"dest_root"`
	Mode             string         `json:"mode"`                     // "link" | "copy" | "move" | "softlink"
	OverwriteMode    string         `json:"overwrite_mode,omitempty"` // "size" (default) | "never" | "always" | "latest"
	MediaType        string         `json:"media_type"`
	Category         string         `json:"category"` // optional secondary category folder
	Title            string         `json:"title"`
	OriginalTitle    string         `json:"original_title,omitempty"`
	Year             string         `json:"year"`
	ReleaseDate      string         `json:"release_date,omitempty"`
	TmdbID           int            `json:"tmdb_id"`
	IMDbID           string         `json:"imdb_id,omitempty"`
	Season           int            `json:"season"`
	Episode          int            `json:"episode"`
	Overview         string         `json:"overview,omitempty"`
	PosterPath       string         `json:"poster_path,omitempty"`
	BackdropPath     string         `json:"backdrop_path,omitempty"`
	VoteAverage      float64        `json:"vote_average,omitempty"`
	Runtime          int            `json:"runtime,omitempty"`
	GenreIDs         []int          `json:"genre_ids,omitempty"`
	Genres           []string       `json:"genres,omitempty"`
	Studios          []string       `json:"studios,omitempty"`
	OriginCountries  []string       `json:"origin_countries,omitempty"`
	OriginalLanguage string         `json:"original_language,omitempty"`
	Directors        []CreditPerson `json:"directors,omitempty"`
	Actors           []CreditPerson `json:"actors,omitempty"`
	VideoFormat      string         `json:"video_format,omitempty"`
	VideoCodec       string         `json:"video_codec,omitempty"`
	AudioCodec       string         `json:"audio_codec,omitempty"`
	ResourceTeam     string         `json:"resource_team,omitempty"`
	WriteNFO         bool           `json:"write_nfo"` // default OFF — Emby scrapes natively
	Template         string         `json:"template,omitempty"`
}

// ActiveTransferTask represents one currently running file transfer tracked by Service.Organize.
type ActiveTransferTask struct {
	TaskID     string             `json:"task_id"`
	SrcPath    string             `json:"src"`
	DestPath   string             `json:"dest"`
	Title      string             `json:"title"`
	Year       string             `json:"year"`
	MediaType  string             `json:"type"`
	TmdbID     int                `json:"tmdbid"`
	Season     int                `json:"season"`
	PosterPath string             `json:"poster_path,omitempty"`
	Mode       string             `json:"mode"`
	State      string             `json:"state"`
	FileSize   int64              `json:"size"`
	StartedAt  string             `json:"started_at"`
	cancel     context.CancelFunc `json:"-"`
}

// Result captures the outcome of one organized media file.
type Result struct {
	SrcPath     string `json:"src_path"`
	DestPath    string `json:"dest_path"`
	Mode        string `json:"mode"`
	Subtitles   int    `json:"subtitles"`
	NFOWrote    bool   `json:"nfo_wrote"`
	PosterWrote bool   `json:"poster_wrote,omitempty"`
	Skipped     bool   `json:"skipped,omitempty"`
}

// TorrentLister abstracts downloader finished torrent queries for unattended auto-transfer.
type TorrentLister interface {
	ListTorrents(ctx context.Context) ([]downloader.Torrent, error)
}

type allTorrentLister interface {
	ListAllTorrents(ctx context.Context) ([]downloader.Torrent, error)
}

// Service handles local media transfer, subtitle follow, MP3-aligned NFO/artwork scraping, real-time fsnotify watch, Emby refresh, and history.
type Service struct {
	store           *store.Store
	pool            *mpcore.Pool
	notifier        *notify.Service
	cacheKeyFn      func() string
	torrents        TorrentLister
	recognizeFn     MediaRecognizer
	seasonDetailFn  SeasonDetailFetcher
	onTransferDone  func(ctx context.Context, res Result, req ManualRequest)
	client          *http.Client
	autoMu          sync.Mutex
	activeMu        sync.RWMutex
	activeTasks     map[string]ActiveTransferTask
	watchMu         sync.Mutex
	watcher         *fsnotify.Watcher
	watchReloadCh   chan struct{}
}

// SetTorrentLister attaches a downloader client used by periodic completion auto-transfer.
func (s *Service) SetTorrentLister(tl TorrentLister) {
	s.torrents = tl
}

// SetRecognizer attaches the scored TMDB + LLM recognition engine used during auto & manual organize.
func (s *Service) SetRecognizer(fn MediaRecognizer) {
	s.recognizeFn = fn
}

// SetSeasonDetailFetcher attaches a TMDB season-detail loader used by MP3-aligned episode/season scraping.
func (s *Service) SetSeasonDetailFetcher(fn SeasonDetailFetcher) {
	s.seasonDetailFn = fn
}

// SetOnTransferDone attaches an optional hook fired after media transfer succeeds.
func (s *Service) SetOnTransferDone(fn func(ctx context.Context, res Result, req ManualRequest)) {
	s.onTransferDone = fn
}

func New(st *store.Store, pool *mpcore.Pool, notifier *notify.Service, cacheKeyFn func() string) *Service {
	return &Service{
		store:       st,
		pool:        pool,
		notifier:    notifier,
		cacheKeyFn:  cacheKeyFn,
		client:      &http.Client{Timeout: 10 * time.Second},
		activeTasks: map[string]ActiveTransferTask{},
	}
}

// ListActiveQueue returns currently in-flight transfer tasks for GET /api/v1/transfer/queue/page.
func (s *Service) ListActiveQueue() []ActiveTransferTask {
	s.activeMu.RLock()
	defer s.activeMu.RUnlock()
	out := make([]ActiveTransferTask, 0, len(s.activeTasks))
	for _, t := range s.activeTasks {
		out = append(out, t)
	}
	return out
}

// RenderDestination computes the normalized target path and strictly guarantees containment under req.DestRoot.
func RenderDestination(req ManualRequest) (string, error) {
	if strings.TrimSpace(req.DestRoot) == "" {
		return "", errors.New("目标媒体库目录不能为空")
	}
	absRoot, err := filepath.Abs(req.DestRoot)
	if err != nil {
		return "", err
	}
	ext := filepath.Ext(req.SrcPath)
	title := sanitizeSegment(req.Title)
	if title == "" {
		title = sanitizeSegment(strings.TrimSuffix(filepath.Base(req.SrcPath), ext))
	}
	if title == "" {
		return "", errors.New("无法生成有效的目标媒体名称")
	}
	year := sanitizeYear(req.Year)
	folder := title
	if year != "" {
		folder = fmt.Sprintf("%s (%s)", title, year)
	}
	parts := []string{absRoot}
	if cat := sanitizeSegment(req.Category); cat != "" {
		parts = append(parts, cat)
	}
	parts = append(parts, folder)

	if req.MediaType == "电视剧" || req.Season > 0 || req.Episode > 0 {
		season := req.Season
		if season <= 0 {
			season = 1
		}
		ep := max(1, req.Episode)
		se := fmt.Sprintf("S%02dE%02d", season, ep)
		parts = append(parts, fmt.Sprintf("Season %d", season))
		fileName := fmt.Sprintf("%s - %s%s", title, se, ext)
		if req.Template != "" {
			fileName = applyTemplate(req.Template, req, title, year, season, ep, se, ext)
		}
		parts = append(parts, fileName)
	} else {
		fileName := fmt.Sprintf("%s%s", folder, ext)
		if req.Template != "" {
			fileName = applyTemplate(req.Template, req, title, year, 0, 0, "", ext)
		}
		parts = append(parts, fileName)
	}
	dest := filepath.Clean(filepath.Join(parts...))
	rel, err := filepath.Rel(absRoot, dest)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", errors.New("生成的目标路径越界，已拒绝整理")
	}
	return dest, nil
}

func applyTemplate(tpl string, req ManualRequest, title, year string, season, episode int, se, ext string) string {
	origTitle := sanitizeSegment(req.OriginalTitle)
	if origTitle == "" {
		origTitle = title
	}
	seasonStr := ""
	if season > 0 {
		seasonStr = fmt.Sprintf("S%02d", season)
	}
	epStr := ""
	if episode > 0 {
		epStr = fmt.Sprintf("E%02d", episode)
	}
	tmdbStr := ""
	if req.TmdbID > 0 {
		tmdbStr = strconv.Itoa(req.TmdbID)
	}
	rep := strings.NewReplacer(
		"{{title}}", title, "{title}", title,
		"{{en_title}}", origTitle, "{en_title}", origTitle,
		"{{original_title}}", origTitle, "{original_title}", origTitle,
		"{{year}}", year, "{year}", year,
		"{{season}}", seasonStr, "{season}", seasonStr,
		"{{episode}}", epStr, "{episode}", epStr,
		"{{season_episode}}", se, "{season_episode}", se,
		"{{tmdbid}}", tmdbStr, "{tmdbid}", tmdbStr,
		"{{videoFormat}}", sanitizeSegment(req.VideoFormat), "{videoFormat}", sanitizeSegment(req.VideoFormat),
		"{{videoCodec}}", sanitizeSegment(req.VideoCodec), "{videoCodec}", sanitizeSegment(req.VideoCodec),
		"{{audioCodec}}", sanitizeSegment(req.AudioCodec), "{audioCodec}", sanitizeSegment(req.AudioCodec),
		"{{resourceTeam}}", sanitizeSegment(req.ResourceTeam), "{resourceTeam}", sanitizeSegment(req.ResourceTeam),
		"{{fileExt}}", ext, "{fileExt}", ext,
	)
	out := sanitizeSegment(rep.Replace(tpl))
	if out == "" {
		out = title
	}
	if !strings.HasSuffix(strings.ToLower(out), strings.ToLower(ext)) {
		out += ext
	}
	return out
}

func sanitizeSegment(s string) string {
	s = strings.TrimSpace(s)
	s = strings.NewReplacer("/", " ", "\\", " ", ":", " ", "*", "", "?", "", "\"", "", "<", "", ">", "", "|", "", "\x00", "").Replace(s)
	s = strings.TrimSpace(s)
	if s == "." || s == ".." || strings.Contains(s, "..") {
		s = strings.ReplaceAll(s, "..", "")
		s = strings.Trim(s, ". ")
	}
	return s
}

func sanitizeYear(y string) string {
	y = strings.TrimSpace(y)
	if len(y) != 4 {
		return ""
	}
	for _, c := range y {
		if c < '0' || c > '9' {
			return ""
		}
	}
	return y
}

func (s *Service) resolveOverwriteMode(ctx context.Context, explicit string) string {
	mode := strings.ToLower(strings.TrimSpace(explicit))
	if mode == "" && s.store != nil {
		if v, ok, _ := s.store.GetSetting(ctx, "TRANSFER_OVERWRITE_MODE"); ok {
			mode = strings.ToLower(strings.TrimSpace(v))
		}
	}
	switch mode {
	case "never", "always", "latest", "size":
		return mode
	default:
		return "size"
	}
}

// Organize transfers one media file safely (validates src, overwrite policy, and same-file identity before touching dest).
func (s *Service) Organize(ctx context.Context, req ManualRequest) (Result, error) {
	if req.SrcPath == "" || req.DestRoot == "" {
		return Result{}, errors.New("源文件路径与目标媒体库目录不能为空")
	}
	if req.Mode == "" {
		req.Mode = "link"
	}
	switch req.Mode {
	case "link", "hardlink", "copy", "move", "softlink", "symlink":
	default:
		return Result{}, fmt.Errorf("不支持的整理模式: %s", req.Mode)
	}
	srcInfo, err := os.Stat(req.SrcPath)
	if err != nil {
		return Result{}, fmt.Errorf("源文件不存在或不可读取: %w", err)
	}
	if srcInfo.IsDir() {
		return Result{}, errors.New("源路径必须是媒体文件而非目录")
	}

	// Auto-recognize via WASM + scored TMDB/LLM if title or tmdb_id is missing.
	var hintEN string
	var hintTmdbID int
	if (req.Title == "" || req.TmdbID == 0 || req.VideoFormat == "") && s.pool != nil {
		if meta, err := s.pool.ParseMetaPath(ctx, req.SrcPath); err == nil {
			if req.Title == "" {
				if meta.CNName != "" {
					req.Title = meta.CNName
				} else {
					req.Title = meta.ENName
				}
			}
			hintEN = meta.ENName
			if req.Year == "" {
				req.Year = meta.Year
			}
			if req.MediaType == "" {
				req.MediaType = meta.MediaType
			}
			if req.Season == 0 && meta.BeginSeason != nil {
				req.Season = int(*meta.BeginSeason)
			}
			if req.Episode == 0 && meta.BeginEpisode != nil {
				req.Episode = int(*meta.BeginEpisode)
			}
			if meta.TMDBID != nil && *meta.TMDBID > 0 {
				hintTmdbID = int(*meta.TMDBID)
			}
			if req.VideoFormat == "" {
				req.VideoFormat = meta.ResourcePix
			}
			if req.VideoCodec == "" {
				req.VideoCodec = meta.VideoEncode
			}
			if req.AudioCodec == "" {
				req.AudioCodec = meta.AudioEncode
			}
			if req.ResourceTeam == "" {
				req.ResourceTeam = meta.ResourceTeam
			}
		}
	}
	if req.TmdbID == 0 && s.recognizeFn != nil {
		if rec, rerr := s.recognizeFn(ctx, filepath.Base(req.SrcPath), req.Title, hintEN, req.Year, req.MediaType, hintTmdbID); rerr == nil && rec.TmdbID > 0 {
			applyRecognizedToRequest(&req, rec)
		}
	}
	if req.Template == "" && s.store != nil {
		isTV := req.MediaType == "电视剧" || req.Season > 0 || req.Episode > 0
		key := "MOVIE_RENAME_FORMAT"
		if isTV {
			key = "TV_RENAME_FORMAT"
		}
		if tpl, ok, _ := s.store.GetSetting(ctx, key); ok && strings.TrimSpace(tpl) != "" {
			req.Template = strings.TrimSpace(tpl)
		}
	}

	dest, err := RenderDestination(req)
	if err != nil {
		s.recordHistory(context.Background(), req, "", srcInfo.Size(), 0, err.Error())
		return Result{}, err
	}

	taskCtx, taskCancel := context.WithCancel(ctx)
	defer taskCancel()

	taskKey := fmt.Sprintf("%d-%s", time.Now().UnixNano(), filepath.Base(req.SrcPath))
	s.activeMu.Lock()
	if s.activeTasks == nil {
		s.activeTasks = map[string]ActiveTransferTask{}
	}
	s.activeTasks[taskKey] = ActiveTransferTask{
		TaskID:     taskKey,
		SrcPath:    req.SrcPath,
		DestPath:   dest,
		Title:      req.Title,
		Year:       req.Year,
		MediaType:  req.MediaType,
		TmdbID:     req.TmdbID,
		Season:     req.Season,
		PosterPath: req.PosterPath,
		Mode:       req.Mode,
		State:      "running",
		FileSize:   srcInfo.Size(),
		StartedAt:  time.Now().Format("2006-01-02 15:04:05"),
		cancel:     taskCancel,
	}
	s.activeMu.Unlock()
	defer func() {
		s.activeMu.Lock()
		delete(s.activeTasks, taskKey)
		s.activeMu.Unlock()
	}()

	overwriteMode := s.resolveOverwriteMode(taskCtx, req.OverwriteMode)
	skipped, err := transferFileSafe(taskCtx, req.SrcPath, srcInfo, dest, req.Mode, overwriteMode)
	if err != nil {
		s.recordHistory(context.Background(), req, dest, srcInfo.Size(), 0, err.Error())
		return Result{}, err
	}
	if skipped {
		return Result{SrcPath: req.SrcPath, DestPath: dest, Mode: req.Mode, Skipped: true}, nil
	}

	if err := taskCtx.Err(); err != nil {
		s.recordHistory(context.Background(), req, dest, srcInfo.Size(), 0, err.Error())
		return Result{}, err
	}
	subs := followSubtitles(taskCtx, req.SrcPath, dest, req.Mode, overwriteMode)
	if err := taskCtx.Err(); err != nil {
		s.recordHistory(context.Background(), req, dest, srcInfo.Size(), 0, err.Error())
		return Result{}, err
	}
	nfoWrote, posterWrote := false, false
	if req.WriteNFO {
		nfoWrote, posterWrote = writeMediaMetadata(taskCtx, s.store, s.client, s.seasonDetailFn, dest, req)
	}
	if err := taskCtx.Err(); err != nil {
		s.recordHistory(context.Background(), req, dest, srcInfo.Size(), 0, err.Error())
		return Result{}, err
	}

	s.recordHistory(context.Background(), req, dest, srcInfo.Size(), 1, "")
	s.RefreshEmbyPath(taskCtx, dest)
	if s.notifier != nil {
		_ = s.notifier.Send(taskCtx, notify.Event{
			Type:  "transfer.completed",
			Title: "媒体整理完成",
			Text:  fmt.Sprintf("%s → %s (%s)", filepath.Base(req.SrcPath), dest, req.Mode),
			Payload: map[string]any{
				"title":   req.Title,
				"year":    req.Year,
				"tmdb_id": req.TmdbID,
				"dest":    dest,
			},
		})
	}
	res := Result{SrcPath: req.SrcPath, DestPath: dest, Mode: req.Mode, Subtitles: subs, NFOWrote: nfoWrote, PosterWrote: posterWrote}
	if s.onTransferDone != nil {
		s.onTransferDone(taskCtx, res, req)
	}
	return res, nil
}

func applyRecognizedToRequest(req *ManualRequest, rec RecognizedInfo) {
	if rec.TmdbID > 0 {
		req.TmdbID = rec.TmdbID
	}
	if rec.Title != "" {
		req.Title = rec.Title
	}
	if rec.OriginalTitle != "" && req.OriginalTitle == "" {
		req.OriginalTitle = rec.OriginalTitle
	}
	if rec.Year != "" {
		req.Year = rec.Year
	}
	if rec.ReleaseDate != "" && req.ReleaseDate == "" {
		req.ReleaseDate = rec.ReleaseDate
	}
	if rec.MediaType != "" && req.MediaType == "" {
		req.MediaType = rec.MediaType
	}
	if rec.Overview != "" && req.Overview == "" {
		req.Overview = rec.Overview
	}
	if rec.PosterPath != "" && req.PosterPath == "" {
		req.PosterPath = rec.PosterPath
	}
	if rec.BackdropPath != "" && req.BackdropPath == "" {
		req.BackdropPath = rec.BackdropPath
	}
	if rec.VoteAverage > 0 && req.VoteAverage == 0 {
		req.VoteAverage = rec.VoteAverage
	}
	if rec.Runtime > 0 && req.Runtime == 0 {
		req.Runtime = rec.Runtime
	}
	if len(rec.GenreIDs) > 0 && len(req.GenreIDs) == 0 {
		req.GenreIDs = append([]int(nil), rec.GenreIDs...)
	}
	if len(rec.Genres) > 0 && len(req.Genres) == 0 {
		req.Genres = append([]string(nil), rec.Genres...)
	}
	if len(rec.Studios) > 0 && len(req.Studios) == 0 {
		req.Studios = append([]string(nil), rec.Studios...)
	}
	if len(rec.OriginCountries) > 0 && len(req.OriginCountries) == 0 {
		req.OriginCountries = append([]string(nil), rec.OriginCountries...)
	}
	if rec.OriginalLanguage != "" && req.OriginalLanguage == "" {
		req.OriginalLanguage = rec.OriginalLanguage
	}
	if rec.IMDbID != "" && req.IMDbID == "" {
		req.IMDbID = rec.IMDbID
	}
	if len(rec.Directors) > 0 && len(req.Directors) == 0 {
		req.Directors = append([]CreditPerson(nil), rec.Directors...)
	}
	if len(rec.Actors) > 0 && len(req.Actors) == 0 {
		req.Actors = append([]CreditPerson(nil), rec.Actors...)
	}
}

// transferFileSafe never deletes dest before validating src, overwrite policy, and staging replacements atomically.
// Returns (skipped=true, nil) when dest already exists and overwriteMode protects it from being clobbered.
func transferFileSafe(ctx context.Context, src string, srcInfo os.FileInfo, dest, mode, overwriteMode string) (bool, error) {
	if destInfo, err := os.Stat(dest); err == nil {
		if os.SameFile(srcInfo, destInfo) {
			// Source and destination already refer to the exact same file/inode — no-op safely.
			return false, nil
		}
		switch strings.ToLower(strings.TrimSpace(overwriteMode)) {
		case "never":
			return true, nil
		case "size":
			if srcInfo.Size() <= destInfo.Size() {
				return true, nil
			}
		case "latest":
			if !srcInfo.ModTime().After(destInfo.ModTime()) {
				return true, nil
			}
		case "always":
			// Proceed with atomic temp-file replacement.
		default:
			if srcInfo.Size() <= destInfo.Size() {
				return true, nil
			}
		}
	}
	destDir := filepath.Dir(dest)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return false, err
	}
	tmpPath := filepath.Join(destDir, fmt.Sprintf(".yomuse-tmp-%d-%s", time.Now().UnixNano(), filepath.Base(dest)))
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	switch mode {
	case "link", "hardlink":
		if err := os.Link(src, tmpPath); err != nil {
			if err := copyFileContext(ctx, src, tmpPath); err != nil {
				return false, err
			}
		}
		if err := os.Rename(tmpPath, dest); err != nil {
			return false, err
		}
		cleanupTmp = false
		return false, nil
	case "softlink", "symlink":
		if err := os.Symlink(src, tmpPath); err != nil {
			return false, err
		}
		if err := os.Rename(tmpPath, dest); err != nil {
			return false, err
		}
		cleanupTmp = false
		return false, nil
	case "copy":
		if err := copyFileContext(ctx, src, tmpPath); err != nil {
			return false, err
		}
		if err := os.Rename(tmpPath, dest); err != nil {
			return false, err
		}
		cleanupTmp = false
		return false, nil
	case "move":
		if err := os.Rename(src, dest); err == nil {
			cleanupTmp = false
			return false, nil
		}
		if err := copyFileContext(ctx, src, tmpPath); err != nil {
			return false, err
		}
		if err := os.Rename(tmpPath, dest); err != nil {
			return false, err
		}
		cleanupTmp = false
		return false, os.Remove(src)
	default:
		return false, fmt.Errorf("不支持的整理模式: %s", mode)
	}
}

func copyFileContext(ctx context.Context, src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	buf := make([]byte, 256<<10)
	for {
		if err := ctx.Err(); err != nil {
			_ = out.Close()
			_ = os.Remove(dest)
			return err
		}
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				_ = out.Close()
				_ = os.Remove(dest)
				return werr
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			_ = out.Close()
			_ = os.Remove(dest)
			return rerr
		}
	}
	return out.Close()
}

func followSubtitles(ctx context.Context, src, dest, mode, overwriteMode string) int {
	srcDir := filepath.Dir(src)
	srcStem := strings.TrimSuffix(filepath.Base(src), filepath.Ext(src))
	destDir := filepath.Dir(dest)
	destStem := strings.TrimSuffix(filepath.Base(dest), filepath.Ext(dest))
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return 0
	}
	count := 0
	for _, e := range entries {
		if e.IsDir() || !strm.IsSubtitleExt(e.Name()) {
			continue
		}
		ext := filepath.Ext(e.Name())
		subStem := strings.TrimSuffix(e.Name(), ext)
		if subStem != srcStem && !strings.HasPrefix(subStem, srcStem+".") {
			continue
		}
		suffix := strings.TrimPrefix(subStem, srcStem)
		srcSub := filepath.Join(srcDir, e.Name())
		info, err := os.Stat(srcSub)
		if err != nil {
			continue
		}
		dstSub := filepath.Join(destDir, destStem+suffix+ext)
		if skipped, err := transferFileSafe(ctx, srcSub, info, dstSub, mode, overwriteMode); err == nil && !skipped {
			count++
		}
	}
	return count
}

func (s *Service) recordHistory(ctx context.Context, req ManualRequest, dest string, fileSize int64, status int, errmsg string) {
	_, _ = s.store.DB().ExecContext(ctx, `
		INSERT INTO transfer_history(src_path, dest_path, mode, media_type, title, year, tmdb_id, season, episode, status, errmsg, image, file_size, category)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, req.SrcPath, dest, req.Mode, req.MediaType, req.Title, req.Year, req.TmdbID, req.Season, req.Episode, status, errmsg, req.PosterPath, fileSize, req.Category)
}
