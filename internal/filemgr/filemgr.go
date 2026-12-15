package filemgr

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/yyhoworks/YoMovie/internal/cloudstrm"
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
	cloud *cloudstrm.Service
}

func New(cloud *cloudstrm.Service) *Service {
	return &Service{cloud: cloud}
}

func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/storage/list", s.handleList)
	mux.HandleFunc("POST /api/v1/storage/mkdir", s.handleMkdir)
	mux.HandleFunc("POST /api/v1/storage/rename", s.handleRename)
	mux.HandleFunc("POST /api/v1/storage/delete", s.handleDelete)
}

type storageReq struct {
	Storage   string `json:"storage"` // "local" or "cloud:<accountID>"
	Path      string `json:"path"`
	Name      string `json:"name"`
	NewName   string `json:"new_name"`
	FileID    string `json:"fileid"`
}

func (s *Service) handleList(w http.ResponseWriter, r *http.Request) {
	var req storageReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "无效的目录请求"})
		return
	}
	if strings.HasPrefix(req.Storage, "cloud:") && s.cloud != nil {
		accountID := strings.TrimPrefix(req.Storage, "cloud:")
		entries, err := s.cloud.ListCloudDir(r.Context(), accountID, req.FileID)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"success": false, "message": err.Error()})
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
		writeJSON(w, http.StatusOK, out)
		return
	}

	dir := req.Path
	if dir == "" {
		dir = "/"
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": err.Error()})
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
	writeJSON(w, http.StatusOK, out)
}

func (s *Service) handleMkdir(w http.ResponseWriter, r *http.Request) {
	var req storageReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Path == "" || req.Name == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "缺少目录路径或名称"})
		return
	}
	if strings.ContainsAny(req.Name, "/\\") || req.Name == ".." {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "目录名包含非法字符"})
		return
	}
	err := os.MkdirAll(filepath.Join(req.Path, req.Name), 0o755)
	writeJSON(w, http.StatusOK, map[string]any{"success": err == nil, "message": errString(err)})
}

func (s *Service) handleRename(w http.ResponseWriter, r *http.Request) {
	var req storageReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Path == "" || req.NewName == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "缺少原路径或新名称"})
		return
	}
	if strings.ContainsAny(req.NewName, "/\\") || req.NewName == ".." {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "新名称包含非法字符"})
		return
	}
	target := filepath.Join(filepath.Dir(req.Path), req.NewName)
	err := os.Rename(req.Path, target)
	writeJSON(w, http.StatusOK, map[string]any{"success": err == nil, "message": errString(err)})
}

func (s *Service) handleDelete(w http.ResponseWriter, r *http.Request) {
	var req storageReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Path == "" || req.Path == "/" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "无效的删除路径"})
		return
	}
	err := os.RemoveAll(req.Path)
	writeJSON(w, http.StatusOK, map[string]any{"success": err == nil, "message": errString(err)})
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
