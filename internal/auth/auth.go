package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/scrypt"

	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/store"
)

const (
	settingAdminUser     = "ADMIN_USER"
	settingAdminPassHash = "ADMIN_PASSWORD_HASH"
	tokenTTL             = 30 * 24 * time.Hour
	maxLoginBodyBytes    = 64 << 10
)

// Service manages single-admin authentication and per-user UI config persistence.
type Service struct {
	store     *store.Store
	tokenKey  []byte
	bootstrap string // one-time generated password (only populated on first init without env)
}

type tokenClaims struct {
	Sub string `json:"sub"`
	Exp int64  `json:"exp"`
}

// New initializes auth with a persisted HMAC signing key and ensures an admin user exists.
func New(ctx context.Context, st *store.Store) (*Service, error) {
	key, err := loadOrCreateKey(filepath.Join(st.DataDir(), "auth.key"))
	if err != nil {
		return nil, fmt.Errorf("auth: load key: %w", err)
	}
	svc := &Service{store: st, tokenKey: key}
	if err := svc.ensureAdmin(ctx); err != nil {
		return nil, err
	}
	return svc, nil
}

// BootstrapPassword returns the generated first-run password if no password existed yet.
func (s *Service) BootstrapPassword() string { return s.bootstrap }

func (s *Service) ensureAdmin(ctx context.Context) error {
	if _, ok, err := s.store.GetSetting(ctx, settingAdminPassHash); err != nil {
		return err
	} else if ok {
		return nil
	}
	user := strings.TrimSpace(os.Getenv("YOMUSE_ADMIN_USER"))
	if user == "" {
		user = "admin"
	}
	pass := os.Getenv("YOMUSE_ADMIN_PASSWORD")
	if pass == "" {
		buf := make([]byte, 12)
		_, _ = rand.Read(buf)
		pass = hex.EncodeToString(buf)
		s.bootstrap = pass
	}
	if err := s.store.SetSetting(ctx, settingAdminUser, user); err != nil {
		return err
	}
	h, err := hashPassword(pass)
	if err != nil {
		return err
	}
	return s.store.SetSetting(ctx, settingAdminPassHash, h)
}

func hashPassword(pass string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	dk, err := scrypt.Key([]byte(pass), salt, 32768, 8, 1, 32)
	if err != nil {
		return "", err
	}
	return "scrypt$" + hex.EncodeToString(salt) + "$" + hex.EncodeToString(dk), nil
}

func verifyPassword(stored, pass string) (ok bool, needsRehash bool) {
	if strings.HasPrefix(stored, "scrypt$") {
		parts := strings.SplitN(stored, "$", 3)
		if len(parts) != 3 {
			return false, false
		}
		salt, err1 := hex.DecodeString(parts[1])
		want, err2 := hex.DecodeString(parts[2])
		if err1 != nil || err2 != nil {
			return false, false
		}
		dk, err := scrypt.Key([]byte(pass), salt, 32768, 8, 1, len(want))
		if err != nil {
			return false, false
		}
		return hmac.Equal(dk, want), false
	}
	// Compatibility for legacy sha256 hashes generated prior to scrypt migration.
	parts := strings.SplitN(stored, "$", 2)
	if len(parts) != 2 {
		return false, false
	}
	salt, err1 := hex.DecodeString(parts[0])
	want, err2 := hex.DecodeString(parts[1])
	if err1 != nil || err2 != nil {
		return false, false
	}
	got := sha256.Sum256(append(salt, []byte(pass)...))
	return hmac.Equal(got[:], want), true
}

func loadOrCreateKey(path string) ([]byte, error) {
	if b, err := os.ReadFile(path); err == nil && len(b) == 32 {
		return b, nil
	} else if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, key, 0o600); err != nil {
		return nil, err
	}
	return key, nil
}

// IssueToken signs an HMAC-SHA256 bearer token for username.
func (s *Service) IssueToken(username string) string {
	claims, _ := json.Marshal(tokenClaims{Sub: username, Exp: time.Now().Add(tokenTTL).Unix()})
	payload := base64.RawURLEncoding.EncodeToString(claims)
	mac := hmac.New(sha256.New, s.tokenKey)
	mac.Write([]byte(payload))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return payload + "." + sig
}

// VerifyToken checks signature and expiration, returning the subject username.
func (s *Service) VerifyToken(token string) (string, error) {
	parts := strings.SplitN(strings.TrimSpace(token), ".", 2)
	if len(parts) != 2 {
		return "", errors.New("invalid token format")
	}
	mac := hmac.New(sha256.New, s.tokenKey)
	mac.Write([]byte(parts[0]))
	wantSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(parts[1]), []byte(wantSig)) {
		return "", errors.New("invalid token signature")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", err
	}
	var c tokenClaims
	if err := json.Unmarshal(raw, &c); err != nil {
		return "", err
	}
	if c.Sub == "" || time.Now().Unix() > c.Exp {
		return "", errors.New("token expired")
	}
	return c.Sub, nil
}

// Middleware protects /api/v1/* routes except login, public health, and signed /play endpoints.
func (s *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
	if !strings.HasPrefix(p, "/api/v1/") ||
		p == "/api/v1/login/access-token" ||
		p == "/api/v1/login/logout" ||
		p == "/api/v1/auth/providers" ||
		p == "/api/v1/mfa/passkey/authenticate/start" ||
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
		tok := extractBearer(r)
		if _, err := s.VerifyToken(tok); err != nil {
			httpx.Fail(w, http.StatusUnauthorized, "认证已失效，请重新登录")
			return
		}
		next.ServeHTTP(w, r)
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

func extractBearer(r *http.Request) string {
	authz := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(authz), "bearer ") {
		return strings.TrimSpace(authz[7:])
	}
	if q := strings.TrimSpace(r.URL.Query().Get("token")); q != "" {
		return q
	}
	if c, err := r.Cookie("yomuse_token"); err == nil && strings.TrimSpace(c.Value) != "" {
		return strings.TrimSpace(c.Value)
	}
	return ""
}

// RegisterRoutes mounts login, current user, profile update, and user UI config endpoints.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/login/access-token", s.handleLogin)
	mux.HandleFunc("POST /api/v1/login/logout", s.handleLogout)
	mux.HandleFunc("GET /api/v1/auth/providers", s.handleAuthProviders)
	mux.HandleFunc("POST /api/v1/mfa/passkey/authenticate/start", s.handlePasskeyDisabled)
	mux.HandleFunc("GET /api/v1/user/current", s.handleCurrentUser)
	mux.HandleFunc("PUT /api/v1/user/current", s.handleUpdateCurrentUser)
	mux.HandleFunc("GET /api/v1/user/config/{key}", s.handleGetUserConfig)
	mux.HandleFunc("POST /api/v1/user/config/{key}", s.handleSetUserConfig)
}

func (s *Service) handleAuthProviders(w http.ResponseWriter, _ *http.Request) {
	httpx.OK(w, []any{})
}

func (s *Service) handlePasskeyDisabled(w http.ResponseWriter, _ *http.Request) {
	httpx.OK(w, map[string]any{"enabled": false})
}

func (s *Service) handleLogout(w http.ResponseWriter, _ *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     "yomuse_token",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
	})
	httpx.OK(w, map[string]any{"logged_out": true})
}

func defaultPermissions() map[string]any {
	return map[string]any{
		"discovery": true,
		"search":    true,
		"subscribe": true,
		"manage":    true,
		"admin":     true,
		"features": map[string]bool{
			"discovery": true,
			"search":    true,
			"subscribe": true,
			"manage":    true,
			"admin":     true,
		},
	}
}

func (s *Service) handleLogin(w http.ResponseWriter, r *http.Request) {
	// Cap unauthenticated login payload size to 64 KiB so multipart uploads cannot exhaust disk.
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBodyBytes)
	var username, password string
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	switch {
	case strings.Contains(ct, "application/json"):
		var body struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			httpx.RawJSON(w, http.StatusBadRequest, map[string]any{"detail": "登录请求过大或格式无效"})
			return
		}
		username, password = body.Username, body.Password
	case strings.Contains(ct, "multipart/form-data"):
		if err := r.ParseMultipartForm(maxLoginBodyBytes); err != nil {
			httpx.RawJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"detail": "登录请求过大"})
			return
		}
		username, password = r.FormValue("username"), r.FormValue("password")
	default:
		if err := r.ParseForm(); err != nil {
			httpx.RawJSON(w, http.StatusBadRequest, map[string]any{"detail": "登录表单解析失败"})
			return
		}
		username, password = r.FormValue("username"), r.FormValue("password")
	}

	wantUser, _, _ := s.store.GetSetting(r.Context(), settingAdminUser)
	wantHash, _, _ := s.store.GetSetting(r.Context(), settingAdminPassHash)
	ok, needsRehash := verifyPassword(wantHash, password)
	if username == "" || username != wantUser || !ok {
		httpx.RawJSON(w, http.StatusUnauthorized, map[string]any{"detail": "用户名或密码错误"})
		return
	}
	if needsRehash {
		if upgraded, err := hashPassword(password); err == nil {
			_ = s.store.SetSetting(r.Context(), settingAdminPassHash, upgraded)
		}
	}
	tok := s.IssueToken(wantUser)
	http.SetCookie(w, &http.Cookie{
		Name:     "yomuse_token",
		Value:    tok,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(tokenTTL.Seconds()),
	})
	// Login uses frontend pluginApi (raw response mode), keeping exact OAuth2 payload.
	httpx.RawJSON(w, http.StatusOK, map[string]any{
		"access_token": tok,
		"token_type":   "bearer",
		"super_user":   true,
		"user_id":      1,
		"user_name":    wantUser,
		"avatar":       "",
		"level":        2,
		"permissions":  defaultPermissions(),
	})
}

func (s *Service) handleCurrentUser(w http.ResponseWriter, r *http.Request) {
	user, _, _ := s.store.GetSetting(r.Context(), settingAdminUser)
	if user == "" {
		user = "admin"
	}
	httpx.OK(w, map[string]any{
		"id":           1,
		"name":         user,
		"is_active":    true,
		"is_superuser": true,
		"avatar":       "",
		"level":        2,
		"permissions":  defaultPermissions(),
	})
}

func (s *Service) handleUpdateCurrentUser(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBodyBytes)
	var body struct {
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的用户更新请求")
		return
	}
	if name := strings.TrimSpace(body.Name); name != "" {
		if err := s.store.SetSetting(r.Context(), settingAdminUser, name); err != nil {
			httpx.Fail(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if body.Password != "" {
		if len(body.Password) < 6 {
			httpx.Fail(w, http.StatusBadRequest, "密码长度至少 6 位")
			return
		}
		h, err := hashPassword(body.Password)
		if err != nil {
			httpx.Fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := s.store.SetSetting(r.Context(), settingAdminPassHash, h); err != nil {
			httpx.Fail(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	httpx.OKMessage(w, "账号信息已更新", map[string]any{"updated": true})
}

func (s *Service) handleGetUserConfig(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	var raw string
	err := s.store.DB().QueryRowContext(r.Context(), `SELECT value FROM user_configs WHERE key = ?`, key).Scan(&raw)
	if err != nil {
		httpx.OK(w, map[string]any{"value": nil})
		return
	}
	var val any
	if json.Unmarshal([]byte(raw), &val) != nil {
		val = raw
	}
	httpx.OK(w, map[string]any{"value": val})
}

func (s *Service) handleSetUserConfig(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	var payload any
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的用户配置 JSON")
		return
	}
	raw, _ := json.Marshal(payload)
	_, err := s.store.DB().ExecContext(r.Context(), `
		INSERT INTO user_configs(key, value, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP
	`, key, string(raw))
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"saved": true})
}
