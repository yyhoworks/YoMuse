package filemgr

import (
	"encoding/json"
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
	fsMu      sync.Mutex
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

	pol := s.buildPathPolicy(r.Context())
	realDir, matchedRoot, virtualRoots, restrictChildren, perr := pol.validateReadDir(req.Path)
	if perr != nil {
		status := http.StatusForbidden
		if ae, ok := perr.(*pathAccessError); ok {
			status = ae.status
		}
		httpx.Fail(w, status, perr.Error())
		return
	}
	if len(virtualRoots) > 0 {
		out := make([]FileItem, 0, len(virtualRoots))
		for _, root := range virtualRoots {
			info, err := os.Stat(root)
			if err != nil {
				continue
			}
			name := filepath.Base(root)
			out = append(out, FileItem{
				Storage:  "local",
				Type:     "dir",
				Path:     root,
				Name:     name,
				Basename: name,
				ModifyAt: info.ModTime().Unix(),
			})
		}
		httpx.OK(w, out)
		return
	}
	var entries []os.DirEntry
	var err error
	if matchedRoot != "" {
		if rel, rerr := filepath.Rel(matchedRoot, realDir); rerr == nil && !strings.HasPrefix(rel, "..") {
			rootFS, oerr := os.OpenRoot(matchedRoot)
			if oerr != nil {
				httpx.Fail(w, http.StatusBadRequest, oerr.Error())
				return
			}
			defer rootFS.Close()
			f, ferr := rootFS.Open(rel)
			if ferr != nil {
				httpx.Fail(w, http.StatusBadRequest, ferr.Error())
				return
			}
			entries, err = f.ReadDir(-1)
			_ = f.Close()
		} else {
			httpx.Fail(w, http.StatusForbidden, "目录路径超出允许管理的范围")
			return
		}
	} else {
		entries, err = os.ReadDir(realDir)
	}
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	out := make([]FileItem, 0, len(entries))
	for _, e := range entries {
		fullPath := filepath.Join(realDir, e.Name())
		if !pol.canListChild(fullPath, restrictChildren) {
			continue
		}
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
			Path:      fullPath,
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
	s.fsMu.Lock()
	defer s.fsMu.Unlock()

	pol := s.buildPathPolicy(r.Context())
	matchedRoot, relTarget, perr := pol.validateMkdir(req.Path, name)
	if perr != nil {
		status := http.StatusForbidden
		if ae, ok := perr.(*pathAccessError); ok {
			status = ae.status
		}
		httpx.Fail(w, status, perr.Error())
		return
	}
	rootFS, err := os.OpenRoot(matchedRoot)
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rootFS.Close()
	if err := rootFS.MkdirAll(relTarget, 0o755); err != nil {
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
	s.fsMu.Lock()
	defer s.fsMu.Unlock()

	pol := s.buildPathPolicy(r.Context())
	matchedRoot, relSrc, relDst, perr := pol.validateRename(req.Path, newName)
	if perr != nil {
		status := http.StatusForbidden
		if ae, ok := perr.(*pathAccessError); ok {
			status = ae.status
		}
		httpx.Fail(w, status, perr.Error())
		return
	}
	rootFS, err := os.OpenRoot(matchedRoot)
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rootFS.Close()
	if err := rootFS.Rename(relSrc, relDst); err != nil {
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
	s.fsMu.Lock()
	defer s.fsMu.Unlock()

	pol := s.buildPathPolicy(r.Context())
	matchedRoot, relTarget, perr := pol.validateDelete(req.Path)
	if perr != nil {
		status := http.StatusForbidden
		if ae, ok := perr.(*pathAccessError); ok {
			status = ae.status
		}
		httpx.Fail(w, status, perr.Error())
		return
	}
	rootFS, err := os.OpenRoot(matchedRoot)
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rootFS.Close()
	if err := rootFS.RemoveAll(relTarget); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"deleted": true})
}
