package notify

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestSendFromNotificationsJSONTelegramAndWeChatApp(t *testing.T) {
	var gotTG bool
	var gotWX bool

	tgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/botdemo_token/sendMessage" {
			gotTG = true
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer tgSrv.Close()

	wxSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			_, _ = w.Write([]byte(`{"errcode":0,"access_token":"wx_tok_123","expires_in":7200}`))
		case "/cgi-bin/message/send":
			if r.URL.Query().Get("access_token") == "wx_tok_123" {
				gotWX = true
				_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
				return
			}
			http.Error(w, "bad token", http.StatusUnauthorized)
		default:
			http.NotFound(w, r)
		}
	}))
	defer wxSrv.Close()

	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "notify.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	channels := []ChannelRecord{
		{
			ID:      "ch-tg",
			Name:    "DemoTG",
			Type:    "telegram",
			Enabled: true,
			Config:  map[string]any{"TELEGRAM_TOKEN": "demo_token", "TELEGRAM_CHAT_ID": "99999"},
			Switchs: []string{"资源下载", "整理入库"},
		},
		{
			ID:      "ch-wx",
			Name:    "DemoWX",
			Type:    "wechat",
			Enabled: true,
			Config: map[string]any{
				"WECHAT_CORPID":     "ww_demo",
				"WECHAT_APP_ID":     "1000002",
				"WECHAT_APP_SECRET": "sec_demo",
				"WECHAT_PROXY":      wxSrv.URL,
			},
			Switchs: []string{"资源下载", "整理入库"},
		},
	}
	raw, _ := json.Marshal(channels)
	if err := st.SetSetting(ctx, "Notifications", string(raw)); err != nil {
		t.Fatal(err)
	}

	svc := New(st)
	svc.telegramBaseURL = tgSrv.URL
	if err := svc.Send(ctx, Event{Type: "整理入库", Title: "YOMUSE 测试", Text: "入库成功"}); err != nil {
		t.Fatalf("send failed: %v", err)
	}
	if !gotTG || !gotWX {
		t.Fatalf("expected both telegram (%v) and wechat (%v) deliveries", gotTG, gotWX)
	}

	// Verify real domain event "transfer.completed" matches Chinese switch "整理入库".
	gotTG, gotWX = false, false
	if err := svc.Send(ctx, Event{Type: "transfer.completed", Title: "自动整理", Text: "DemoShow S01E01"}); err != nil {
		t.Fatalf("transfer.completed send failed: %v", err)
	}
	if !gotTG || !gotWX {
		t.Fatalf("expected transfer.completed to match 整理入库 switch (tg=%v wx=%v)", gotTG, gotWX)
	}

	// Verify sanitizeHTTPError strips URL credentials (bot token / corpsecret).
	rawErr := &url.Error{
		Op:  "Get",
		URL: "https://qyapi.weixin.qq.com/cgi-bin/gettoken?corpid=ww_demo&corpsecret=top_secret_val",
		Err: errors.New("dial tcp timeout"),
	}
	safeErr := sanitizeHTTPError("wechat gettoken failed", rawErr)
	if strings.Contains(safeErr.Error(), "top_secret_val") || !strings.Contains(safeErr.Error(), "qyapi.weixin.qq.com") {
		t.Fatalf("expected sanitized error without secret, got %q", safeErr.Error())
	}

	// Verify channel switch filtering skips unmatched event type.
	gotTG, gotWX = false, false
	if err := svc.Send(ctx, Event{Type: "站点", Title: "跳过", Text: "不在开关内"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotTG || gotWX {
		t.Fatalf("expected channel switch to skip unmatched event type")
	}
	if !strings.Contains(tgSrv.URL, "127.0.0.1") {
		t.Fatalf("unexpected test server url: %s", tgSrv.URL)
	}
}
