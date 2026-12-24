package auth

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/store"
)

// isNonAdminAllowedRoute defines the default-deny allowlist of /api/v1/* endpoints accessible to standard users.
// All system settings, classification policies, migration, credentials, site management, downloads, STRM, and user CRUD require superuser.
func isNonAdminAllowedRoute(method, p string) bool {
	if p == "/api/v1/user/current" && (method == http.MethodGet || method == http.MethodPut) {
		return true
	}
	if strings.HasPrefix(p, "/api/v1/user/config/") && (method == http.MethodGet || method == http.MethodPost) {
		return true
	}
	if method == http.MethodGet && (p == "/api/v1/system/version" || p == "/api/v1/system/global/user" || p == "/api/v1/message/notification" || p == "/api/v1/system/message") {
		return true
	}
	if method == http.MethodGet && strings.HasPrefix(p, "/api/v1/system/setting/public/") {
		return true
	}
	if method == http.MethodGet && strings.HasPrefix(p, "/api/v1/dashboard/") {
		return true
	}
	if method == http.MethodGet && (strings.HasPrefix(p, "/api/v1/discover/") ||
		strings.HasPrefix(p, "/api/v1/recommend/") ||
		strings.HasPrefix(p, "/api/v1/tmdb/") ||
		strings.HasPrefix(p, "/api/v1/douban/") ||
		strings.HasPrefix(p, "/api/v1/bangumi/") ||
		strings.HasPrefix(p, "/api/v1/search/")) {
		return true
	}
	if strings.HasPrefix(p, "/api/v1/media/") {
		// Global classification policy mutations require superuser; allow read-only media lookups and status queries.
		if method == http.MethodGet {
			return true
		}
		return method == http.MethodPost && (p == "/api/v1/media/status" || p == "/api/v1/media/mapping/match")
	}
	if strings.HasPrefix(p, "/api/v1/subscribe/") {
		// Global RSS match / refresh / metadata check trigger background indexing across all subscriptions and are admin-only.
		if p == "/api/v1/subscribe/rss-match" || p == "/api/v1/subscribe/refresh" || p == "/api/v1/subscribe/check" {
			return false
		}
		return true
	}
	if method == http.MethodGet {
		switch p {
		case "/api/v1/mediaserver/exists",
			"/api/v1/mediaserver/episodes",
			"/api/v1/mediaserver/latest",
			"/api/v1/mediaserver/playing",
			"/api/v1/mediaserver/library":
			return true
		}
		if strings.HasPrefix(p, "/api/v1/mediaserver/play/") {
			return true
		}
	}
	if method == http.MethodPost && (p == "/api/v1/mediaserver/exists_remote" || p == "/api/v1/mediaserver/notexists") {
		return true
	}
	return false
}

// isQueryTokenAllowedRoute restricts ?token= URL query auth strictly to EventSource/SSE and file-download streams
// where browsers cannot attach an Authorization header.
func isQueryTokenAllowedRoute(method, p string) bool {
	if method != http.MethodGet {
		return false
	}
	if p == "/api/v1/system/logging" ||
		strings.HasPrefix(p, "/api/v1/system/logging/download/") ||
		p == "/api/v1/system/message" ||
		p == "/api/v1/search/title/stream" {
		return true
	}
	return strings.HasPrefix(p, "/api/v1/search/media/") && strings.HasSuffix(p, "/stream")
}

// Middleware protects /api/v1/* routes except login, public health, and signed /play endpoints,
// and enforces a default-deny superuser boundary for administrative APIs.
func (s *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if !strings.HasPrefix(p, "/api/v1/") ||
			p == "/api/v1/login/initialization" ||
			p == "/api/v1/login/access-token" ||
			p == "/api/v1/login/logout" ||
			p == "/api/v1/auth/providers" ||
			p == "/api/v1/system/global" ||
			p == "/api/v1/system/ping" ||
			p == "/api/v1/system/cache/image" ||
			strings.HasPrefix(p, "/api/v1/system/img/") {
			next.ServeHTTP(w, r)
			return
		}
		if (p == "/api/v1/strm/webhook/emby" || p == "/api/v1/webhook/emby") && s.validWebhookSecret(r) {
			next.ServeHTTP(w, r)
			return
		}
		if scriptID, ok := extractScriptWebhookID(p); ok && s.scriptWebhookVerifier != nil && s.scriptWebhookVerifier(r, scriptID) {
			next.ServeHTTP(w, r)
			return
		}
		tok := extractBearer(r)
		claims, err := s.VerifyClaims(tok)
		if err != nil {
			if apiUser, ok := s.authenticateAPIToken(r); ok {
				ctx := context.WithValue(r.Context(), ctxUserKey, apiUser.Name)
				ctx = context.WithValue(ctx, ctxUserIDKey, apiUser.ID)
				ctx = context.WithValue(ctx, ctxSuperuserKey, apiUser.IsSuperuser)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
			httpx.Fail(w, http.StatusUnauthorized, "认证已失效，请重新登录")
			return
		}
		if s.store != nil {
			if revoked, rerr := s.store.IsTokenRevoked(r.Context(), tokenRevocationID(tok, claims), time.Now().Unix()); rerr != nil || revoked {
				httpx.Fail(w, http.StatusUnauthorized, "登录会话已退出，请重新登录")
				return
			}
		}
		var u store.User
		var ok bool
		if claims.UID > 0 {
			u, ok, err = s.store.GetUserByID(r.Context(), claims.UID)
		} else {
			u, ok, err = s.store.GetUserByName(r.Context(), claims.Sub)
		}
		if err != nil || !ok || !u.IsActive {
			httpx.Fail(w, http.StatusUnauthorized, "用户不存在或已停用，请重新登录")
			return
		}
		if claims.Ver != "" && claims.Ver != passwordVersion(u.HashedPassword) {
			httpx.Fail(w, http.StatusUnauthorized, "登录凭据已失效，请重新登录")
			return
		}
		if !u.IsSuperuser && !isNonAdminAllowedRoute(r.Method, p) {
			httpx.Fail(w, http.StatusForbidden, "仅管理员可执行此操作")
			return
		}
		ctx := context.WithValue(r.Context(), ctxUserKey, u.Name)
		ctx = context.WithValue(ctx, ctxUserIDKey, u.ID)
		ctx = context.WithValue(ctx, ctxSuperuserKey, u.IsSuperuser)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Service) validWebhookSecret(r *http.Request) bool {
	if s.store == nil {
		return false
	}
	var expected string
	for _, key := range []string{"WEBHOOK_SECRET", "EMBY_WEBHOOK_SECRET", "EMBY_API_KEY"} {
		if v, ok, _ := s.store.GetSetting(r.Context(), key); ok && strings.TrimSpace(v) != "" {
			expected = strings.TrimSpace(v)
			break
		}
	}
	if expected == "" {
		return false
	}
	candidates := []string{
		r.URL.Query().Get("secret"),
		r.URL.Query().Get("token"),
		r.URL.Query().Get("api_key"),
		r.Header.Get("X-Webhook-Secret"),
		r.Header.Get("X-Emby-Token"),
	}
	for _, cand := range candidates {
		c := strings.TrimSpace(cand)
		if c != "" && len(c) == len(expected) && subtle.ConstantTimeCompare([]byte(c), []byte(expected)) == 1 {
			return true
		}
	}
	return false
}

func extractScriptWebhookID(p string) (string, bool) {
	const prefix = "/api/v1/toolbox/scripts/"
	const suffix = "/hook"
	if !strings.HasPrefix(p, prefix) || !strings.HasSuffix(p, suffix) {
		return "", false
	}
	id := strings.TrimSuffix(strings.TrimPrefix(p, prefix), suffix)
	if id == "" || strings.Contains(id, "/") {
		return "", false
	}
	return id, true
}

// authenticateAPIToken validates external API calls carrying API_TOKEN strictly via request headers
// (X-API-KEY or Authorization: Bearer), never URL query params, using constant-time comparison.
func (s *Service) authenticateAPIToken(r *http.Request) (store.User, bool) {
	if s.store == nil {
		return store.User{}, false
	}
	expected, ok, err := s.store.GetSetting(r.Context(), "API_TOKEN")
	if err != nil || !ok {
		return store.User{}, false
	}
	expected = strings.TrimSpace(expected)
	if len(expected) < 16 {
		return store.User{}, false
	}
	var candidates []string
	if h := strings.TrimSpace(r.Header.Get("X-API-KEY")); h != "" {
		candidates = append(candidates, h)
	}
	authz := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(authz), "bearer ") {
		if b := strings.TrimSpace(authz[7:]); b != "" {
			candidates = append(candidates, b)
		}
	}
	matched := false
	for _, cand := range candidates {
		if len(cand) == len(expected) && subtle.ConstantTimeCompare([]byte(cand), []byte(expected)) == 1 {
			matched = true
			break
		}
	}
	if !matched {
		return store.User{}, false
	}
	users, uerr := s.store.ListUsers(r.Context())
	if uerr != nil {
		return store.User{}, false
	}
	for _, u := range users {
		if u.IsActive && u.IsSuperuser {
			return u, true
		}
	}
	return store.User{}, false
}

func extractBearer(r *http.Request) string {
	authz := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(authz), "bearer ") {
		return strings.TrimSpace(authz[7:])
	}
	if isQueryTokenAllowedRoute(r.Method, r.URL.Path) {
		if q := strings.TrimSpace(r.URL.Query().Get("token")); q != "" {
			return q
		}
	}
	if c, err := r.Cookie("yomuse_token"); err == nil && c.Value != "" {
		return c.Value
	}
	return ""
}
