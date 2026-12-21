package transfer

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yyhoworks/YoMuse/pkg/strm"
	"github.com/yyhoworks/YoMuse/internal/downloader"
	"github.com/yyhoworks/YoMuse/internal/mpcore"
	"github.com/yyhoworks/YoMuse/internal/notify"
	"github.com/yyhoworks/YoMuse/internal/store"
)

// ManualRequest configures a local file organization action (link/copy/move/softlink).
type ManualRequest struct {
	SrcPath   string `json:"src_path"`
	DestRoot  string `json:"dest_root"`
	Mode      string `json:"mode"` // "link" | "copy" | "move" | "softlink"
	MediaType string `json:"media_type"`
	Category  string `json:"category"` // optional secondary category folder
	Title     string `json:"title"`
	Year      string `json:"year"`
	TmdbID    int    `json:"tmdb_id"`
	Season    int    `json:"season"`
	Episode   int    `json:"episode"`
	WriteNFO  bool   `json:"write_nfo"` // default OFF — Emby scrapes natively
	Template  string `json:"template,omitempty"`
}

// Result captures the outcome of one organized media file.
type Result struct {
	SrcPath   string `json:"src_path"`
	DestPath  string `json:"dest_path"`
	Mode      string `json:"mode"`
	Subtitles int    `json:"subtitles"`
	NFOWrote  bool   `json:"nfo_wrote"`
}

// TorrentLister abstracts qBittorrent finished torrent queries for unattended auto-transfer.
type TorrentLister interface {
	ListTorrents(ctx context.Context) ([]downloader.Torrent, error)
}

// Service handles local media transfer, subtitle follow, optional lightweight NFO, Emby refresh, and history.
type Service struct {
	store      *store.Store
	pool       *mpcore.Pool
	notifier   *notify.Service
	cacheKeyFn     func() string
	torrents       TorrentLister
	onTransferDone func(ctx context.Context, res Result, req ManualRequest)
	client         *http.Client
	autoMu         sync.Mutex
}

// SetTorrentLister attaches a downloader client used by periodic completion auto-transfer.
func (s *Service) SetTorrentLister(tl TorrentLister) {
	s.torrents = tl
}

// SetOnTransferDone attaches an optional hook fired after media transfer succeeds.
func (s *Service) SetOnTransferDone(fn func(ctx context.Context, res Result, req ManualRequest)) {
	s.onTransferDone = fn
}

func New(st *store.Store, pool *mpcore.Pool, notifier *notify.Service, cacheKeyFn func() string) *Service {
	return &Service{
		store:      st,
		pool:       pool,
		notifier:   notifier,
		cacheKeyFn: cacheKeyFn,
		client:     &http.Client{Timeout: 10 * time.Second},
	}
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
		se := fmt.Sprintf("S%02dE%02d", season, max(1, req.Episode))
		parts = append(parts, fmt.Sprintf("Season %d", season))
		fileName := fmt.Sprintf("%s - %s%s", title, se, ext)
		if req.Template != "" {
			fileName = applyTemplate(req.Template, title, year, se, ext)
		}
		parts = append(parts, fileName)
	} else {
		fileName := fmt.Sprintf("%s%s", folder, ext)
		if req.Template != "" {
			fileName = applyTemplate(req.Template, title, year, "", ext)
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

func applyTemplate(tpl, title, year, se, ext string) string {
	rep := strings.NewReplacer(
		"{{title}}", title,
		"{title}", title,
		"{{year}}", year,
		"{year}", year,
		"{{season_episode}}", se,
		"{season_episode}", se,
		"{{fileExt}}", ext,
		"{fileExt}", ext,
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

type movieNFO struct {
	XMLName xml.Name `xml:"movie"`
	Title   string   `xml:"title"`
	Year    string   `xml:"year,omitempty"`
	TmdbID  int      `xml:"tmdbid,omitempty"`
}

type episodeNFO struct {
	XMLName xml.Name `xml:"episodedetails"`
	Title   string   `xml:"title"`
	Year    string   `xml:"year,omitempty"`
	Season  int      `xml:"season"`
	Episode int      `xml:"episode"`
	TmdbID  int      `xml:"tmdbid,omitempty"`
}

// Organize transfers one media file safely (validates src & same-file identity before touching dest).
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

	// Auto-recognize via WASM if title was not provided manually.
	if req.Title == "" && s.pool != nil {
		if meta, err := s.pool.ParseMetaPath(ctx, req.SrcPath); err == nil {
			if meta.CNName != "" {
				req.Title = meta.CNName
			} else {
				req.Title = meta.ENName
			}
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
		}
	}

	dest, err := RenderDestination(req)
	if err != nil {
		s.recordHistory(context.Background(), req, "", 0, err.Error())
		return Result{}, err
	}
	if err := transferFileSafe(ctx, req.SrcPath, srcInfo, dest, req.Mode); err != nil {
		s.recordHistory(context.Background(), req, dest, 0, err.Error())
		return Result{}, err
	}

	subs := followSubtitles(ctx, req.SrcPath, dest, req.Mode)
	nfoWrote := false
	if req.WriteNFO {
		nfoPath := strings.TrimSuffix(dest, filepath.Ext(dest)) + ".nfo"
		var doc any
		if req.MediaType == "电视剧" || req.Season > 0 || req.Episode > 0 {
			doc = episodeNFO{Title: req.Title, Year: sanitizeYear(req.Year), Season: max(1, req.Season), Episode: max(1, req.Episode), TmdbID: req.TmdbID}
		} else {
			doc = movieNFO{Title: req.Title, Year: sanitizeYear(req.Year), TmdbID: req.TmdbID}
		}
		if raw, merr := xml.MarshalIndent(doc, "", "  "); merr == nil {
			payload := append([]byte(xml.Header), raw...)
			if os.WriteFile(nfoPath, payload, 0o644) == nil {
				nfoWrote = true
			}
		}
	}

	s.recordHistory(context.Background(), req, dest, 1, "")
	s.RefreshEmbyPath(ctx, dest)
	if s.notifier != nil {
		_ = s.notifier.Send(ctx, notify.Event{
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
	res := Result{SrcPath: req.SrcPath, DestPath: dest, Mode: req.Mode, Subtitles: subs, NFOWrote: nfoWrote}
	if s.onTransferDone != nil {
		s.onTransferDone(ctx, res, req)
	}
	return res, nil
}

// transferFileSafe never deletes dest before validating src and staging replacements atomically.
func transferFileSafe(ctx context.Context, src string, srcInfo os.FileInfo, dest, mode string) error {
	if destInfo, err := os.Stat(dest); err == nil {
		if os.SameFile(srcInfo, destInfo) {
			// Source and destination already refer to the exact same file/inode — no-op safely.
			return nil
		}
	}
	destDir := filepath.Dir(dest)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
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
				return err
			}
		}
		if err := os.Rename(tmpPath, dest); err != nil {
			return err
		}
		cleanupTmp = false
		return nil
	case "softlink", "symlink":
		if err := os.Symlink(src, tmpPath); err != nil {
			return err
		}
		if err := os.Rename(tmpPath, dest); err != nil {
			return err
		}
		cleanupTmp = false
		return nil
	case "copy":
		if err := copyFileContext(ctx, src, tmpPath); err != nil {
			return err
		}
		if err := os.Rename(tmpPath, dest); err != nil {
			return err
		}
		cleanupTmp = false
		return nil
	case "move":
		if err := os.Rename(src, dest); err == nil {
			cleanupTmp = false
			return nil
		}
		if err := copyFileContext(ctx, src, tmpPath); err != nil {
			return err
		}
		if err := os.Rename(tmpPath, dest); err != nil {
			return err
		}
		cleanupTmp = false
		return os.Remove(src)
	default:
		return fmt.Errorf("不支持的整理模式: %s", mode)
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

func followSubtitles(ctx context.Context, src, dest, mode string) int {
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
		if transferFileSafe(ctx, srcSub, info, dstSub, mode) == nil {
			count++
		}
	}
	return count
}

func (s *Service) recordHistory(ctx context.Context, req ManualRequest, dest string, status int, errmsg string) {
	_, _ = s.store.DB().ExecContext(ctx, `
		INSERT INTO transfer_history(src_path, dest_path, mode, media_type, title, year, tmdb_id, season, episode, status, errmsg)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, req.SrcPath, dest, req.Mode, req.MediaType, req.Title, req.Year, req.TmdbID, req.Season, req.Episode, status, errmsg)
}
