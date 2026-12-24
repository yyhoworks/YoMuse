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
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/crypto/scrypt"

	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/store"
)

const (
	settingAdminUser     = "ADMIN_USER"
	settingAdminPassHash = "ADMIN_PASSWORD_HASH"
	tokenTTL             = 30 * 24 * time.Hour
	maxLoginBodyBytes    = 64 << 10
	maxProfileBodyBytes  = 2 << 20 // 2 MiB to accommodate 800KB base64 avatars
)

type ctxKey string

const (
	ctxUserKey      ctxKey = "yomuse_user"
	ctxUserIDKey    ctxKey = "yomuse_user_id"
	ctxSuperuserKey ctxKey = "yomuse_superuser"
)

// UserFromContext returns the authenticated username injected by Middleware.
func UserFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(ctxUserKey).(string); ok {
		return v
	}
	return ""
}

// UserIDFromContext returns the authenticated user's immutable numeric ID injected by Middleware.
func UserIDFromContext(ctx context.Context) int64 {
	if v, ok := ctx.Value(ctxUserIDKey).(int64); ok {
		return v
	}
	return 0
}

// IsSuperuserFromContext reports whether the authenticated user has superuser privileges.
func IsSuperuserFromContext(ctx context.Context) bool {
	v, _ := ctx.Value(ctxSuperuserKey).(bool)
	return v
}

// Service manages multi-user authentication (scrypt + MP3 bcrypt) and per-user UI config persistence.
type Service struct {
	store                 *store.Store
	tokenKey              []byte
	bootstrap             string // one-time generated password (only populated on first init without env)
	limiter               *loginRateLimiter
	scriptWebhookVerifier func(r *http.Request, scriptID string) bool
}

// SetScriptWebhookVerifier wires per-script webhook token verification for /api/v1/toolbox/scripts/{id}/hook.
func (s *Service) SetScriptWebhookVerifier(fn func(r *http.Request, scriptID string) bool) {
	s.scriptWebhookVerifier = fn
}

type tokenClaims struct {
	JTI string `json:"jti,omitempty"`
	UID int64  `json:"uid,omitempty"`
	Sub string `json:"sub"`
	Ver string `json:"ver,omitempty"`
	Exp int64  `json:"exp"`
}

func newTokenJTI() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func tokenRevocationID(rawToken string, c tokenClaims) string {
	if strings.TrimSpace(c.JTI) != "" {
		return strings.TrimSpace(c.JTI)
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(rawToken)))
	return "sha:" + hex.EncodeToString(sum[:16])
}

func passwordVersion(hash string) string {
	sum := sha256.Sum256([]byte(hash))
	return hex.EncodeToString(sum[:8])
}

// New initializes auth with a persisted HMAC signing key and ensures at least one admin user exists.
func New(ctx context.Context, st *store.Store) (*Service, error) {
	key, err := loadOrCreateKey(filepath.Join(st.DataDir(), "auth.key"))
	if err != nil {
		return nil, fmt.Errorf("auth: load key: %w", err)
	}
	svc := &Service{store: st, tokenKey: key, limiter: newLoginRateLimiter()}
	if err := svc.ensureAdmin(ctx); err != nil {
		return nil, err
	}
	return svc, nil
}

// BootstrapPassword returns the generated first-run password if no password existed yet.
func (s *Service) BootstrapPassword() string { return s.bootstrap }

func (s *Service) ensureAdmin(ctx context.Context) error {
	n, err := s.store.CountUsers(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}

	// Upgrade legacy single-admin settings into the users table seamlessly.
	if legacyHash, ok, err := s.store.GetSetting(ctx, settingAdminPassHash); err != nil {
		return err
	} else if ok && strings.TrimSpace(legacyHash) != "" {
		legacyUser, _, _ := s.store.GetSetting(ctx, settingAdminUser)
		if strings.TrimSpace(legacyUser) == "" {
			legacyUser = "admin"
		}
		permsRaw, _ := json.Marshal(defaultPermissions(true))
		_, err := s.store.UpsertUser(ctx, store.User{
			Name:            strings.TrimSpace(legacyUser),
			HashedPassword:  strings.TrimSpace(legacyHash),
			IsActive:        true,
			IsSuperuser:     true,
			PermissionsJSON: string(permsRaw),
			SettingsJSON:    "{}",
		})
		return err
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
	h, err := hashPassword(pass)
	if err != nil {
		return err
	}
	permsRaw, _ := json.Marshal(defaultPermissions(true))
	_, err = s.store.UpsertUser(ctx, store.User{
		Name:            user,
		HashedPassword:  h,
		IsActive:        true,
		IsSuperuser:     true,
		PermissionsJSON: string(permsRaw),
		SettingsJSON:    "{}",
	})
	return err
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
	if strings.HasPrefix(stored, "$2a$") || strings.HasPrefix(stored, "$2b$") || strings.HasPrefix(stored, "$2y$") {
		return bcrypt.CompareHashAndPassword([]byte(stored), []byte(pass)) == nil, false
	}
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

// IssueTokenForUser signs an HMAC-SHA256 bearer token bound to immutable user ID and password hash version.
func (s *Service) IssueTokenForUser(u store.User) string {
	claims, _ := json.Marshal(tokenClaims{
		JTI: newTokenJTI(),
		UID: u.ID,
		Sub: u.Name,
		Ver: passwordVersion(u.HashedPassword),
		Exp: time.Now().Add(tokenTTL).Unix(),
	})
	payload := base64.RawURLEncoding.EncodeToString(claims)
	mac := hmac.New(sha256.New, s.tokenKey)
	mac.Write([]byte(payload))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return payload + "." + sig
}

// IssueToken signs an HMAC-SHA256 bearer token for username (binds UID/Ver if user exists in store).
func (s *Service) IssueToken(username string) string {
	if s.store != nil {
		if u, ok, err := s.store.GetUserByName(context.Background(), username); err == nil && ok {
			return s.IssueTokenForUser(u)
		}
	}
	claims, _ := json.Marshal(tokenClaims{JTI: newTokenJTI(), Sub: username, Exp: time.Now().Add(tokenTTL).Unix()})
	payload := base64.RawURLEncoding.EncodeToString(claims)
	mac := hmac.New(sha256.New, s.tokenKey)
	mac.Write([]byte(payload))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return payload + "." + sig
}

// VerifyClaims checks signature and expiration, returning parsed tokenClaims.
func (s *Service) VerifyClaims(token string) (tokenClaims, error) {
	parts := strings.SplitN(strings.TrimSpace(token), ".", 2)
	if len(parts) != 2 {
		return tokenClaims{}, errors.New("invalid token format")
	}
	mac := hmac.New(sha256.New, s.tokenKey)
	mac.Write([]byte(parts[0]))
	wantSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(parts[1]), []byte(wantSig)) {
		return tokenClaims{}, errors.New("invalid token signature")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return tokenClaims{}, err
	}
	var c tokenClaims
	if err := json.Unmarshal(raw, &c); err != nil {
		return tokenClaims{}, err
	}
	if (c.UID <= 0 && c.Sub == "") || time.Now().Unix() > c.Exp {
		return tokenClaims{}, errors.New("token expired")
	}
	return c, nil
}

// VerifyToken checks signature and expiration, returning the subject username.
func (s *Service) VerifyToken(token string) (string, error) {
	c, err := s.VerifyClaims(token)
	if err != nil {
		return "", err
	}
	return c.Sub, nil
}

// RegisterRoutes mounts login, current user, multi-user CRUD, and user-config routes.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/login/initialization", s.handleInitializationStatus)
	mux.HandleFunc("POST /api/v1/login/access-token", s.handleLogin)
	mux.HandleFunc("POST /api/v1/login/logout", s.handleLogout)
	mux.HandleFunc("GET /api/v1/auth/providers", s.handleAuthProviders)
	mux.HandleFunc("GET /api/v1/user/current", s.handleCurrentUser)
	mux.HandleFunc("PUT /api/v1/user/current", s.handleUpdateCurrentUser)
	mux.HandleFunc("GET /api/v1/user/{$}", s.handleListUsers)
	mux.HandleFunc("GET /api/v1/user", s.handleListUsers)
	mux.HandleFunc("POST /api/v1/user/{$}", s.handleCreateUser)
	mux.HandleFunc("POST /api/v1/user", s.handleCreateUser)
	mux.HandleFunc("PUT /api/v1/user/{$}", s.handleUpdateUser)
	mux.HandleFunc("PUT /api/v1/user", s.handleUpdateUser)
	mux.HandleFunc("DELETE /api/v1/user/id/{id}", s.handleDeleteUserByID)
	mux.HandleFunc("DELETE /api/v1/user/name/{name}", s.handleDeleteUserByName)
	mux.HandleFunc("GET /api/v1/user/config/{key}", s.handleGetUserConfig)
	mux.HandleFunc("POST /api/v1/user/config/{key}", s.handleSetUserConfig)
}

func (s *Service) handleInitializationStatus(w http.ResponseWriter, r *http.Request) {
	initialized := true
	if s.store != nil {
		if n, err := s.store.CountUsers(r.Context()); err == nil {
			initialized = n > 0
		}
	}
	httpx.OK(w, map[string]any{
		"initialized":         initialized,
		"configured_username": nil,
	})
}

func (s *Service) handleAuthProviders(w http.ResponseWriter, _ *http.Request) {
	httpx.OK(w, []any{})
}

func (s *Service) handleLogout(w http.ResponseWriter, r *http.Request) {
	if s.store != nil {
		if tok := extractBearer(r); tok != "" {
			if claims, err := s.VerifyClaims(tok); err == nil {
				_ = s.store.RevokeToken(r.Context(), tokenRevocationID(tok, claims), claims.Exp, time.Now().Unix())
			}
		}
	}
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

func defaultPermissions(super bool) map[string]any {
	return map[string]any{
		"discovery": true,
		"search":    true,
		"subscribe": true,
		"manage":    super,
		"admin":     super,
		"features": map[string]bool{
			"discovery": true,
			"search":    true,
			"subscribe": true,
			"manage":    super,
			"admin":     super,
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

	username = strings.TrimSpace(username)
	ip := clientIP(r)
	lowerUser := strings.ToLower(username)
	var limitKeys []rateKey
	if lowerUser != "" {
		limitKeys = append(limitKeys,
			rateKey{key: "pair:" + ip + ":" + lowerUser, threshold: loginMaxFailures},
			rateKey{key: "user:" + lowerUser, threshold: loginMaxUserFailures},
			rateKey{key: "ip:" + ip, threshold: loginMaxIPSprayFailures},
		)
	} else {
		limitKeys = append(limitKeys, rateKey{key: "ip:" + ip, threshold: loginMaxFailures})
	}
	if allowed, wait := s.limiter.Allow(limitKeys...); !allowed {
		secs := int(wait.Seconds()) + 1
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		httpx.RawJSON(w, http.StatusTooManyRequests, map[string]any{"detail": fmt.Sprintf("登录失败次数过多，请在 %d 秒后重试", secs)})
		return
	}

	u, found, err := s.store.GetUserByName(r.Context(), username)
	if err != nil || !found || !u.IsActive {
		s.limiter.RecordFailure(limitKeys...)
		httpx.RawJSON(w, http.StatusUnauthorized, map[string]any{"detail": "用户名或密码错误"})
		return
	}
	ok, needsRehash := verifyPassword(u.HashedPassword, password)
	if !ok {
		s.limiter.RecordFailure(limitKeys...)
		httpx.RawJSON(w, http.StatusUnauthorized, map[string]any{"detail": "用户名或密码错误"})
		return
	}
	if lowerUser != "" {
		// Reset the user's own buckets on success without clearing global IP spray counter.
		s.limiter.Reset(
			rateKey{key: "pair:" + ip + ":" + lowerUser},
			rateKey{key: "user:" + lowerUser},
		)
	} else {
		s.limiter.Reset(limitKeys...)
	}
	if needsRehash {
		if upgraded, herr := hashPassword(password); herr == nil {
			u.HashedPassword = upgraded
			_, _ = s.store.UpdateUserByID(r.Context(), u)
		}
	}

	tok := s.IssueTokenForUser(u)
	http.SetCookie(w, &http.Cookie{
		Name:     "yomuse_token",
		Value:    tok,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(tokenTTL.Seconds()),
	})
	level := 1
	if u.IsSuperuser {
		level = 2
	}
	// Login uses frontend pluginApi (raw response mode), keeping exact OAuth2 payload.
	httpx.RawJSON(w, http.StatusOK, map[string]any{
		"access_token": tok,
		"token_type":   "bearer",
		"super_user":   u.IsSuperuser,
		"user_id":      u.ID,
		"user_name":    u.Name,
		"avatar":       u.Avatar,
		"level":        level,
		"permissions":  decodeUserPermissions(u),
	})
}
