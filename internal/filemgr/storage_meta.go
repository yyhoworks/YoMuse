package filemgr

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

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
	out := []map[string]any{}
	seen := map[string]bool{}
	addEntry := func(name, stName, path string) {
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		if strings.TrimSpace(stName) == "" {
			stName = "local"
		}
		key := stName + "|" + path
		if seen[key] {
			return
		}
		seen[key] = true
		if strings.TrimSpace(name) == "" {
			name = filepath.Base(path)
		}
		out = append(out, map[string]any{
			"name":          name,
			"storage":       stName,
			"download_path": path,
			"save_path":     path,
		})
	}
	if s.store != nil {
		if raw, ok, _ := s.store.GetSetting(r.Context(), "Directories"); ok && strings.TrimSpace(raw) != "" {
			var parsed []map[string]any
			if json.Unmarshal([]byte(raw), &parsed) == nil {
				for _, item := range parsed {
					name, _ := item["name"].(string)
					stName, _ := item["storage"].(string)
					dp, _ := item["download_path"].(string)
					addEntry(name, stName, dp)
				}
			}
		}
		if dirs, err := s.store.ListEnabledDirectories(r.Context()); err == nil {
			for _, d := range dirs {
				addEntry(d.Name, "local", d.SrcPath)
			}
		}
	}
	httpx.OK(w, out)
}
