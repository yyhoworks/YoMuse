package site

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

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
	return fmt.Sprintf("%x", sum)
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

func (s *Service) handleCookieCloud(w http.ResponseWriter, r *http.Request) {
	host, _, _ := s.store.GetSetting(r.Context(), "COOKIECLOUD_HOST")
	uuid, _, _ := s.store.GetSetting(r.Context(), "COOKIECLOUD_KEY")
	pass, _, _ := s.store.GetSetting(r.Context(), "COOKIECLOUD_PASSWORD")
	if strings.TrimSpace(host) == "" || strings.TrimSpace(uuid) == "" || pass == "" {
		httpx.Fail(w, http.StatusBadRequest, "未配置 CookieCloud 地址、UUID 或密码")
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, strings.TrimRight(strings.TrimSpace(host), "/")+"/get/"+strings.TrimSpace(uuid), nil)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	resp, err := s.client.Do(req)
	if err != nil {
		httpx.Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	defer resp.Body.Close()
	var payload struct {
		Encrypted string `json:"encrypted"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil || payload.Encrypted == "" {
		httpx.Fail(w, http.StatusBadGateway, "CookieCloud 响应异常")
		return
	}
	plain, err := DecryptCookieCloud(strings.TrimSpace(uuid), pass, payload.Encrypted)
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	var decoded struct {
		CookieData map[string][]struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"cookie_data"`
	}
	if err := json.Unmarshal(plain, &decoded); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "CookieCloud 解密内容 JSON 解析失败")
		return
	}
	sites, _ := s.List(r.Context())
	synced := 0
	for _, st := range sites {
		if st.Domain == "" {
			continue
		}
		if cookies, ok := decoded.CookieData[st.Domain]; ok && len(cookies) > 0 {
			pairs := make([]string, 0, len(cookies))
			for _, c := range cookies {
				pairs = append(pairs, c.Name+"="+c.Value)
			}
			_ = s.store.SetSetting(r.Context(), "SITE_COOKIE_"+string(st.ID), strings.Join(pairs, "; "))
			synced++
		}
	}
	httpx.OKMessage(w, fmt.Sprintf("CookieCloud 同步完成，更新 %d 个站点", synced), map[string]any{"synced": synced})
}
