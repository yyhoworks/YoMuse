package site

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

// DecryptCookieCloud decrypts CryptoJS AES-CBC OpenSSL salted ciphertext from a CookieCloud server.
func DecryptCookieCloud(uuid, password, encryptedB64 string) ([]byte, error) {
	pass := md5Hex(uuid + "-" + password)
	if len(pass) > 16 {
		pass = pass[:16]
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encryptedB64))
	if err != nil || len(raw) < 16 || string(raw[:8]) != "Salted__" {
		return nil, errors.New("CookieCloud 密文格式无效")
	}
	salt := raw[8:16]
	ct := raw[16:]
	key, iv := evpBytesToKey([]byte(pass), salt, 32, 16)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	if len(ct) == 0 || len(ct)%aes.BlockSize != 0 {
		return nil, errors.New("CookieCloud 密文长度无效")
	}
	plain := make([]byte, len(ct))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, ct)
	pad := int(plain[len(plain)-1])
	if pad <= 0 || pad > aes.BlockSize || pad > len(plain) {
		return nil, errors.New("CookieCloud 解密填充失败，请检查 UUID 与密码")
	}
	return plain[:len(plain)-pad], nil
}

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func evpBytesToKey(pass, salt []byte, keyLen, ivLen int) ([]byte, []byte) {
	var d, prev []byte
	for len(d) < keyLen+ivLen {
		h := md5.New()
		h.Write(prev)
		h.Write(pass)
		h.Write(salt)
		prev = h.Sum(nil)
		d = append(d, prev...)
	}
	return d[:keyLen], d[keyLen : keyLen+ivLen]
}

func parseCookieCloudBlacklist(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r' || r == ' ' || r == '\t'
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		d := strings.ToLower(strings.TrimSpace(p))
		if d == "" {
			continue
		}
		if strings.Contains(d, "://") {
			if u, err := url.Parse(d); err == nil && u.Hostname() != "" {
				d = strings.ToLower(u.Hostname())
			}
		}
		d = strings.TrimPrefix(d, "*.")
		d = strings.TrimPrefix(d, ".")
		d = strings.TrimPrefix(d, "www.")
		if idx := strings.IndexByte(d, ':'); idx > 0 {
			d = d[:idx]
		}
		if d != "" {
			out = append(out, d)
		}
	}
	return out
}

func isCookieCloudDomainBlocked(domain string, blacklist []string) bool {
	norm := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(domain), "www."))
	if norm == "" || len(blacklist) == 0 {
		return false
	}
	for _, b := range blacklist {
		if norm == b || strings.HasSuffix(norm, "."+b) {
			return true
		}
	}
	return false
}

func applyCookieCloudAuthHeader(req *http.Request, rawHeader string) {
	trimmed := strings.TrimSpace(rawHeader)
	if trimmed == "" {
		return
	}
	if idx := strings.IndexByte(trimmed, ':'); idx > 0 {
		name := strings.TrimSpace(trimmed[:idx])
		val := strings.TrimSpace(trimmed[idx+1:])
		if name != "" && val != "" {
			req.Header.Set(name, val)
			return
		}
	}
	req.Header.Set("Authorization", trimmed)
}

// NextCookieCloudSyncRun schedules periodic CookieCloud sync when COOKIECLOUD_INTERVAL > 0 (minutes).
func (s *Service) NextCookieCloudSyncRun(ctx context.Context, now time.Time) time.Time {
	if s.store == nil {
		return time.Time{}
	}
	rawInt, ok, _ := s.store.GetSetting(ctx, "COOKIECLOUD_INTERVAL")
	if !ok {
		return time.Time{}
	}
	mins, err := strconv.Atoi(strings.Trim(strings.TrimSpace(rawInt), `"`))
	if err != nil || mins <= 0 {
		return time.Time{}
	}
	host, _, _ := s.store.GetSetting(ctx, "COOKIECLOUD_HOST")
	uuid, _, _ := s.store.GetSetting(ctx, "COOKIECLOUD_KEY")
	pass, _, _ := s.store.GetSetting(ctx, "COOKIECLOUD_PASSWORD")
	if strings.TrimSpace(host) == "" || strings.TrimSpace(uuid) == "" || pass == "" {
		return time.Time{}
	}
	if mins < 5 {
		mins = 5
	}
	if mins > 10080 {
		mins = 10080
	}
	return now.Add(time.Duration(mins) * time.Minute)
}

// SyncCookieCloud pulls and decrypts cookies from CookieCloud, honoring COOKIECLOUD_AUTH_HEADER
// and COOKIECLOUD_BLACKLIST, and persists updated site cookies.
func (s *Service) SyncCookieCloud(ctx context.Context) (synced int, skipped int, err error) {
	if s.store == nil {
		return 0, 0, errors.New("站点存储未初始化")
	}
	host, _, _ := s.store.GetSetting(ctx, "COOKIECLOUD_HOST")
	uuid, _, _ := s.store.GetSetting(ctx, "COOKIECLOUD_KEY")
	pass, _, _ := s.store.GetSetting(ctx, "COOKIECLOUD_PASSWORD")
	authHeader, _, _ := s.store.GetSetting(ctx, "COOKIECLOUD_AUTH_HEADER")
	rawBlacklist, _, _ := s.store.GetSetting(ctx, "COOKIECLOUD_BLACKLIST")
	if strings.TrimSpace(host) == "" || strings.TrimSpace(uuid) == "" || pass == "" {
		return 0, 0, errors.New("未配置 CookieCloud 地址、UUID 或密码")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(strings.TrimSpace(host), "/")+"/get/"+strings.TrimSpace(uuid), nil)
	if err != nil {
		return 0, 0, err
	}
	applyCookieCloudAuthHeader(req, authHeader)
	resp, err := s.client.Do(req)
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return 0, 0, fmt.Errorf("CookieCloud HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Encrypted string `json:"encrypted"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil || payload.Encrypted == "" {
		return 0, 0, errors.New("CookieCloud 响应异常")
	}
	plain, err := DecryptCookieCloud(strings.TrimSpace(uuid), pass, payload.Encrypted)
	if err != nil {
		return 0, 0, err
	}
	var decoded struct {
		CookieData map[string][]struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"cookie_data"`
	}
	if err := json.Unmarshal(plain, &decoded); err != nil {
		return 0, 0, errors.New("CookieCloud 解密内容 JSON 解析失败")
	}
	blacklist := parseCookieCloudBlacklist(rawBlacklist)
	sites, listErr := s.List(ctx)
	if listErr != nil {
		return 0, 0, fmt.Errorf("读取站点列表失败: %w", listErr)
	}
	for _, st := range sites {
		if st.Domain == "" {
			continue
		}
		if isCookieCloudDomainBlocked(st.Domain, blacklist) {
			skipped++
			continue
		}
		if cookies, ok := decoded.CookieData[st.Domain]; ok && len(cookies) > 0 {
			pairs := make([]string, 0, len(cookies))
			for _, c := range cookies {
				pairs = append(pairs, c.Name+"="+c.Value)
			}
			if werr := s.store.SetSetting(ctx, "SITE_COOKIE_"+string(st.ID), strings.Join(pairs, "; ")); werr != nil {
				return synced, skipped, fmt.Errorf("写入站点 %s Cookie 失败: %w", st.Domain, werr)
			}
			synced++
		}
	}
	return synced, skipped, nil
}

func (s *Service) handleCookieCloud(w http.ResponseWriter, r *http.Request) {
	synced, skipped, err := s.SyncCookieCloud(r.Context())
	if err != nil {
		status := http.StatusBadGateway
		if strings.Contains(err.Error(), "未配置") || strings.Contains(err.Error(), "密文") || strings.Contains(err.Error(), "解析失败") {
			status = http.StatusBadRequest
		}
		httpx.Fail(w, status, err.Error())
		return
	}
	msg := fmt.Sprintf("CookieCloud 同步完成，更新 %d 个站点", synced)
	if skipped > 0 {
		msg = fmt.Sprintf("CookieCloud 同步完成，更新 %d 个站点（黑名单跳过 %d 个）", synced, skipped)
	}
	httpx.OKMessage(w, msg, map[string]any{"synced": synced, "skipped": skipped})
}
