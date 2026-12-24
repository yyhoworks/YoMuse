package site

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

const defaultSignInUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0 Safari/537.36"

type signInOutcome struct {
	Adapter string
	Status  string // "ok" | "login_ok" | "no_page" | "cookie_expired" | "failed"
	OK      bool
	Message string
}

var (
	reHTMLTags   = regexp.MustCompile(`<[^>]+>`)
	reSignStreak = regexp.MustCompile(`这是您的第\s*(\d+)\s*次签到|连续签到[^\d]*(\d+)\s*天`)
	reSignBonus  = regexp.MustCompile(`获得[^\d]*(\d+(?:\.\d+)?)\s*(?:个)?(?:魔力值?|积分|灵石|魔力)|签到已得[^\d]*(\d+(?:\.\d+)?)`)
)

// DescribeAdapterProtocol returns a short human-readable protocol label for UI display.
func DescribeAdapterProtocol(proto string, hasToken bool) string {
	switch strings.ToLower(strings.TrimSpace(proto)) {
	case "nexusphp":
		return "标准 NexusPHP"
	case "ajax_json":
		return "AJAX JSON 签到"
	case "signin_php":
		return "signin.php 签到"
	case "post_signin":
		return "POST sign_in.php"
	case "plugin_signin":
		return "插件接口签到"
	case "api_profile":
		return "API Token 保号"
	case "login_only":
		return "模拟登录保号"
	default:
		if hasToken {
			return "智能适配 (Token/HTTP)"
		}
		return "智能适配 (HTTP)"
	}
}

func isCloudflareChallenge(code int, body string) bool {
	if code != http.StatusForbidden && code != http.StatusServiceUnavailable {
		return false
	}
	low := strings.ToLower(body)
	return strings.Contains(low, "just a moment") ||
		strings.Contains(low, "cf-browser-verification") ||
		strings.Contains(low, "challenge-platform") ||
		strings.Contains(low, "attention required! | cloudflare")
}

func hasCaptchaRequirement(body string) bool {
	low := strings.ToLower(body)
	return strings.Contains(low, "imagehash") ||
		strings.Contains(low, "captcha") ||
		strings.Contains(body, "请输入验证码") ||
		strings.Contains(body, "签到验证码")
}

func hasLoginEvidence(body string) bool {
	low := strings.ToLower(body)
	markers := []string{
		"logout.php",
		"userdetails.php",
		"mybonus.php",
		"usercp.php",
		"torrents.php",
		"欢迎回来",
		"魔力值",
		"分享率",
		"做种积分",
		"welcome back",
	}
	for _, m := range markers {
		if strings.Contains(low, m) || strings.Contains(body, m) {
			return true
		}
	}
	return false
}

func isLoginRequired(finalURL string, code int, body string) bool {
	if code == http.StatusUnauthorized {
		return true
	}
	lowURL := strings.ToLower(finalURL)
	if strings.Contains(lowURL, "login.php") || strings.Contains(lowURL, "takelogin.php") || strings.HasSuffix(lowURL, "/login") {
		return true
	}
	lowBody := strings.ToLower(body)
	hasPasswordInput := strings.Contains(lowBody, `type="password"`) || strings.Contains(lowBody, `type='password'`)
	hasLoginForm := strings.Contains(lowBody, "takelogin.php") || strings.Contains(lowBody, `name="password"`)
	if (hasPasswordInput || hasLoginForm) && !hasLoginEvidence(body) {
		return true
	}
	if (strings.Contains(body, "请先登录") || strings.Contains(body, "未登录") || strings.Contains(lowBody, "not logged in")) && !hasLoginEvidence(body) {
		return true
	}
	return false
}

func parseSignedInMessage(body string) (string, bool) {
	alreadyKeywords := []string{
		"您今天已经签到过了",
		"今天已经签到",
		"已经签到",
		"重复签到",
		"今日已签到",
		"already signed",
		"already checked in",
		"attending today",
	}
	for _, kw := range alreadyKeywords {
		if strings.Contains(body, kw) || strings.Contains(strings.ToLower(body), kw) {
			return "今日已签到", true
		}
	}

	successKeywords := []string{
		"签到成功",
		"签到已得",
		"这是您的第",
		"打卡成功",
		"连续签到",
		"signed in successfully",
		"check-in successful",
	}
	matched := false
	for _, kw := range successKeywords {
		if strings.Contains(body, kw) || strings.Contains(strings.ToLower(body), kw) {
			matched = true
			break
		}
	}
	if !matched {
		return "", false
	}

	plain := reHTMLTags.ReplaceAllString(body, " ")
	var parts []string
	if m := reSignStreak.FindStringSubmatch(plain); len(m) > 2 {
		days := m[1]
		if days == "" {
			days = m[2]
		}
		if days != "" {
			parts = append(parts, fmt.Sprintf("第 %s 次/天", days))
		}
	}
	if m := reSignBonus.FindStringSubmatch(plain); len(m) > 2 {
		bonus := m[1]
		if bonus == "" {
			bonus = m[2]
		}
		if bonus != "" {
			parts = append(parts, fmt.Sprintf("魔力 +%s", bonus))
		}
	}
	if len(parts) > 0 {
		return "签到成功 · " + strings.Join(parts, "，"), true
	}
	return "签到成功", true
}

func parseJSONSignInPayload(body string) (string, string, bool) {
	trimmed := strings.TrimSpace(body)
	if !strings.HasPrefix(trimmed, "{") {
		return "", "", false
	}
	var m map[string]any
	if json.Unmarshal([]byte(trimmed), &m) != nil {
		return "", "", false
	}
	msg := ""
	for _, k := range []string{"message", "msg", "data"} {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			msg = strings.TrimSpace(v)
			break
		}
	}
	// Check standard status/state/code patterns across AJAX/JSON PT checkin endpoints.
	statusStr := strings.ToLower(strings.TrimSpace(fmt.Sprint(m["status"])))
	stateStr := strings.ToLower(strings.TrimSpace(fmt.Sprint(m["state"])))
	codeStr := strings.ToLower(strings.TrimSpace(fmt.Sprint(m["code"])))

	if statusStr == "1" || statusStr == "ok" || statusStr == "success" ||
		stateStr == "success" || stateStr == "ok" ||
		codeStr == "0" || codeStr == "200" {
		if msg == "" {
			msg = "签到成功"
		}
		return "ok", msg, true
	}
	if msg != "" {
		if parsedMsg, ok := parseSignedInMessage(msg); ok {
			return "ok", parsedMsg, true
		}
		lowMsg := strings.ToLower(msg)
		if strings.Contains(lowMsg, "login") || strings.Contains(msg, "登录") || strings.Contains(lowMsg, "unauthorized") {
			return "cookie_expired", "凭据已失效：" + msg, true
		}
		if strings.Contains(lowMsg, "already") || strings.Contains(msg, "已签") || strings.Contains(msg, "重复") {
			return "ok", msg, true
		}
		return "failed", msg, true
	}
	return "", "", false
}

func doSiteHTTP(ctx context.Context, client *http.Client, method, endpoint string, meta siteMetaPayload, formBody string) (int, string, string, error) {
	var bodyReader io.Reader
	if formBody != "" {
		bodyReader = strings.NewReader(formBody)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
	if err != nil {
		return 0, "", "", err
	}
	if formBody != "" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if strings.TrimSpace(meta.Cookie) != "" {
		req.Header.Set("Cookie", meta.Cookie)
	}
	if strings.TrimSpace(meta.APIKey) != "" {
		req.Header.Set("x-api-key", strings.TrimSpace(meta.APIKey))
	}
	if strings.TrimSpace(meta.Token) != "" {
		tok := strings.TrimSpace(meta.Token)
		if !strings.Contains(strings.ToLower(tok), "bearer ") {
			req.Header.Set("Authorization", "Bearer "+tok)
		} else {
			req.Header.Set("Authorization", tok)
		}
	}
	ua := strings.TrimSpace(meta.UA)
	if ua == "" {
		ua = defaultSignInUA
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", "", err
	}
	defer resp.Body.Close()
	raw, rerr := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if rerr != nil {
		return resp.StatusCode, resp.Request.URL.String(), "", rerr
	}
	finalURL := endpoint
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	return resp.StatusCode, finalURL, string(raw), nil
}

func evaluateSignInResponse(adapter string, code int, finalURL, body string) signInOutcome {
	if isCloudflareChallenge(code, body) {
		return signInOutcome{Adapter: adapter, Status: "failed", Message: "触发 Cloudflare 验证，纯 HTTP 无法自动通过"}
	}
	if code == http.StatusNotFound {
		return signInOutcome{Adapter: adapter, Status: "no_page", Message: "无此签到接口（HTTP 404）"}
	}
	if isLoginRequired(finalURL, code, body) {
		return signInOutcome{Adapter: adapter, Status: "cookie_expired", Message: "Cookie / 凭据已失效（跳转登录页或未授权）"}
	}
	if code >= 400 {
		return signInOutcome{Adapter: adapter, Status: "failed", Message: fmt.Sprintf("HTTP %d", code)}
	}
	if st, msg, isJSON := parseJSONSignInPayload(body); isJSON {
		return signInOutcome{Adapter: adapter, Status: st, OK: st == "ok", Message: msg}
	}
	if msg, ok := parseSignedInMessage(body); ok {
		return signInOutcome{Adapter: adapter, Status: "ok", OK: true, Message: msg}
	}
	if hasCaptchaRequirement(body) {
		return signInOutcome{Adapter: adapter, Status: "failed", Message: "站点签到需要图形验证码，纯 HTTP 已跳过"}
	}
	if hasLoginEvidence(body) {
		return signInOutcome{Adapter: adapter, Status: "login_ok", OK: true, Message: "登录态有效，但未识别到签到回执（请核对签到协议）"}
	}
	return signInOutcome{Adapter: adapter, Status: "failed", Message: "未识别到有效登录或签到凭据"}
}

func executeSiteSignIn(ctx context.Context, client *http.Client, baseURL string, meta siteMetaPayload, proto string) signInOutcome {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	p := strings.ToLower(strings.TrimSpace(proto))
	if p == "" {
		p = "auto"
	}

	type probe struct {
		name   string
		method string
		path   string
		form   string
	}

	var probes []probe
	switch p {
	case "nexusphp":
		probes = []probe{{name: "标准 NexusPHP", method: http.MethodGet, path: "/attendance.php"}}
	case "ajax_json":
		probes = []probe{{name: "AJAX JSON 签到", method: http.MethodGet, path: "/attendance-ajax.php"}}
	case "signin_php":
		probes = []probe{{name: "signin.php 签到", method: http.MethodGet, path: "/signin.php"}}
	case "post_signin":
		probes = []probe{{name: "POST sign_in.php", method: http.MethodPost, path: "/sign_in.php", form: url.Values{"action": {"sign_in"}}.Encode()}}
	case "plugin_signin":
		probes = []probe{{name: "插件接口签到", method: http.MethodGet, path: "/plugin_sign-in.php?cmd=signin"}}
	case "api_profile":
		return executeSiteLogin(ctx, client, base, meta)
	case "login_only":
		return executeSiteLogin(ctx, client, base, meta)
	default:
		if strings.TrimSpace(meta.Cookie) == "" && (strings.TrimSpace(meta.APIKey) != "" || strings.TrimSpace(meta.Token) != "") {
			return executeSiteLogin(ctx, client, base, meta)
		}
		probes = []probe{
			{name: "标准 NexusPHP", method: http.MethodGet, path: "/attendance.php"},
			{name: "AJAX JSON 签到", method: http.MethodGet, path: "/attendance-ajax.php"},
			{name: "signin.php 签到", method: http.MethodGet, path: "/signin.php"},
			{name: "插件接口签到", method: http.MethodGet, path: "/plugin_sign-in.php?cmd=signin"},
			{name: "POST sign_in.php", method: http.MethodPost, path: "/sign_in.php", form: url.Values{"action": {"sign_in"}}.Encode()},
		}
	}

	allNotFound := true
	for _, pr := range probes {
		code, finalURL, body, err := doSiteHTTP(ctx, client, pr.method, base+pr.path, meta, pr.form)
		if err != nil {
			return signInOutcome{Adapter: pr.name, Status: "failed", Message: err.Error()}
		}
		out := evaluateSignInResponse(pr.name, code, finalURL, body)
		if out.Status == "no_page" {
			continue
		}
		allNotFound = false
		return out
	}
	if allNotFound {
		return signInOutcome{Adapter: "智能适配", Status: "no_page", Message: "无标准签到页（HTTP 404），可改选模拟登录保号"}
	}
	return signInOutcome{Adapter: "智能适配", Status: "failed", Message: "未匹配到可用签到入口"}
}

func executeSiteLogin(ctx context.Context, client *http.Client, baseURL string, meta siteMetaPayload) signInOutcome {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	// Token / APIKey sites (e.g. REST API sites)
	if strings.TrimSpace(meta.Cookie) == "" && (strings.TrimSpace(meta.APIKey) != "" || strings.TrimSpace(meta.Token) != "") {
		code, finalURL, body, err := doSiteHTTP(ctx, client, http.MethodPost, base+"/api/member/profile", meta, "")
		if err != nil {
			return signInOutcome{Adapter: "API Token 保号", Status: "failed", Message: err.Error()}
		}
		if code == http.StatusUnauthorized || code == http.StatusForbidden {
			return signInOutcome{Adapter: "API Token 保号", Status: "cookie_expired", Message: fmt.Sprintf("API 凭据无效 (HTTP %d)", code)}
		}
		if code == http.StatusOK && (strings.Contains(body, `"code":"0"`) || strings.Contains(body, `"code":0`) || strings.Contains(strings.ToLower(body), `"success"`)) {
			return signInOutcome{Adapter: "API Token 保号", Status: "login_ok", OK: true, Message: "API 模拟登录保号成功"}
		}
		if code != http.StatusNotFound {
			return evaluateSignInResponse("API Token 保号", code, finalURL, body)
		}
	}

	paths := []string{"/index.php", "/usercp.php", "/"}
	for _, p := range paths {
		code, finalURL, body, err := doSiteHTTP(ctx, client, http.MethodGet, base+p, meta, "")
		if err != nil {
			return signInOutcome{Adapter: "模拟登录保号", Status: "failed", Message: err.Error()}
		}
		if isCloudflareChallenge(code, body) {
			return signInOutcome{Adapter: "模拟登录保号", Status: "failed", Message: "触发 Cloudflare 验证，纯 HTTP 无法自动通过"}
		}
		if code == http.StatusNotFound {
			continue
		}
		if isLoginRequired(finalURL, code, body) {
			return signInOutcome{Adapter: "模拟登录保号", Status: "cookie_expired", Message: "Cookie 已失效（跳转登录页）"}
		}
		if code >= 400 {
			return signInOutcome{Adapter: "模拟登录保号", Status: "failed", Message: fmt.Sprintf("HTTP %d", code)}
		}
		if hasLoginEvidence(body) {
			return signInOutcome{Adapter: "模拟登录保号", Status: "login_ok", OK: true, Message: "模拟登录保号成功（已验证在线态）"}
		}
	}
	return signInOutcome{Adapter: "模拟登录保号", Status: "failed", Message: "已访问首页但未识别到有效登录态"}
}
