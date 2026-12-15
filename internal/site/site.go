package site

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/yyhoworks/YoMovie/internal/store"
)

// Site describes a configured PT/indexer site (Prowlarr, direct RSS, or thin generic NexusPHP).
type Site struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Domain     string  `json:"domain,omitempty"`
	URL        string  `json:"url,omitempty"`
	Kind       string  `json:"kind"` // "prowlarr" | "rss" | "nexusphp"
	RSSURL     string  `json:"rss"`
	Cookie     string  `json:"cookie,omitempty"`
	HRHours    int     `json:"hr_hours"`
	MinRatio   float64 `json:"min_ratio"`
	IsActive   bool    `json:"is_active"`
	SignInNote string  `json:"signin_note,omitempty"`
}

// SiteStat holds lightweight NexusPHP traffic statistics (replacing SiteStatistic plugin).
type SiteStat struct {
	SiteID   string `json:"site_id"`
	SiteName string `json:"site_name"`
	Uploaded string `json:"uploaded"`
	Download string `json:"download"`
	Ratio    string `json:"ratio"`
	Bonus    string `json:"bonus"`
	SignedIn bool   `json:"signed_in"`
	Checked  int64  `json:"checked"`
}

// Service manages sites, CookieCloud sync, and thin generic NexusPHP signin/stats (ZERO OCR/Playwright).
type Service struct {
	store  *store.Store
	client *http.Client
}

func New(st *store.Store) *Service {
	return &Service{
		store:  st,
		client: &http.Client{Timeout: 15 * time.Second},
	}
}

func (s *Service) List(ctx context.Context) ([]Site, error) {
	rows, err := s.store.DB().QueryContext(ctx, `SELECT id, name, kind, rss_url, hr_hours, min_ratio, enabled FROM sites ORDER BY name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Site{}
	for rows.Next() {
		var st Site
		var en int
		if err := rows.Scan(&st.ID, &st.Name, &st.Kind, &st.RSSURL, &st.HRHours, &st.MinRatio, &en); err != nil {
			return nil, err
		}
		st.IsActive = en == 1
		out = append(out, st)
	}
	return out, rows.Err()
}

func (s *Service) Save(ctx context.Context, st Site) error {
	if st.ID == "" {
		st.ID = fmt.Sprintf("site-%d", time.Now().UnixNano())
	}
	if st.Kind == "" {
		st.Kind = "prowlarr"
	}
	en := 0
	if st.IsActive {
		en = 1
	}
	_, err := s.store.DB().ExecContext(ctx, `
		INSERT INTO sites(id, name, kind, rss_url, hr_hours, min_ratio, enabled, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name, kind = excluded.kind, rss_url = excluded.rss_url,
			hr_hours = excluded.hr_hours, min_ratio = excluded.min_ratio,
			enabled = excluded.enabled, updated_at = CURRENT_TIMESTAMP
	`, st.ID, st.Name, st.Kind, st.RSSURL, st.HRHours, st.MinRatio, en)
	if err != nil {
		return err
	}
	if st.Cookie != "" {
		_ = s.store.SetSetting(ctx, "SITE_COOKIE_"+st.ID, st.Cookie)
	}
	if st.URL != "" {
		_ = s.store.SetSetting(ctx, "SITE_URL_"+st.ID, st.URL)
	}
	return nil
}

// AutoSignIn performs standard HTTP attendance.php checkin on NexusPHP sites (no OCR/captcha solver).
func (s *Service) AutoSignIn(ctx context.Context) ([]map[string]any, error) {
	sites, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	results := []map[string]any{}
	for _, st := range sites {
		if !st.IsActive || st.Kind != "nexusphp" {
			continue
		}
		baseURL, _, _ := s.store.GetSetting(ctx, "SITE_URL_"+st.ID)
		cookie, _, _ := s.store.GetSetting(ctx, "SITE_COOKIE_"+st.ID)
		if baseURL == "" || cookie == "" {
			continue
		}
		msg, ok := s.signInNexusPHP(ctx, strings.TrimRight(baseURL, "/")+"/attendance.php", cookie)
		results = append(results, map[string]any{"site": st.Name, "ok": ok, "message": msg})
	}
	return results, nil
}

func (s *Service) signInNexusPHP(ctx context.Context, endpoint, cookie string) (string, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err.Error(), false
	}
	req.Header.Set("Cookie", cookie)
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := s.client.Do(req)
	if err != nil {
		return err.Error(), false
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	text := string(body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Sprintf("HTTP %d", resp.StatusCode), false
	}
	if strings.Contains(text, "签到已得") || strings.Contains(text, "这是您的第") || strings.Contains(text, "已经签到") {
		return "签到成功", true
	}
	return "已完成访问（未识别标准签到文案，请人工核对）", true
}

var (
	reRatio  = regexp.MustCompile(`(?:分享率|Ratio)[^0-9]*([0-9]+(?:\.[0-9]+)?|Inf)`)
	reUpload = regexp.MustCompile(`(?:上传量|Uploaded)[^0-9]*([0-9]+(?:\.[0-9]+)?\s*[KMGTP]?i?B)`)
	reDown   = regexp.MustCompile(`(?:下载量|Downloaded)[^0-9]*([0-9]+(?:\.[0-9]+)?\s*[KMGTP]?i?B)`)
	reBonus  = regexp.MustCompile(`(?:魔力值|Bonus)[^0-9]*([0-9,]+(?:\.[0-9]+)?)`)
)

// FetchStatistics parses lightweight NexusPHP usercp/index metrics for enabled NexusPHP sites.
func (s *Service) FetchStatistics(ctx context.Context) ([]SiteStat, error) {
	sites, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	out := []SiteStat{}
	for _, st := range sites {
		if !st.IsActive || st.Kind != "nexusphp" {
			continue
		}
		baseURL, _, _ := s.store.GetSetting(ctx, "SITE_URL_"+st.ID)
		cookie, _, _ := s.store.GetSetting(ctx, "SITE_COOKIE_"+st.ID)
		if baseURL == "" || cookie == "" {
			continue
		}
		stat := SiteStat{SiteID: st.ID, SiteName: st.Name, Checked: time.Now().Unix()}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/index.php", nil)
		if err != nil {
			continue
		}
		req.Header.Set("Cookie", cookie)
		req.Header.Set("User-Agent", "Mozilla/5.0")
		resp, err := s.client.Do(req)
		if err != nil {
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
		_ = resp.Body.Close()
		html := string(raw)
		if m := reUpload.FindStringSubmatch(html); len(m) > 1 {
			stat.Uploaded = m[1]
		}
		if m := reDown.FindStringSubmatch(html); len(m) > 1 {
			stat.Download = m[1]
		}
		if m := reRatio.FindStringSubmatch(html); len(m) > 1 {
			stat.Ratio = m[1]
		}
		if m := reBonus.FindStringSubmatch(html); len(m) > 1 {
			stat.Bonus = m[1]
		}
		out = append(out, stat)
	}
	return out, nil
}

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

// RegisterRoutes mounts /api/v1/site/* endpoints.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/site/", s.handleList)
	mux.HandleFunc("POST /api/v1/site/", s.handleSave)
	mux.HandleFunc("PUT /api/v1/site/", s.handleSave)
	mux.HandleFunc("DELETE /api/v1/site/{id}", s.handleDelete)
	mux.HandleFunc("GET /api/v1/site/test/{id}", s.handleTest)
	mux.HandleFunc("POST /api/v1/site/signin", s.handleSignIn)
	mux.HandleFunc("GET /api/v1/site/statistic", s.handleStatistic)
}

func (s *Service) handleList(w http.ResponseWriter, r *http.Request) {
	sites, err := s.List(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, sites)
}

func (s *Service) handleSave(w http.ResponseWriter, r *http.Request) {
	var st Site
	if err := json.NewDecoder(r.Body).Decode(&st); err != nil || strings.TrimSpace(st.Name) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "站点名称不能为空"})
		return
	}
	if err := s.Save(r.Context(), st); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": st})
}

func (s *Service) handleDelete(w http.ResponseWriter, r *http.Request) {
	_, err := s.store.DB().ExecContext(r.Context(), `DELETE FROM sites WHERE id = ?`, r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (s *Service) handleTest(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	u, ok, _ := s.store.GetSetting(r.Context(), "SITE_URL_"+id)
	if !ok || u == "" {
		_ = s.store.DB().QueryRowContext(r.Context(), `SELECT rss_url FROM sites WHERE id = ?`, id).Scan(&u)
	}
	if u == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": "该站点未配置 URL 或 RSS 地址"})
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, u, nil)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"success": false, "message": err.Error()})
		return
	}
	if ck, ok, _ := s.store.GetSetting(r.Context(), "SITE_COOKIE_"+id); ok && ck != "" {
		req.Header.Set("Cookie", ck)
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := s.client.Do(req)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"success": false, "message": err.Error()})
		return
	}
	_ = resp.Body.Close()
	writeJSON(w, http.StatusOK, map[string]any{"success": resp.StatusCode < 400, "message": fmt.Sprintf("HTTP %d", resp.StatusCode)})
}

func (s *Service) handleSignIn(w http.ResponseWriter, r *http.Request) {
	res, err := s.AutoSignIn(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "data": res})
}

func (s *Service) handleStatistic(w http.ResponseWriter, r *http.Request) {
	stats, err := s.FetchStatistics(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
