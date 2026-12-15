package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yyhoworks/YoMuse/internal/store"
)

func TestAuthLoginMiddlewareAndUserConfig(t *testing.T) {
	t.Setenv("YOMUSE_ADMIN_USER", "demo_user")
	t.Setenv("YOMUSE_ADMIN_PASSWORD", "demo-pass-123")
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	svc, err := New(ctx, st)
	if err != nil {
		t.Fatalf("new auth: %v", err)
	}
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)
	handler := svc.Middleware(mux)

	// Unauthenticated /api/v1/user/current must be 401.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/user/current", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	// Login via OAuth2 form body returns bearer token.
	form := url.Values{"username": {"demo_user"}, "password": {"demo-pass-123"}}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/login/access-token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", rec.Code, rec.Body.String())
	}
	var loginResp struct {
		AccessToken string `json:"access_token"`
		SuperUser   bool   `json:"super_user"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &loginResp); err != nil || loginResp.AccessToken == "" || !loginResp.SuperUser {
		t.Fatalf("unexpected login response: %s", rec.Body.String())
	}

	// Authenticated request saves and reads DashboardGridLayout user config.
	putReq := httptest.NewRequest(http.MethodPost, "/api/v1/user/config/DashboardGridLayout", bytes.NewBufferString(`{"storage":{"w":4}}`))
	putReq.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, putReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("save user config failed: %d", rec.Code)
	}

	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/user/config/DashboardGridLayout", nil)
	getReq.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, getReq)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"storage"`) {
		t.Fatalf("get user config failed: %d %s", rec.Code, rec.Body.String())
	}

	// Logout clears yomuse_token HttpOnly cookie (MaxAge < 0) even without Authorization header.
	logoutRec := httptest.NewRecorder()
	handler.ServeHTTP(logoutRec, httptest.NewRequest(http.MethodPost, "/api/v1/login/logout", nil))
	if logoutRec.Code != http.StatusOK {
		t.Fatalf("logout failed: %d %s", logoutRec.Code, logoutRec.Body.String())
	}
	cleared := false
	for _, c := range logoutRec.Result().Cookies() {
		if c.Name == "yomuse_token" && c.MaxAge < 0 && c.Value == "" && c.HttpOnly {
			cleared = true
		}
	}
	if !cleared {
		t.Fatalf("expected expired HttpOnly yomuse_token cookie on logout, got %+v", logoutRec.Result().Cookies())
	}
}
