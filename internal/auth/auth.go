package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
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

	"github.com/yyhoworks/YoMovie/internal/store"
)

const (
	settingAdminUser     = "ADMIN_USER"
	settingAdminPassHash = "ADMIN_PASSWORD_HASH"
	tokenTTL             = 30 * 24 * time.Hour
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
	user := strings.TrimSpace(os.Getenv("YOMOVIE_ADMIN_USER"))
	if user == "" {
		user = "admin"
	}
	pass := os.Getenv("YOMOVIE_ADMIN_PASSWORD")
	if pass == "" {
		buf := make([]byte, 12)
		_, _ = rand.Read(buf)
		pass = hex.EncodeToString(buf)
		s.bootstrap = pass
	}
	if err := s.store.SetSetting(ctx, settingAdminUser, user); err != nil {
		return err
	}
	return s.store.SetSetting(ctx, settingAdminPassHash, hashPassword(pass))
}

func hashPassword(pass string) string {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	sum := sha256.Sum256(append(salt, []byte(pass)...))
	return hex.EncodeToString(salt) + "$" + hex.EncodeToString(sum[:])
}

func verifyPassword(stored, pass string) bool {
	parts := strings.SplitN(stored, "$", 2)
	if len(parts) != 2 {
		return false
	}
	salt, err := hex.DecodeString(parts[0])
	if err != nil {
		return false
	}
	want, err := hex.DecodeString(parts[1])
	if err != nil {
		return false
	}
	got := sha256.Sum256(append(salt, []byte(pass)...))
	return hmac.Equal(got[:], want)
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
			p == "/api/v1/system/global" ||
			strings.HasPrefix(p, "/api/v1/system/img/") {
			next.ServeHTTP(w, r)
			return
		}
		tok := extractBearer(r)
		if _, err := s.VerifyToken(tok); err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"detail": "认证已失效，请重新登录"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func extractBearer(r *http.Request) string {
	authz := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(authz), "bearer ") {
		return strings.TrimSpace(authz[7:])
	}
	if q := strings.TrimSpace(r.URL.Query().Get("token")); q != "" {
		return q
	}
	return ""
}

// RegisterRoutes mounts login, current user, and user UI config endpoints.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/login/access-token", s.handleLogin)
	mux.HandleFunc("GET /api/v1/user/current", s.handleCurrentUser)
	mux.HandleFunc("GET /api/v1/user/config/{key}", s.handleGetUserConfig)
	mux.HandleFunc("POST /api/v1/user/config/{key}", s.handleSetUserConfig)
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
	var username, password string
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	switch {
	case strings.Contains(ct, "application/json"):
		var body struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		username, password = body.Username, body.Password
	case strings.Contains(ct, "multipart/form-data"):
		_ = r.ParseMultipartForm(1 << 20)
		username, password = r.FormValue("username"), r.FormValue("password")
	default:
		_ = r.ParseForm()
		username, password = r.FormValue("username"), r.FormValue("password")
	}

	wantUser, _, _ := s.store.GetSetting(r.Context(), settingAdminUser)
	wantHash, _, _ := s.store.GetSetting(r.Context(), settingAdminPassHash)
	if username == "" || username != wantUser || !verifyPassword(wantHash, password) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"detail": "用户名或密码错误"})
		return
	}
	tok := s.IssueToken(wantUser)
	writeJSON(w, http.StatusOK, map[string]any{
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
	writeJSON(w, http.StatusOK, map[string]any{
		"id":           1,
		"name":         user,
		"is_active":    true,
		"is_superuser": true,
		"avatar":       "",
		"level":        2,
		"permissions":  defaultPermissions(),
	})
}

func (s *Service) handleGetUserConfig(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	var raw string
	err := s.store.DB().QueryRowContext(r.Context(), `SELECT value FROM user_configs WHERE key = ?`, key).Scan(&raw)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"value": nil}})
		return
	}
	var val any
	if json.Unmarshal([]byte(raw), &val) != nil {
		val = raw
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": map[string]any{"value": val}})
}

func (s *Service) handleSetUserConfig(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	var payload any
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "无效的用户配置 JSON"})
		return
	}
	raw, _ := json.Marshal(payload)
	_, err := s.store.DB().ExecContext(r.Context(), `
		INSERT INTO user_configs(key, value, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP
	`, key, string(raw))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
