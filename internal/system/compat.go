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
	mux.HandleFunc("DELETE /api/v1/mediaserver/account-bindings/{server}", s.handleDeleteMediaServerAccountBinding)
	mux.HandleFunc("GET /api/v1/system/usage/statistic", s.handleUsageStatistic)
	s.registerBackupRoutes(mux)
	mux.HandleFunc("POST /api/v1/llm/manage", s.handleLLMManage)
	mux.HandleFunc("POST /api/v1/storage/manage", s.handleStorageManage)
	mux.HandleFunc("GET /api/v1/transfer/tasks/manual-reviews", s.handleManualReviews)
	mux.HandleFunc("GET /api/v1/history/download", s.handleDownloadHistory)
	mux.HandleFunc("DELETE /api/v1/history/download", s.handleDeleteDownloadHistory)
	s.registerRuleRoutes(mux)
	mux.HandleFunc("GET /api/v1/system/message", s.handleMessageStream)
	mux.HandleFunc("GET /api/v1/system/img/{cache}", s.handleImageProxy)
	mux.HandleFunc("GET /api/v1/system/cache/image", s.handleImageProxy)
	mux.HandleFunc("GET /api/v1/media/classification/policy", s.handleGetClassificationPolicy)
	mux.HandleFunc("PUT /api/v1/media/classification/policy", s.handlePutClassificationPolicy)
	mux.HandleFunc("GET /api/v1/media/classification/fields", s.handleGetClassificationFields)
	mux.HandleFunc("GET /api/v1/media/classification/history", s.handleGetClassificationHistory)
	s.registerClassificationExtraRoutes(mux)
	mux.HandleFunc("GET /api/v1/media/category", s.handleGetMediaCategory)
	mux.HandleFunc("GET /api/v1/mediaserver/library", s.handleMediaServerLibrary)
	mux.HandleFunc("GET /api/v1/mediaserver/latest", s.handleMediaServerLatest)
	mux.HandleFunc("GET /api/v1/mediaserver/playing", s.handleMediaServerPlaying)
	mux.HandleFunc("GET /api/v1/mediaserver/episodes", s.handleMediaServerEpisodes)
	mux.HandleFunc("GET /api/v1/mediaserver/play/{id}", s.handleMediaServerPlay)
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
	"RECOGNIZE_SOURCE":            true,
	"SEARCH_SOURCE":               true,
	"APP_NAME":                    true,
	"DefaultMovieSubscribeConfig": true,
	"DefaultTvSubscribeConfig":    true,
	"EpisodeFormatRuleTable":      true,
	"UserCustomCSS":               true,
}

func (s *Service) handleGetPublicSetting(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if key == "IndexerSites" {
		if raw, ok, _ := s.store.GetSetting(r.Context(), "IndexerSites"); ok && strings.TrimSpace(raw) != "" {
			var parsed any
			if json.Unmarshal([]byte(raw), &parsed) == nil && parsed != nil {
				httpx.OK(w, map[string]any{"value": parsed})
				return
			}
		}
		httpx.OK(w, map[string]any{"value": []any{}})
		return
	}
	if key == "Storages" {
		out := []map[string]any{}
		if raw, ok, _ := s.store.GetSetting(r.Context(), "Storages"); ok && strings.TrimSpace(raw) != "" {
			var list []map[string]any
			if json.Unmarshal([]byte(raw), &list) == nil {
				for _, item := range list {
					// Never expose storage credentials via public setting endpoint.
					out = append(out, map[string]any{
						"id":      item["id"],
						"name":    item["name"],
						"type":    item["type"],
						"enabled": item["enabled"],
					})
				}
			}
		}
		httpx.OK(w, map[string]any{"value": out})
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
	var expectedRev int
	hasExpected := false
	if rawExp, ok := body["expected_revision"]; ok && rawExp != nil {
		if f, ok := rawExp.(float64); ok && int(f) > 0 {
			expectedRev = int(f)
			hasExpected = true
		}
	}
	if nested, ok := body["policy"].(map[string]any); ok && nested != nil {
		policy = nested
	}
	if _, ok := policy["categories"]; !ok || policy["categories"] == nil {
		policy["categories"] = []any{}
	}
	if _, ok := policy["rules"]; !ok || policy["rules"] == nil {
		policy["rules"] = []any{}
	}
	if valid, issues := validatePolicyStruct(policy); !valid {
		msg := "分类策略校验未通过"
		if len(issues) > 0 {
			if m, ok := issues[0]["message"].(string); ok && strings.TrimSpace(m) != "" {
				msg = m
			}
		}
		httpx.RawJSON(w, http.StatusBadRequest, map[string]any{
			"success": false,
			"message": msg,
			"data": map[string]any{
				"code":   "invalid_classification_policy",
				"issues": issues,
			},
		})
		return
	}

	s.rulesMu.Lock()
	defer s.rulesMu.Unlock()

	curActive, curRev, history := s.loadClassificationEnvelope(r.Context())
	if hasExpected && expectedRev != curRev {
		httpx.RawJSON(w, http.StatusConflict, map[string]any{
			"success": false,
			"message": "分类策略版本已变化，请刷新后重试",
			"data": map[string]any{
				"code":              "classification_revision_conflict",
				"expected_revision": expectedRev,
				"current_revision":  curRev,
			},
		})
		return
	}

	// Preserve the baseline revision (e.g. rev #1) in history on first publish so rollback/1 always succeeds.
	if len(history) == 0 && curActive != nil {
		var baseSnap map[string]any
		if rawBase, err := json.Marshal(curActive); err == nil && json.Unmarshal(rawBase, &baseSnap) == nil && baseSnap != nil {
			baseSnap["revision"] = curRev
			history = append(history, baseSnap)
		}
	}

	nextRev := curRev + 1
	policy["revision"] = nextRev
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
	envelope := map[string]any{
		"active":   policy,
		"revision": nextRev,
		"history":  history,
	}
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
	httpx.OK(w, map[string]any{"revision": rev, "active_revision": rev, "items": items})
}

func (s *Service) handleDeleteMediaServerAccountBinding(w http.ResponseWriter, r *http.Request) {
	server := strings.TrimSpace(decodePathParam(r, "server"))
	if server == "" {
		httpx.Fail(w, http.StatusBadRequest, "缺少媒体服务器标识")
		return
	}
	raw, ok, _ := s.store.GetSetting(r.Context(), "MediaServerAccountBindings")
	if !ok || strings.TrimSpace(raw) == "" {
		httpx.OK(w, map[string]any{"deleted": true})
		return
	}
	var list []map[string]any
	if json.Unmarshal([]byte(raw), &list) != nil {
		httpx.OK(w, map[string]any{"deleted": true})
		return
	}
	filtered := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if strings.EqualFold(strings.TrimSpace(fmt.Sprint(item["server"])), server) ||
			strings.EqualFold(strings.TrimSpace(fmt.Sprint(item["name"])), server) {
			continue
		}
		filtered = append(filtered, item)
	}
	b, _ := json.Marshal(filtered)
	if err := s.store.SetSetting(r.Context(), "MediaServerAccountBindings", string(b)); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"deleted": true})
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
