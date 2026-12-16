package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/yyhoworks/YoMuse/internal/httpx"
	"github.com/yyhoworks/YoMuse/internal/store"
)

func decodeUserPermissions(u store.User) map[string]any {
	var m map[string]any
	if json.Unmarshal([]byte(u.PermissionsJSON), &m) == nil && len(m) > 0 {
		if u.IsSuperuser {
			m["admin"] = true
			m["manage"] = true
		}
		return m
	}
	return defaultPermissions(u.IsSuperuser)
}

func decodeUserSettings(u store.User) map[string]any {
	var m map[string]any
	if json.Unmarshal([]byte(u.SettingsJSON), &m) == nil && m != nil {
		return m
	}
	return map[string]any{}
}

func toUserDTO(u store.User) map[string]any {
	settings := decodeUserSettings(u)
	nickname, _ := settings["nickname"].(string)
	level := 1
	if u.IsSuperuser {
		level = 2
	}
	return map[string]any{
		"id":           u.ID,
		"name":         u.Name,
		"email":        u.Email,
		"nickname":     nickname,
		"is_active":    u.IsActive,
		"is_superuser": u.IsSuperuser,
		"avatar":       u.Avatar,
		"is_otp":       u.IsOTP,
		"level":        level,
		"permissions":  decodeUserPermissions(u),
		"settings":     settings,
	}
}

func (s *Service) currentActor(r *http.Request) (store.User, bool) {
	if uid := UserIDFromContext(r.Context()); uid > 0 {
		if u, ok, err := s.store.GetUserByID(r.Context(), uid); err == nil && ok {
			return u, true
		}
		return store.User{}, false
	}
	name := UserFromContext(r.Context())
	if name == "" {
		if users, err := s.store.ListUsers(r.Context()); err == nil && len(users) > 0 {
			return users[0], true
		}
		return store.User{}, false
	}
	u, ok, err := s.store.GetUserByName(r.Context(), name)
	if err != nil || !ok {
		return store.User{}, false
	}
	return u, true
}

func (s *Service) handleCurrentUser(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentActor(r)
	if !ok {
		httpx.Fail(w, http.StatusUnauthorized, "当前用户不存在")
		return
	}
	httpx.OK(w, toUserDTO(u))
}

func (s *Service) handleUpdateCurrentUser(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentActor(r)
	if !ok {
		httpx.Fail(w, http.StatusUnauthorized, "当前用户不存在")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxProfileBodyBytes)
	var body struct {
		Email    *string        `json:"email"`
		Avatar   *string        `json:"avatar"`
		Password string         `json:"password"`
		Settings map[string]any `json:"settings"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的用户更新请求")
		return
	}
	email := u.Email
	if body.Email != nil {
		email = strings.TrimSpace(*body.Email)
	}
	avatar := u.Avatar
	if body.Avatar != nil {
		avatar = *body.Avatar
	}
	settingsJSON := u.SettingsJSON
	if body.Settings != nil {
		merged := decodeUserSettings(u)
		for k, v := range body.Settings {
			merged[k] = v
		}
		if raw, err := json.Marshal(merged); err == nil {
			settingsJSON = string(raw)
		}
	}
	var newHash string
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
		newHash = h
	}
	saved, err := s.store.UpdateUserProfile(r.Context(), u.ID, email, avatar, newHash, settingsJSON)
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Re-issue cookie if password changed so this active session stays valid while old sessions are revoked.
	if newHash != "" {
		tok := s.IssueTokenForUser(saved)
		http.SetCookie(w, &http.Cookie{
			Name:     "yomuse_token",
			Value:    tok,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   int(tokenTTL.Seconds()),
		})
	}
	httpx.OKMessage(w, "账号信息已更新", toUserDTO(saved))
}

func (s *Service) handleListUsers(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.currentActor(r)
	if !ok || !actor.IsSuperuser {
		httpx.Fail(w, http.StatusForbidden, "仅管理员可查看用户列表")
		return
	}
	users, err := s.store.ListUsers(r.Context())
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]map[string]any, 0, len(users))
	for _, u := range users {
		out = append(out, toUserDTO(u))
	}
	httpx.OK(w, out)
}

func (s *Service) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.currentActor(r)
	if !ok || !actor.IsSuperuser {
		httpx.Fail(w, http.StatusForbidden, "仅管理员可创建用户")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxProfileBodyBytes)
	var body struct {
		Name        string         `json:"name"`
		Email       string         `json:"email"`
		Password    string         `json:"password"`
		Avatar      string         `json:"avatar"`
		IsActive    *bool          `json:"is_active"`
		IsSuperuser bool           `json:"is_superuser"`
		Permissions map[string]any `json:"permissions"`
		Settings    map[string]any `json:"settings"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的用户创建请求")
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		httpx.Fail(w, http.StatusBadRequest, "用户名不能为空")
		return
	}
	if len(body.Password) < 6 {
		httpx.Fail(w, http.StatusBadRequest, "密码长度至少 6 位")
		return
	}
	if _, exists, _ := s.store.GetUserByName(r.Context(), name); exists {
		httpx.Fail(w, http.StatusBadRequest, "用户名已存在")
		return
	}
	h, err := hashPassword(body.Password)
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	active := true
	if body.IsActive != nil {
		active = *body.IsActive
	}
	perms := body.Permissions
	if len(perms) == 0 {
		perms = defaultPermissions(body.IsSuperuser)
	}
	permsRaw, _ := json.Marshal(perms)
	settingsRaw, _ := json.Marshal(body.Settings)
	if body.Settings == nil {
		settingsRaw = []byte("{}")
	}
	saved, err := s.store.UpsertUser(r.Context(), store.User{
		Name:            name,
		Email:           strings.TrimSpace(body.Email),
		HashedPassword:  h,
		IsActive:        active,
		IsSuperuser:     body.IsSuperuser,
		Avatar:          body.Avatar,
		PermissionsJSON: string(permsRaw),
		SettingsJSON:    string(settingsRaw),
	})
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OKMessage(w, "用户创建成功", toUserDTO(saved))
}

func (s *Service) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.currentActor(r)
	if !ok || !actor.IsSuperuser {
		httpx.Fail(w, http.StatusForbidden, "仅管理员可修改用户")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxProfileBodyBytes)
	var body struct {
		ID          int64          `json:"id"`
		Name        string         `json:"name"`
		Email       *string        `json:"email"`
		Password    string         `json:"password"`
		Avatar      *string        `json:"avatar"`
		IsActive    *bool          `json:"is_active"`
		IsSuperuser *bool          `json:"is_superuser"`
		Permissions map[string]any `json:"permissions"`
		Settings    map[string]any `json:"settings"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的用户更新请求")
		return
	}
	var target store.User
	var found bool
	if body.ID > 0 {
		target, found, _ = s.store.GetUserByID(r.Context(), body.ID)
	}
	if !found && strings.TrimSpace(body.Name) != "" {
		target, found, _ = s.store.GetUserByName(r.Context(), body.Name)
	}
	if !found {
		httpx.Fail(w, http.StatusNotFound, "用户不存在")
		return
	}
	if strings.TrimSpace(body.Name) != "" {
		target.Name = strings.TrimSpace(body.Name)
	}
	if body.Email != nil {
		target.Email = strings.TrimSpace(*body.Email)
	}
	if body.Avatar != nil {
		target.Avatar = *body.Avatar
	}
	if body.IsActive != nil {
		target.IsActive = *body.IsActive
	}
	if body.IsSuperuser != nil {
		target.IsSuperuser = *body.IsSuperuser
	}
	if body.Permissions != nil {
		if raw, err := json.Marshal(body.Permissions); err == nil {
			target.PermissionsJSON = string(raw)
		}
	}
	if body.Settings != nil {
		merged := decodeUserSettings(target)
		for k, v := range body.Settings {
			merged[k] = v
		}
		if raw, err := json.Marshal(merged); err == nil {
			target.SettingsJSON = string(raw)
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
		target.HashedPassword = h
	} else {
		target.HashedPassword = ""
	}
	saved, err := s.store.UpdateUserByID(r.Context(), target)
	if err != nil {
		if errors.Is(err, store.ErrLastActiveSuperuser) {
			httpx.Fail(w, http.StatusBadRequest, err.Error())
			return
		}
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OKMessage(w, "用户已更新", toUserDTO(saved))
}

func (s *Service) deleteUserGuard(w http.ResponseWriter, r *http.Request, target store.User) bool {
	actor, ok := s.currentActor(r)
	if !ok || !actor.IsSuperuser {
		httpx.Fail(w, http.StatusForbidden, "仅管理员可删除用户")
		return false
	}
	if target.ID == actor.ID {
		httpx.Fail(w, http.StatusBadRequest, "不能删除当前登录账号")
		return false
	}
	return true
}

func (s *Service) handleDeleteUserByID(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		httpx.Fail(w, http.StatusBadRequest, "无效的用户 ID")
		return
	}
	target, found, _ := s.store.GetUserByID(r.Context(), id)
	if !found {
		httpx.Fail(w, http.StatusNotFound, "用户不存在")
		return
	}
	if !s.deleteUserGuard(w, r, target) {
		return
	}
	if err := s.store.DeleteUserByID(r.Context(), target.ID); err != nil {
		if errors.Is(err, store.ErrLastActiveSuperuser) {
			httpx.Fail(w, http.StatusBadRequest, err.Error())
			return
		}
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OKMessage(w, "用户已删除", map[string]any{"deleted": true})
}

func (s *Service) handleDeleteUserByName(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PathValue("name"))
	target, found, _ := s.store.GetUserByName(r.Context(), name)
	if !found {
		httpx.Fail(w, http.StatusNotFound, "用户不存在")
		return
	}
	if !s.deleteUserGuard(w, r, target) {
		return
	}
	if err := s.store.DeleteUserByName(r.Context(), target.Name); err != nil {
		if errors.Is(err, store.ErrLastActiveSuperuser) {
			httpx.Fail(w, http.StatusBadRequest, err.Error())
			return
		}
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OKMessage(w, "用户已删除", map[string]any{"deleted": true})
}

func isValidUserConfigKey(key string) bool {
	k := strings.TrimSpace(key)
	return k != "" && !strings.Contains(k, ":") && len(k) <= 128
}

func (s *Service) handleGetUserConfig(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.PathValue("key"))
	if !isValidUserConfigKey(key) {
		httpx.Fail(w, http.StatusBadRequest, "无效的配置键名")
		return
	}
	actor, ok := s.currentActor(r)
	if !ok {
		httpx.Fail(w, http.StatusUnauthorized, "当前用户不存在")
		return
	}
	var raw string
	err := s.store.DB().QueryRowContext(r.Context(), `SELECT value FROM user_configs WHERE key = ?`, fmt.Sprintf("uid:%d:%s", actor.ID, key)).Scan(&raw)
	if err != nil {
		// Read-only fallback to MP3-migrated username-scoped key for this same authenticated user.
		err = s.store.DB().QueryRowContext(r.Context(), `SELECT value FROM user_configs WHERE key = ?`, "u:"+actor.Name+":"+key).Scan(&raw)
	}
	if err != nil && actor.IsSuperuser {
		// Legacy single-admin bare key fallback is restricted to superusers and non-namespaced keys.
		err = s.store.DB().QueryRowContext(r.Context(), `SELECT value FROM user_configs WHERE key = ?`, key).Scan(&raw)
	}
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
	key := strings.TrimSpace(r.PathValue("key"))
	if !isValidUserConfigKey(key) {
		httpx.Fail(w, http.StatusBadRequest, "无效的配置键名")
		return
	}
	actor, ok := s.currentActor(r)
	if !ok {
		httpx.Fail(w, http.StatusUnauthorized, "当前用户不存在")
		return
	}
	var payload any
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的用户配置 JSON")
		return
	}
	raw, _ := json.Marshal(payload)
	storageKey := fmt.Sprintf("uid:%d:%s", actor.ID, key)
	_, err := s.store.DB().ExecContext(r.Context(), `
		INSERT INTO user_configs(key, value, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP
	`, storageKey, string(raw))
	if err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, map[string]any{"saved": true})
}
