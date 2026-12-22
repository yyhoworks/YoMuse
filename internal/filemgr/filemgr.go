package filemgr

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/yyhoworks/YoMuse/internal/cloudstrm"
	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/store"
)

// FileItem matches MoviePilot-Frontend's FileManager item contract for both local and cloud storage.
type FileItem struct {
	Storage   string `json:"storage"`
	Type      string `json:"type"` // "dir" | "file"
	Path      string `json:"path"`
	Name      string `json:"name"`
	Basename  string `json:"basename"`
	Extension string `json:"extension"`
	Size      int64  `json:"size"`
	ModifyAt  int64  `json:"modify_time"`
	FileID    string `json:"fileid,omitempty"`
	PickCode  string `json:"pickcode,omitempty"`
}

// Service unifies local filesystem management and 4 cloud drives browsing via cloudstrm.
type Service struct {
	store     *store.Store
	cloud     *cloudstrm.Service
	storageMu sync.Mutex
}

func New(st *store.Store, cloud *cloudstrm.Service) *Service {
	return &Service{store: st, cloud: cloud}
}

func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/storage/options", s.handleOptions)
	mux.HandleFunc("POST /api/v1/storage/instances", s.handleSaveInstances)
	mux.HandleFunc("GET /api/v1/storage/catalog", s.handleStorageCatalog)
	mux.HandleFunc("GET /api/v1/storage/directories", s.handleListDirectories)
	mux.HandleFunc("GET /api/v1/download/paths", s.handleDownloadPaths)
	mux.HandleFunc("POST /api/v1/storage/list", s.handleList)
	mux.HandleFunc("POST /api/v1/storage/mkdir", s.handleMkdir)
	mux.HandleFunc("POST /api/v1/storage/rename", s.handleRename)
	mux.HandleFunc("POST /api/v1/storage/delete", s.handleDelete)
}

type storageReq struct {
	Storage string `json:"storage"` // "local" or "cloud:<accountID>"
	Path    string `json:"path"`
	Name    string `json:"name"`
	NewName string `json:"new_name"`
	FileID  string `json:"fileid"`
}

func isLocalStorage(st string) bool {
	return st == "" || st == "local"
}

func (s *Service) handleStorageCatalog(w http.ResponseWriter, _ *http.Request) {
	// Translated 1:1 from MP3 v3 app/api/endpoints/storage.py::storage_catalog.
	httpx.OK(w, []map[string]any{
		{"type": "local", "name": "本地存储", "name_i18n": "本地存储", "icon": "mdi-folder-outline", "remote": false},
		{"type": "115", "name": "115 网盘", "name_i18n": "115 网盘", "icon": "mdi-cloud-outline", "remote": true},
		{"type": "123", "name": "123 云盘", "name_i18n": "123 云盘", "icon": "mdi-cloud-outline", "remote": true},
		{"type": "quark", "name": "夸克网盘", "name_i18n": "夸克网盘", "icon": "mdi-cloud-outline", "remote": true},
		{"type": "openlist", "name": "OpenList / AList", "name_i18n": "OpenList / AList", "icon": "mdi-server-network", "remote": true},
	})
}

func (s *Service) handleOptions(w http.ResponseWriter, r *http.Request) {
	opts := make([]map[string]any, 0, 8)
	seen := map[string]bool{}
	if s.store != nil {
		if raw, ok, _ := s.store.GetSetting(r.Context(), "Storages"); ok && strings.TrimSpace(raw) != "" {
			var saved []map[string]any
			if json.Unmarshal([]byte(raw), &saved) == nil {
				for _, item := range saved {
					t, _ := item["type"].(string)
					n, _ := item["name"].(string)
					id, _ := item["id"].(string)
					t = strings.TrimSpace(t)
					n = strings.TrimSpace(n)
					id = strings.TrimSpace(id)
					if t == "" {
						continue
					}
					if id == "" {
						id = t
					}
					if n == "" {
						n = id
					}
					if seen[id] {
						continue
					}
					seen[id] = true
					opts = append(opts, map[string]any{
						"id":      id,
						"type":    t,
						"name":    n,
						"storage": id,
					})
				}
			}
		}
	}
	if !seen["local"] {
		opts = append([]map[string]any{{"id": "local", "type": "local", "name": "本地存储", "storage": "local"}}, opts...)
		seen["local"] = true
	}
	if s.store != nil {
		if accs, err := s.store.ListAccounts(r.Context()); err == nil {
			for _, a := range accs {
				if !a.Disabled {
					sid := "cloud:" + a.ID
					if seen[sid] {
						continue
					}
					seen[sid] = true
					opts = append(opts, map[string]any{
						"id":      sid,
						"type":    "cloud",
						"name":    a.Name + " (" + a.Provider + ")",
						"storage": sid,
					})
				}
			}
		}
	}
	httpx.OK(w, opts)
}

func (s *Service) handleSaveInstances(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		httpx.Fail(w, http.StatusServiceUnavailable, "存储服务未初始化")
		return
	}
	var incoming []struct {
		ID   string `json:"id"`
		Type string `json:"type"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的存储实例列表")
		return
	}

	s.storageMu.Lock()
	defer s.storageMu.Unlock()

	existingByID := map[string]map[string]any{}
	existingByType := map[string]map[string]any{}
	if raw, ok, _ := s.store.GetSetting(r.Context(), "Storages"); ok && strings.TrimSpace(raw) != "" {
		var saved []map[string]any
		if json.Unmarshal([]byte(raw), &saved) == nil {
			for _, item := range saved {
				id, _ := item["id"].(string)
				t, _ := item["type"].(string)
				if strings.TrimSpace(id) != "" {
					existingByID[strings.TrimSpace(id)] = item
				}
				if strings.TrimSpace(t) != "" {
					if _, exists := existingByType[strings.TrimSpace(t)]; !exists {
						existingByType[strings.TrimSpace(t)] = item
					}
				}
			}
		}
	}

	merged := make([]map[string]any, 0, len(incoming))
	options := make([]map[string]any, 0, len(incoming))
	usedIDs := make(map[string]bool, len(incoming))
	for i, item := range incoming {
		t := strings.TrimSpace(item.Type)
		n := strings.TrimSpace(item.Name)
		id := strings.TrimSpace(item.ID)
		if t == "" || n == "" {
			httpx.Fail(w, http.StatusBadRequest, "存储实例类型与名称不能为空")
			return
		}
		if id == "" {
			if t == "local" && !usedIDs["local"] {
				id = "local"
			} else {
				id = fmt.Sprintf("%s-%d", t, i+1)
				for suffix := i + 1; usedIDs[id]; suffix++ {
					id = fmt.Sprintf("%s-%d", t, suffix)
				}
			}
		}
		if usedIDs[id] {
			httpx.Fail(w, http.StatusBadRequest, "存在重复的存储实例 ID: "+id)
			return
		}
		usedIDs[id] = true

		cfg := map[string]any{}
		if prev, ok := existingByID[id]; ok {
			if c, cok := prev["config"].(map[string]any); cok {
				cfg = c
			}
		} else if prev, ok := existingByType[t]; ok && id == t {
			if c, cok := prev["config"].(map[string]any); cok {
				cfg = c
			}
		}
		merged = append(merged, map[string]any{
			"id":     id,
			"type":   t,
			"name":   n,
			"config": cfg,
		})
		options = append(options, map[string]any{
			"id":   id,
			"type": t,
			"name": n,
		})
	}

	b, err := json.Marshal(merged)
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.store.SetSetting(r.Context(), "Storages", string(b)); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, options)
}

func (s *Service) handleListDirectories(w http.ResponseWriter, r *http.Request) {
	out := []map[string]any{}
	if s.store != nil {
		if raw, ok, _ := s.store.GetSetting(r.Context(), "Directories"); ok && strings.TrimSpace(raw) != "" {
			var parsed []map[string]any
			if json.Unmarshal([]byte(raw), &parsed) == nil {
				out = parsed
			}
		}
		if len(out) == 0 {
			if dirs, err := s.store.ListEnabledDirectories(r.Context()); err == nil {
				for i, d := range dirs {
					out = append(out, map[string]any{
						"name":          d.Name,
						"priority":      i + 1,
						"storage":       "local",
						"download_path": d.SrcPath,
						"library_path":  d.DestPath,
						"media_type":    d.MediaType,
						"transfer_type": d.TransferMode,
						"scraping":      d.WriteNFO,
						"notify":        d.Notify,
					})
				}
			}
		}
	}
	httpx.OK(w, out)
}

func (s *Service) handleDownloadPaths(w http.ResponseWriter, r *http.Request) {
	paths := []string{}
	if s.store != nil {
		if list, err := s.store.ListDownloadSourcePaths(r.Context()); err == nil {
			paths = list
		}
	}
	httpx.OK(w, paths)
}

func (s *Service) handleList(w http.ResponseWriter, r *http.Request) {
	var req storageReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的目录请求")
		return
	}
	if strings.HasPrefix(req.Storage, "cloud:") && s.cloud != nil {
		accountID := strings.TrimPrefix(req.Storage, "cloud:")
		entries, err := s.cloud.ListCloudDir(r.Context(), accountID, req.FileID)
		if err != nil {
			httpx.Fail(w, http.StatusBadGateway, err.Error())
			return
		}
		out := make([]FileItem, 0, len(entries))
		for _, e := range entries {
			kind := "file"
			if e.Dir {
				kind = "dir"
			}
			ext := filepath.Ext(e.Name)
			out = append(out, FileItem{
				Storage:   req.Storage,
				Type:      kind,
				Path:      strings.TrimRight(req.Path, "/") + "/" + e.Name,
				Name:      e.Name,
				Basename:  strings.TrimSuffix(e.Name, ext),
				Extension: strings.TrimPrefix(ext, "."),
				Size:      e.Size,
				FileID:    e.ID,
				PickCode:  e.PickCode,
			})
		}
		httpx.OK(w, out)
		return
	}
	if !isLocalStorage(req.Storage) {
		httpx.Fail(w, http.StatusBadRequest, "不支持的存储类型: "+req.Storage)
		return
	}

	dir := req.Path
	if dir == "" {
		dir = "/"
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	out := make([]FileItem, 0, len(entries))
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		kind := "file"
		if e.IsDir() {
			kind = "dir"
		}
		ext := filepath.Ext(e.Name())
		out = append(out, FileItem{
			Storage:   "local",
			Type:      kind,
			Path:      filepath.Join(dir, e.Name()),
			Name:      e.Name(),
			Basename:  strings.TrimSuffix(e.Name(), ext),
			Extension: strings.TrimPrefix(ext, "."),
			Size:      info.Size(),
			ModifyAt:  info.ModTime().Unix(),
		})
	}
	httpx.OK(w, out)
}

func (s *Service) handleMkdir(w http.ResponseWriter, r *http.Request) {
	var req storageReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的目录创建请求")
		return
	}
	if !isLocalStorage(req.Storage) {
		httpx.Fail(w, http.StatusBadRequest, "网盘存储为只读浏览模式，不支持新建目录")
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		name = strings.TrimSpace(req.Name)
	}
	if req.Path == "" || name == "" {
		httpx.Fail(w, http.StatusBadRequest, "缺少目录路径或名称")
		return
	}
	if strings.ContainsAny(name, "/\\\x00") || name == "." || name == ".." {
		httpx.Fail(w, http.StatusBadRequest, "目录名包含非法字符")
		return
	}
	if err := os.MkdirAll(filepath.Join(req.Path, name), 0o755); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"created": true})
}

func (s *Service) handleRename(w http.ResponseWriter, r *http.Request) {
	var req storageReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的重命名请求")
		return
	}
	if !isLocalStorage(req.Storage) {
		httpx.Fail(w, http.StatusBadRequest, "网盘存储为只读浏览模式，不支持重命名")
		return
	}
	newName := strings.TrimSpace(r.URL.Query().Get("new_name"))
	if newName == "" {
		newName = strings.TrimSpace(req.NewName)
	}
	if req.Path == "" || newName == "" {
		httpx.Fail(w, http.StatusBadRequest, "缺少原路径或新名称")
		return
	}
	if strings.ContainsAny(newName, "/\\\x00") || newName == "." || newName == ".." {
		httpx.Fail(w, http.StatusBadRequest, "新名称包含非法字符")
		return
	}
	target := filepath.Join(filepath.Dir(req.Path), newName)
	if err := os.Rename(req.Path, target); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"renamed": true})
}

func (s *Service) handleDelete(w http.ResponseWriter, r *http.Request) {
	var req storageReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的删除请求")
		return
	}
	// Never let cloud storage requests touch the local filesystem!
	if !isLocalStorage(req.Storage) {
		httpx.Fail(w, http.StatusBadRequest, "网盘文件请通过 STRM 联动删除（回收站安全模式）处理，禁止直接本地删除")
		return
	}
	clean := filepath.Clean(req.Path)
	if req.Path == "" || clean == "/" || clean == "." || clean == string(filepath.Separator) {
		httpx.Fail(w, http.StatusBadRequest, "拒绝删除根目录或空路径")
		return
	}
	if err := os.RemoveAll(clean); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"deleted": true})
}
