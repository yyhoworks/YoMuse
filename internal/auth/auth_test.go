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

	"golang.org/x/crypto/bcrypt"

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

func TestBcryptLoginAndProfileUpdate(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "users.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	bcryptHash, err := bcrypt.GenerateFromPassword([]byte("mp3-secret-pass"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.UpsertUser(ctx, store.User{
		Name:           "mp3_demo_user",
		Email:          "demo@example.test",
		HashedPassword: string(bcryptHash),
		IsActive:       true,
		IsSuperuser:    true,
		Avatar:         "data:image/png;base64,AAAA",
		SettingsJSON:   `{"telegram_userid":"123456","wechat_userid":"demo_wx"}`,
	})
	if err != nil {
		t.Fatal(err)
	}

	svc, err := New(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	// Ensure default admin was NOT created because an MP3 user already exists.
	if _, hasAdmin, _ := st.GetUserByName(ctx, "admin"); hasAdmin {
		t.Fatalf("default admin should not be created when users already exist")
	}

	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)
	handler := svc.Middleware(mux)

	form := url.Values{"username": {"mp3_demo_user"}, "password": {"mp3-secret-pass"}}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/login/access-token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bcrypt login failed: %d %s", rec.Code, rec.Body.String())
	}
	var loginResp struct {
		AccessToken string `json:"access_token"`
		UserName    string `json:"user_name"`
		Avatar      string `json:"avatar"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &loginResp)
	if loginResp.AccessToken == "" || loginResp.UserName != "mp3_demo_user" || loginResp.Avatar != "data:image/png;base64,AAAA" {
		t.Fatalf("unexpected login response: %+v", loginResp)
	}

	// GET /api/v1/user/current returns full profile including email, avatar, and notification settings.
	curReq := httptest.NewRequest(http.MethodGet, "/api/v1/user/current", nil)
	curReq.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, curReq)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"telegram_userid":"123456"`) {
		t.Fatalf("unexpected current user: %d %s", rec.Code, rec.Body.String())
	}

	// PUT /api/v1/user/current persists email, avatar, and settings and returns updated user DTO.
	updReq := httptest.NewRequest(http.MethodPut, "/api/v1/user/current", strings.NewReader(`{
		"email":"updated@example.test",
		"avatar":"data:image/png;base64,BBBB",
		"settings":{"nickname":"DemoNick","telegram_userid":"654321"}
	}`))
	updReq.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, updReq)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"email":"updated@example.test"`) || !strings.Contains(rec.Body.String(), `"nickname":"DemoNick"`) {
		t.Fatalf("unexpected update current user: %d %s", rec.Code, rec.Body.String())
	}

	// GET /api/v1/user/ lists users without exposing password hashes.
	listReq := httptest.NewRequest(http.MethodGet, "/api/v1/user/", nil)
	listReq.Header.Set("Authorization", "Bearer "+loginResp.AccessToken)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, listReq)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "mp3_demo_user") || strings.Contains(rec.Body.String(), "hashed_password") {
		t.Fatalf("unexpected user list: %d %s", rec.Code, rec.Body.String())
	}
}

func TestRBACTokenBindingLastSuperuserAndConfigIsolation(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "rbac.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	svc, err := New(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	adminUser, ok, _ := st.GetUserByName(ctx, "admin")
	if !ok {
		t.Fatal("expected bootstrap admin")
	}
	adminTok := svc.IssueTokenForUser(adminUser)

	// Create a regular non-superuser account.
	regHash, _ := hashPassword("member-pass-1")
	regUser, err := st.UpsertUser(ctx, store.User{
		Name:           "demo_member",
		HashedPassword: regHash,
		IsActive:       true,
		IsSuperuser:    false,
	})
	if err != nil {
		t.Fatal(err)
	}
	memberTok := svc.IssueTokenForUser(regUser)

	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)
	mux.HandleFunc("POST /api/v1/migrate/mp3", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /api/v1/system/setting/{key}", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("POST /api/v1/llm/manage", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := svc.Middleware(mux)

	// 1. Regular user is denied on administrative routes (default-deny RBAC).
	for _, tc := range []struct {
		method, path string
	}{
		{http.MethodPost, "/api/v1/migrate/mp3"},
		{http.MethodGet, "/api/v1/system/setting/Notifications"},
		{http.MethodPost, "/api/v1/llm/manage"},
		{http.MethodGet, "/api/v1/user/"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("Authorization", "Bearer "+memberTok)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s expected 403 for non-superuser, got %d", tc.method, tc.path, rec.Code)
		}
	}

	// 2. Regular user is still allowed on self profile & own user_config, but blocked on cross-user keys.
	badCfgReq := httptest.NewRequest(http.MethodGet, "/api/v1/user/config/u:admin:Dashboard", nil)
	badCfgReq.Header.Set("Authorization", "Bearer "+memberTok)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, badCfgReq)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("cross-user config key expected 400, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. Cannot demote or deactivate the last active superuser.
	demoteReq := httptest.NewRequest(http.MethodPut, "/api/v1/user/", strings.NewReader(`{"id":1,"is_superuser":false,"is_active":false}`))
	demoteReq.Header.Set("Authorization", "Bearer "+adminTok)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, demoteReq)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("demoting last active superuser expected 400, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Token is bound to immutable UID and password version; deleting & recreating same username invalidates old token.
	if err := st.DeleteUserByID(ctx, regUser.ID); err != nil {
		t.Fatal(err)
	}
	recreatedHash, _ := hashPassword("new-pass-2")
	if _, err := st.UpsertUser(ctx, store.User{
		Name:           "demo_member",
		HashedPassword: recreatedHash,
		IsActive:       true,
		IsSuperuser:    true,
	}); err != nil {
		t.Fatal(err)
	}
	reuseReq := httptest.NewRequest(http.MethodGet, "/api/v1/user/current", nil)
	reuseReq.Header.Set("Authorization", "Bearer "+memberTok)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, reuseReq)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("old token must not authenticate recreated user with same name, got %d", rec.Code)
	}
}

func TestHardenedRBACLogoutRevocationQueryTokenAndRateLimit(t *testing.T) {
	t.Setenv("YOMUSE_ADMIN_USER", "demo_admin")
	t.Setenv("YOMUSE_ADMIN_PASSWORD", "admin-pass-123")
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "hardened.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	svc, err := New(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	regHash, _ := hashPassword("member-pass-1")
	regUser, err := st.UpsertUser(ctx, store.User{
		Name:           "demo_member",
		HashedPassword: regHash,
		IsActive:       true,
		IsSuperuser:    false,
	})
	if err != nil {
		t.Fatal(err)
	}
	memberTok1 := svc.IssueTokenForUser(regUser)
	memberTok2 := svc.IssueTokenForUser(regUser)

	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)
	mux.HandleFunc("PUT /api/v1/media/classification/policy", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /api/v1/media/classification/policy", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("POST /api/v1/subscribe/rss-match", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /api/v1/search/title/stream", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := svc.Middleware(mux)

	// 1. Non-admin blocked from PUT classification policy and POST rss-match, allowed GET classification policy.
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{http.MethodPut, "/api/v1/media/classification/policy", http.StatusForbidden},
		{http.MethodPost, "/api/v1/subscribe/rss-match", http.StatusForbidden},
		{http.MethodGet, "/api/v1/media/classification/policy", http.StatusOK},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("Authorization", "Bearer "+memberTok1)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("%s %s expected %d, got %d", tc.method, tc.path, tc.want, rec.Code)
		}
	}

	// 2. ?token= rejected on normal JSON APIs, allowed on SSE streams.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/user/current?token="+memberTok1, nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for ?token= on JSON endpoint, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/search/title/stream?token="+memberTok1, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for ?token= on SSE stream endpoint, got %d", rec.Code)
	}

	// 3. Logout revokes only the logged-out bearer token; another active token remains valid.
	logoutReq := httptest.NewRequest(http.MethodPost, "/api/v1/login/logout", nil)
	logoutReq.Header.Set("Authorization", "Bearer "+memberTok1)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, logoutReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("logout expected 200, got %d", rec.Code)
	}
	checkRevoked := httptest.NewRequest(http.MethodGet, "/api/v1/user/current", nil)
	checkRevoked.Header.Set("Authorization", "Bearer "+memberTok1)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, checkRevoked)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token expected 401, got %d", rec.Code)
	}
	checkSibling := httptest.NewRequest(http.MethodGet, "/api/v1/user/current", nil)
	checkSibling.Header.Set("Authorization", "Bearer "+memberTok2)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, checkSibling)
	if rec.Code != http.StatusOK {
		t.Fatalf("sibling token expected 200, got %d", rec.Code)
	}

	// 4. Repeated failed logins trigger 429 Too Many Requests with Retry-After header.
	for i := 0; i < loginMaxFailures; i++ {
		form := url.Values{"username": {"demo_admin"}, "password": {"wrong-pass"}}
		req := httptest.NewRequest(http.MethodPost, "/api/v1/login/access-token", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.RemoteAddr = "192.0.2.10:12345"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d expected 401, got %d", i+1, rec.Code)
		}
	}
	form := url.Values{"username": {"demo_admin"}, "password": {"admin-pass-123"}}
	lockedReq := httptest.NewRequest(http.MethodPost, "/api/v1/login/access-token", strings.NewReader(form.Encode()))
	lockedReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	lockedReq.RemoteAddr = "192.0.2.10:12345"
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, lockedReq)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("expected 429 with Retry-After after max failures, got %d hdr=%q", rec.Code, rec.Header().Get("Retry-After"))
	}
}

func TestRateLimitBehindReverseProxyDoesNotLockOtherUsers(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	t.Setenv("YOMUSE_ADMIN_USER", "admin_a")
	t.Setenv("YOMUSE_ADMIN_PASSWORD", "pass-a-123")
	svc, err := New(ctx, st)
	if err != nil {
		t.Fatalf("auth.New: %v", err)
	}
	hashB, _ := hashPassword("pass-b-123")
	if _, err := st.UpsertUser(ctx, store.User{Name: "user_b", HashedPassword: hashB, IsActive: true, PermissionsJSON: "{}", SettingsJSON: "{}"}); err != nil {
		t.Fatalf("create user_b: %v", err)
	}

	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)
	handler := svc.Middleware(mux)

	// M4: User A fails login 10 times behind a reverse proxy (same RemoteAddr 127.0.0.1).
	for i := 0; i < loginMaxFailures; i++ {
		form := url.Values{"username": {"admin_a"}, "password": {"wrong"}}
		req := httptest.NewRequest(http.MethodPost, "/api/v1/login/access-token", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.RemoteAddr = "127.0.0.1:50000"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d expected 401, got %d", i+1, rec.Code)
		}
	}

	// User A from same proxy IP is locked (429).
	formA := url.Values{"username": {"admin_a"}, "password": {"pass-a-123"}}
	reqA := httptest.NewRequest(http.MethodPost, "/api/v1/login/access-token", strings.NewReader(formA.Encode()))
	reqA.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqA.RemoteAddr = "127.0.0.1:50001"
	recA := httptest.NewRecorder()
	handler.ServeHTTP(recA, reqA)
	if recA.Code != http.StatusTooManyRequests {
		t.Fatalf("expected admin_a locked (429), got %d", recA.Code)
	}

	// User B behind the exact same reverse proxy IP MUST STILL succeed (200).
	formB := url.Values{"username": {"user_b"}, "password": {"pass-b-123"}}
	reqB := httptest.NewRequest(http.MethodPost, "/api/v1/login/access-token", strings.NewReader(formB.Encode()))
	reqB.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqB.RemoteAddr = "127.0.0.1:50002"
	recB := httptest.NewRecorder()
	handler.ServeHTTP(recB, reqB)
	if recB.Code != http.StatusOK {
		t.Fatalf("M4: expected user_b behind same reverse proxy to succeed (200), got %d: %s", recB.Code, recB.Body.String())
	}

	// Trusted proxy X-Forwarded-For extraction resolves real client IP for loopback proxy,
	// while untrusted LAN peers cannot spoof X-Forwarded-For unless listed in YOMUSE_TRUSTED_PROXIES.
	xffReq := httptest.NewRequest(http.MethodGet, "/", nil)
	xffReq.RemoteAddr = "127.0.0.1:50003"
	xffReq.Header.Set("X-Forwarded-For", "198.51.100.42")
	if gotIP := clientIP(xffReq); gotIP != "198.51.100.42" {
		t.Fatalf("M4: expected clientIP from trusted loopback proxy XFF to be 198.51.100.42, got %q", gotIP)
	}
	lanSpoofReq := httptest.NewRequest(http.MethodGet, "/", nil)
	lanSpoofReq.RemoteAddr = "192.168.1.50:50004"
	lanSpoofReq.Header.Set("X-Forwarded-For", "198.51.100.99")
	if gotIP := clientIP(lanSpoofReq); gotIP != "192.168.1.50" {
		t.Fatalf("M4: expected untrusted LAN peer XFF to be ignored, got %q", gotIP)
	}
}

func TestNonAdminReadOnlyMediaAndPublicSettingAllowlist(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	svc, err := New(ctx, st)
	if err != nil {
		t.Fatalf("auth.New: %v", err)
	}
	hashUser, _ := hashPassword("normal-pass-123")
	normalUser, err := st.UpsertUser(ctx, store.User{
		Name:            "demo_member",
		HashedPassword:  hashUser,
		IsActive:        true,
		IsSuperuser:     false,
		PermissionsJSON: `{"discovery":true,"search":true,"subscribe":true}`,
		SettingsJSON:    "{}",
	})
	if err != nil {
		t.Fatalf("create normal user: %v", err)
	}
	tok := svc.IssueTokenForUser(normalUser)

	mux := http.NewServeMux()
	okHandler := func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"success":true}`))
	}
	for _, route := range []string{
		"GET /api/v1/recommend/source",
		"GET /api/v1/recommend/tmdb_trending",
		"GET /api/v1/tmdb/credits/100/movie",
		"GET /api/v1/tmdb/person/50",
		"GET /api/v1/douban/credits/200/movie",
		"GET /api/v1/bangumi/credits/300",
		"GET /api/v1/system/setting/public/IndexerSites",
		"GET /api/v1/system/global/user",
		"GET /api/v1/system/setting/TMDB_API_KEY",
		"POST /api/v1/system/setting/public/IndexerSites",
		"GET /api/v1/system/env",
		"POST /api/v1/storage/list",
		"POST /api/v1/storage/delete",
	} {
		mux.HandleFunc(route, okHandler)
	}
	handler := svc.Middleware(mux)

	check := func(method, path string, wantCode int) {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != wantCode {
			t.Fatalf("%s %s: expected %d, got %d (%s)", method, path, wantCode, rec.Code, rec.Body.String())
		}
	}

	// Read-only discover/recommend/metadata/public-setting endpoints must be accessible to standard users.
	check(http.MethodGet, "/api/v1/recommend/source", http.StatusOK)
	check(http.MethodGet, "/api/v1/recommend/tmdb_trending", http.StatusOK)
	check(http.MethodGet, "/api/v1/tmdb/credits/100/movie", http.StatusOK)
	check(http.MethodGet, "/api/v1/tmdb/person/50", http.StatusOK)
	check(http.MethodGet, "/api/v1/douban/credits/200/movie", http.StatusOK)
	check(http.MethodGet, "/api/v1/bangumi/credits/300", http.StatusOK)
	check(http.MethodGet, "/api/v1/system/setting/public/IndexerSites", http.StatusOK)
	check(http.MethodGet, "/api/v1/system/global/user", http.StatusOK)

	// Admin-only settings, mutations, and file manager must remain 403 Forbidden.
	check(http.MethodGet, "/api/v1/system/setting/TMDB_API_KEY", http.StatusForbidden)
	check(http.MethodPost, "/api/v1/system/setting/public/IndexerSites", http.StatusForbidden)
	check(http.MethodGet, "/api/v1/system/env", http.StatusForbidden)
	check(http.MethodPost, "/api/v1/storage/list", http.StatusForbidden)
	check(http.MethodPost, "/api/v1/storage/delete", http.StatusForbidden)
}

func TestAPITokenHeaderAuthAndInitializationEndpoint(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "yomuse.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	svc, err := New(ctx, st)
	if err != nil {
		t.Fatalf("auth.New: %v", err)
	}
	const validToken = "demo_api_token_1234567890_abcdef"
	if err := st.SetSetting(ctx, "API_TOKEN", validToken); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)
	mux.HandleFunc("GET /api/v1/system/env", func(w http.ResponseWriter, r *http.Request) {
		if !IsSuperuserFromContext(r.Context()) || UserFromContext(r.Context()) == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"success":true}`))
	})
	handler := svc.Middleware(mux)

	// 1. Unauthenticated /api/v1/login/initialization succeeds and reports initialized=true.
	recInit := httptest.NewRecorder()
	handler.ServeHTTP(recInit, httptest.NewRequest(http.MethodGet, "/api/v1/login/initialization", nil))
	if recInit.Code != http.StatusOK || !strings.Contains(recInit.Body.String(), `"initialized":true`) {
		t.Fatalf("expected 200 initialized=true, got %d %s", recInit.Code, recInit.Body.String())
	}

	// 2. X-API-KEY header authenticates as active superuser.
	reqKey := httptest.NewRequest(http.MethodGet, "/api/v1/system/env", nil)
	reqKey.Header.Set("X-API-KEY", validToken)
	recKey := httptest.NewRecorder()
	handler.ServeHTTP(recKey, reqKey)
	if recKey.Code != http.StatusOK {
		t.Fatalf("expected X-API-KEY auth 200, got %d %s", recKey.Code, recKey.Body.String())
	}

	// 3. Authorization: Bearer <API_TOKEN> also authenticates.
	reqBearer := httptest.NewRequest(http.MethodGet, "/api/v1/system/env", nil)
	reqBearer.Header.Set("Authorization", "Bearer "+validToken)
	recBearer := httptest.NewRecorder()
	handler.ServeHTTP(recBearer, reqBearer)
	if recBearer.Code != http.StatusOK {
		t.Fatalf("expected Bearer API_TOKEN auth 200, got %d %s", recBearer.Code, recBearer.Body.String())
	}

	// 4. Wrong token and query-param ?token=<API_TOKEN> must be rejected (401).
	reqWrong := httptest.NewRequest(http.MethodGet, "/api/v1/system/env", nil)
	reqWrong.Header.Set("X-API-KEY", "wrong_token_1234567890_abcdef")
	recWrong := httptest.NewRecorder()
	handler.ServeHTTP(recWrong, reqWrong)
	if recWrong.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong API_TOKEN, got %d", recWrong.Code)
	}
	reqQuery := httptest.NewRequest(http.MethodGet, "/api/v1/system/env?token="+validToken, nil)
	recQuery := httptest.NewRecorder()
	handler.ServeHTTP(recQuery, reqQuery)
	if recQuery.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for query-param API_TOKEN, got %d", recQuery.Code)
	}
}
