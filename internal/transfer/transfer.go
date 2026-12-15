package transfer

import (
	"context"
	"encoding/json"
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
	"github.com/yyhoworks/YoMovie/internal/mpcore"
	"github.com/yyhoworks/YoMovie/internal/notify"
	"github.com/yyhoworks/YoMovie/internal/store"
)

// ManualRequest configures a local file organization action (link/copy/move/softlink).
type ManualRequest struct {
	SrcPath     string `json:"src_path"`
	DestRoot    string `json:"dest_root"`
	Mode        string `json:"mode"` // "link" | "copy" | "move" | "softlink"
	MediaType   string `json:"media_type"`
	Category    string `json:"category"` // optional secondary category folder
	Title       string `json:"title"`
	Year        string `json:"year"`
	TmdbID      int    `json:"tmdb_id"`
	Season      int    `json:"season"`
	Episode     int    `json:"episode"`
	WriteNFO    bool   `json:"write_nfo"` // default OFF — Emby scrapes natively
	Template    string `json:"template,omitempty"`
}

// Result captures the outcome of one organized media file.
type Result struct {
	SrcPath   string `json:"src_path"`
	DestPath  string `json:"dest_path"`
	Mode      string `json:"mode"`
	Subtitles int    `json:"subtitles"`
	NFOWrote  bool   `json:"nfo_wrote"`
}

// Service handles local media transfer, subtitle follow, optional lightweight NFO, Emby refresh, and LinkedMediaDel.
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

// RenderDestination computes the normalized target path from title/year/season/episode and optional template.
func RenderDestination(req ManualRequest) string {
	ext := filepath.Ext(req.SrcPath)
	title := sanitizeSegment(req.Title)
	if title == "" {
		title = sanitizeSegment(strings.TrimSuffix(filepath.Base(req.SrcPath), ext))
	}
	folder := title
	if req.Year != "" {
		folder = fmt.Sprintf("%s (%s)", title, req.Year)
	}
	parts := []string{req.DestRoot}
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
			fileName = applyTemplate(req.Template, req, se, ext)
		}
		parts = append(parts, fileName)
	} else {
		fileName := fmt.Sprintf("%s%s", folder, ext)
		if req.Template != "" {
			fileName = applyTemplate(req.Template, req, "", ext)
		}
		parts = append(parts, fileName)
	}
	return filepath.Join(parts...)
}

func applyTemplate(tpl string, req ManualRequest, se, ext string) string {
	rep := strings.NewReplacer(
		"{{title}}", sanitizeSegment(req.Title),
		"{title}", sanitizeSegment(req.Title),
		"{{year}}", sanitizeSegment(req.Year),
		"{year}", sanitizeSegment(req.Year),
		"{{season_episode}}", se,
		"{season_episode}", se,
		"{{fileExt}}", ext,
		"{fileExt}", ext,
	)
	out := strings.TrimSpace(rep.Replace(tpl))
	if !strings.HasSuffix(strings.ToLower(out), strings.ToLower(ext)) {
		out += ext
	}
	return out
}

func sanitizeSegment(s string) string {
	s = strings.TrimSpace(s)
	return strings.NewReplacer("/", " ", "\\", " ", ":", " ", "*", "", "?", "", "\"", "", "<", "", ">", "", "|", "").Replace(s)
}

// Organize transfers one media file (hardlink/copy/move/softlink), follows matching subtitles, optionally writes NFO, and logs history.
func (s *Service) Organize(ctx context.Context, req ManualRequest) (Result, error) {
	if req.SrcPath == "" || req.DestRoot == "" {
		return Result{}, errors.New("源文件路径与目标媒体库目录不能为空")
	}
	if req.Mode == "" {
		req.Mode = "link"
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

	dest := RenderDestination(req)
	if err := transferFile(req.SrcPath, dest, req.Mode); err != nil {
		s.recordHistory(ctx, req, dest, 0, err.Error())
		return Result{}, err
	}

	subs := followSubtitles(req.SrcPath, dest, req.Mode)
	nfoWrote := false
	if req.WriteNFO {
		nfoPath := strings.TrimSuffix(dest, filepath.Ext(dest)) + ".nfo"
		nfoBody := fmt.Sprintf("<movie><title>%s</title><year>%s</year><tmdbid>%d</tmdbid></movie>\n", req.Title, req.Year, req.TmdbID)
		if os.WriteFile(nfoPath, []byte(nfoBody), 0o644) == nil {
			nfoWrote = true
		}
	}

	s.recordHistory(ctx, req, dest, 1, "")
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

func transferFile(src, dest, mode string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	_ = os.Remove(dest)
	switch mode {
	case "link", "hardlink":
		if err := os.Link(src, dest); err == nil {
			return nil
		}
		return copyFile(src, dest)
	case "softlink", "symlink":
		return os.Symlink(src, dest)
	case "move":
		if err := os.Rename(src, dest); err == nil {
			return nil
		}
		if err := copyFile(src, dest); err != nil {
			return err
		}
		return os.Remove(src)
	case "copy":
		return copyFile(src, dest)
	default:
		return fmt.Errorf("不支持的整理模式: %s", mode)
	}
}

func copyFile(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dest)
		return err
	}
	return out.Close()
}

func followSubtitles(src, dest, mode string) int {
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
		dstSub := filepath.Join(destDir, destStem+suffix+ext)
		if transferFile(filepath.Join(srcDir, e.Name()), dstSub, mode) == nil {
			count++
		}
	}
	return count
}

// RefreshEmby triggers Emby /Library/Refresh (replacing MediaServerRefresh plugin).
func (s *Service) RefreshEmby(ctx context.Context) {
	host, ok1, _ := s.store.GetSetting(ctx, "EMBY_HOST")
	key, ok2, _ := s.store.GetSetting(ctx, "EMBY_API_KEY")
	if !ok1 || !ok2 || strings.TrimSpace(host) == "" || strings.TrimSpace(key) == "" {
		return
	}
	u := strings.TrimRight(strings.TrimSpace(host), "/") + "/emby/Library/Refresh?api_key=" + strings.TrimSpace(key)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, nil)
	if err != nil {
		return
	}
	if resp, err := s.client.Do(req); err == nil {
		_ = resp.Body.Close()
	}
}

func (s *Service) recordHistory(ctx context.Context, req ManualRequest, dest string, status int, errmsg string) {
	_, _ = s.store.DB().ExecContext(ctx, `
		INSERT INTO transfer_history(src_path, dest_path, mode, media_type, title, year, tmdb_id, season, episode, status, errmsg)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, req.SrcPath, dest, req.Mode, req.MediaType, req.Title, req.Year, req.TmdbID, req.Season, req.Episode, status, errmsg)
}

// RegisterRoutes mounts /api/v1/history/transfer and /api/v1/transfer/manual.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/history/transfer", s.handleListHistory)
	mux.HandleFunc("DELETE /api/v1/history/transfer", s.handleDeleteHistory)
	mux.HandleFunc("POST /api/v1/transfer/manual", s.handleManual)
}

func (s *Service) handleListHistory(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("count"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.store.DB().QueryContext(r.Context(), `
		SELECT id, src_path, dest_path, mode, media_type, title, year, tmdb_id, season, episode, status, errmsg, created_at
		FROM transfer_history ORDER BY id DESC LIMIT ?
	`, limit)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"list": []any{}, "total": 0}})
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id, tmdb, season, ep, status int
		var src, dest, mode, mt, title, year, errmsg, created string
		if rows.Scan(&id, &src, &dest, &mode, &mt, &title, &year, &tmdb, &season, &ep, &status, &errmsg, &created) == nil {
			list = append(list, map[string]any{
				"id": id, "src": src, "dest": dest, "mode": mode, "type": mt,
				"title": title, "year": year, "tmdbid": tmdb, "seasons": season,
				"episodes": ep, "status": status == 1, "errmsg": errmsg, "date": created,
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"list": list, "total": len(list)}})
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
	var src, dest string
	_ = s.store.DB().QueryRowContext(r.Context(), `SELECT src_path, dest_path FROM transfer_history WHERE id = ?`, body.ID).Scan(&src, &dest)
	if body.DeleteDest && dest != "" {
		_ = os.Remove(dest)
	}
	if body.DeleteSrc && src != "" {
		_ = os.Remove(src)
	}
	_, err := s.store.DB().ExecContext(r.Context(), `DELETE FROM transfer_history WHERE id = ?`, body.ID)
	writeJSON(w, http.StatusOK, map[string]any{"success": err == nil})
}

func (s *Service) handleManual(w http.ResponseWriter, r *http.Request) {
	var req ManualRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "无效的手动整理参数"})
		return
	}
	res, err := s.Organize(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": res})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
