package transfer

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/mpcore"
	"github.com/yyhoworks/YoMuse/pkg/strm"
)

func (s *Service) registerExtraRoutes(mux *http.ServeMux) {
	s.registerQueueReviewRoutes(mux)
	mux.HandleFunc("GET /api/v1/transfer/name", s.handleRecommendName)
	mux.HandleFunc("GET /api/v1/transfer/name/preview", s.handleNamePreview)
	mux.HandleFunc("POST /api/v1/transfer/manual/target-path", s.handleManualTargetPath)
	mux.HandleFunc("POST /api/v1/transfer/manual/history", s.handleManualHistory)
	mux.HandleFunc("POST /api/v1/transfer/episode-format/recommend", s.handleRecommendEpisodeFormat)
	mux.HandleFunc("POST /api/v1/media/scrape/{storage}", s.handleScrapeMedia)
}

func (s *Service) handleRecommendName(w http.ResponseWriter, r *http.Request) {
	rawPath := strings.TrimSpace(r.URL.Query().Get("path"))
	fileType := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("filetype")))
	if rawPath == "" {
		httpx.Fail(w, http.StatusBadRequest, "缺少文件路径")
		return
	}
	req := ManualRequest{SrcPath: rawPath, DestRoot: "/preview"}
	if s.pool != nil {
		if meta, err := s.pool.ParseMetaPath(r.Context(), rawPath); err == nil {
			if meta.CNName != "" {
				req.Title = meta.CNName
			} else {
				req.Title = meta.ENName
			}
			req.Year = meta.Year
			req.MediaType = meta.MediaType
			if meta.BeginSeason != nil {
				req.Season = int(*meta.BeginSeason)
			}
			if meta.BeginEpisode != nil {
				req.Episode = int(*meta.BeginEpisode)
			}
		}
	}
	if req.Title == "" {
		req.Title = strings.TrimSuffix(filepath.Base(rawPath), filepath.Ext(rawPath))
	}
	dest, err := RenderDestination(req)
	if err != nil {
		httpx.OK(w, map[string]any{"name": filepath.Base(rawPath)})
		return
	}
	if fileType == "dir" {
		rel, _ := filepath.Rel("/preview", filepath.Dir(dest))
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) > 0 && parts[0] != "" && parts[0] != "." {
			httpx.OK(w, map[string]any{"name": parts[0]})
			return
		}
	}
	httpx.OK(w, map[string]any{"name": filepath.Base(dest)})
}

func (s *Service) handleNamePreview(w http.ResponseWriter, r *http.Request) {
	title := strings.TrimSpace(r.URL.Query().Get("title"))
	subtitle := strings.TrimSpace(r.URL.Query().Get("subtitle"))
	mtype := strings.TrimSpace(r.URL.Query().Get("mtype"))
	if title == "" {
		httpx.Fail(w, http.StatusBadRequest, "缺少标题")
		return
	}
	req := ManualRequest{
		SrcPath:   title,
		DestRoot:  "/media",
		MediaType: mtype,
	}
	if filepath.Ext(req.SrcPath) == "" {
		req.SrcPath += ".mkv"
	}
	if s.pool != nil {
		if metas, err := s.pool.ParseMetaBatch(r.Context(), []mpcore.MetaItem{{Title: title, Subtitle: subtitle}}); err == nil && len(metas) > 0 {
			meta := metas[0]
			if meta.CNName != "" {
				req.Title = meta.CNName
			} else {
				req.Title = meta.ENName
			}
			req.Year = meta.Year
			if req.MediaType == "" {
				req.MediaType = meta.MediaType
			}
			if meta.BeginSeason != nil {
				req.Season = int(*meta.BeginSeason)
			}
			if meta.BeginEpisode != nil {
				req.Episode = int(*meta.BeginEpisode)
			}
			req.VideoFormat = meta.ResourcePix
			req.VideoCodec = meta.VideoEncode
			req.AudioCodec = meta.AudioEncode
			req.ResourceTeam = meta.ResourceTeam
		}
	}
	if req.Title == "" {
		req.Title = title
	}
	isTV := req.MediaType == "电视剧" || req.Season > 0 || req.Episode > 0
	if req.MediaType == "" {
		if isTV {
			req.MediaType = "电视剧"
		} else {
			req.MediaType = "电影"
		}
	}
	libraryPath := "/media"
	if s.store != nil {
		tplKey := "MOVIE_RENAME_FORMAT"
		if isTV {
			tplKey = "TV_RENAME_FORMAT"
		}
		if tpl, ok, _ := s.store.GetSetting(r.Context(), tplKey); ok && strings.TrimSpace(tpl) != "" {
			req.Template = strings.TrimSpace(tpl)
		}
		if dirs, err := s.store.ListEnabledDirectories(r.Context()); err == nil {
			for _, d := range dirs {
				if d.DestPath != "" && (d.MediaType == "" || d.MediaType == req.MediaType) {
					libraryPath = d.DestPath
					break
				}
			}
		}
		req.Category = s.resolveSecondaryCategory(r.Context(), DirectoryRule{CategoryDir: true}, req.MediaType, req.Title, req.SrcPath, "", CategoryMeta{Year: req.Year})
	}
	req.DestRoot = libraryPath
	fullPath, err := RenderDestination(req)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	rel, _ := filepath.Rel(libraryPath, fullPath)
	relSlash := filepath.ToSlash(rel)
	httpx.OK(w, map[string]any{
		"category":     req.Category,
		"target_dir":   filepath.ToSlash(filepath.Dir(rel)),
		"file_name":    filepath.Base(fullPath),
		"rename_path":  relSlash,
		"library_path": filepath.ToSlash(libraryPath),
		"full_path":    filepath.ToSlash(fullPath),
	})
}

func (s *Service) handleManualTargetPath(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TargetStorage string `json:"target_storage"`
		FileItem      *struct {
			Path string `json:"path"`
		} `json:"fileitem"`
		FileItems []struct {
			Path string `json:"path"`
		} `json:"fileitems"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的路径匹配请求")
		return
	}
	srcPath := ""
	if body.FileItem != nil {
		srcPath = strings.TrimSpace(body.FileItem.Path)
	} else if len(body.FileItems) > 0 {
		srcPath = strings.TrimSpace(body.FileItems[0].Path)
	}
	var matched map[string]any
	if s.store != nil {
		if raw, ok, _ := s.store.GetSetting(r.Context(), "Directories"); ok && strings.TrimSpace(raw) != "" {
			var dirs []map[string]any
			if json.Unmarshal([]byte(raw), &dirs) == nil {
				for _, d := range dirs {
					dlPath, _ := d["download_path"].(string)
					libPath, _ := d["library_path"].(string)
					if strings.TrimSpace(libPath) == "" {
						continue
					}
					if srcPath != "" && dlPath != "" && strings.HasPrefix(filepath.ToSlash(srcPath), strings.TrimRight(filepath.ToSlash(dlPath), "/")) {
						matched = d
						break
					}
					if matched == nil {
						matched = d
					}
				}
			}
		}
		if matched == nil {
			if dirs, err := s.store.ListEnabledDirectories(r.Context()); err == nil && len(dirs) > 0 {
				d := dirs[0]
				matched = map[string]any{
					"library_path":  d.DestPath,
					"storage":       "local",
					"transfer_type": d.TransferMode,
					"scraping":      d.WriteNFO,
				}
			}
		}
	}
	if matched == nil {
		httpx.OK(w, map[string]any{
			"target_path":             "",
			"target_storage":          "local",
			"transfer_type":           "link",
			"scrape":                  false,
			"library_type_folder":     false,
			"library_category_folder": false,
		})
		return
	}
	targetStorage, _ := matched["library_storage"].(string)
	if targetStorage == "" {
		targetStorage, _ = matched["storage"].(string)
	}
	if targetStorage == "" {
		targetStorage = "local"
	}
	transferType, _ := matched["transfer_type"].(string)
	if transferType == "" {
		transferType = "link"
	}
	scrape, _ := matched["scraping"].(bool)
	typeFolder, _ := matched["library_type_folder"].(bool)
	catFolder, _ := matched["library_category_folder"].(bool)
	httpx.OK(w, map[string]any{
		"target_path":             matched["library_path"],
		"target_storage":          targetStorage,
		"transfer_type":           transferType,
		"scrape":                  scrape,
		"library_type_folder":     typeFolder,
		"library_category_folder": catFolder,
	})
}

func (s *Service) handleManualHistory(w http.ResponseWriter, r *http.Request) {
	var body struct {
		FileItem *struct {
			Path string `json:"path"`
		} `json:"fileitem"`
		FileItems []struct {
			Path string `json:"path"`
		} `json:"fileitems"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	paths := []string{}
	if body.FileItem != nil && strings.TrimSpace(body.FileItem.Path) != "" {
		paths = append(paths, strings.TrimSpace(body.FileItem.Path))
	}
	for _, it := range body.FileItems {
		if p := strings.TrimSpace(it.Path); p != "" {
			paths = append(paths, p)
		}
	}
	total := 0
	for _, p := range paths {
		var c int
		_ = s.store.DB().QueryRowContext(
			r.Context(),
			`SELECT COUNT(*) FROM transfer_history WHERE status = 1 AND (src_path = ? OR src_path LIKE ?)`,
			p, strings.TrimRight(p, "/")+"/%",
		).Scan(&c)
		total += c
	}
	httpx.OK(w, map[string]any{
		"history_count": total,
		"reorganize":    total > 0,
	})
}

var episodeRecommendPatterns = []struct {
	name    string
	pattern string
	re      *regexp.Regexp
	format  string
}{
	{"SxxExx", `(?i)S\d{1,2}E(\d{1,3})`, regexp.MustCompile(`(?i)(S\d{1,2}E)\d{1,3}`), "${1}{ep}"},
	{"EPxx", `(?i)\bEP?(\d{1,3})\b`, regexp.MustCompile(`(?i)\b(EP?)\d{1,3}\b`), "${1}{ep}"},
	{"第N集", `第(\d{1,3})[集话話]`, regexp.MustCompile(`第\d{1,3}[集话話]`), "第{ep}集"},
	{"方括号集号", `\[(\d{2,3})(?:v\d)?\]`, regexp.MustCompile(`\[\d{2,3}(?:v\d)?\]`), "[{ep}]"},
	{"横杠集号", `\s-\s(\d{2,3})\b`, regexp.MustCompile(`\s-\s\d{2,3}\b`), " - {ep}"},
}

func (s *Service) handleRecommendEpisodeFormat(w http.ResponseWriter, r *http.Request) {
	var body struct {
		FileItem *struct {
			Name string `json:"name"`
			Path string `json:"path"`
		} `json:"fileitem"`
		FileItems []struct {
			Name string `json:"name"`
			Path string `json:"path"`
		} `json:"fileitems"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的推荐请求")
		return
	}
	sample := ""
	if body.FileItem != nil {
		sample = body.FileItem.Name
		if sample == "" {
			sample = filepath.Base(body.FileItem.Path)
		}
	} else if len(body.FileItems) > 0 {
		sample = body.FileItems[0].Name
		if sample == "" {
			sample = filepath.Base(body.FileItems[0].Path)
		}
	}
	if sample == "" {
		httpx.OK(w, map[string]any{"episode_format": "", "message": "未提供样本文件名"})
		return
	}
	for _, pat := range episodeRecommendPatterns {
		if m := pat.re.FindString(sample); m != "" {
			epFmt := pat.re.ReplaceAllString(m, pat.format)
			httpx.OK(w, map[string]any{
				"episode_format": epFmt,
				"rule_name":      pat.name,
				"pattern":        pat.pattern,
				"sample_file":    sample,
				"message":        "已根据文件名匹配推荐集数格式",
			})
			return
		}
	}
	httpx.OK(w, map[string]any{
		"episode_format": "",
		"sample_file":    sample,
		"message":        "未能自动识别集数格式，请手动填写如 E{ep}",
	})
}

func (s *Service) handleScrapeMedia(w http.ResponseWriter, r *http.Request) {
	storage := strings.TrimSpace(r.PathValue("storage"))
	if storage != "" && storage != "local" {
		httpx.Fail(w, http.StatusBadRequest, "仅支持对本地存储文件执行 NFO/艺术图刮削")
		return
	}
	var item struct {
		Path string `json:"path"`
		Type string `json:"type"`
	}
	if err := json.NewDecoder(r.Body).Decode(&item); err != nil || strings.TrimSpace(item.Path) == "" {
		httpx.Fail(w, http.StatusBadRequest, "缺少待刮削的文件路径")
		return
	}
	targetPath := strings.TrimSpace(item.Path)
	info, err := os.Stat(targetPath)
	if err != nil {
		httpx.Fail(w, http.StatusNotFound, "目标路径不存在: "+err.Error())
		return
	}
	mediaFile := targetPath
	if info.IsDir() {
		entries, rerr := os.ReadDir(targetPath)
		if rerr == nil {
			for _, e := range entries {
				if !e.IsDir() && strm.IsVideoExt(e.Name()) && !isSampleMediaFile(e.Name(), filepath.Join(targetPath, e.Name())) {
					mediaFile = filepath.Join(targetPath, e.Name())
					break
				}
			}
		}
	}
	req := ManualRequest{
		SrcPath:   mediaFile,
		MediaType: strings.TrimSpace(r.URL.Query().Get("mtype")),
		WriteNFO:  true,
	}
	if mid, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("media_id"))); err == nil && mid > 0 {
		req.TmdbID = mid
	}
	if sn, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("season"))); err == nil && sn > 0 {
		req.Season = sn
	}
	if ep, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("episode"))); err == nil && ep > 0 {
		req.Episode = ep
	}
	var hintEN string
	if s.pool != nil {
		if meta, err := s.pool.ParseMetaPath(r.Context(), mediaFile); err == nil {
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
		}
	}
	if s.recognizeFn != nil {
		if rec, rerr := s.recognizeFn(r.Context(), filepath.Base(mediaFile), req.Title, hintEN, req.Year, req.MediaType, req.TmdbID); rerr == nil && rec.TmdbID > 0 {
			applyRecognizedToRequest(&req, rec)
		}
	}
	if req.Title == "" {
		req.Title = strings.TrimSuffix(filepath.Base(mediaFile), filepath.Ext(mediaFile))
	}
	nfoWrote, posterWrote := writeMediaMetadata(r.Context(), s.store, s.client, s.seasonDetailFn, mediaFile, req)
	httpx.OKMessage(w, "刮削完成", map[string]any{
		"nfo_wrote":    nfoWrote,
		"poster_wrote": posterWrote,
		"title":        req.Title,
		"tmdb_id":      req.TmdbID,
	})
}
