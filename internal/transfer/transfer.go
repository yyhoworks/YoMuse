package transfer

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/yyhoworks/YoLink/pkg/strm"
	"github.com/yyhoworks/YoMovie/internal/httpx"
	"github.com/yyhoworks/YoMovie/internal/mpcore"
	"github.com/yyhoworks/YoMovie/internal/notify"
	"github.com/yyhoworks/YoMovie/internal/store"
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

// Service handles local media transfer, subtitle follow, optional lightweight NFO, Emby refresh, and history.
type Service struct {
	store      *store.Store
	pool       *mpcore.Pool
	notifier   *notify.Service
	cacheKeyFn func() string
	client     *http.Client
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
	s.RefreshEmby(ctx)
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
	return Result{SrcPath: req.SrcPath, DestPath: dest, Mode: req.Mode, Subtitles: subs, NFOWrote: nfoWrote}, nil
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
	tmpPath := filepath.Join(destDir, fmt.Sprintf(".yomovie-tmp-%d-%s", time.Now().UnixNano(), filepath.Base(dest)))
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

// RefreshEmby triggers Emby /Library/Refresh (reads flat EMBY_HOST or MP3 MediaServers config).
func (s *Service) RefreshEmby(ctx context.Context) {
	host, key := s.embyConfig(ctx)
	if host == "" || key == "" {
		return
	}
	u := strings.TrimRight(host, "/") + "/emby/Library/Refresh?api_key=" + key
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, nil)
	if err != nil {
		return
	}
	if resp, err := s.client.Do(req); err == nil {
		_ = resp.Body.Close()
	}
}

func (s *Service) embyConfig(ctx context.Context) (string, string) {
	host, _, _ := s.store.GetSetting(ctx, "EMBY_HOST")
	key, _, _ := s.store.GetSetting(ctx, "EMBY_API_KEY")
	if strings.TrimSpace(host) != "" && strings.TrimSpace(key) != "" {
		return strings.TrimSpace(host), strings.TrimSpace(key)
	}
	// Compatibility fallback: read MP3 frontend MediaServers JSON setting.
	if raw, ok, _ := s.store.GetSetting(ctx, "MediaServers"); ok && raw != "" {
		var servers []struct {
			Type    string         `json:"type"`
			Enabled bool           `json:"enabled"`
			Config  map[string]any `json:"config"`
		}
		if json.Unmarshal([]byte(raw), &servers) == nil {
			for _, srv := range servers {
				if srv.Enabled && strings.EqualFold(srv.Type, "emby") {
					h, _ := srv.Config["host"].(string)
					k, _ := srv.Config["apikey"].(string)
					if h != "" && k != "" {
						return strings.TrimSpace(h), strings.TrimSpace(k)
					}
				}
			}
		}
	}
	return "", ""
}

func (s *Service) recordHistory(ctx context.Context, req ManualRequest, dest string, status int, errmsg string) {
	_, _ = s.store.DB().ExecContext(ctx, `
		INSERT INTO transfer_history(src_path, dest_path, mode, media_type, title, year, tmdb_id, season, episode, status, errmsg)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, req.SrcPath, dest, req.Mode, req.MediaType, req.Title, req.Year, req.TmdbID, req.Season, req.Episode, status, errmsg)
}

// RegisterRoutes mounts /api/v1/history/transfer and /api/v1/transfer/* routes.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/history/transfer", s.handleListHistory)
	mux.HandleFunc("DELETE /api/v1/history/transfer", s.handleDeleteHistory)
	mux.HandleFunc("POST /api/v1/transfer/manual", s.handleManual)
	mux.HandleFunc("GET /api/v1/transfer/queue/page", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, map[string]any{"list": []any{}, "total": 0})
	})
}

func (s *Service) handleListHistory(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page <= 0 {
		page = 1
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("count"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	title := strings.TrimSpace(r.URL.Query().Get("title"))
	statusParam := strings.TrimSpace(r.URL.Query().Get("status"))

	where := []string{"1=1"}
	args := []any{}
	if title != "" {
		where = append(where, "(title LIKE ? OR src_path LIKE ? OR dest_path LIKE ?)")
		pat := "%" + title + "%"
		args = append(args, pat, pat, pat)
	}
	if statusParam == "true" || statusParam == "1" {
		where = append(where, "status = 1")
	} else if statusParam == "false" || statusParam == "0" {
		where = append(where, "status = 0")
	}
	whereSQL := strings.Join(where, " AND ")

	var total int
	_ = s.store.DB().QueryRowContext(r.Context(), "SELECT COUNT(*) FROM transfer_history WHERE "+whereSQL, args...).Scan(&total)

	queryArgs := append(append([]any{}, args...), limit, (page-1)*limit)
	rows, err := s.store.DB().QueryContext(r.Context(), `
		SELECT id, src_path, dest_path, mode, media_type, title, year, tmdb_id, season, episode, status, errmsg, created_at
		FROM transfer_history WHERE `+whereSQL+` ORDER BY id DESC LIMIT ? OFFSET ?
	`, queryArgs...)
	if err != nil {
		httpx.OK(w, map[string]any{"list": []any{}, "total": 0})
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id, tmdb, season, ep, status int
		var src, dest, mode, mt, t, year, errmsg, created string
		if rows.Scan(&id, &src, &dest, &mode, &mt, &t, &year, &tmdb, &season, &ep, &status, &errmsg, &created) == nil {
			list = append(list, map[string]any{
				"id": id, "src": src, "dest": dest, "mode": mode, "type": mt,
				"title": t, "year": year, "tmdbid": tmdb, "seasons": season,
				"episodes": ep, "status": status == 1, "errmsg": errmsg, "date": created,
			})
		}
	}
	httpx.OK(w, map[string]any{"list": list, "total": total})
}

func (s *Service) handleDeleteHistory(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID         int  `json:"id"`
		DeleteSrc  bool `json:"deletesrc"`
		DeleteDest bool `json:"deletedest"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.ID <= 0 {
		body.ID, _ = strconv.Atoi(r.URL.Query().Get("id"))
	}
	if strings.EqualFold(r.URL.Query().Get("deletesrc"), "true") {
		body.DeleteSrc = true
	}
	if strings.EqualFold(r.URL.Query().Get("deletedest"), "true") {
		body.DeleteDest = true
	}
	if body.ID <= 0 {
		httpx.Fail(w, http.StatusBadRequest, "缺少历史记录 ID")
		return
	}
	var src, dest string
	_ = s.store.DB().QueryRowContext(r.Context(), `SELECT src_path, dest_path FROM transfer_history WHERE id = ?`, body.ID).Scan(&src, &dest)
	if body.DeleteDest && dest != "" {
		if err := os.Remove(dest); err != nil && !os.IsNotExist(err) {
			httpx.Fail(w, http.StatusInternalServerError, "删除目标文件失败: "+err.Error())
			return
		}
	}
	if body.DeleteSrc && src != "" {
		if err := os.Remove(src); err != nil && !os.IsNotExist(err) {
			httpx.Fail(w, http.StatusInternalServerError, "删除源文件失败: "+err.Error())
			return
		}
	}
	if _, err := s.store.DB().ExecContext(r.Context(), `DELETE FROM transfer_history WHERE id = ?`, body.ID); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"deleted": true, "id": body.ID})
}

func (s *Service) handleManual(w http.ResponseWriter, r *http.Request) {
	var raw struct {
		ManualRequest
		TargetPath   string `json:"target_path"`
		TransferType string `json:"transfer_type"`
		FileItem     *struct {
			Path string `json:"path"`
		} `json:"fileitem"`
	}
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的手动整理参数")
		return
	}
	req := raw.ManualRequest
	if req.SrcPath == "" && raw.FileItem != nil {
		req.SrcPath = raw.FileItem.Path
	}
	if req.DestRoot == "" && raw.TargetPath != "" {
		req.DestRoot = raw.TargetPath
	}
	if req.Mode == "" && raw.TransferType != "" {
		req.Mode = raw.TransferType
	}
	res, err := s.Organize(r.Context(), req)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	httpx.OKMessage(w, "整理完成", res)
}
