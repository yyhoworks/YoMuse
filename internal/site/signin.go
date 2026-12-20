package site

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"
)

func (s *Service) loadExcludedSignInSites(ctx context.Context) map[string]bool {
	out := map[string]bool{}
	if s.store == nil {
		return out
	}
	raw, ok, err := s.store.GetSetting(ctx, "ToolSignInExcludedSites")
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return out
	}
	var names []string
	if json.Unmarshal([]byte(raw), &names) == nil {
		for _, n := range names {
			if k := strings.ToLower(strings.TrimSpace(n)); k != "" {
				out[k] = true
			}
		}
	}
	return out
}

// AutoSignIn performs standard HTTP attendance.php checkin on NexusPHP sites (no OCR/captcha solver).
func (s *Service) AutoSignIn(ctx context.Context) ([]map[string]any, error) {
	sites, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	excluded := s.loadExcludedSignInSites(ctx)
	results := []map[string]any{}
	signed, failed, skipped := 0, 0, 0
	for _, st := range sites {
		if !st.IsActive || st.Kind == "prowlarr" {
			continue
		}
		if excluded[strings.ToLower(strings.TrimSpace(st.Name))] {
			skipped++
			results = append(results, map[string]any{
				"site":    st.Name,
				"status":  "ignored",
				"ok":      false,
				"skipped": true,
				"ignored": true,
				"message": "已手动忽略签到",
			})
			continue
		}
		meta := s.loadSiteMeta(ctx, string(st.ID))
		if meta.URL == "" || meta.Cookie == "" {
			skipped++
			results = append(results, map[string]any{
				"site":    st.Name,
				"status":  "skipped",
				"ok":      false,
				"skipped": true,
				"message": "未配置站点网址或 Cookie，已跳过",
			})
			continue
		}
		siteCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
		msg, status := s.signInNexusPHPStatus(siteCtx, strings.TrimRight(meta.URL, "/")+"/attendance.php", meta.Cookie, meta.UA)
		cancel()
		switch status {
		case "ok":
			signed++
			results = append(results, map[string]any{"site": st.Name, "status": "ok", "ok": true, "message": msg})
		case "no_page":
			skipped++
			results = append(results, map[string]any{"site": st.Name, "status": "no_page", "ok": false, "skipped": true, "message": msg})
		default:
			failed++
			results = append(results, map[string]any{"site": st.Name, "status": "failed", "ok": false, "message": msg})
		}
		log.Printf("site signin [%s]: status=%s msg=%s", st.Name, status, msg)
	}
	log.Printf("site signin summary: total=%d signed=%d failed=%d skipped=%d", len(results), signed, failed, skipped)
	return results, nil
}

func (s *Service) signInNexusPHPStatus(ctx context.Context, endpoint, cookie, ua string) (string, string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err.Error(), "failed"
	}
	req.Header.Set("Cookie", cookie)
	if strings.TrimSpace(ua) == "" {
		ua = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0 Safari/537.36"
	}
	req.Header.Set("User-Agent", ua)
	resp, err := s.client.Do(req)
	if err != nil {
		return err.Error(), "failed"
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	text := string(body)
	if resp.StatusCode == http.StatusNotFound {
		return "无标准 attendance.php 签到页（HTTP 404）", "no_page"
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Sprintf("HTTP %d", resp.StatusCode), "failed"
	}
	if strings.Contains(text, "签到已得") || strings.Contains(text, "这是您的第") || strings.Contains(text, "已经签到") {
		return "签到成功", "ok"
	}
	return "已完成访问（未识别标准签到文案，请人工核对）", "ok"
}

var (
	reRatio  = regexp.MustCompile(`(?:分享率|Ratio)[^0-9]*([0-9]+(?:\.[0-9]+)?|Inf)`)
	reUpload = regexp.MustCompile(`(?:上传量|Uploaded)[^0-9]*([0-9]+(?:\.[0-9]+)?\s*[KMGTP]?i?B)`)
	reDown   = regexp.MustCompile(`(?:下载量|Downloaded)[^0-9]*([0-9]+(?:\.[0-9]+)?\s*[KMGTP]?i?B)`)
	reBonus  = regexp.MustCompile(`(?:魔力值|Bonus)[^0-9]*([0-9,]+(?:\.[0-9]+)?)`)
)

// FetchStatistics parses lightweight NexusPHP index metrics for enabled NexusPHP sites.
func (s *Service) FetchStatistics(ctx context.Context) ([]SiteStat, error) {
	sites, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	out := []SiteStat{}
	for _, st := range sites {
		if !st.IsActive || st.Kind == "prowlarr" {
			continue
		}
		meta := s.loadSiteMeta(ctx, string(st.ID))
		if meta.URL == "" || meta.Cookie == "" {
			continue
		}
		stat := SiteStat{SiteID: string(st.ID), SiteName: st.Name, Checked: time.Now().Unix()}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(meta.URL, "/")+"/index.php", nil)
		if err != nil {
			continue
		}
		req.Header.Set("Cookie", meta.Cookie)
		ua := meta.UA
		if strings.TrimSpace(ua) == "" {
			ua = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0 Safari/537.36"
		}
		req.Header.Set("User-Agent", ua)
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
