package system

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/notify"
)

func (s *Service) registerNotificationRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/notification/channels", s.handleGetNotificationChannels)
	mux.HandleFunc("POST /api/v1/notification/channels/connections", s.handleCreateChannelConnection)
	mux.HandleFunc("GET /api/v1/notification/channels/{id}/connection", s.handleGetChannelConnectionForm)
	mux.HandleFunc("PUT /api/v1/notification/channels/{id}/connection", s.handleUpdateChannelConnection)
	mux.HandleFunc("DELETE /api/v1/notification/channels/{id}/connection", s.handleDeleteChannelConnection)
	mux.HandleFunc("PUT /api/v1/notification/channels/{id}/credential", s.handleRotateChannelCredential)
	mux.HandleFunc("GET /api/v1/notification/channels/{id}/references", s.handleGetChannelReferences)
	mux.HandleFunc("PUT /api/v1/notification/channels/{id}/notification", s.handleUpdateNotificationRoute)
	mux.HandleFunc("PUT /api/v1/notification/channels/{id}/interaction", s.handleUpdateInteractionPolicy)
	mux.HandleFunc("PUT /api/v1/notification/channels/order/notification", s.handleReorderChannels)
	mux.HandleFunc("PUT /api/v1/notification/channels/order/interaction", s.handleReorderChannels)

	mux.HandleFunc("GET /api/v1/system/notification/template/{key}/context", s.handleGetTemplateContext)
	mux.HandleFunc("GET /api/v1/system/notification/template/{key}/context/options", s.handleGetTemplateOptions)
	mux.HandleFunc("POST /api/v1/system/notification/template/preview", s.handlePreviewTemplate)
	mux.HandleFunc("POST /api/v1/system/notification/template/test", s.handleTestTemplate)
}

func (s *Service) loadNotificationRecords(ctx context.Context) []notify.ChannelRecord {
	raw, ok, _ := s.store.GetSetting(ctx, "Notifications")
	if !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	var list []notify.ChannelRecord
	if json.Unmarshal([]byte(raw), &list) != nil {
		return nil
	}
	for i := range list {
		if strings.TrimSpace(list[i].ID) == "" {
			list[i].ID = fmt.Sprintf("ch-%d", i+1)
		}
		if list[i].Config == nil {
			list[i].Config = map[string]any{}
		}
	}
	return list
}

func (s *Service) saveNotificationRecords(ctx context.Context, list []notify.ChannelRecord) error {
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	return s.store.SetSetting(ctx, "Notifications", string(b))
}

func channelEditableFields(provider string) (editable []string, secrets map[string]bool) {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "telegram":
		return []string{"TELEGRAM_TOKEN", "TELEGRAM_CHAT_ID", "TELEGRAM_ADMINS", "TELEGRAM_USERS"}, map[string]bool{"TELEGRAM_TOKEN": true}
	case "wechat":
		return []string{"WECHAT_CORPID", "WECHAT_APP_ID", "WECHAT_APP_SECRET", "WECHAT_TOKEN", "WECHAT_ENCODING_AESKEY", "WECHAT_PROXY", "WECHAT_ADMINS"}, map[string]bool{
			"WECHAT_APP_SECRET":      true,
			"WECHAT_TOKEN":           true,
			"WECHAT_ENCODING_AESKEY": true,
		}
	default:
		return []string{"WEBHOOK_URL", "WEBHOOK_METHOD"}, map[string]bool{}
	}
}

func toChannelConnectionDTO(rec notify.ChannelRecord) map[string]any {
	return map[string]any{
		"id":                 rec.ID,
		"name":               rec.Name,
		"provider":           rec.Type,
		"mode":               "standard",
		"identity_namespace": rec.Type,
		"enabled":            rec.Enabled,
		"revision":           1,
		"credential_status":  "ready",
	}
}

func (s *Service) handleRotateChannelCredential(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var body struct {
		Secret string `json:"secret"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Secret) == "" {
		httpx.Fail(w, http.StatusBadRequest, "新凭据不能为空")
		return
	}
	records := s.loadNotificationRecords(r.Context())
	for i := range records {
		if records[i].ID != id {
			continue
		}
		if records[i].Config == nil {
			records[i].Config = map[string]any{}
		}
		switch strings.ToLower(strings.TrimSpace(records[i].Type)) {
		case "telegram":
			records[i].Config["TELEGRAM_TOKEN"] = strings.TrimSpace(body.Secret)
		case "wechat":
			records[i].Config["WECHAT_APP_SECRET"] = strings.TrimSpace(body.Secret)
		default:
			records[i].Config["WEBHOOK_URL"] = strings.TrimSpace(body.Secret)
		}
		if err := s.saveNotificationRecords(r.Context(), records); err != nil {
			httpx.Fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		httpx.OK(w, toChannelConnectionDTO(records[i]))
		return
	}
	httpx.Fail(w, http.StatusNotFound, "未找到该通知渠道")
}

func (s *Service) handleGetNotificationChannels(w http.ResponseWriter, r *http.Request) {
	records := s.loadNotificationRecords(r.Context())
	connections := make([]map[string]any, 0, len(records))
	notifications := make([]map[string]any, 0, len(records))
	interactions := make([]map[string]any, 0, len(records))
	orderIDs := make([]string, 0, len(records))
	caps := map[string]any{}
	targetKinds := map[string][]string{}

	for _, rec := range records {
		connections = append(connections, toChannelConnectionDTO(rec))
		switchs := rec.Switchs
		if switchs == nil {
			switchs = []string{}
		}
		notifications = append(notifications, map[string]any{
			"connection_id": rec.ID,
			"enabled":       rec.Enabled,
			"message_types": switchs,
			"revision":      1,
		})
		interactions = append(interactions, map[string]any{
			"connection_id": rec.ID,
			"enabled":       false,
			"admission":     "manual",
			"revision":      1,
		})
		orderIDs = append(orderIDs, rec.ID)
		caps[rec.ID] = map[string]any{
			"target_kinds": []string{},
		}
		targetKinds[rec.ID] = []string{}
	}

	httpx.OK(w, map[string]any{
		"providers": map[string]string{
			"telegram": "Telegram",
			"wechat":   "企业微信",
			"webhook":  "Webhook",
		},
		"capabilities":              caps,
		"connections":               connections,
		"notifications":             notifications,
		"notification_target_kinds": targetKinds,
		"interactions":              interactions,
		"orders": map[string]any{
			"notification": orderIDs,
			"interaction":  orderIDs,
		},
		"can_edit_provider_config": true,
		"can_delete_connections":   true,
	})
}

func (s *Service) handleCreateChannelConnection(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name           string         `json:"name"`
		Provider       string         `json:"provider"`
		ProviderConfig map[string]any `json:"provider_config"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的渠道创建请求")
		return
	}
	provider := strings.ToLower(strings.TrimSpace(body.Provider))
	if provider == "" {
		provider = "telegram"
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = provider
	}
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	rec := notify.ChannelRecord{
		ID:      "ch-" + hex.EncodeToString(buf),
		Name:    name,
		Type:    provider,
		Enabled: true,
		Config:  body.ProviderConfig,
		Switchs: []string{"资源下载", "整理入库", "订阅", "站点", "媒体服务器", "手动处理", "其它"},
	}
	if rec.Config == nil {
		rec.Config = map[string]any{}
	}
	list := append(s.loadNotificationRecords(r.Context()), rec)
	if err := s.saveNotificationRecords(r.Context(), list); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, toChannelConnectionDTO(rec))
}

func isChannelSecretKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	for _, needle := range []string{"token", "secret", "apikey", "api_key", "password", "aeskey", "aes_key", "webhook"} {
		if strings.Contains(k, needle) {
			return true
		}
	}
	return false
}

func (s *Service) handleGetChannelConnectionForm(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	for _, rec := range s.loadNotificationRecords(r.Context()) {
		if rec.ID != id {
			continue
		}
		editable, secrets := channelEditableFields(rec.Type)
		values := map[string]any{}
		configured := []string{}
		for k, v := range rec.Config {
			strVal := strings.TrimSpace(fmt.Sprint(v))
			if secrets[k] || isChannelSecretKey(k) {
				if strVal != "" && strVal != "<nil>" {
					configured = append(configured, k)
				}
				continue
			}
			values[k] = v
		}
		httpx.OK(w, map[string]any{
			"revision":          1,
			"values":            values,
			"editable_fields":   editable,
			"configured_fields": configured,
		})
		return
	}
	httpx.Fail(w, http.StatusNotFound, "消息渠道不存在")
}

func (s *Service) handleUpdateChannelConnection(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Name           string         `json:"name"`
		Enabled        *bool          `json:"enabled"`
		ProviderConfig map[string]any `json:"provider_config"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的渠道更新请求")
		return
	}
	list := s.loadNotificationRecords(r.Context())
	for i := range list {
		if list[i].ID != id {
			continue
		}
		if strings.TrimSpace(body.Name) != "" {
			list[i].Name = strings.TrimSpace(body.Name)
		}
		if body.Enabled != nil {
			list[i].Enabled = *body.Enabled
		}
		if body.ProviderConfig != nil {
			if list[i].Config == nil {
				list[i].Config = map[string]any{}
			}
			for k, v := range body.ProviderConfig {
				if v == nil || strings.TrimSpace(fmt.Sprint(v)) == "" {
					continue
				}
				list[i].Config[k] = v
			}
		}
		if err := s.saveNotificationRecords(r.Context(), list); err != nil {
			httpx.Fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		httpx.OK(w, toChannelConnectionDTO(list[i]))
		return
	}
	httpx.Fail(w, http.StatusNotFound, "消息渠道不存在")
}

func (s *Service) handleDeleteChannelConnection(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	list := s.loadNotificationRecords(r.Context())
	kept := make([]notify.ChannelRecord, 0, len(list))
	var removed *notify.ChannelRecord
	for _, rec := range list {
		if rec.ID == id {
			cp := rec
			removed = &cp
			continue
		}
		kept = append(kept, rec)
	}
	if removed == nil {
		httpx.Fail(w, http.StatusNotFound, "消息渠道不存在")
		return
	}
	if err := s.saveNotificationRecords(r.Context(), kept); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, toChannelConnectionDTO(*removed))
}

func (s *Service) handleGetChannelReferences(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	memberCount := 0
	taskCount := 0
	if s.store != nil && id != "" {
		var provider string
		for _, rec := range s.loadNotificationRecords(r.Context()) {
			if rec.ID == id {
				provider = strings.ToLower(strings.TrimSpace(rec.Type))
				if rec.Enabled {
					taskCount = len(rec.Switchs)
				}
				break
			}
		}
		if provider != "" {
			if users, err := s.store.ListUsers(r.Context()); err == nil {
				for _, u := range users {
					if !u.IsActive || strings.TrimSpace(u.SettingsJSON) == "" {
						continue
					}
					var settings map[string]any
					if json.Unmarshal([]byte(u.SettingsJSON), &settings) != nil {
						continue
					}
					switch provider {
					case "telegram":
						if v, _ := settings["telegram_userid"].(string); strings.TrimSpace(v) != "" {
							memberCount++
						}
					case "wechat":
						if v, _ := settings["wechat_userid"].(string); strings.TrimSpace(v) != "" {
							memberCount++
						}
					}
				}
			}
		}
	}
	httpx.OK(w, map[string]any{"member_count": memberCount, "task_count": taskCount})
}

func (s *Service) handleUpdateNotificationRoute(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Enabled      bool     `json:"enabled"`
		MessageTypes []string `json:"message_types"`
		Rules        []struct {
			MessageType  string   `json:"message_type"`
			MessageTypes []string `json:"message_types"`
			Enabled      *bool    `json:"enabled"`
		} `json:"rules"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的通知路由请求")
		return
	}
	list := s.loadNotificationRecords(r.Context())
	for i := range list {
		if list[i].ID != id {
			continue
		}
		list[i].Enabled = body.Enabled
		if body.MessageTypes != nil {
			list[i].Switchs = body.MessageTypes
		} else if body.Rules != nil {
			seen := map[string]bool{}
			derived := make([]string, 0, len(body.Rules))
			for _, rule := range body.Rules {
				if rule.Enabled != nil && !*rule.Enabled {
					continue
				}
				for _, mt := range append([]string{rule.MessageType}, rule.MessageTypes...) {
					mt = strings.TrimSpace(mt)
					if mt != "" && !seen[mt] {
						seen[mt] = true
						derived = append(derived, mt)
					}
				}
			}
			list[i].Switchs = derived
		}
		if err := s.saveNotificationRecords(r.Context(), list); err != nil {
			httpx.Fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		httpx.OK(w, map[string]any{
			"connection_id": id,
			"enabled":       list[i].Enabled,
			"message_types": list[i].Switchs,
			"revision":      1,
		})
		return
	}
	httpx.Fail(w, http.StatusNotFound, "消息渠道不存在")
}

func (s *Service) handleUpdateInteractionPolicy(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	httpx.OK(w, map[string]any{
		"connection_id": id,
		"enabled":       false,
		"admission":     "manual",
		"revision":      1,
	})
}

func (s *Service) handleReorderChannels(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Order []string `json:"order"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body)
	list := s.loadNotificationRecords(r.Context())
	byID := map[string]notify.ChannelRecord{}
	for _, rec := range list {
		byID[rec.ID] = rec
	}
	reordered := make([]notify.ChannelRecord, 0, len(list))
	seen := map[string]bool{}
	for _, id := range body.Order {
		if rec, ok := byID[id]; ok && !seen[id] {
			reordered = append(reordered, rec)
			seen[id] = true
		}
	}
	for _, rec := range list {
		if !seen[rec.ID] {
			reordered = append(reordered, rec)
		}
	}
	_ = s.saveNotificationRecords(r.Context(), reordered)
	out := make([]string, 0, len(reordered))
	for _, rec := range reordered {
		out = append(out, rec.ID)
	}
	httpx.OK(w, out)
}

func (s *Service) handleListBellNotifications(w http.ResponseWriter, r *http.Request) {
	rows, err := s.store.DB().QueryContext(r.Context(), `
		SELECT id, mtype, title, text, created_at FROM notifications_log ORDER BY id DESC LIMIT 60
	`)
	if err != nil {
		httpx.OK(w, []any{})
		return
	}
	defer rows.Close()
	out := make([]map[string]any, 0, 32)
	for rows.Next() {
		var id int64
		var mtype, title, text, createdAt string
		if rows.Scan(&id, &mtype, &title, &text, &createdAt) != nil {
			continue
		}
		out = append(out, map[string]any{
			"id":    id,
			"mtype": mtype,
			"title": title,
			"text":  text,
			"date":  createdAt,
			"read":  true,
		})
	}
	httpx.OK(w, out)
}

func (s *Service) handleClearBellNotifications(w http.ResponseWriter, r *http.Request) {
	_, _ = s.store.DB().ExecContext(r.Context(), `DELETE FROM notifications_log`)
	httpx.OK(w, map[string]any{"cleared": true})
}
