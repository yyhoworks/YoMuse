package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/yyhoworks/YoMovie/internal/store"
)

// Event represents one YoMovie domain notification or external webhook event (e.g. MediaCoverGenerator).
type Event struct {
	Type    string         `json:"type"`
	Title   string         `json:"title"`
	Text    string         `json:"text"`
	Payload map[string]any `json:"payload,omitempty"`
}

// Service delivers notifications via Telegram Bot API, Enterprise WeChat, and generic Webhooks.
type Service struct {
	store  *store.Store
	client *http.Client
}

func New(st *store.Store) *Service {
	return &Service{
		store:  st,
		client: &http.Client{Timeout: 12 * time.Second},
	}
}

// Send dispatches an event to all enabled channels best-effort and returns the first error encountered.
func (s *Service) Send(ctx context.Context, ev Event) error {
	var firstErr error
	if err := s.sendTelegram(ctx, ev); err != nil && firstErr == nil {
		firstErr = err
	}
	if err := s.sendWeChat(ctx, ev); err != nil && firstErr == nil {
		firstErr = err
	}
	if err := s.sendWebhook(ctx, ev); err != nil && firstErr == nil {
		firstErr = err
	}
	return firstErr
}

func (s *Service) sendTelegram(ctx context.Context, ev Event) error {
	token, ok1, _ := s.store.GetSetting(ctx, "TELEGRAM_TOKEN")
	chatID, ok2, _ := s.store.GetSetting(ctx, "TELEGRAM_CHAT_ID")
	if !ok1 || !ok2 || strings.TrimSpace(token) == "" || strings.TrimSpace(chatID) == "" {
		return nil
	}
	body, _ := json.Marshal(map[string]any{
		"chat_id": strings.TrimSpace(chatID),
		"text":    fmt.Sprintf("%s\n%s", ev.Title, ev.Text),
	})
	u := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", strings.TrimSpace(token))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("telegram HTTP %d", resp.StatusCode)
	}
	return nil
}

func (s *Service) sendWeChat(ctx context.Context, ev Event) error {
	webhook, ok, _ := s.store.GetSetting(ctx, "WECHAT_WEBHOOK_URL")
	if !ok || strings.TrimSpace(webhook) == "" {
		return nil
	}
	body, _ := json.Marshal(map[string]any{
		"msgtype": "markdown",
		"markdown": map[string]string{
			"content": fmt.Sprintf("### %s\n%s", ev.Title, ev.Text),
		},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSpace(webhook), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("wechat HTTP %d", resp.StatusCode)
	}
	return nil
}

func (s *Service) sendWebhook(ctx context.Context, ev Event) error {
	rawURL, ok, _ := s.store.GetSetting(ctx, "WEBHOOK_URL")
	if !ok || strings.TrimSpace(rawURL) == "" {
		return nil
	}
	body, _ := json.Marshal(ev)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSpace(rawURL), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("webhook HTTP %d", resp.StatusCode)
	}
	return nil
}
