package playback

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/yyhoworks/YoMuse/pkg/cloud"
)

// IsNonPublicIP re-exports cloud.IsNonPublicIP for playback SSRF guards.
func IsNonPublicIP(addr netip.Addr) bool {
	return cloud.IsNonPublicIP(addr)
}

// ProxyAddressBlocked reports whether an IP must be blocked from outbound media proxy/probe calls.
func ProxyAddressBlocked(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)
	return !ok || IsNonPublicIP(addr)
}

// SafeMediaClient returns an HTTP client whose dialer blocks loopback, RFC1918, CGNAT, and link-local targets.
func SafeMediaClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 30 * time.Second
	transport.Proxy = nil
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		for _, ip := range ips {
			if ProxyAddressBlocked(ip.IP) {
				return nil, errors.New("网盘地址解析到了内网")
			}
		}
		var last error
		for _, ip := range ips {
			conn, err := (&net.Dialer{Timeout: 15 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
			if err == nil {
				return conn, nil
			}
			last = err
		}
		return nil, last
	}
	return &http.Client{
		Transport:     transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse },
	}
}
