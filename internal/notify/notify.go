package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yyhoworks/YoMuse/internal/store"
)

// Event represents one YoMuse domain notification or external webhook event.
type Event struct {
	Type    string         `json:"type"`
	Title   string         `json:"title"`
	Text    string         `json:"text"`
	Payload map[string]any `json:"payload,omitempty"`
}

// ChannelRecord mirrors MoviePilot V3 Notifications JSON entries persisted in settings["Notifications"].
type ChannelRecord struct {
	ID      string         `json:"id"`
	Name    string         `json:"name"`
	Type    string         `json:"type"`
	Enabled bool           `json:"enabled"`
	Config  map[string]any `json:"config"`
	Switchs []string       `json:"switchs"`
}

type cachedWeChatToken struct {
	token   string
	expires time.Time
}

// Service delivers notifications via Telegram Bot API, Enterprise WeChat App/Webhook, and generic Webhooks.
type Service struct {
	store           *store.Store
	client          *http.Client
	telegramBaseURL string // overridable in tests; defaults to https://api.telegram.org
	nowFn           func() time.Time

	wxMu     sync.Mutex
	wxTokens map[string]cachedWeChatToken
	onSent   func(Event)
}

// SetOnSent registers a lightweight hook invoked whenever a notification event is recorded/dispatched.
func (s *Service) SetOnSent(fn func(Event)) {
	s.wxMu.Lock()
	s.onSent = fn
	s.wxMu.Unlock()
}

func New(st *store.Store) *Service {
	return &Service{
		store:           st,
		client:          &http.Client{Timeout: 15 * time.Second},
		telegramBaseURL: "https://api.telegram.org",
		wxTokens:        map[string]cachedWeChatToken{},
	}
}

func (s *Service) httpClientFor(ctx context.Context, useProxy bool) *http.Client {
	if !useProxy || s.store == nil {
		return s.client
	}
	proxyHost, _, _ := s.store.GetSetting(ctx, "PROXY_HOST")
	raw := strings.TrimSpace(proxyHost)
	if raw == "" {
		return s.client
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	pu, err := url.Parse(raw)
	if err != nil || pu.Host == "" {
		return s.client
	}
	return &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
			Proxy: http.ProxyURL(pu),
		},
	}
}

func cfgStr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if m == nil {
			continue
		}
		if v, ok := m[k]; ok && v != nil {
			s := strings.TrimSpace(fmt.Sprint(v))
			if s != "" && s != "<nil>" {
				return s
			}
		}
	}
	return ""
}

func (s *Service) recordHistory(ctx context.Context, ev Event) {
	if s.store == nil || (strings.TrimSpace(ev.Title) == "" && strings.TrimSpace(ev.Text) == "") {
		return
	}
	_, _ = s.store.DB().ExecContext(ctx,
		`INSERT INTO notifications_log(mtype, title, text) VALUES (?, ?, ?)`,
		strings.TrimSpace(ev.Type), strings.TrimSpace(ev.Title), strings.TrimSpace(ev.Text),
	)
	_, _ = s.store.DB().ExecContext(ctx,
		`DELETE FROM notifications_log WHERE id NOT IN (SELECT id FROM notifications_log ORDER BY id DESC LIMIT 200)`,
	)
}

func (s *Service) loadChannels(ctx context.Context) []ChannelRecord {
	if s.store == nil {
		return nil
	}
	raw, ok, _ := s.store.GetSetting(ctx, "Notifications")
	if !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	var list []ChannelRecord
	if json.Unmarshal([]byte(raw), &list) != nil {
		return nil
	}
	return list
}

func normalizeEventCategories(evType string) []string {
	t := strings.ToLower(strings.TrimSpace(evType))
	if t == "" {
		return nil
	}
	out := []string{t}
	switch {
	case strings.HasPrefix(t, "transfer.") || t == "organize" || t == "整理入库":
		out = append(out, "整理入库", "organize", "transfer.completed")
	case strings.HasPrefix(t, "download.") || t == "download" || t == "资源下载":
		out = append(out, "资源下载", "download")
	case strings.HasPrefix(t, "subscribe.") || t == "subscribe" || t == "订阅":
		out = append(out, "订阅", "subscribe")
	case strings.HasPrefix(t, "site.") || t == "site" || t == "站点":
		out = append(out, "站点", "site")
	case strings.HasPrefix(t, "mediaserver.") || t == "mediaserver" || t == "媒体服务器":
		out = append(out, "媒体服务器", "mediaserver")
	case strings.HasPrefix(t, "manual.") || t == "manual" || t == "手动处理":
		out = append(out, "手动处理", "manual")
	default:
		out = append(out, "其它", "other")
	}
	return out
}

func channelAllowsEvent(ch ChannelRecord, evType string) bool {
	if evType == "" || strings.EqualFold(evType, "test") || len(ch.Switchs) == 0 {
		return true
	}
	cats := normalizeEventCategories(evType)
	for _, sw := range ch.Switchs {
		s := strings.ToLower(strings.TrimSpace(sw))
		for _, c := range cats {
			if s == c {
				return true
			}
		}
	}
	return false
}

func sanitizeHTTPError(prefix string, err error) error {
	if err == nil {
		return nil
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		host := ""
		if parsed, perr := url.Parse(ue.URL); perr == nil && parsed.Host != "" {
			host = parsed.Host
		}
		if host != "" {
			return fmt.Errorf("%s (%s): %v", prefix, host, ue.Err)
		}
		return fmt.Errorf("%s: %v", prefix, ue.Err)
	}
	return fmt.Errorf("%s: %v", prefix, err)
}

type notificationSwitchItem struct {
	Type        string `json:"type"`
	Action      string `json:"action"`
	MissingUser string `json:"missing_user"`
	Enabled     *bool  `json:"enabled,omitempty"`
}

func (s *Service) now() time.Time {
	if s != nil && s.nowFn != nil {
		return s.nowFn()
	}
	return time.Now()
}

func (s *Service) isAllowedBySwitchs(ctx context.Context, ev Event) bool {
	if s.store == nil || ev.Type == "" || strings.EqualFold(ev.Type, "test") {
		return true
	}
	raw, ok, _ := s.store.GetSetting(ctx, "NotificationSwitchs")
	raw = strings.TrimSpace(raw)
	if !ok || raw == "" || raw == "[]" || raw == "null" {
		return true
	}
	var items []notificationSwitchItem
	if json.Unmarshal([]byte(raw), &items) != nil || len(items) == 0 {
		return true
	}
	cats := normalizeEventCategories(ev.Type)
	hasActor := false
	if ev.Payload != nil {
		for _, k := range []string{"user", "username", "actor"} {
			if v, ok := ev.Payload[k]; ok && strings.TrimSpace(fmt.Sprint(v)) != "" && fmt.Sprint(v) != "<nil>" {
				hasActor = true
				break
			}
		}
	}
	for _, item := range items {
		it := strings.ToLower(strings.TrimSpace(item.Type))
		matched := false
		for _, c := range cats {
			if it == c {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		if item.Enabled != nil && !*item.Enabled {
			return false
		}
		action := strings.ToLower(strings.TrimSpace(item.Action))
		switch action {
		case "", "none", "off", "false", "disabled":
			return false
		case "user":
			if !hasActor && strings.EqualFold(strings.TrimSpace(item.MissingUser), "skip") {
				return false
			}
		}
		return true
	}
	return true
}

func parseHHMMMinutes(raw string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) != 2 {
		return 0, false
	}
	h, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	m, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

func (s *Service) isWithinSendTime(ctx context.Context, ev Event) bool {
	if s.store == nil || strings.EqualFold(ev.Type, "test") {
		return true
	}
	raw, ok, _ := s.store.GetSetting(ctx, "NotificationSendTime")
	raw = strings.TrimSpace(raw)
	if !ok || raw == "" || raw == "{}" || raw == "null" {
		return true
	}
	var window struct {
		Start string `json:"start"`
		End   string `json:"end"`
	}
	if json.Unmarshal([]byte(raw), &window) != nil {
		return true
	}
	startMin, ok1 := parseHHMMMinutes(window.Start)
	endMin, ok2 := parseHHMMMinutes(window.End)
	if !ok1 || !ok2 {
		return true
	}
	if startMin == 0 && endMin == 23*60+59 {
		return true
	}
	now := s.now()
	curMin := now.Hour()*60 + now.Minute()
	if startMin <= endMin {
		return curMin >= startMin && curMin <= endMin
	}
	// Overnight window (e.g., 22:00 - 08:00).
	return curMin >= startMin || curMin <= endMin
}

// Send dispatches an event to all enabled channels best-effort and returns the first error encountered.
func (s *Service) Send(ctx context.Context, ev Event) error {
	s.recordHistory(ctx, ev)
	s.wxMu.Lock()
	cb := s.onSent
	s.wxMu.Unlock()
	if cb != nil {
		cb(ev)
	}
	if !s.isAllowedBySwitchs(ctx, ev) || !s.isWithinSendTime(ctx, ev) {
		return nil
	}
	var firstErr error
	recordErr := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}

	channels := s.loadChannels(ctx)
	sentTG := false
	sentWX := false
	sentWH := false

	for _, ch := range channels {
		if !ch.Enabled || !channelAllowsEvent(ch, ev.Type) {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(ch.Type)) {
		case "telegram":
			tok := cfgStr(ch.Config, "TELEGRAM_TOKEN", "token")
			chatID := cfgStr(ch.Config, "TELEGRAM_CHAT_ID", "chat_id")
			if tok != "" && chatID != "" {
				sentTG = true
				recordErr(s.sendTelegramDirect(ctx, tok, chatID, ev))
			}
		case "wechat":
			corpID := cfgStr(ch.Config, "WECHAT_CORPID", "corpid")
			appID := cfgStr(ch.Config, "WECHAT_APP_ID", "agentid")
			secret := cfgStr(ch.Config, "WECHAT_APP_SECRET", "corpsecret")
			proxyBase := cfgStr(ch.Config, "WECHAT_PROXY", "proxy")
			toUser := cfgStr(ch.Config, "WECHAT_ADMINS", "touser")
			if corpID != "" && appID != "" && secret != "" {
				sentWX = true
				recordErr(s.sendWeChatApp(ctx, corpID, appID, secret, proxyBase, toUser, ev))
			} else if wh := cfgStr(ch.Config, "WECHAT_WEBHOOK_URL", "webhook"); wh != "" {
				sentWX = true
				recordErr(s.sendWeChatWebhook(ctx, wh, ev))
			}
		case "webhook":
			if wh := cfgStr(ch.Config, "WEBHOOK_URL", "url"); wh != "" {
				sentWH = true
				recordErr(s.sendWebhookURL(ctx, wh, ev))
			}
		}
	}

	// Backward-compatible flat setting fallback if not already configured via Notifications JSON.
	if !sentTG {
		token, ok1, _ := s.store.GetSetting(ctx, "TELEGRAM_TOKEN")
		chatID, ok2, _ := s.store.GetSetting(ctx, "TELEGRAM_CHAT_ID")
		if ok1 && ok2 && strings.TrimSpace(token) != "" && strings.TrimSpace(chatID) != "" {
			recordErr(s.sendTelegramDirect(ctx, strings.TrimSpace(token), strings.TrimSpace(chatID), ev))
		}
	}
	if !sentWX {
		if webhook, ok, _ := s.store.GetSetting(ctx, "WECHAT_WEBHOOK_URL"); ok && strings.TrimSpace(webhook) != "" {
			recordErr(s.sendWeChatWebhook(ctx, strings.TrimSpace(webhook), ev))
		}
	}
	if !sentWH {
		if rawURL, ok, _ := s.store.GetSetting(ctx, "WEBHOOK_URL"); ok && strings.TrimSpace(rawURL) != "" {
			recordErr(s.sendWebhookURL(ctx, strings.TrimSpace(rawURL), ev))
		}
	}
	return firstErr
}

func (s *Service) sendTelegramDirect(ctx context.Context, token, chatID string, ev Event) error {
	text := strings.TrimSpace(ev.Title)
	if bodyText := strings.TrimSpace(ev.Text); bodyText != "" {
		if text != "" {
			text += "\n" + bodyText
		} else {
			text = bodyText
		}
	}
	payload, _ := json.Marshal(map[string]any{
		"chat_id": chatID,
		"text":    text,
	})
	base := strings.TrimRight(s.telegramBaseURL, "/")
	endpoint := fmt.Sprintf("%s/bot%s/sendMessage", base, token)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := s.httpClientFor(ctx, strings.HasPrefix(base, "https://api.telegram.org"))
	resp, err := client.Do(req)
	if err != nil {
		return sanitizeHTTPError("telegram send failed", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return fmt.Errorf("telegram HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	return nil
}

func (s *Service) getWeChatAccessToken(ctx context.Context, base, corpID, appID, secret string) (string, error) {
	cacheKey := base + "|" + corpID + "|" + appID
	s.wxMu.Lock()
	if c, ok := s.wxTokens[cacheKey]; ok && time.Now().Before(c.expires) {
		s.wxMu.Unlock()
		return c.token, nil
	}
	s.wxMu.Unlock()

	u := fmt.Sprintf("%s/cgi-bin/gettoken?corpid=%s&corpsecret=%s", base, url.QueryEscape(corpID), url.QueryEscape(secret))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return "", sanitizeHTTPError("wechat gettoken failed", err)
	}
	defer resp.Body.Close()
	var res struct {
		ErrCode     int    `json:"errcode"`
		ErrMsg      string `json:"errmsg"`
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&res); err != nil {
		return "", err
	}
	if res.ErrCode != 0 || res.AccessToken == "" {
		return "", fmt.Errorf("wechat gettoken errcode=%d %s", res.ErrCode, res.ErrMsg)
	}
	ttl := time.Duration(res.ExpiresIn-120) * time.Second
	if ttl < 60*time.Second {
		ttl = 60 * time.Second
	}
	s.wxMu.Lock()
	s.wxTokens[cacheKey] = cachedWeChatToken{token: res.AccessToken, expires: time.Now().Add(ttl)}
	s.wxMu.Unlock()
	return res.AccessToken, nil
}

func (s *Service) sendWeChatApp(ctx context.Context, corpID, appID, secret, proxyBase, toUser string, ev Event) error {
	base := strings.TrimRight(strings.TrimSpace(proxyBase), "/")
	if base == "" {
		base = "https://qyapi.weixin.qq.com"
	}
	accessToken, err := s.getWeChatAccessToken(ctx, base, corpID, appID, secret)
	if err != nil {
		return err
	}
	agentID, _ := strconv.Atoi(strings.TrimSpace(appID))
	if strings.TrimSpace(toUser) == "" {
		toUser = "@all"
	}
	content := strings.TrimSpace(ev.Title)
	if bodyText := strings.TrimSpace(ev.Text); bodyText != "" {
		if content != "" {
			content += "\n" + bodyText
		} else {
			content = bodyText
		}
	}
	payload, _ := json.Marshal(map[string]any{
		"touser":  toUser,
		"msgtype": "text",
		"agentid": agentID,
		"text":    map[string]string{"content": content},
	})
	endpoint := fmt.Sprintf("%s/cgi-bin/message/send?access_token=%s", base, url.QueryEscape(accessToken))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return sanitizeHTTPError("wechat send failed", err)
	}
	defer resp.Body.Close()
	var res struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&res)
	if resp.StatusCode >= 300 || res.ErrCode != 0 {
		return fmt.Errorf("wechat send HTTP %d errcode=%d %s", resp.StatusCode, res.ErrCode, res.ErrMsg)
	}
	return nil
}

func (s *Service) sendWeChatWebhook(ctx context.Context, webhook string, ev Event) error {
	body, _ := json.Marshal(map[string]any{
		"msgtype": "markdown",
		"markdown": map[string]string{
			"content": fmt.Sprintf("### %s\n%s", ev.Title, ev.Text),
		},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhook, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return sanitizeHTTPError("wechat webhook failed", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("wechat webhook HTTP %d", resp.StatusCode)
	}
	return nil
}

func (s *Service) sendWebhookURL(ctx context.Context, rawURL string, ev Event) error {
	body, _ := json.Marshal(ev)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return sanitizeHTTPError("webhook failed", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("webhook HTTP %d", resp.StatusCode)
	}
	return nil
}
