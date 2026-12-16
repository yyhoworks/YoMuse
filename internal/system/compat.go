package system

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

func (s *Service) registerCompatRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/system/ping", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, map[string]any{"status": "ok"})
	})
	mux.HandleFunc("GET /api/v1/system/update/status", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, map[string]any{"updates": []any{}})
	})
	mux.HandleFunc("GET /api/v1/system/setting/public/{key}", s.handleGetPublicSetting)
	mux.HandleFunc("GET /api/v1/github/auth/status", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, map[string]any{"authorized": false})
	})
	mux.HandleFunc("GET /api/v1/github/community", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, nil)
	})
	mux.HandleFunc("GET /api/v1/message/webpush/public-key", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, map[string]any{"public_key": ""})
	})
	mux.HandleFunc("GET /api/v1/message/notification", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, []any{})
	})
	mux.HandleFunc("DELETE /api/v1/message/notification", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, map[string]any{"cleared": true})
	})
	mux.HandleFunc("GET /api/v1/download/clients", s.handleDownloadClients)
	mux.HandleFunc("GET /api/v1/mediaserver/clients", s.handleMediaServerClients)
	mux.HandleFunc("GET /api/v1/mediaserver/account-bindings", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, []any{})
	})
	mux.HandleFunc("POST /api/v1/mediaserver/account-bindings", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, map[string]any{})
	})
	mux.HandleFunc("GET /api/v1/system/usage/statistic", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, map[string]any{})
	})
	mux.HandleFunc("GET /api/v1/system/modulelist", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, []any{})
	})
	mux.HandleFunc("GET /api/v1/system/identifiers", func(w http.ResponseWriter, r *http.Request) {
		raw, _, _ := s.store.GetSetting(r.Context(), "CustomIdentifiers")
		httpx.OK(w, parseStringList(raw))
	})
	mux.HandleFunc("GET /api/v1/user/", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, []map[string]any{
			{"id": 1, "name": "admin", "is_active": true, "is_superuser": true},
		})
	})
	mux.HandleFunc("GET /api/v1/mfa/passkey/list", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, []any{})
	})
	mux.HandleFunc("GET /api/v1/transfer/tasks/manual-reviews", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, []any{})
	})
	mux.HandleFunc("GET /api/v1/history/download", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, []any{})
	})
	mux.HandleFunc("GET /api/v1/search/last/context", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, map[string]any{})
	})
	mux.HandleFunc("GET /api/v1/rule/custom", func(w http.ResponseWriter, r *http.Request) {
		raw, _, _ := s.store.GetSetting(r.Context(), "CustomFilterRules")
		var v any
		if json.Unmarshal([]byte(raw), &v) == nil && v != nil {
			httpx.OK(w, v)
			return
		}
		httpx.OK(w, []any{})
	})
	mux.HandleFunc("GET /api/v1/rule/groups", func(w http.ResponseWriter, r *http.Request) {
		raw, _, _ := s.store.GetSetting(r.Context(), "FilterRuleGroups")
		var v any
		if json.Unmarshal([]byte(raw), &v) == nil && v != nil {
			httpx.OK(w, v)
			return
		}
		httpx.OK(w, []any{})
	})
	mux.HandleFunc("GET /api/v1/system/message", s.handleMessageStream)
	mux.HandleFunc("GET /api/v1/system/img/{cache}", s.handleImageProxy)
	mux.HandleFunc("GET /api/v1/system/cache/image", s.handleImageProxy)
	mux.HandleFunc("GET /api/v1/media/classification/policy", s.handleGetClassificationPolicy)
	mux.HandleFunc("PUT /api/v1/media/classification/policy", s.handlePutClassificationPolicy)
	mux.HandleFunc("GET /api/v1/media/classification/fields", s.handleGetClassificationFields)
	mux.HandleFunc("GET /api/v1/media/classification/history", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, map[string]any{"revision": 1, "items": []any{}})
	})
	mux.HandleFunc("GET /api/v1/media/category", s.handleGetMediaCategory)
	mux.HandleFunc("GET /api/v1/media/mapping", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, []any{})
	})
	mux.HandleFunc("GET /api/v1/mediaserver/library", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, []any{})
	})
	mux.HandleFunc("GET /api/v1/mediaserver/latest", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, []any{})
	})
	mux.HandleFunc("GET /api/v1/mediaserver/playing", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, []any{})
	})
	mux.HandleFunc("GET /api/v1/mediaserver/episodes", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, map[string]any{})
	})
	mux.HandleFunc("GET /api/v1/mediaserver/exists", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, map[string]any{"item": nil})
	})
	mux.HandleFunc("POST /api/v1/mediaserver/exists_remote", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, map[string]any{})
	})
	mux.HandleFunc("POST /api/v1/mediaserver/notexists", func(w http.ResponseWriter, _ *http.Request) {
		httpx.OK(w, []any{})
	})
}

func (s *Service) handleDownloadClients(w http.ResponseWriter, r *http.Request) {
	if raw, ok, _ := s.store.GetSetting(r.Context(), "Downloaders"); ok && strings.TrimSpace(raw) != "" {
		var list []map[string]any
		if json.Unmarshal([]byte(raw), &list) == nil {
			out := make([]map[string]any, 0, len(list))
			for _, item := range list {
				if en, ok := item["enabled"].(bool); ok && !en {
					continue
				}
				out = append(out, map[string]any{
					"name": item["name"],
					"type": item["type"],
				})
			}
			httpx.OK(w, out)
			return
		}
	}
	if host, ok, _ := s.store.GetSetting(r.Context(), "QB_HOST"); ok && strings.TrimSpace(host) != "" {
		httpx.OK(w, []map[string]any{{"name": "qBittorrent", "type": "qbittorrent"}})
		return
	}
	httpx.OK(w, []any{})
}

func (s *Service) handleMediaServerClients(w http.ResponseWriter, r *http.Request) {
	if raw, ok, _ := s.store.GetSetting(r.Context(), "MediaServers"); ok && strings.TrimSpace(raw) != "" {
		var list []map[string]any
		if json.Unmarshal([]byte(raw), &list) == nil {
			out := make([]map[string]any, 0, len(list))
			for _, item := range list {
				if en, ok := item["enabled"].(bool); ok && !en {
					continue
				}
				out = append(out, map[string]any{
					"name": item["name"],
					"type": item["type"],
				})
			}
			httpx.OK(w, out)
			return
		}
	}
	if host, ok, _ := s.store.GetSetting(r.Context(), "EMBY_HOST"); ok && strings.TrimSpace(host) != "" {
		httpx.OK(w, []map[string]any{{"name": "Emby", "type": "emby"}})
		return
	}
	httpx.OK(w, []any{})
}

var publicSettingAllowlist = map[string]bool{
	"RECOGNIZE_SOURCE": true,
	"SEARCH_SOURCE":    true,
	"APP_NAME":         true,
}

func (s *Service) handleGetPublicSetting(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if key == "IndexerSites" {
		httpx.OK(w, map[string]any{"value": []any{}})
		return
	}
	if !publicSettingAllowlist[key] {
		httpx.OK(w, map[string]any{"value": nil})
		return
	}
	s.handleGetSetting(w, r)
}

func (s *Service) handleMessageStream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	flusher, _ := w.(http.Flusher)
	_, _ = fmt.Fprint(w, ": connected\n\n")
	if flusher != nil {
		flusher.Flush()
	}
	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}

func (s *Service) handleGetClassificationPolicy(w http.ResponseWriter, r *http.Request) {
	if raw, ok, _ := s.store.GetSetting(r.Context(), "MediaClassificationPolicy"); ok && strings.TrimSpace(raw) != "" {
		var envelope struct {
			Active map[string]any `json:"active"`
		}
		if json.Unmarshal([]byte(raw), &envelope) == nil && len(envelope.Active) > 0 {
			httpx.OK(w, envelope.Active)
			return
		}
	}
	if raw, ok, _ := s.store.GetSetting(r.Context(), "ClassificationPolicy"); ok && strings.TrimSpace(raw) != "" {
		var parsed any
		if json.Unmarshal([]byte(raw), &parsed) == nil {
			httpx.OK(w, parsed)
			return
		}
	}
	categories := parseCategoryYAMLToClassification(s.getCategoryYAML(r))
	httpx.OK(w, map[string]any{
		"schema_version":  2,
		"revision":        1,
		"mode":            "first_match",
		"enrichment_mode": "primary_only",
		"categories":      categories,
		"rules":           []any{},
		"fallbacks":       map[string]string{},
		"field_aliases":   map[string]any{},
	})
}

func (s *Service) handleGetMediaCategory(w http.ResponseWriter, r *http.Request) {
	movies := []string{}
	tvs := []string{}
	for _, cat := range parseCategoryYAMLToClassification(s.getCategoryYAML(r)) {
		name, _ := cat["name"].(string)
		mt, _ := cat["media_type"].(string)
		if name == "" {
			continue
		}
		if mt == "电视剧" {
			tvs = append(tvs, name)
		} else {
			movies = append(movies, name)
		}
	}
	httpx.OK(w, map[string]any{"movie": movies, "tv": tvs})
}

func (s *Service) handlePutClassificationPolicy(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的分类策略配置")
		return
	}
	// Persist into the same canonical MediaClassificationPolicy envelope read by GET.
	envelope := map[string]any{"active": body}
	if raw, ok, _ := s.store.GetSetting(r.Context(), "MediaClassificationPolicy"); ok && strings.TrimSpace(raw) != "" {
		var existing map[string]any
		if json.Unmarshal([]byte(raw), &existing) == nil {
			existing["active"] = body
			envelope = existing
		}
	}
	b, _ := json.Marshal(envelope)
	if err := s.store.SetSetting(r.Context(), "MediaClassificationPolicy", string(b)); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, body)
}

func (s *Service) handleGetClassificationFields(w http.ResponseWriter, _ *http.Request) {
	httpx.OK(w, map[string]any{
		"fields": []map[string]any{
			{"key": "original_language", "label": "原始语言", "value_type": "string"},
			{"key": "genre_ids", "label": "题材标签", "value_type": "string_list"},
			{"key": "origin_country", "label": "制作地区", "value_type": "string_list"},
			{"key": "year", "label": "年份", "value_type": "year"},
		},
		"limits": map[string]any{"max_categories": 64, "max_rules": 128},
	})
}

func (s *Service) getCategoryYAML(r *http.Request) string {
	raw, _, _ := s.store.GetSetting(r.Context(), "category.yaml")
	return raw
}

func parseCategoryYAMLToClassification(raw string) []map[string]any {
	out := []map[string]any{}
	curType := ""
	idx := 0
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if indent == 0 && strings.HasSuffix(trimmed, ":") {
			k := strings.ToLower(strings.TrimSuffix(trimmed, ":"))
			switch k {
			case "movie", "电影":
				curType = "电影"
			case "tv", "电视剧":
				curType = "电视剧"
			default:
				curType = ""
			}
			continue
		}
		if curType != "" && indent > 0 && indent <= 4 && strings.HasSuffix(trimmed, ":") {
			name := strings.TrimSpace(strings.TrimSuffix(trimmed, ":"))
			if name != "" {
				idx++
				out = append(out, map[string]any{
					"id":         fmt.Sprintf("cat-%d", idx),
					"media_type": curType,
					"name":       name,
					"path":       []string{name},
					"enabled":    true,
					"labels":     []string{},
				})
			}
		}
	}
	return out
}
