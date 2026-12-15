package cloud

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	quarkUA   = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) quark-cloud-drive/2.5.20 Chrome/100.0.4896.160 Electron/18.3.5.4-b478491100 Safari/537.36 Channel/pckk_other_ch"
	quarkTVUA = "Mozilla/5.0 (Linux; U; Android 13; zh-cn; M2004J7AC Build/UKQ1.231108.001) AppleWebKit/533.1 (KHTML, like Gecko) Mobile Safari/533.1"
)

// MobileSign computes the 139 web client request signature.
func MobileSign(body, ts, nonce string) string {
	enc := url.QueryEscape(body)
	rep := strings.NewReplacer("+", "%20", "%21", "!", "%27", "'", "%28", "(", "%29", ")", "%2A", "*")
	chars := strings.Split(rep.Replace(enc), "")
	sort.Strings(chars)
	first := md5.Sum([]byte(base64.StdEncoding.EncodeToString([]byte(strings.Join(chars, "")))))
	second := md5.Sum([]byte(ts + ":" + nonce))
	last := md5.Sum([]byte(hex.EncodeToString(first[:]) + hex.EncodeToString(second[:])))
	return strings.ToUpper(hex.EncodeToString(last[:]))
}

// Mobile sends a retried read-only 139 request.
func (p *Providers) Mobile(ctx context.Context, a *Account, u string, body any) (Object, error) {
	return p.MobileDo(ctx, a, u, body, true)
}

// MobileDo signs and sends a 139 request with explicit retry control.
func (p *Providers) MobileDo(ctx context.Context, a *Account, u string, body any, retry bool) (Object, error) {
	raw, _ := json.Marshal(body)
	ts := time.Now().In(time.FixedZone("CST", 8*3600)).Format("2006-01-02 15:04:05")
	nonce := randomID()[:16]
	h := Headers(map[string]string{"Authorization": "Basic " + a.Secrets["authorization"], "Caller": "web", "CMS-DEVICE": "default", "Mcloud-Channel": "1000101", "Mcloud-Client": "10701", "Mcloud-Route": "001", "Mcloud-Sign": ts + "," + nonce + "," + MobileSign(string(raw), ts, nonce), "Mcloud-Version": "7.14.0", "Origin": "https://yun.139.com", "Referer": "https://yun.139.com/w/", "x-DeviceInfo": "||9|7.14.0|chrome|120.0.0.0|||windows 10||zh-CN|||", "x-huawei-channelSrc": "10000034", "x-inner-ntwk": "2", "x-m4c-caller": "PC", "x-m4c-src": "10002", "x-SvcType": "1", "X-Yun-Api-Version": "v1", "X-Yun-App-Channel": "10000034", "X-Yun-Channel-Source": "10000034", "X-Yun-Client-Info": "||9|7.14.0|chrome|120.0.0.0|||windows 10||zh-CN|||dW5kZWZpbmVk||", "X-Yun-Module-Type": "100", "X-Yun-Svc-Type": "1"})
	r, e := p.DoRequest(ctx, "POST", u, body, h, nil, retry)
	if e != nil {
		return nil, e
	}
	if e = MobileResponseError(r); e != nil {
		return nil, e
	}
	return r, nil
}

// Quark sends a retried Quark web request.
func (p *Providers) Quark(ctx context.Context, a *Account, method, path string, body any, q map[string]string) (Object, error) {
	return p.QuarkDo(ctx, a, method, path, body, q, true)
}

// QuarkDo sends a Quark web request with explicit retry control and cookie rotation.
func (p *Providers) QuarkDo(ctx context.Context, a *Account, method, path string, body any, q map[string]string, retry bool) (Object, error) {
	if q == nil {
		q = map[string]string{}
	}
	q["pr"] = "ucpro"
	q["fr"] = "pc"
	r, e := p.DoRequest(ctx, method, QueryURL("https://drive.quark.cn/1/clouddrive"+path, q), body, Headers(map[string]string{"Cookie": a.Secrets["cookie"], "Referer": "https://pan.quark.cn/", "User-Agent": quarkUA}), func(cookies []*http.Cookie) {
		for _, c := range cookies {
			if (c.Name != "__puus" && c.Name != "__pus") || c.Value == "" {
				continue
			}
			parts := strings.Split(a.Secrets["cookie"], ";")
			found := false
			for i, part := range parts {
				if strings.TrimSpace(strings.SplitN(part, "=", 2)[0]) == c.Name {
					parts[i] = c.Name + "=" + c.Value
					found = true
				}
			}
			if !found {
				parts = append(parts, c.Name+"="+c.Value)
			}
			a.Secrets["cookie"] = strings.Join(parts, ";")
		}
	}, retry)
	if e != nil {
		return nil, e
	}
	return r, QuarkResponseError(r)
}

// TV sends a signed Quark TV API request.
func (p *Providers) TV(ctx context.Context, a *Account, path string, q map[string]string) (Object, error) {
	ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
	hash := sha256.Sum256([]byte("GET&" + path + "&" + ts + "&kw2dvtd7p4t3pjl2d9ed9yc8yej8kw2d"))
	rid := md5.Sum([]byte(a.Secrets["device_id"] + ts))
	for k, v := range tvDevice(a) {
		q[k] = v
	}
	q["access_token"] = a.Secrets["access_token"]
	q["req_id"] = hex.EncodeToString(rid[:])
	r, e := p.RequestRead(ctx, "GET", QueryURL("https://open-api-drive.quark.cn"+path, q), nil, Headers(map[string]string{"User-Agent": quarkTVUA, "x-pan-tm": ts, "x-pan-token": hex.EncodeToString(hash[:]), "x-pan-client-id": "d3194e61504e493eb6222857bccfed94"}), nil)
	if e != nil {
		return nil, e
	}
	return r, APISuccess(r)
}

func tvDevice(a *Account) map[string]string {
	return map[string]string{"device_id": a.Secrets["device_id"], "app_ver": "1.8.2.2", "device_brand": "Xiaomi", "platform": "tv", "device_name": "M2004J7AC", "device_model": "M2004J7AC", "build_device": "M2004J7AC", "build_product": "M2004J7AC", "device_gpu": "Adreno (TM) 550", "activity_rect": "{}", "channel": "GENERAL"}
}

// ValidateRefreshEndpoint ensures a custom refresh endpoint resolves only to public IPs.
func ValidateRefreshEndpoint(ctx context.Context, u *url.URL) error {
	host := u.Hostname()
	if host == "quark.cn" || strings.HasSuffix(host, ".quark.cn") {
		return nil
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return errors.New("TV 续期服务地址无法解析，已拒绝发送续期凭据")
	}
	for _, v := range ips {
		addr, ok := netip.AddrFromSlice(v.IP)
		if !ok || IsNonPublicIP(addr) {
			return errors.New("TV 续期服务地址指向内网或本机地址，已拒绝发送续期凭据；自建续期服务请使用公网 HTTPS 地址")
		}
	}
	return nil
}

func (p *Providers) refreshTV(ctx context.Context, a *Account) error {
	endpoint := a.Secrets["refresh_endpoint"]
	if endpoint == "" {
		return errors.New("夸克 TV Access Token 不可用。请重新导入，或自行配置可信的 HTTPS 续期服务")
	}
	u, e := url.Parse(endpoint)
	if e != nil || u.Scheme != "https" || u.Host == "" {
		return errors.New("TV 续期服务必须为 HTTPS 地址")
	}
	if e := ValidateRefreshEndpoint(ctx, u); e != nil {
		return e
	}
	if a.Secrets["refresh_token"] == "" {
		return errors.New("请填写夸克 TV Refresh Token")
	}
	body := tvDevice(a)
	rid := md5.Sum([]byte(a.Secrets["device_id"] + strconv.FormatInt(time.Now().UnixMilli(), 10)))
	body["req_id"] = hex.EncodeToString(rid[:])
	body["refresh_token"] = a.Secrets["refresh_token"]
	r, e := p.Request(ctx, "POST", endpoint, body, nil)
	if e != nil {
		return e
	}
	d := Obj(r["data"])
	if Str(d["access_token"]) == "" {
		return errors.New("夸克 TV 续期服务未返回令牌")
	}
	a.Secrets["access_token"] = Str(d["access_token"])
	if Str(d["refresh_token"]) != "" {
		a.Secrets["refresh_token"] = Str(d["refresh_token"])
	}
	exp := Num(d["expires_in"])
	if exp <= 0 {
		exp = 3600
	}
	a.Secrets["expires_at"] = strconv.FormatInt(time.Now().Unix()+exp, 10)
	return nil
}

func (p *Providers) refreshAli(ctx context.Context, a *Account) error {
	if a.Secrets["client_id"] == "" || a.Secrets["client_secret"] == "" || a.Secrets["refresh_token"] == "" {
		return errors.New("阿里 OpenAPI 令牌不可用；请导入有效 Access Token，或提供自己的应用凭据与 Refresh Token")
	}
	r, e := p.Request(ctx, "POST", "https://openapi.alipan.com/oauth/access_token", Object{"client_id": a.Secrets["client_id"], "client_secret": a.Secrets["client_secret"], "grant_type": "refresh_token", "refresh_token": a.Secrets["refresh_token"]}, nil)
	if e != nil {
		return e
	}
	if Str(r["access_token"]) == "" {
		return errors.New("阿里授权续期失败，请检查应用及令牌类型")
	}
	a.Secrets["access_token"] = Str(r["access_token"])
	if Str(r["refresh_token"]) != "" {
		a.Secrets["refresh_token"] = Str(r["refresh_token"])
	}
	exp := Num(r["expires_in"])
	if exp <= 0 {
		exp = 3600
	}
	a.Secrets["expires_at"] = strconv.FormatInt(time.Now().Unix()+exp, 10)
	return nil
}

// Ali sends a retried Aliyun Drive OpenAPI request.
func (p *Providers) Ali(ctx context.Context, a *Account, path string, body any) (Object, error) {
	r, e := p.RequestRead(ctx, "POST", "https://openapi.alipan.com"+path, body, Headers(map[string]string{"Authorization": "Bearer " + a.Secrets["access_token"]}), nil)
	if e != nil {
		return nil, e
	}
	return r, APISuccess(r)
}

// List returns all entries in a directory across all pages.
func (p *Providers) List(ctx context.Context, aid, parent string) ([]Entry, error) {
	return p.list(ctx, aid, parent, 0)
}

// ListFirstPage returns only the first page of a directory (fast connection check).
func (p *Providers) ListFirstPage(ctx context.Context, aid, parent string) ([]Entry, error) {
	return p.list(ctx, aid, parent, 1)
}

func (p *Providers) list(ctx context.Context, aid, parent string, maxPages int) (entries []Entry, err error) {
	observe := p.observe(ctx, aid, "list")
	defer func() { observe(err) }()
	entries = []Entry{}
	cursor := ""
	seen := map[string]bool{}
	pages := map[string]bool{}
	var revision int64
	expectedTotal := int64(-1)
	offset := 0
	for page := 0; page < 10000; page++ {
		done := false
		err = p.With(ctx, aid, func(a *Account) error {
			if page == 0 {
				revision = a.Revision
			} else if revision != a.Revision {
				return &CloudError{Kind: "configuration", Code: "account_changed", Message: "扫描期间账号配置已改变，请重新扫描"}
			}
			if parent == "" {
				parent = a.Root
			}
			if a.Provider == "115" {
				batch, total, e := p.list115Page(ctx, a, parent, offset)
				if e != nil {
					return e
				}
				if expectedTotal >= 0 && expectedTotal != total {
					return ProtocolError("目录总数在扫描期间发生变化，请重新扫描")
				}
				expectedTotal = total
				for _, f := range batch {
					if seen[f.ID] {
						return ProtocolError("目录分页包含重复条目，请重新扫描")
					}
					seen[f.ID] = true
					entries = append(entries, f)
				}
				offset += len(batch)
				if int64(len(entries)) > total {
					return ProtocolError("目录条目超过返回总数，请重新扫描")
				}
				done = int64(len(entries)) == total
				if !done && len(batch) == 0 {
					return ProtocolError("115 目录分页提前结束，请稍后重试")
				}
				return nil
			}
			var r Object
			var e error
			var rows []any
			var next string
			var total int64
			var data Object
			var listValue, totalValue, cursorValue any
			switch a.Provider {
			case "139":
				r, e = p.Mobile(ctx, a, a.Secrets["api_host"]+"/file/list", Object{"imageThumbnailStyleList": []string{"Small"}, "orderBy": "updated_at", "orderDirection": "DESC", "pageInfo": Object{"pageCursor": cursor, "pageSize": 100}, "parentFileId": parent})
				data = Obj(r["data"])
				listValue, cursorValue = data["items"], data["nextPageCursor"]
			case "139old":
				r, e = p.Mobile(ctx, a, "https://yun.139.com/orchestration/personalCloud/catalog/v1.0/getDisk", Object{"catalogID": parent, "sortDirection": 1, "startNumber": offset + 1, "endNumber": offset + 100, "filterType": 0, "catalogSortType": 0, "contentSortType": 0, "commonAccountInfo": Object{"account": a.Secrets["phone"], "accountType": 1}})
				data = Obj(Obj(r["data"])["getDiskResult"])
				if e == nil {
					dirs, dirOK := data["catalogList"].([]any)
					files, fileOK := data["contentList"].([]any)
					if !dirOK || !fileOK {
						return ProtocolError("移动旧个人云目录响应缺少有效列表")
					}
					listValue = append(dirs, files...)
					totalValue = data["nodeCount"]
				}
			case "quark":
				r, e = p.Quark(ctx, a, "GET", "/file/sort", nil, map[string]string{"pdir_fid": parent, "_size": "100", "_page": strconv.Itoa(page + 1), "_fetch_total": "1", "fetch_all_file": "1", "fetch_risk_file_name": "1", "_sort": "file_type:asc,file_name:asc"})
				data = Obj(r["data"])
				listValue = data["list"]
				totalValue = Obj(r["metadata"])["_total"]
				if totalValue == nil {
					totalValue = Obj(r["metadata"])["total"]
				}
			case "quarktv":
				r, e = p.TV(ctx, a, "/file", map[string]string{"method": "list", "parent_fid": parent, "page_index": strconv.Itoa(page), "page_size": "100", "order_by": "1", "desc": "0", "list_all": "0"})
				data = Obj(r["data"])
				listValue, totalValue = data["files"], data["total_count"]
			case "ali":
				r, e = p.Ali(ctx, a, "/adrive/v1.0/openFile/list", Object{"drive_id": a.Drive, "parent_file_id": parent, "limit": 100, "marker": cursor, "order_by": "name", "order_direction": "ASC"})
				listValue, cursorValue = r["items"], r["next_marker"]
			}
			if e != nil {
				return e
			}
			var ok bool
			rows, ok = listValue.([]any)
			if !ok {
				return ProtocolError("网盘目录响应缺少有效条目列表")
			}
			cursorBased := a.Provider == "139" || a.Provider == "ali"
			if cursorBased {
				if a.Provider == "139" && cursorValue == nil {
					if _, present := data["nextPageCursor"]; present {
						cursorValue = ""
					}
				}
				next, ok = cursorValue.(string)
				if !ok {
					return ProtocolError("网盘目录响应缺少有效分页游标")
				}
			} else {
				total, e = strconv.ParseInt(Str(totalValue), 10, 64)
				if e != nil || total < 0 {
					return ProtocolError("网盘目录响应缺少有效总数")
				}
				if expectedTotal >= 0 && expectedTotal != total {
					return ProtocolError("目录总数在扫描期间发生变化，请重新扫描")
				}
				expectedTotal = total
			}
			for _, v := range rows {
				x := Obj(v)
				var f Entry
				switch a.Provider {
				case "139":
					f = Entry{ID: Str(x["fileId"]), Name: Str(x["name"]), Dir: Str(x["type"]) == "folder", Size: Num(x["size"]), Modified: Str(x["updatedAt"])}
				case "139old":
					f = Entry{ID: Str(x["contentID"]), Name: Str(x["contentName"]), Size: Num(x["contentSize"]), Modified: Str(x["updateTime"])}
					if Str(x["catalogID"]) != "" {
						f.ID = Str(x["catalogID"])
						f.Name = Str(x["catalogName"])
						f.Dir = true
					}
				case "quark":
					f = Entry{ID: Str(x["fid"]), Name: html.UnescapeString(Str(x["file_name"])), Dir: x["dir"] == true || Num(x["file_type"]) == 0, Size: Num(x["size"]), Modified: Str(x["updated_at"])}
				case "quarktv":
					f = Entry{ID: Str(x["fid"]), Name: Str(x["filename"]), Dir: Num(x["isdir"]) == 1, Size: Num(x["size"]), Modified: Str(x["updated_at"])}
				case "ali":
					f = Entry{ID: Str(x["file_id"]), Name: Str(x["name"]), Dir: Str(x["type"]) == "folder", Size: Num(x["size"]), Modified: Str(x["updated_at"])}
				}
				if f.ID == "" || f.Name == "" {
					return ProtocolError("网盘目录返回了缺少 ID 或名称的条目")
				}
				if seen[f.ID] {
					return ProtocolError("目录分页包含重复条目，请重新扫描")
				}
				entries = append(entries, f)
				seen[f.ID] = true
			}
			offset += len(rows)
			if cursorBased {
				if next == "" {
					done = true
					return nil
				}
				if pages[next] || len(rows) == 0 {
					return ProtocolError("网盘分页游标重复或分页无进展，已停止扫描")
				}
				pages[next] = true
				cursor = next
			} else {
				if int64(len(entries)) > total {
					return ProtocolError("目录条目超过返回总数，请重新扫描")
				}
				if int64(len(entries)) == total {
					done = true
					return nil
				}
				if len(rows) == 0 {
					return ProtocolError("目录分页提前结束，请稍后重试")
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		if done {
			return entries, nil
		}
		if maxPages > 0 && page+1 >= maxPages {
			return entries, nil
		}
	}
	return nil, ProtocolError("目录超过分页上限，请缩小扫描范围")
}

// Resolve obtains a direct or proxied playback URL for a cloud media file.
func (p *Providers) Resolve(ctx context.Context, m Media) (target PlaybackTarget, err error) {
	observe := p.observe(ctx, m.Account, "resolve")
	defer func() { observe(err) }()
	ctx = WithPlaybackPriority(ctx)
	err = p.With(ctx, m.Account, func(a *Account) error {
		var r Object
		var e error
		target.Mode = "302"
		switch a.Provider {
		case "115":
			target, e = p.resolve115(ctx, a, m)
		case "139":
			r, e = p.Mobile(ctx, a, a.Secrets["api_host"]+"/file/getDownloadUrl", Object{"fileId": m.RemoteID})
			d := Obj(r["data"])
			target.URL = Str(d["url"])
			if d["cdnSwitch"] == true && Str(d["cdnUrl"]) != "" {
				target.URL = Str(d["cdnUrl"])
			}
		case "139old":
			r, e = p.Mobile(ctx, a, "https://yun.139.com/orchestration/personalCloud/uploadAndDownload/v1.0/downloadRequest", Object{"appName": "", "contentID": m.RemoteID, "commonAccountInfo": Object{"account": a.Secrets["phone"], "accountType": 1}})
			target.URL = Str(Obj(r["data"])["downloadURL"])
		case "quark":
			r, e = p.Quark(ctx, a, "POST", "/file/download", Object{"fids": []string{m.RemoteID}}, nil)
			rows := Arr(r["data"])
			if len(rows) > 0 {
				target.URL = Str(Obj(rows[0])["download_url"])
			}
			target.Headers = Headers(map[string]string{"Cookie": a.Secrets["cookie"], "Referer": "https://pan.quark.cn/", "User-Agent": quarkUA})
			target.Mode = "proxy-required"
			if a.AllowProxy {
				target.Mode = "proxy"
			}
		case "quarktv":
			r, e = p.TV(ctx, a, "/file", map[string]string{"method": "download", "group_by": "source", "fid": m.RemoteID, "resolution": "low,normal,high,super,2k,4k", "support": "dolby_vision"})
			target.URL = Str(Obj(r["data"])["download_url"])
		case "ali":
			r, e = p.Ali(ctx, a, "/adrive/v1.0/openFile/getDownloadUrl", Object{"drive_id": a.Drive, "file_id": m.RemoteID, "expire_sec": 600})
			target.URL = Str(r["url"])
		}
		if e != nil {
			return e
		}
		u, e := url.Parse(target.URL)
		if e != nil || u.Host == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return errors.New("网盘未返回有效的原文件下载地址，请检查权限或账号权益")
		}
		return nil
	})
	return
}

// Quota returns storage usage for an account.
func (p *Providers) Quota(ctx context.Context, id string) (usage QuotaUsage, err error) {
	observe := p.observe(ctx, id, "quota")
	defer func() { observe(err) }()
	if a, er := p.store.Account(id); er == nil && !a.Disabled && !SupportsQuota(a.Provider) {
		return usage, &CloudError{Kind: "unsupported", Code: "quota_unsupported", Message: "此通道暂未提供容量查询，仍可浏览和生成 STRM"}
	}
	err = p.With(ctx, id, func(a *Account) error {
		var result Object
		var e error
		switch a.Provider {
		case "115":
			usage, e = p.Quota115(ctx, a)
		case "139", "139old":
			result, e = p.Mobile(ctx, a, "https://user-njs.yun.139.com/user/disk/quota/detail", Object{})
			if e == nil {
				data := Obj(result["data"])
				total, free := Num(data["diskSize"]), Num(data["freeDiskSize"])
				_, hasFree := data["freeDiskSize"]
				if total > 0 && hasFree && free >= 0 && free <= total && total < 1<<42 {
					usage.Total = total * 1024 * 1024
					usage.Used = (total - free) * 1024 * 1024
				}
			}
		case "quark":
			result, e = p.Quark(ctx, a, "GET", "/member", nil, map[string]string{"fetch_subscribe": "false", "_ch": "home", "fetch_identity": "false"})
			if e == nil {
				data := Obj(result["data"])
				usage.Total = Num(data["total_capacity"])
				usage.Used = Num(data["use_capacity"])
				if _, ok := data["use_capacity"]; !ok {
					usage.Total = 0
				}
			}
		case "quarktv":
			result, e = p.TV(ctx, a, "/user", map[string]string{"method": "member_info"})
			if e == nil {
				data := Obj(result["data"])
				usage.Total = Num(data["capacity"])
				usage.Used = Num(data["used"])
				if _, ok := data["used"]; !ok {
					usage.Total = 0
				}
			}
		case "ali":
			result, e = p.Ali(ctx, a, "/adrive/v1.0/user/getSpaceInfo", Object{})
			if e == nil {
				data := Obj(result["personal_space_info"])
				usage.Total = Num(data["total_size"])
				usage.Used = Num(data["used_size"])
				if _, ok := data["used_size"]; !ok {
					usage.Total = 0
				}
			}
		default:
			return &CloudError{Kind: "unsupported", Code: "quota_unsupported", Message: "此通道暂未提供容量查询，仍可浏览和生成 STRM"}
		}
		if e != nil {
			return e
		}
		if usage.Total <= 0 || usage.Used < 0 {
			return errors.New("当前授权未返回容量信息，仍可测试连接和浏览文件")
		}
		return nil
	})
	return
}
