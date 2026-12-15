package playback

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Signature computes the YoLink-compatible HMAC-SHA256 play signature for media id.
func Signature(playKey []byte, id string) string {
	h := hmac.New(sha256.New, playKey)
	h.Write([]byte(id))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

// VerifySignature checks a query signature in constant time.
func VerifySignature(playKey []byte, id, sig string) bool {
	if len(playKey) == 0 || id == "" || sig == "" {
		return false
	}
	return hmac.Equal([]byte(sig), []byte(Signature(playKey, id)))
}

// MediaID derives the deterministic YoLink-compatible media ID for an account file.
func MediaID(accountID, provider, drive, remoteID string) string {
	h := sha256.Sum256([]byte(strings.Join([]string{accountID, provider, drive, remoteID}, "\x00")))
	return hex.EncodeToString(h[:16])
}

// PlayURL builds the signed STRM playback URL inheriting YoLink's /play/{id}?k={sig} format.
func PlayURL(baseURL, id string, playKey []byte) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	return fmt.Sprintf("%s/play/%s?k=%s", base, id, Signature(playKey, id))
}

// LoadOrCreateKey reads a 32-byte play.key file or atomically generates one if absent.
func LoadOrCreateKey(path string) ([]byte, error) {
	if b, err := os.ReadFile(path); err == nil && len(b) == 32 {
		return b, nil
	} else if err == nil {
		return nil, fmt.Errorf("playback: invalid key length in %s: %d", filepath.Base(path), len(b))
	} else if !os.IsNotExist(err) {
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
