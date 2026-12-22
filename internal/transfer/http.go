package transfer

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

// RegisterRoutes mounts /api/v1/history/transfer and /api/v1/transfer/* routes.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/history/transfer", s.handleListHistory)
	mux.HandleFunc("DELETE /api/v1/history/transfer", s.handleDeleteHistory)
	mux.HandleFunc("POST /api/v1/transfer/manual", s.handleManual)
	s.registerExtraRoutes(mux)
	mux.HandleFunc("GET /api/v1/transfer/queue/page", func(w http.ResponseWriter, _ *http.Request) {
		active := s.ListActiveQueue()
		// Project into TransferQueueDialog.vue's { media, season, tasks } group contract.
		type queueGroup struct {
			Media  map[string]any   `json:"media"`
			Season string           `json:"season,omitempty"`
			Tasks  []map[string]any `json:"tasks"`
		}
		groups := make([]queueGroup, 0, len(active))
		byKey := map[string]int{}
		for _, t := range active {
			seasonStr := ""
			if t.Season > 0 {
				seasonStr = fmt.Sprintf("S%02d", t.Season)
			}
			titleYear := t.Title
			if t.Year != "" {
				titleYear = fmt.Sprintf("%s (%s)", t.Title, t.Year)
			}
			mediaID := ""
			mediaSource := ""
			if t.TmdbID > 0 {
				mediaID = strconv.Itoa(t.TmdbID)
				mediaSource = "themoviedb"
			}
			key := fmt.Sprintf("%s:%s:%s:%s", mediaSource, mediaID, titleYear, seasonStr)
			taskObj := map[string]any{
				"task_id": t.TaskID,
				"state":   t.State,
				"fileitem": map[string]any{
					"storage": "local",
					"type":    "file",
					"path":    t.SrcPath,
					"name":    filepath.Base(t.SrcPath),
					"size":    t.FileSize,
				},
				"dest":       t.DestPath,
				"mode":       t.Mode,
				"started_at": t.StartedAt,
			}
			if idx, ok := byKey[key]; ok {
				groups[idx].Tasks = append(groups[idx].Tasks, taskObj)
				continue
			}
			byKey[key] = len(groups)
			groups = append(groups, queueGroup{
				Media: map[string]any{
					"media_source": mediaSource,
					"media_id":     mediaID,
					"tmdb_id":      t.TmdbID,
					"title":        t.Title,
					"title_year":   titleYear,
					"year":         t.Year,
					"type":         t.MediaType,
					"poster_path":  t.PosterPath,
				},
				Season: seasonStr,
				Tasks:  []map[string]any{taskObj},
			})
		}
		httpx.OK(w, map[string]any{"items": groups, "list": groups, "total": len(groups)})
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
		SELECT id, src_path, dest_path, mode, media_type, title, year, tmdb_id, season, episode,
		       status, errmsg, created_at, image, src_storage, dest_storage, file_size, category
		FROM transfer_history WHERE `+whereSQL+` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?
	`, queryArgs...)
	if err != nil {
		httpx.OK(w, map[string]any{"list": []any{}, "total": 0})
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id, tmdb, season, ep, status int
		var fileSize int64
		var src, dest, mode, mt, t, year, errmsg, created, image, srcSt, destSt, cat string
		if rows.Scan(&id, &src, &dest, &mode, &mt, &t, &year, &tmdb, &season, &ep, &status, &errmsg, &created, &image, &srcSt, &destSt, &fileSize, &cat) == nil {
			if srcSt == "" {
				srcSt = "local"
			}
			if destSt == "" {
				destSt = "local"
			}
			seasonStr, epStr := "", ""
			if season > 0 {
				seasonStr = fmt.Sprintf("S%02d", season)
			}
			if ep > 0 {
				epStr = fmt.Sprintf("E%02d", ep)
			}
			list = append(list, map[string]any{
				"id":           id,
				"src":          src,
				"dest":         dest,
				"src_storage":  srcSt,
				"dest_storage": destSt,
				"src_fileitem": map[string]any{
					"storage": srcSt,
					"type":    "file",
					"path":    src,
					"name":    filepath.Base(src),
					"size":    fileSize,
				},
				"dest_fileitem": map[string]any{
					"storage": destSt,
					"type":    "file",
					"path":    dest,
					"name":    filepath.Base(dest),
					"size":    fileSize,
				},
				"mode":     mode,
				"type":     mt,
				"category": cat,
				"title":    t,
				"year":     year,
				"tmdbid":   tmdb,
				"seasons":  seasonStr,
				"episodes": epStr,
				"image":    image,
				"status":   status == 1,
				"errmsg":   errmsg,
				"date":     strings.Replace(strings.TrimSuffix(created, "Z"), "T", " ", 1),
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
