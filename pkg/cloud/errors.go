package cloud

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// CloudError is the safe, provider-independent contract used by scheduling,
// health and diagnostics. Message must be application-owned text, never an
// upstream response, request URL, credential or download link.
type CloudError struct {
	WriteRejected bool          `json:"-"` // Explicit response semantics, never a business-code prefix.
	Kind          string        `json:"kind"`
	Code          string        `json:"code,omitempty"`
	Retryable     bool          `json:"retryable"`
	RetryAfter    time.Duration `json:"-"`
	Message       string        `json:"message"`
	cause         error
}

func (e *CloudError) Error() string { return e.Message }
func (e *CloudError) Unwrap() error { return e.cause }

// ErrorKindFallback classifies legacy non-CloudError messages when provided by a host.
var ErrorKindFallback func(string) string

// ClassifyError maps an error to its normalized error kind.
func ClassifyError(err error) string {
	if err == nil {
		return ""
	}
	var ce *CloudError
	if errors.As(err, &ce) {
		return ce.Kind
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "network"
	}
	if ErrorKindFallback != nil {
		return ErrorKindFallback(err.Error())
	}
	return "other"
}

// RetryAfter parses an HTTP Retry-After header (seconds or HTTP-date), capped at 24h.
func RetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	const maximum = 24 * time.Hour
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		if seconds <= 0 {
			return 0
		}
		if seconds >= int64(maximum/time.Second) {
			return maximum
		}
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		return min(maximum, max(time.Duration(0), at.Sub(now)))
	}
	return 0
}

// HTTPError converts an upstream HTTP status into a safe CloudError.
func HTTPError(status int, retryHeader string, now time.Time) *CloudError {
	e := &CloudError{Kind: "other", Code: strconv.Itoa(status), Message: fmt.Sprintf("网盘接口返回 HTTP %d，请检查通道配置或账号权益", status)}
	e.WriteRejected = status >= 400 && status < 500 && status != http.StatusRequestTimeout
	switch {
	case status == http.StatusUnauthorized:
		e.Kind, e.Message = "credentials", "网盘凭据已失效，请更新凭据后重新验证"
	case status == http.StatusForbidden:
		e.Kind, e.Message = "permission", "网盘拒绝访问，请检查权限、账号权益或通道限制"
	case status == http.StatusNotFound:
		e.Kind, e.Message = "source", "网盘未找到请求的资源，请核对来源目录或文件"
	case status == http.StatusTooManyRequests:
		e.Kind, e.Retryable, e.Message = "rate_limit", true, "网盘请求受限，请等待后重试"
		e.RetryAfter = max(30*time.Second, RetryAfter(retryHeader, now))
	case status == http.StatusRequestTimeout || status >= 500 && status <= 599:
		e.Kind, e.Retryable, e.Message = "network", true, "网盘暂时不可用，请稍后重试"
		e.RetryAfter = RetryAfter(retryHeader, now)
	}
	return e
}

// ProtocolError reports malformed or unexpected upstream payloads.
func ProtocolError(message string) error {
	return &CloudError{Kind: "protocol", Code: "invalid_response", Message: message}
}

// APIError maps HTTP-shaped API status codes or delegates to BusinessError.
func APIError(code string) error {
	if status, err := strconv.Atoi(code); err == nil && (status == 401 || status == 403 || status == 404 || status == 408 || status == 429 || status >= 500 && status <= 599) {
		return HTTPError(status, "", time.Now())
	}
	return BusinessError(code)
}

// BusinessError classifies a provider-specific business code without inheriting HTTP semantics.
func BusinessError(code string) error {
	return &CloudError{Kind: "other", Code: SafeCode(code), Message: fmt.Sprintf("网盘接口拒绝请求（%s），请检查通道状态或账号权益", SafeCode(code))}
}

// NetworkError converts transport/context errors into safe CloudErrors.
func NetworkError(err error) error {
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &CloudError{Kind: "network", Code: "timeout", Retryable: true, Message: "网盘请求超时，请稍后重试", cause: context.DeadlineExceeded}
	}
	return &CloudError{Kind: "network", Code: "connection", Retryable: true, Message: "网盘连接失败，请检查容器网络或授权服务"}
}

// ErrTrashUnsupported is returned for providers without recycle-bin APIs.
var ErrTrashUnsupported = &CloudError{Kind: "configuration", Code: "trash_unsupported", Message: "此网盘通道暂不支持移入回收站（夸克 TV 接口没有删除能力），请改用夸克网页通道或手动删除"}

// ErrAliWriteScope is returned when Aliyun token lacks file:all:write permission.
var ErrAliWriteScope = &CloudError{Kind: "permission", Code: "write_scope", Message: "阿里云盘授权缺少写权限，需要重新授权写权限（file:all:write）后再执行联动删除"}

// AliWriteScopeCode reports whether an Aliyun error code indicates missing write scope.
func AliWriteScopeCode(code string) bool {
	switch code {
	case "PermissionDenied", "ForbiddenNoPermission.File", "ForbiddenNoPermission", "ScopeNotAllowed":
		return true
	}
	return false
}
