package site

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestAutoSignInAdaptersCookieExpiryDailyCacheAndLoginMode(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "site_signin.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	var okHits atomic.Int32
	srvOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/attendance.php" {
			okHits.Add(1)
			_, _ = w.Write([]byte("<html><body>签到成功，这是您的第 <b>18</b> 次签到，获得 100 魔力值</body></html>"))
			return
		}
		http.NotFound(w, r)
	}))
	defer srvOK.Close()

	srvExpired := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/attendance.php" {
			http.Redirect(w, r, "/login.php", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte(`<html><body><form action="takelogin.php"><input type="password" name="password"></form></body></html>`))
	}))
	defer srvExpired.Close()

	srvLogin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/index.php" {
			_, _ = w.Write([]byte(`<html><body>欢迎回来，<a href="logout.php">退出</a> 魔力值: 9999</body></html>`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srvLogin.Close()

	svc := New(st)
	_ = svc.Save(ctx, &Site{ID: "s-ok", Name: "DemoPT-OK", Kind: "nexusphp", URL: srvOK.URL, Cookie: "c=1", IsActive: true})
	_ = svc.Save(ctx, &Site{ID: "s-exp", Name: "DemoPT-Expired", Kind: "nexusphp", URL: srvExpired.URL, Cookie: "c=bad", IsActive: true})
	_ = svc.Save(ctx, &Site{ID: "s-login", Name: "DemoPT-Login", Kind: "nexusphp", URL: srvLogin.URL, Cookie: "c=2", IsActive: true})

	_, err = svc.SaveAutoSignInConfig(ctx, AutoSignInConfig{
		Enabled:      true,
		Notify:       false,
		DailyCache:   true,
		UseProxy:     false,
		ScheduleMode: "interval",
		IntervalExpr: "2.3/9-23",
		Concurrency:  3,
		RetryKeyword: "超时|失败",
		SignSites:    []string{"s-ok", "s-exp"},
		LoginSites:   []string{"s-login"},
	})
	if err != nil {
		t.Fatalf("save config: %v", err)
	}

	res, err := svc.AutoSignIn(ctx)
	if err != nil {
		t.Fatalf("AutoSignIn: %v", err)
	}
	if len(res) != 3 {
		t.Fatalf("expected 3 results, got %d: %#v", len(res), res)
	}
	bySite := map[string]map[string]any{}
	for _, r := range res {
		bySite[r["site"].(string)] = r
	}
	if bySite["DemoPT-OK"]["status"] != "ok" {
		t.Fatalf("expected DemoPT-OK ok, got %#v", bySite["DemoPT-OK"])
	}
	if bySite["DemoPT-Expired"]["status"] != "cookie_expired" {
		t.Fatalf("expected DemoPT-Expired cookie_expired, got %#v", bySite["DemoPT-Expired"])
	}
	if bySite["DemoPT-Login"]["status"] != "login_ok" {
		t.Fatalf("expected DemoPT-Login login_ok, got %#v", bySite["DemoPT-Login"])
	}

	// Second run on same day must hit daily cache for DemoPT-OK (no extra HTTP call).
	if _, err := svc.AutoSignIn(ctx); err != nil {
		t.Fatalf("second AutoSignIn: %v", err)
	}
	if okHits.Load() != 1 {
		t.Fatalf("expected daily cache to prevent repeat signin HTTP call, got hits=%d", okHits.Load())
	}

	// Clearing today's cache allows DemoPT-OK to run again.
	if removed := svc.ClearTodaySignInCache(ctx); removed < 3 {
		t.Fatalf("expected >=3 cached entries removed, got %d", removed)
	}
	if _, err := svc.AutoSignIn(ctx); err != nil {
		t.Fatalf("third AutoSignIn: %v", err)
	}
	if okHits.Load() != 2 {
		t.Fatalf("expected hit=2 after clearing cache, got %d", okHits.Load())
	}

	// Selecting the same site in BOTH sign_sites and login_sites must execute BOTH modes.
	svc.ClearTodaySignInCache(ctx)
	_, err = svc.SaveAutoSignInConfig(ctx, AutoSignInConfig{
		Enabled:      true,
		DailyCache:   false,
		ScheduleMode: "random",
		Concurrency:  2,
		SignSites:    []string{"s-ok"},
		LoginSites:   []string{"s-ok"},
	})
	if err != nil {
		t.Fatalf("save overlap config: %v", err)
	}
	bothRes, err := svc.AutoSignIn(ctx)
	if err != nil {
		t.Fatalf("overlap AutoSignIn: %v", err)
	}
	if len(bothRes) != 2 {
		t.Fatalf("expected 2 results (signin + login) for overlapping site selection, got %d: %#v", len(bothRes), bothRes)
	}
}

func TestParseSignedInMessageHTMLAndPlainStreak(t *testing.T) {
	cases := []struct {
		body      string
		wantSub   string
		wantBonus string
	}{
		{"签到成功，这是您的第 18 次签到，获得 50 魔力值", "第 18 次/天", "魔力 +50"},
		{"<html><body>签到成功，这是您的第 <b>24</b> 次签到，获得 <b>120</b> 魔力值</body></html>", "第 24 次/天", "魔力 +120"},
		{"<div>打卡成功，这是您的第 <span>7</span> 次签到</div>", "第 7 次/天", ""},
		{"<p>签到成功，您已连续签到 <b>15</b> 天，签到已得 <b>35.5</b> 魔力</p>", "第 15 次/天", "魔力 +35.5"},
	}
	for _, tc := range cases {
		msg, ok := parseSignedInMessage(tc.body)
		if !ok {
			t.Fatalf("expected ok for %q", tc.body)
		}
		if !strings.Contains(msg, tc.wantSub) {
			t.Fatalf("body %q: expected %q in %q", tc.body, tc.wantSub, msg)
		}
		if tc.wantBonus != "" && !strings.Contains(msg, tc.wantBonus) {
			t.Fatalf("body %q: expected bonus %q in %q", tc.body, tc.wantBonus, msg)
		}
	}
}
