package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
)

const encryptedSettingPrefix = "enc:v1:"

// isSensitiveSettingKey identifies settings keys whose values hold credentials, API keys, or cookies
// and must be encrypted at rest in SQLite. Plaintext legacy rows remain transparently readable.
func isSensitiveSettingKey(key string) bool {
	k := strings.TrimSpace(key)
	if k == "" {
		return false
	}
	if strings.HasPrefix(k, "site_meta:") || strings.HasPrefix(k, "ToolScriptConfig:") || strings.HasPrefix(k, "ToolScriptWebhookToken:") {
		return true
	}
	switch k {
	case "Downloaders", "MediaServers", "Notifications", "MediaServerAccountBindings",
		"QB_PASSWORD", "EMBY_API_KEY", "TMDB_API_KEY", "PROWLARR_API_KEY",
		"OPENAI_API_KEY", "LLM_API_KEY", "WEBHOOK_SECRET", "EMBY_WEBHOOK_SECRET",
		"GITHUB_TOKEN", "TELEGRAM_TOKEN", "WECHAT_CORPSECRET", "COOKIECLOUD_PASSWORD":
		return true
	}
	upper := strings.ToUpper(k)
	for _, marker := range []string{"PASSWORD", "SECRET", "API_KEY", "APIKEY", "TOKEN", "COOKIE"} {
		if strings.Contains(upper, marker) {
			return true
		}
	}
	return false
}

func (s *Store) sealSettingValue(key, plain string) (string, error) {
	return sealSettingWithKey(s.secretKey, key, plain)
}

func sealSettingWithKey(secretKey []byte, key, plain string) (string, error) {
	if plain == "" || len(secretKey) != 32 || !isSensitiveSettingKey(key) {
		return plain, nil
	}
	if strings.HasPrefix(plain, encryptedSettingPrefix) {
		return plain, nil
	}
	block, err := aes.NewCipher(secretKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plain), []byte(key))
	return encryptedSettingPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// sealLegacySensitiveSettings idempotently encrypts any pre-existing plaintext sensitive rows in settings.
func sealLegacySensitiveSettings(ctx context.Context, db *sql.DB, secretKey []byte) error {
	if len(secretKey) != 32 {
		return nil
	}
	rows, err := db.QueryContext(ctx, `SELECT key, value FROM settings WHERE value != ''`)
	if err != nil {
		return err
	}
	type pending struct {
		key    string
		sealed string
	}
	var updates []pending
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			_ = rows.Close()
			return err
		}
		if !isSensitiveSettingKey(k) || strings.HasPrefix(v, encryptedSettingPrefix) {
			continue
		}
		sealed, err := sealSettingWithKey(secretKey, k, v)
		if err != nil {
			_ = rows.Close()
			return err
		}
		updates = append(updates, pending{key: k, sealed: sealed})
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	// Close cursor before opening write tx on single-connection SQLite pool.
	if err := rows.Close(); err != nil {
		return err
	}
	if len(updates) == 0 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, u := range updates {
		if _, err := tx.ExecContext(ctx, `UPDATE settings SET value = ?, updated_at = CURRENT_TIMESTAMP WHERE key = ?`, u.sealed, u.key); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) openSettingValue(key, stored string) (string, error) {
	if !strings.HasPrefix(stored, encryptedSettingPrefix) {
		// Backward-compatible passthrough for legacy plaintext rows written before v0.2.7.
		return stored, nil
	}
	if len(s.secretKey) != 32 {
		return "", errors.New("store: missing secret key to decrypt setting")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, encryptedSettingPrefix))
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(s.secretKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("store: corrupted encrypted setting")
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], []byte(key))
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
