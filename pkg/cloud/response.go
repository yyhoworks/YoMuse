package cloud

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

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
