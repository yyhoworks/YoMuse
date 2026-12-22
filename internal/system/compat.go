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
		httpx.OK(w, map[string]any{
			"current_version": s.version,
			"updates":         []any{},
		})
	})
	mux.HandleFunc("GET /api/v1/system/settings", s.handleQuerySystemSettings)
	s.registerNotificationRoutes(mux)
	s.registerDiagnosticsRoutes(mux)
	mux.HandleFunc("GET /api/v1/notification/channels/notification-accounts", func(w http.ResponseWriter, r *http.Request) {
		users, err := s.store.ListUsers(r.Context())
		if err != nil || len(users) == 0 {
			httpx.OK(w, []map[string]string{{"name": "admin", "identity": "admin"}})
			return
		}
		out := make([]map[string]string, 0, len(users))
		for _, u := range users {
			if !u.IsActive {
				continue
			}
			out = append(out, map[string]string{"name": u.Name, "identity": u.Name})
		}
		httpx.OK(w, out)
	})
	mux.HandleFunc("GET /api/v1/system/setting/public/{key}", s.handleGetPublicSetting)
	mux.HandleFunc("GET /api/v1/github/auth/status", s.handleGithubAuthStatus)
	mux.HandleFunc("GET /api/v1/login/github-auth/status", s.handleGithubAuthStatus)
	mux.HandleFunc("POST /api/v1/github/auth/manual", s.handleGithubAuthManual)
	mux.HandleFunc("DELETE /api/v1/github/auth/token", s.handleGithubAuthDelete)
	mux.HandleFunc("GET /api/v1/message/notification", s.handleListBellNotifications)
	mux.HandleFunc("DELETE /api/v1/message/notification", s.handleClearBellNotifications)
	mux.HandleFunc("GET /api/v1/download/clients", s.handleDownloadClients)
	mux.HandleFunc("GET /api/v1/mediaserver/clients", s.handleMediaServerClients)
	mux.HandleFunc("GET /api/v1/mediaserver/account-bindings", func(w http.ResponseWriter, r *http.Request) {
		if raw, ok, _ := s.store.GetSetting(r.Context(), "MediaServerAccountBindings"); ok && strings.TrimSpace(raw) != "" {
			var list any
			if json.Unmarshal([]byte(raw), &list) == nil && list != nil {
				httpx.OK(w, list)
				return
			}
		}
		httpx.OK(w, []any{})
	})
	mux.HandleFunc("POST /api/v1/mediaserver/account-bindings", func(w http.ResponseWriter, r *http.Request) {
		var body any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			httpx.Fail(w, http.StatusBadRequest, "无效的媒体服务器账号绑定数据")
			return
		}
		b, err := json.Marshal(body)
		if err != nil {
			httpx.Fail(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.store.SetSetting(r.Context(), "MediaServerAccountBindings", string(b)); err != nil {
			httpx.Fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		httpx.OK(w, body)
	})
	mux.HandleFunc("GET /api/v1/system/usage/statistic", s.handleUsageStatistic)
	mux.HandleFunc("GET /api/v1/system/database/backups", s.handleDatabaseBackups)
	mux.HandleFunc("POST /api/v1/llm/manage", s.handleLLMManage)
	mux.HandleFunc("POST /api/v1/notification/manage", s.handleUnsupportedManageAction(""))
	mux.HandleFunc("POST /api/v1/storage/manage", s.handleStorageManage)
	mux.HandleFunc("GET /api/v1/system/identifiers", func(w http.ResponseWriter, r *http.Request) {
		raw, _, _ := s.store.GetSetting(r.Context(), "CustomIdentifiers")
		httpx.OK(w, parseStringList(raw))
	})
	mux.HandleFunc("GET /api/v1/transfer/tasks/manual-reviews", s.handleManualReviews)
	mux.HandleFunc("GET /api/v1/history/download", s.handleDownloadHistory)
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
	mux.HandleFunc("GET /api/v1/media/classification/history", s.handleGetClassificationHistory)
	mux.HandleFunc("GET /api/v1/media/category", s.handleGetMediaCategory)
	mux.HandleFunc("GET /api/v1/mediaserver/library", s.handleMediaServerLibrary)
	mux.HandleFunc("GET /api/v1/mediaserver/latest", s.handleMediaServerLatest)
	mux.HandleFunc("GET /api/v1/mediaserver/playing", s.handleMediaServerPlaying)
	mux.HandleFunc("GET /api/v1/mediaserver/episodes", s.handleMediaServerEpisodes)
	mux.HandleFunc("GET /api/v1/mediaserver/exists", s.handleMediaServerExists)
	mux.HandleFunc("POST /api/v1/mediaserver/exists_remote", s.handleMediaServerExistsRemote)
	mux.HandleFunc("POST /api/v1/mediaserver/notexists", s.handleMediaServerNotExists)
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
	var fallback []map[string]any
	if host, ok, _ := s.store.GetSetting(r.Context(), "QB_HOST"); ok && strings.TrimSpace(host) != "" {
		fallback = append(fallback, map[string]any{"name": "qBittorrent", "type": "qbittorrent"})
	}
	if host, ok, _ := s.store.GetSetting(r.Context(), "TR_HOST"); ok && strings.TrimSpace(host) != "" {
		fallback = append(fallback, map[string]any{"name": "Transmission", "type": "transmission"})
	}
	if len(fallback) > 0 {
		httpx.OK(w, fallback)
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
	// Support both ClassificationPolicyPublishRequest ({ expected_revision, policy: {...} })
	// and direct policy objects for backward compatibility.
	policy := body
	if nested, ok := body["policy"].(map[string]any); ok && nested != nil {
		policy = nested
	}
	if _, ok := policy["categories"]; !ok || policy["categories"] == nil {
		policy["categories"] = []any{}
	}
	if _, ok := policy["rules"]; !ok || policy["rules"] == nil {
		policy["rules"] = []any{}
	}

	// Persist into the canonical MediaClassificationPolicy envelope with full policy snapshots per revision.
	envelope := map[string]any{"active": policy}
	rev := 1
	var history []map[string]any
	if raw, ok, _ := s.store.GetSetting(r.Context(), "MediaClassificationPolicy"); ok && strings.TrimSpace(raw) != "" {
		var existing map[string]any
		if json.Unmarshal([]byte(raw), &existing) == nil {
			if prevRev, ok := existing["revision"].(float64); ok && int(prevRev) >= 1 {
				rev = int(prevRev) + 1
			}
			if rawHist, ok := existing["history"].([]any); ok {
				for _, item := range rawHist {
					if hm, ok := item.(map[string]any); ok {
						history = append(history, hm)
					}
				}
			}
			envelope = existing
		}
	}
	policy["revision"] = rev
	policy["updated_at"] = time.Now().Format(time.RFC3339)

	// Deep clone full policy snapshot for ClassificationPolicyControlPanel history & rollback rendering.
	var snap map[string]any
	if rawSnap, err := json.Marshal(policy); err == nil {
		_ = json.Unmarshal(rawSnap, &snap)
	}
	if snap != nil {
		history = append([]map[string]any{snap}, history...)
		if len(history) > 20 {
			history = history[:20]
		}
	}
	envelope["active"] = policy
	envelope["revision"] = rev
	envelope["history"] = history
	b, _ := json.Marshal(envelope)
	if err := s.store.SetSetting(r.Context(), "MediaClassificationPolicy", string(b)); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, policy)
}

func (s *Service) handleGetClassificationHistory(w http.ResponseWriter, r *http.Request) {
	rev := 1
	items := []map[string]any{}
	if raw, ok, _ := s.store.GetSetting(r.Context(), "MediaClassificationPolicy"); ok && strings.TrimSpace(raw) != "" {
		var existing struct {
			Revision int              `json:"revision"`
			History  []map[string]any `json:"history"`
		}
		if json.Unmarshal([]byte(raw), &existing) == nil {
			if existing.Revision > 0 {
				rev = existing.Revision
			}
			if existing.History != nil {
				items = existing.History
			}
		}
	}
	httpx.OK(w, map[string]any{"revision": rev, "items": items})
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

func maskSecretToken(tok string) string {
	tok = strings.TrimSpace(tok)
	if len(tok) <= 8 {
		return "****"
	}
	return tok[:4] + "****" + tok[len(tok)-4:]
}

func (s *Service) buildGithubAuthStatus(r *http.Request) map[string]any {
	tok, ok, _ := s.store.GetSetting(r.Context(), "GITHUB_TOKEN")
	tok = strings.TrimSpace(tok)
	if !ok || tok == "" {
		return map[string]any{
			"configured":            false,
			"valid":                 nil,
			"source":                nil,
			"login":                 nil,
			"masked_token":          nil,
			"expires_at":            nil,
			"needs_reauthorization": false,
		}
	}
	return map[string]any{
		"configured":            true,
		"valid":                 nil,
		"source":                "manual",
		"login":                 nil,
		"masked_token":          maskSecretToken(tok),
		"expires_at":            nil,
		"needs_reauthorization": false,
	}
}

func (s *Service) handleGithubAuthStatus(w http.ResponseWriter, r *http.Request) {
	httpx.OK(w, s.buildGithubAuthStatus(r))
}

func (s *Service) handleGithubAuthManual(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的 GitHub Token 请求")
		return
	}
	tok := strings.TrimSpace(body.Token)
	if tok == "" {
		httpx.Fail(w, http.StatusBadRequest, "GitHub Token 不能为空")
		return
	}
	if err := s.store.SetSetting(r.Context(), "GITHUB_TOKEN", tok); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, s.buildGithubAuthStatus(r))
}

func (s *Service) handleGithubAuthDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.store.SetSetting(r.Context(), "GITHUB_TOKEN", ""); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"cleared": true})
}

func isSensitiveSettingKey(key string) bool {
	u := strings.ToUpper(strings.TrimSpace(key))
	for _, kw := range []string{"PASSWORD", "SECRET", "TOKEN", "API_KEY", "APIKEY", "COOKIE", "CREDENTIAL"} {
		if strings.Contains(u, kw) {
			return true
		}
	}
	return false
}

func redactNestedSecrets(v any) (any, bool) {
	switch cur := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(cur))
		redacted := false
		for k, val := range cur {
			if isSensitiveSettingKey(k) {
				out[k] = "******"
				redacted = true
				continue
			}
			cleanVal, childRedacted := redactNestedSecrets(val)
			out[k] = cleanVal
			if childRedacted {
				redacted = true
			}
		}
		return out, redacted
	case []any:
		out := make([]any, len(cur))
		redacted := false
		for i, elem := range cur {
			cleanElem, childRedacted := redactNestedSecrets(elem)
			out[i] = cleanElem
			if childRedacted {
				redacted = true
			}
		}
		return out, redacted
	default:
		return v, false
	}
}

func (s *Service) handleUnsupportedManageAction(listField string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Action string `json:"action"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		act := strings.ToLower(strings.TrimSpace(body.Action))
		if act == "" || act == "list" || act == "status" || act == "get" {
			if listField != "" {
				httpx.OK(w, map[string]any{listField: []any{}, "items": []any{}})
				return
			}
			httpx.OK(w, map[string]any{})
			return
		}
		httpx.Fail(w, http.StatusNotImplemented, "当前操作在 YOMUSE 轻量模式暂不支持")
	}
}

func (s *Service) handleQuerySystemSettings(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.URL.Query().Get("setting_key"))
	items := make([]map[string]any, 0, 1)
	if key != "" && !isRestrictedScriptSettingKey(key) {
		raw, ok, err := s.store.GetSetting(r.Context(), key)
		if err == nil && ok {
			sensitive := isSensitiveSettingKey(key)
			item := map[string]any{
				"setting_key": key,
				"group":       "system",
				"label":       key,
				"has_value":   strings.TrimSpace(raw) != "",
				"redacted":    sensitive,
				"source":      "store",
				"value_type":  "string",
				"definition": map[string]any{
					"declared_type":     "string",
					"nullable":          true,
					"persistence":       "db",
					"sensitive":         sensitive,
					"update_operations": []string{"set"},
					"value_shape":       "scalar",
				},
			}
			if !sensitive {
				var decoded any
				if json.Unmarshal([]byte(raw), &decoded) == nil {
					cleanVal, nestedRedacted := redactNestedSecrets(decoded)
					item["value"] = cleanVal
					if nestedRedacted {
						item["redacted"] = true
					}
				} else {
					item["value"] = decodeEnvValue(key, raw)
				}
			}
			items = append(items, item)
		}
	}
	httpx.OK(w, map[string]any{
		"include_values": true,
		"matched_count":  len(items),
		"settings":       items,
		"show_secrets":   false,
	})
}
