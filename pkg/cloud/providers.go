package cloud

import (
	"bytes"
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Hooks lets a host application plug in optional telemetry, auto-ingest pacing,
// and pre-request hooks without coupling pkg/cloud to upload or health internals.
type Hooks struct {
	Observe       Observer
	IsAutoRequest func(context.Context) bool
	AutoMustStop  func(error) bool
	BeforeRequest func(context.Context, *http.Request) error
	Client        func() *http.Client
	Key115        func() *rsa.PublicKey
}

// Providers implements Clouds + Quota for 115, 移动云盘 (139/139old), 夸克 (quark/quarktv), and 阿里云盘 (ali).
type Providers struct {
	store        AccountStore
	client       *http.Client
	locks        sync.Map
	key115       *rsa.PublicKey
	refreshMu    sync.Mutex
	refreshed139 map[string]time.Time
	hooks        Hooks
}

// New constructs a Providers instance backed by store and optional hooks.
func New(store AccountStore, hooks ...Hooks) *Providers {
	var h Hooks
	if len(hooks) > 0 {
		h = hooks[0]
	}
	return &Providers{
		store: store,
		client: &http.Client{
			Timeout:       40 * time.Second,
			CheckRedirect: func(r *http.Request, via []*http.Request) error { return http.ErrUseLastResponse },
		},
		refreshed139: map[string]time.Time{},
		hooks:        h,
	}
}

// Client returns the underlying HTTP client.
func (p *Providers) Client() *http.Client {
	if p.hooks.Client != nil {
		if c := p.hooks.Client(); c != nil {
			return c
		}
	}
	return p.client
}

// SetClient overrides the HTTP client (primarily for tests).
func (p *Providers) SetClient(c *http.Client) { p.client = c }

// SetKey115 overrides the 115 RSA public key (for isolated protocol tests).
func (p *Providers) SetKey115(k *rsa.PublicKey) { p.key115 = k }

// Lock returns the per-account fair gate.
func (p *Providers) Lock(id string) *AccountGate {
	v, _ := p.locks.LoadOrStore(id, &AccountGate{})
	return v.(*AccountGate)
}

func (p *Providers) observe(ctx context.Context, id, op string) func(error) {
	if p.hooks.Observe != nil {
		return p.hooks.Observe(ctx, id, op)
	}
	return func(error) {}
}

func (p *Providers) isAuto(ctx context.Context) bool {
	return p.hooks.IsAutoRequest != nil && p.hooks.IsAutoRequest(ctx)
}

func (p *Providers) autoMustStop(err error) bool {
	return p.hooks.AutoMustStop != nil && p.hooks.AutoMustStop(err)
}

// With acquires the account gate, loads & prepares credentials, runs fn, and persists renewed secrets.
func (p *Providers) With(ctx context.Context, id string, fn func(*Account) error) (err error) {
	mu := p.Lock(id)
	high, _ := ctx.Value(playbackPriorityKey{}).(bool)
	if err = mu.Acquire(ctx, high); err != nil {
		return err
	}
	defer mu.Unlock()
	a, e := p.store.Account(id)
	if e != nil {
		return errors.New("账号不存在或凭据不可用")
	}
	if a.Disabled {
		return errors.New("此网盘已停用，请先在网盘管理中启用")
	}
	if expected, ok := ctx.Value(expectedAccountRevisionKey{}).(ExpectedAccountRevision); ok && (expected.ID != a.ID || expected.Revision != a.Revision) {
		return &CloudError{Kind: "configuration", Code: "account_changed", Message: "检查期间账号配置已改变，请重新诊断"}
	}
	before, _ := json.Marshal(a.Secrets)
	defer func() {
		after, _ := json.Marshal(a.Secrets)
		if !bytes.Equal(before, after) {
			if e := p.store.SaveAccount(a); e != nil && err == nil {
				err = &CloudError{Kind: "storage", Code: "credential_save", Message: "凭据续期后保存失败，请检查数据卷"}
			}
		}
	}()
	if err = p.prepare(ctx, &a); err != nil {
		return err
	}
	return fn(&a)
}

// Request issues a non-retried JSON/form request.
func (p *Providers) Request(ctx context.Context, method, u string, body any, h http.Header) (Object, error) {
	return p.RequestCookies(ctx, method, u, body, h, nil)
}

// RequestCookies issues a non-retried request and forwards response cookies.
func (p *Providers) RequestCookies(ctx context.Context, method, u string, body any, h http.Header, receive func([]*http.Cookie)) (Object, error) {
	return p.DoRequest(ctx, method, u, body, h, receive, false)
}

// RequestRead issues a retried read-only request with backoff on transient failures.
func (p *Providers) RequestRead(ctx context.Context, method, u string, body any, h http.Header, receive func([]*http.Cookie)) (Object, error) {
	return p.DoRequest(ctx, method, u, body, h, receive, true)
}

// RetryableCloud reports whether err is a retryable CloudError.
func RetryableCloud(err error) bool {
	var ce *CloudError
	return errors.As(err, &ce) && ce.Retryable
}

func retryBackoff(err error, attempt int) time.Duration {
	var ce *CloudError
	if errors.As(err, &ce) && ce.RetryAfter > 0 {
		return min(ce.RetryAfter, 5*time.Second)
	}
	return 300 * time.Millisecond << (attempt - 1)
}

// DoRequest executes an HTTP JSON/form request with optional transient retries.
func (p *Providers) DoRequest(ctx context.Context, method, u string, body any, h http.Header, receive func([]*http.Cookie), retry bool) (Object, error) {
	var raw []byte
	contentType := "application/json"
	if body != nil {
		var e error
		if form, ok := body.(url.Values); ok {
			raw = []byte(form.Encode())
			contentType = "application/x-www-form-urlencoded"
		} else {
			raw, e = json.Marshal(body)
		}
		if e != nil {
			return nil, e
		}
	}
	attempts := 1
	if retry {
		attempts = 3
	}
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			timer := time.NewTimer(retryBackoff(lastErr, attempt))
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
		}
		out, err := p.doRequestOnce(ctx, method, u, raw, contentType, body != nil, h, receive)
		if err == nil {
			return out, nil
		}
		lastErr = err
		if !retry || !RetryableCloud(err) || (p.isAuto(ctx) && p.autoMustStop(err)) {
			return nil, err
		}
	}
	return nil, lastErr
}

func (p *Providers) doRequestOnce(ctx context.Context, method, u string, raw []byte, contentType string, hasBody bool, h http.Header, receive func([]*http.Cookie)) (Object, error) {
	delay := 180 * time.Millisecond
	if p.isAuto(ctx) {
		delay = time.Second
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
	}
	req, e := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(raw))
	if e != nil {
		return nil, errors.New("无效的网盘接口地址")
	}
	req.Header = h.Clone()
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	req.Header.Set("Accept", "application/json")
	if hasBody {
		req.Header.Set("Content-Type", contentType)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "Mozilla/5.0")
	}
	if p.hooks.BeforeRequest != nil {
		if e = p.hooks.BeforeRequest(ctx, req); e != nil {
			return nil, e
		}
	}
	resp, e := p.Client().Do(req)
	if e != nil {
		return nil, NetworkError(e)
	}
	defer resp.Body.Close()
	if receive != nil {
		receive(resp.Cookies())
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, HTTPError(resp.StatusCode, resp.Header.Get("Retry-After"), time.Now())
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if e != nil {
		return nil, NetworkError(e)
	}
	if len(b) > 4<<20 {
		return nil, ProtocolError("网盘接口响应过大")
	}
	var out Object
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if dec.Decode(&out) != nil || out == nil {
		return nil, ProtocolError("网盘接口响应格式异常")
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		return nil, ProtocolError("网盘接口响应格式异常")
	}
	return out, nil
}

func (p *Providers) prepare(ctx context.Context, a *Account) error {
	if a.Secrets == nil {
		a.Secrets = map[string]string{}
	}
	switch a.Provider {
	case "115":
		cookie, e := Validate115Cookie(a.Secrets["cookie"])
		if e != nil {
			return e
		}
		a.Secrets["cookie"] = cookie
	case "139", "139old":
		a.Secrets["authorization"] = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(a.Secrets["authorization"]), "Basic "))
		decoded, e := base64.StdEncoding.DecodeString(a.Secrets["authorization"])
		parts := strings.SplitN(string(decoded), ":", 3)
		if e != nil || len(parts) != 3 {
			return errors.New("移动 Authorization 格式错误，应导入 Basic 后面的完整值")
		}
		a.Secrets["phone"] = parts[1]
		tokenParts := strings.Split(parts[2], "|")
		if len(tokenParts) >= 4 {
			exp, _ := strconv.ParseInt(tokenParts[3], 10, 64)
			if exp > 0 && exp < time.Now().Add(15*24*time.Hour).UnixMilli() {
				if exp < time.Now().UnixMilli() {
					return errors.New("移动 Authorization 已过期，请重新从官网登录后导入")
				}
				if !p.throttled139(a.ID) {
					if e = p.Refresh139(ctx, a, parts); e != nil {
						return e
					}
					p.markRefreshed139(a.ID)
				}
			}
		}
		if a.Provider == "139" && a.Secrets["api_host"] == "" {
			r, e := p.Mobile(ctx, a, "https://user-njs.yun.139.com/user/route/qryRoutePolicy", Object{"userInfo": Object{"userType": 1, "accountType": 1, "accountName": a.Secrets["phone"]}, "modAddrType": 1})
			if e != nil {
				return e
			}
			for _, v := range Arr(Obj(r["data"])["routePolicyList"]) {
				x := Obj(v)
				if Str(x["modName"]) == "personal" {
					u := Str(x["httpsUrl"])
					parsed, _ := url.Parse(u)
					if parsed != nil && parsed.Scheme == "https" && (strings.HasSuffix(parsed.Hostname(), ".139.com") || strings.HasSuffix(parsed.Hostname(), ".10086.cn")) {
						a.Secrets["api_host"] = strings.TrimRight(u, "/")
					}
				}
			}
			if a.Secrets["api_host"] == "" {
				return errors.New("移动云盘未返回个人云路由，请确认所选个人云版本")
			}
		}
	case "quark":
		if a.Secrets["cookie"] == "" {
			return errors.New("请导入夸克网页登录后的 Cookie")
		}
	case "quarktv":
		if a.Secrets["device_id"] == "" {
			a.Secrets["device_id"] = randomID()
		}
		exp, _ := strconv.ParseInt(a.Secrets["expires_at"], 10, 64)
		if a.Secrets["access_token"] == "" || (exp > 0 && exp < time.Now().Add(2*time.Minute).Unix()) {
			if e := p.refreshTV(ctx, a); e != nil {
				return e
			}
		}
	case "ali":
		exp, _ := strconv.ParseInt(a.Secrets["expires_at"], 10, 64)
		if a.Secrets["access_token"] == "" || (exp > 0 && exp < time.Now().Add(2*time.Minute).Unix()) {
			if e := p.refreshAli(ctx, a); e != nil {
				return e
			}
		}
		if a.Drive == "" {
			return errors.New("请填写阿里 OpenAPI 的 drive_id（资源库或备份盘 ID）")
		}
	default:
		return errors.New("不支持的网盘类型")
	}
	return nil
}

func (p *Providers) throttled139(id string) bool {
	p.refreshMu.Lock()
	defer p.refreshMu.Unlock()
	last, ok := p.refreshed139[id]
	return ok && time.Since(last) < time.Hour
}

func (p *Providers) markRefreshed139(id string) {
	p.refreshMu.Lock()
	defer p.refreshMu.Unlock()
	if p.refreshed139 == nil {
		p.refreshed139 = map[string]time.Time{}
	}
	p.refreshed139[id] = time.Now()
}

// Refresh139 renews a 139 personal-cloud authorization token.
func (p *Providers) Refresh139(ctx context.Context, a *Account, parts []string) error {
	var escaped bytes.Buffer
	_ = xml.EscapeText(&escaped, []byte(parts[2]))
	token := escaped.String()
	escaped.Reset()
	_ = xml.EscapeText(&escaped, []byte(parts[1]))
	body := "<root><token>" + token + "</token><account>" + escaped.String() + "</account><clienttype>656</clienttype></root>"
	req, e := http.NewRequestWithContext(ctx, "POST", "https://aas.caiyun.feixin.10086.cn/tellin/authTokenRefresh.do", strings.NewReader(body))
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/xml")
	resp, e := p.Client().Do(req)
	if e != nil {
		return NetworkError(e)
	}
	defer resp.Body.Close()
	var x struct {
		Return string `xml:"return"`
		Token  string `xml:"token"`
	}
	if resp.StatusCode != 200 {
		return HTTPError(resp.StatusCode, resp.Header.Get("Retry-After"), time.Now())
	}
	if xml.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&x) != nil {
		return ProtocolError("移动续期接口返回格式异常，请稍后重试")
	}
	if x.Return != "0" || x.Token == "" {
		return &CloudError{Kind: "other", Code: "refresh_rejected", Message: "移动续期请求未成功，请核对账号与通道状态"}
	}
	if original := strings.Split(parts[2], "|"); len(original) >= 4 {
		renewed := strings.Split(x.Token, "|")
		valid := false
		if len(renewed) >= 4 {
			exp, perr := strconv.ParseInt(renewed[3], 10, 64)
			valid = perr == nil && exp > 0
		}
		if !valid {
			return &CloudError{Kind: "protocol", Code: "refresh_shape", Message: "移动续期返回的令牌格式异常，已保留原凭据，请稍后重试"}
		}
	}
	a.Secrets["authorization"] = base64.StdEncoding.EncodeToString([]byte(parts[0] + ":" + parts[1] + ":" + x.Token))
	return nil
}

// Str converts a decoded JSON value to string safely.
func Str(v any) string {
	if v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return string(x)
	default:
		return fmt.Sprint(x)
	}
}

// Num converts a decoded JSON numeric/string value to int64.
func Num(v any) int64 { n, _ := strconv.ParseInt(Str(v), 10, 64); return n }

// Obj casts a decoded JSON value to Object or returns an empty map.
func Obj(v any) Object {
	if x, ok := v.(map[string]any); ok {
		return x
	}
	return Object{}
}

// Arr casts a decoded JSON value to []any or returns an empty slice.
func Arr(v any) []any {
	if x, ok := v.([]any); ok {
		return x
	}
	return []any{}
}

// SafeCode sanitizes a provider error code for safe UI display.
func SafeCode(v any) string {
	x := Str(v)
	if len(x) > 64 {
		return "unknown"
	}
	for _, c := range x {
		if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-", c) {
			return "unknown"
		}
	}
	return x
}

// Headers constructs an http.Header from a string map.
func Headers(m map[string]string) http.Header {
	h := http.Header{}
	for k, v := range m {
		h.Set(k, v)
	}
	return h
}

// QueryURL appends query parameters to a base URL.
func QueryURL(base string, q map[string]string) string {
	u, _ := url.Parse(base)
	v := u.Query()
	for k, x := range q {
		v.Set(k, x)
	}
	u.RawQuery = v.Encode()
	return u.String()
}

// APISuccess validates generic provider JSON response status/errno/code envelopes.
func APISuccess(r Object) error {
	if c := Str(r["code"]); c != "" && c != "0" && c != "200" {
		return BusinessError(c)
	}
	if c := Num(r["errno"]); c != 0 {
		return &CloudError{Kind: "other", Code: strconv.FormatInt(c, 10), Message: fmt.Sprintf("网盘接口错误 %d，请检查账号权益或通道状态", c)}
	}
	if n := Num(r["status"]); n >= 400 || n < 0 {
		return APIError(Str(r["status"]))
	}
	return nil
}

func responseBusinessCode(v any) (string, bool) {
	switch v.(type) {
	case string, json.Number, int, int64, float64:
		code := SafeCode(v)
		return code, code != "" && code != "unknown"
	default:
		return "unknown", false
	}
}

// MobileResponseError validates a 139 personal-cloud envelope.
func MobileResponseError(r Object) error {
	success, ok := r["success"].(bool)
	if !ok {
		return ProtocolError("移动云盘响应缺少明确的 success 状态")
	}
	if success {
		return nil
	}
	code, valid := responseBusinessCode(r["code"])
	if !valid || code == "0" || code == "200" || code == "S_OK" {
		return ProtocolError("移动云盘失败响应缺少有效业务码")
	}
	return &CloudError{Kind: "other", Code: code, WriteRejected: true, Message: fmt.Sprintf("移动云盘已拒绝请求（业务码 %s）；请在官方客户端核对同名冲突、容量、文件名及账号状态", code)}
}

// QuarkResponseError validates a Quark web API envelope.
func QuarkResponseError(r Object) error {
	status, hasStatus := r["status"]
	if hasStatus {
		n, err := strconv.Atoi(Str(status))
		if err != nil || n < 100 || n > 599 {
			return ProtocolError("夸克响应包含无效 status 状态")
		}
		if n >= 400 {
			e := HTTPError(n, "", time.Now())
			e.Message = "夸克控制接口：" + e.Message
			if code, valid := responseBusinessCode(r["code"]); valid {
				e.Code = code
				e.Message += fmt.Sprintf("（业务码 %s）", code)
			}
			return e
		}
		if n != 200 {
			return ProtocolError("夸克未返回明确的业务响应状态")
		}
	}
	if code, present := r["code"]; present {
		if _, valid := responseBusinessCode(code); !valid {
			return ProtocolError("夸克响应包含无效业务码")
		}
	}
	err := APISuccess(r)
	if err == nil {
		return nil
	}
	if e, ok := err.(*CloudError); ok && hasStatus && e.Kind == "other" && e.Code != "unknown" && e.Code != "" {
		e.WriteRejected = true
	}
	return err
}
