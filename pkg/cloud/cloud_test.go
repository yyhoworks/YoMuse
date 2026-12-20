package cloud

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"
)

type memAccountStore struct {
	accounts map[string]Account
}

func (m *memAccountStore) Account(id string) (Account, error) {
	a, ok := m.accounts[id]
	if !ok {
		return Account{}, errors.New("account not found")
	}
	cp := a
	cp.Secrets = map[string]string{}
	for k, v := range a.Secrets {
		cp.Secrets[k] = v
	}
	return cp, nil
}

func (m *memAccountStore) SaveAccount(a Account) error {
	m.accounts[a.ID] = a
	return nil
}

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func jsonResp(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestValidate115CookieAndErrors(t *testing.T) {
	c, err := Validate115Cookie("Cookie: UID=1; CID=2; SEID=3")
	if err != nil || c != "UID=1; CID=2; SEID=3" {
		t.Fatalf("expected valid cookie, got c=%q err=%v", c, err)
	}
	if _, err := Validate115Cookie("UID=1; CID=2"); err == nil {
		t.Fatalf("expected missing SEID error")
	}

	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	he := HTTPError(http.StatusTooManyRequests, "45", now)
	if he.Kind != "rate_limit" || !he.Retryable || he.RetryAfter != 45*time.Second {
		t.Fatalf("unexpected 429 error: %+v", he)
	}
	if got := RetryAfter(now.Add(90*time.Second).Format(http.TimeFormat), now); got != 90*time.Second {
		t.Fatalf("expected 90s Retry-After date, got %v", got)
	}
	if got := RetryAfter("99999999", now); got != 24*time.Hour {
		t.Fatalf("expected capped 24h Retry-After, got %v", got)
	}
	for _, tc := range []struct {
		status int
		kind   string
		retry  bool
	}{
		{http.StatusUnauthorized, "credentials", false},
		{http.StatusForbidden, "permission", false},
		{http.StatusNotFound, "source", false},
		{http.StatusServiceUnavailable, "network", true},
	} {
		e := HTTPError(tc.status, "", now)
		if e.Kind != tc.kind || e.Retryable != tc.retry {
			t.Fatalf("status %d got kind=%s retry=%v", tc.status, e.Kind, e.Retryable)
		}
	}
	if ClassifyError(context.Canceled) != "cancelled" || ClassifyError(context.DeadlineExceeded) != "network" {
		t.Fatalf("unexpected ClassifyError for context errors")
	}
	if ClassifyError(APIError("401")) != "credentials" {
		t.Fatalf("expected APIError(401) credentials, got %s", ClassifyError(APIError("401")))
	}
	if ClassifyError(BusinessError("12345")) != "other" {
		t.Fatalf("expected BusinessError other")
	}
	if ClassifyError(ProtocolError("bad")) != "protocol" {
		t.Fatalf("expected ProtocolError protocol")
	}
	if !errors.Is(NetworkError(context.Canceled), context.Canceled) {
		t.Fatalf("expected canceled passthrough")
	}
	if ClassifyError(NetworkError(context.DeadlineExceeded)) != "network" {
		t.Fatalf("expected timeout network error")
	}
}

func TestCloudHelpersUAQuotaAndPublicIP(t *testing.T) {
	if Download115UA(context.Background()) != Pan115UA {
		t.Fatalf("expected default Pan115UA")
	}
	if got := Download115UA(WithPan115UserAgent(context.Background(), "CustomPlayer/1.0")); got != "CustomPlayer/1.0" {
		t.Fatalf("expected custom UA, got %q", got)
	}
	if got := Download115UA(WithPan115UserAgent(context.Background(), "Bad\r\nUA")); got != Pan115UA {
		t.Fatalf("expected CRLF UA rejected, got %q", got)
	}
	if !SupportsQuota("115") || !SupportsQuota("quarktv") || SupportsQuota("unknown") {
		t.Fatalf("unexpected SupportsQuota")
	}
	for _, s := range []string{"127.0.0.1", "10.0.0.1", "192.168.1.5", "100.64.0.1", "::1"} {
		if !IsNonPublicIP(netip.MustParseAddr(s)) {
			t.Fatalf("expected non-public ip for %s", s)
		}
	}
	if IsNonPublicIP(netip.MustParseAddr("198.51.100.10")) {
		// TEST-NET-2 is routable public space per netip; verify normal global IPv4 returns false.
		t.Fatalf("unexpected non-public for global IPv4")
	}
	if !Numeric115ID("123456789") || Numeric115ID("abc") || Numeric115ID("") {
		t.Fatalf("unexpected Numeric115ID results")
	}
}

func TestAccountGatePriorityAndCancel(t *testing.T) {
	var gate AccountGate
	if err := gate.Acquire(context.Background(), false); err != nil {
		t.Fatalf("acquire: %v", err)
	}
	order := make(chan string, 2)
	bg := make(chan struct{})
	go func() {
		close(bg)
		if err := gate.Acquire(context.Background(), false); err == nil {
			order <- "bg"
			gate.Unlock()
		}
	}()
	<-bg
	time.Sleep(15 * time.Millisecond)

	cancelCtx, cancel := context.WithCancel(context.Background())
	cancelErr := make(chan error, 1)
	go func() {
		cancelErr <- gate.Acquire(cancelCtx, true)
	}()
	time.Sleep(15 * time.Millisecond)
	cancel()
	if err := <-cancelErr; !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	fg := make(chan struct{})
	go func() {
		close(fg)
		if err := gate.Acquire(context.Background(), true); err == nil {
			order <- "fg"
			gate.Unlock()
		}
	}()
	<-fg
	time.Sleep(15 * time.Millisecond)
	gate.Unlock()

	first := <-order
	second := <-order
	if first != "fg" || second != "bg" {
		t.Fatalf("expected foreground priority, got %s then %s", first, second)
	}
}

func TestProvidersListResolveAndTrashWithMockHTTP(t *testing.T) {
	st := &memAccountStore{
		accounts: map[string]Account{
			"acc-quark": {
				ID:       "acc-quark",
				Name:     "DemoQuark",
				Provider: "quark",
				Root:     "0",
				Secrets:  map[string]string{"cookie": "kps=demo"},
			},
			"acc-quarktv": {
				ID:       "acc-quarktv",
				Name:     "DemoQuarkTV",
				Provider: "quarktv",
				Root:     "0",
				Secrets:  map[string]string{"access_token": "tok"},
			},
			"acc-115": {
				ID:       "acc-115",
				Name:     "Demo115",
				Provider: "115",
				Root:     "0",
				Secrets:  map[string]string{"cookie": "UID=1; CID=2; SEID=3"},
			},
			"acc-disabled": {
				ID:       "acc-disabled",
				Name:     "Disabled",
				Provider: "quark",
				Disabled: true,
			},
		},
	}

	p := New(st)
	p.SetClient(&http.Client{
		Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
			switch {
			case strings.Contains(r.URL.Path, "/file/sort"):
				return jsonResp(http.StatusOK, `{"code":0,"metadata":{"_total":2},"data":{"list":[{"fid":"f1","file_name":"Movie.mkv","dir":false,"size":1024,"l_updated_at":1700000000000},{"fid":"d1","file_name":"SubDir","dir":true,"size":0}]}}`), nil
			case strings.Contains(r.URL.Path, "/file/download"):
				return jsonResp(http.StatusOK, `{"code":0,"data":[{"fid":"f1","download_url":"https://cdn.example.test/video.mkv"}]}`), nil
			case strings.Contains(r.URL.Path, "/file/delete"):
				return jsonResp(http.StatusOK, `{"code":0,"data":{}}`), nil
			case strings.Contains(r.URL.Path, "/rb/delete"):
				return jsonResp(http.StatusOK, `{"state":true}`), nil
			default:
				return jsonResp(http.StatusNotFound, `{"code":404}`), nil
			}
		}),
	})

	// Disabled account rejected cleanly.
	if _, err := p.List(context.Background(), "acc-disabled", "0"); err == nil {
		t.Fatalf("expected error for disabled account")
	}

	// Revision mismatch guard works.
	revCtx := WithExpectedAccountRevision(context.Background(), "acc-quark", 99)
	if _, err := p.List(revCtx, "acc-quark", "0"); err == nil {
		t.Fatalf("expected revision mismatch error")
	}

	// Quark list + resolve + trash.
	entries, err := p.List(context.Background(), "acc-quark", "0")
	if err != nil || len(entries) != 2 || entries[0].Name != "Movie.mkv" || !entries[1].Dir {
		t.Fatalf("unexpected quark entries: err=%v entries=%+v", err, entries)
	}
	target, err := p.Resolve(context.Background(), Media{Account: "acc-quark", RemoteID: "f1", Name: "Movie.mkv"})
	if err != nil || target.URL != "https://cdn.example.test/video.mkv" || target.Mode != "proxy-required" {
		t.Fatalf("unexpected quark resolve: err=%v target=%+v", err, target)
	}
	if err := p.Trash(context.Background(), Media{Account: "acc-quark", RemoteID: "f1"}); err != nil {
		t.Fatalf("quark trash failed: %v", err)
	}

	// Quark TV explicitly returns ErrTrashUnsupported.
	if err := p.Trash(context.Background(), Media{Account: "acc-quarktv", RemoteID: "f1"}); !errors.Is(err, ErrTrashUnsupported) {
		t.Fatalf("expected ErrTrashUnsupported for quarktv, got %v", err)
	}

	// 115 rejects non-numeric IDs and succeeds on numeric ID.
	if err := p.Trash(context.Background(), Media{Account: "acc-115", RemoteID: "not-a-number"}); err == nil {
		t.Fatalf("expected invalid 115 id error")
	}
	if err := p.Trash(context.Background(), Media{Account: "acc-115", RemoteID: "987654321"}); err != nil {
		t.Fatalf("115 trash failed: %v", err)
	}

	// Ensure empty remote ID rejected before calling provider.
	if err := p.Trash(context.Background(), Media{Account: "acc-quark"}); err == nil {
		t.Fatalf("expected error for empty RemoteID")
	}

	// Exercise Check115 / APISuccess helpers.
	if err := Check115(Object{"state": false, "errNo": 990001}); err == nil {
		t.Fatalf("expected Check115 failure on state=false")
	}
	if err := APISuccess(Object{"code": 0}); err != nil {
		t.Fatalf("expected APISuccess ok, got %v", err)
	}
	if err := APISuccess(Object{"code": 401}); err == nil || ClassifyError(err) != "other" {
		t.Fatalf("expected non-nil business error on code 401, got %v", err)
	}
	_ = bytes.NewReader(nil)
}
