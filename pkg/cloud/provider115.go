package cloud

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Known115Error classifies documented 115 error numbers into safe CloudError kinds.
func Known115Error(code string) (string, string) {
	switch code {
	case "99", "990001", "40101032", "40101035", "40101037":
		return "credentials", "115 凭据已失效，请更新 Cookie 后重试"
	case "40101010":
		return "permission", "115 要求验证，请在官方客户端完成验证后继续"
	}
	return "", ""
}

// Numeric115ID reports whether id is a valid numeric 115 folder/file ID.
func Numeric115ID(id string) bool {
	if id == "" || len(id) > 32 {
		return false
	}
	for _, c := range id {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// Validate115Cookie normalizes and checks that UID, CID, and SEID exist.
func Validate115Cookie(raw string) (string, error) {
	raw = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "Cookie:"))
	if raw == "" || len(raw) > 32768 || strings.ContainsAny(raw, "\r\n\x00") {
		return "", errors.New("请导入有效的 115 Cookie，包含 UID、CID、SEID")
	}
	r := &http.Request{Header: http.Header{"Cookie": {raw}}}
	for _, name := range []string{"UID", "CID", "SEID"} {
		c, err := r.Cookie(name)
		if err != nil || c.Value == "" {
			return "", errors.New("115 Cookie 缺少 UID、CID 或 SEID，请复制完整值")
		}
	}
	return raw, nil
}

// Check115 inspects a decoded 115 API JSON object for failure states.
func Check115(r Object) error {
	if r["state"] != true && Str(r["state"]) != "1" {
		code := r["errno"]
		if code == nil {
			code = r["errNo"]
		}
		kind, message := Known115Error(SafeCode(code))
		if kind == "" {
			kind, message = "other", fmt.Sprintf("115 请求失败（%s），请核对目录、账号权益或风控状态", SafeCode(code))
		}
		return &CloudError{Kind: kind, Code: SafeCode(code), Message: message, WriteRejected: r["state"] == false}
	}
	return nil
}

// Request115 issues a throttled read/resolve 115 webapi request.
func (p *Providers) Request115(ctx context.Context, a *Account, method, endpoint string, body any, receive func([]*http.Cookie)) (Object, error) {
	timer := time.NewTimer(820 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
	}
	ua := Pan115UA
	if method == "POST" {
		ua = Download115UA(ctx)
	}
	r, err := p.RequestRead(ctx, method, endpoint, body, Headers(map[string]string{"Cookie": a.Secrets["cookie"], "Referer": "https://115.com/", "User-Agent": ua}), receive)
	if err != nil {
		return nil, err
	}
	return r, Check115(r)
}

func (p *Providers) list115Page(ctx context.Context, a *Account, parent string, offset int) ([]Entry, int64, error) {
	if !Numeric115ID(parent) {
		return nil, 0, errors.New("115 目录 ID 应为数字，根目录为 0")
	}
	entries := []Entry{}
	r, err := p.Request115(ctx, a, "GET", QueryURL("https://webapi.115.com/files", map[string]string{"cid": parent, "aid": "1", "o": "file_name", "asc": "1", "offset": strconv.Itoa(offset), "limit": "100", "show_dir": "1", "format": "json", "fc_mix": "0"}), nil, nil)
	if err != nil {
		return nil, 0, err
	}
	rows, ok := r["data"].([]any)
	total, countErr := strconv.ParseInt(Str(r["count"]), 10, 64)
	if !ok || countErr != nil || total < 0 {
		return nil, 0, ProtocolError("115 目录响应缺少条目或总数")
	}
	if cid := Str(r["cid"]); cid != "" && cid != parent {
		return nil, 0, ProtocolError("115 返回的目录与请求不符，已停止扫描")
	}
	if r["offset"] != nil {
		actual, err := strconv.ParseInt(Str(r["offset"]), 10, 64)
		if err != nil || actual != int64(offset) {
			return nil, 0, ProtocolError("115 分页位置异常，已停止扫描")
		}
	}
	for _, value := range rows {
		x := Obj(value)
		f := Entry{ID: Str(x["fid"]), PickCode: Str(x["pc"]), Name: html.UnescapeString(Str(x["n"])), Size: Num(x["s"]), Modified: Str(x["t"])}
		if f.ID == "" || f.ID == "0" {
			f.ID, f.Dir = Str(x["cid"]), true
		}
		if !Numeric115ID(f.ID) || f.Name == "" || f.Size < 0 {
			return nil, 0, ProtocolError("115 返回了无效的文件条目")
		}
		entries = append(entries, f)
	}
	return entries, total, nil
}

func (p *Providers) resolve115(ctx context.Context, a *Account, m Media) (PlaybackTarget, error) {
	if !Numeric115ID(m.RemoteID) {
		return PlaybackTarget{}, errors.New("115 文件 ID 无效，请重新生成索引")
	}
	pickcode := m.PickCode
	if pickcode == "" {
		r, err := p.Request115(ctx, a, "GET", QueryURL("https://webapi.115.com/files/get_info", map[string]string{"file_id": m.RemoteID}), nil, nil)
		if err != nil {
			return PlaybackTarget{}, err
		}
		for _, value := range Arr(r["data"]) {
			x := Obj(value)
			if Str(x["fid"]) == m.RemoteID {
				pickcode = Str(x["pc"])
			}
		}
	}
	if pickcode == "" {
		return PlaybackTarget{}, errors.New("115 未返回此文件的 pickcode，请检查文件是否存在")
	}
	var key [16]byte
	if _, err := rand.Read(key[:]); err != nil {
		return PlaybackTarget{}, errors.New("115 下载请求初始化失败")
	}
	body, _ := json.Marshal(map[string]string{"pickcode": pickcode})
	encoded, err := p.encode115(body, key)
	if err != nil {
		return PlaybackTarget{}, err
	}
	cookies := []*http.Cookie{}
	r, err := p.Request115(ctx, a, "POST", QueryURL("https://proapi.115.com/app/chrome/downurl", map[string]string{"t": strconv.FormatInt(time.Now().Unix(), 10)}), url.Values{"data": {encoded}}, func(values []*http.Cookie) { cookies = values })
	if err != nil {
		return PlaybackTarget{}, err
	}
	decoded, err := p.decode115(Str(r["data"]), key)
	if err != nil {
		return PlaybackTarget{}, err
	}
	var data Object
	decoder := json.NewDecoder(bytes.NewReader(decoded))
	decoder.UseNumber()
	if decoder.Decode(&data) != nil {
		return PlaybackTarget{}, errors.New("115 下载响应格式异常")
	}
	file := Obj(data[m.RemoteID])
	target := PlaybackTarget{URL: Str(Obj(file["url"])["url"]), Mode: "302", Headers: Headers(map[string]string{"User-Agent": Download115UA(ctx)})}
	if a.AllowProxy {
		target.Mode = "proxy"
		target.Headers.Set("Referer", "https://115.com/")
		target.Headers.Set("Cookie", a.Secrets["cookie"])
		request := &http.Request{Header: target.Headers}
		for _, cookie := range cookies {
			request.AddCookie(&http.Cookie{Name: cookie.Name, Value: cookie.Value})
		}
	}
	return target, nil
}

// Quota115 retrieves capacity usage for a 115 account.
func (p *Providers) Quota115(ctx context.Context, a *Account) (QuotaUsage, error) {
	r, err := p.Request115(ctx, a, "GET", "https://webapi.115.com/files/index_info", nil, nil)
	if err != nil {
		return QuotaUsage{}, err
	}
	space := Obj(Obj(r["data"])["space_info"])
	used := Obj(space["all_use"])["size"]
	usage := QuotaUsage{Total: Num(Obj(space["all_total"])["size"]), Used: Num(used)}
	if used == nil || usage.Total <= 0 || usage.Used < 0 || usage.Used > usage.Total {
		return QuotaUsage{}, errors.New("115 当前授权未返回有效容量信息")
	}
	return usage, nil
}

// Write115 issues a non-retried state-changing 115 call (e.g. recycle-bin move).
func (p *Providers) Write115(ctx context.Context, a *Account, endpoint string, form url.Values) (Object, error) {
	timer := time.NewTimer(820 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
	}
	return p.RequestCookies(ctx, "POST", endpoint, form, Headers(map[string]string{"Cookie": a.Secrets["cookie"], "Referer": "https://115.com/", "Origin": "https://115.com", "User-Agent": Pan115UA}), nil)
}
