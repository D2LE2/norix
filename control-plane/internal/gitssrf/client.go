package gitssrf

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"syscall"
	"time"
)

// HTTPClient returns a client that checks the address of every connection when it opens it. Checking
// only the URL is not enough: a redirect, or a name that changes its address after the check, could
// still reach the private network (#540).
//
// A proxy of the operator (HTTPS_PROXY) does its own name lookup, so only the URL is checked then.
func (p Policy) HTTPClient(timeout time.Duration) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableKeepAlives = true
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if isProxy(address) {
			return (&net.Dialer{Timeout: dialTimeout}).DialContext(ctx, network, address)
		}
		return p.Dial(ctx, network, address)
	}
	return &http.Client{Timeout: timeout, Transport: transport}
}

const dialTimeout = 10 * time.Second

func isProxy(address string) bool {
	for _, scheme := range []string{"http", "https"} {
		target := &http.Request{URL: &url.URL{Scheme: scheme, Host: "norix.invalid"}}
		if proxy, err := http.ProxyFromEnvironment(target); err == nil && proxy != nil && proxyAddress(proxy) == address {
			return true
		}
	}
	return false
}

func proxyAddress(proxy *url.URL) string {
	port := proxy.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443", "socks5": "1080", "socks5h": "1080"}[proxy.Scheme]
	}
	return net.JoinHostPort(proxy.Hostname(), port)
}

// Dial opens a connection, and checks the address that the name has at that moment.
func (p Policy) Dial(ctx context.Context, network, address string) (net.Conn, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: dialTimeout}
	if !hostAllowlisted(host, p.Allowlist) {
		dialer.Control = func(_, remote string, _ syscall.RawConn) error {
			addr, err := netip.ParseAddrPort(remote)
			if err != nil {
				return err
			}
			if err := checkIP(net.IP(addr.Addr().AsSlice()), p.Allowlist); err != nil {
				return fmt.Errorf("host %s: %w", host, err)
			}
			return nil
		}
	}
	return dialer.DialContext(ctx, network, address)
}

// WithPrivateNetworks also accepts the private ranges, but never this machine nor the metadata address
// of a cloud provider. For services that companies usually run inside, such as sign-in.
func (p Policy) WithPrivateNetworks() Policy {
	p.Allowlist = append([]string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "fc00::/7"}, p.Allowlist...)
	return p
}

// Allows says if the one who runs the panel wrote this host, or its address, in the allowlist.
func (p Policy) Allows(host string) bool {
	return hostAllowlisted(host, p.Allowlist) || net.ParseIP(host) != nil && checkListed(net.ParseIP(host), p.Allowlist)
}

func checkListed(ip net.IP, allowlist []string) bool {
	blocked, _ := isBlockedIP(ip)
	return blocked && checkIP(ip, allowlist) == nil
}
