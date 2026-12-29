package api

import (
	"context"
	"net/netip"
	"os"
	"strings"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
)

// AllowInsecureBootstrapEnv opts into first-admin bootstrap over plain HTTP
// from non-loopback clients (labs / Docker published ports before TLS).
const AllowInsecureBootstrapEnv = "NORIX_ALLOW_INSECURE_BOOTSTRAP"

const bootstrapInsecureHint = "first-admin bootstrap requires HTTPS or a loopback client " +
	"(ssh -L 8000:127.0.0.1:8000 user@host, then open http://127.0.0.1:8000). " +
	"For labs only set NORIX_ALLOW_INSECURE_BOOTSTRAP=1. " +
	"See docs/user/production-tls.md"

func insecureBootstrapAllowed() bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(AllowInsecureBootstrapEnv)))
	return v == "1" || v == "true" || v == "yes"
}

// forwardedHeader is what the guard needs from the request headers.
type forwardedHeader interface {
	Get(key string) string
	Values(key string) []string
}

// requestClaimsHTTPS is true for direct TLS, or for X-Forwarded-Proto from a trusted proxy. From
// anybody else that header is spoofable.
func requestClaimsHTTPS(remoteAddr string, header forwardedHeader, tlsActive bool, trusted []netip.Prefix) bool {
	if tlsActive {
		return true
	}
	peer, ok := parseAddress(remoteAddr)
	if !ok || !isTrusted(peer, trusted) {
		return false
	}
	proto := header.Get("X-Forwarded-Proto")
	if proto == "" {
		proto = header.Get("X-Forwarded-Protocol")
	}
	// Take rightmost / last value if comma-separated.
	if i := strings.LastIndex(proto, ","); i >= 0 {
		proto = proto[i+1:]
	}
	return strings.EqualFold(strings.TrimSpace(proto), "https")
}

// BootstrapTransportAllowed reports whether the password of the first admin may travel over this
// connection. It looks at the real client: behind a proxy on this host, every peer is loopback (#368).
func BootstrapTransportAllowed(remoteAddr string, header forwardedHeader, tlsActive bool, trusted []netip.Prefix) bool {
	if insecureBootstrapAllowed() || requestClaimsHTTPS(remoteAddr, header, tlsActive, trusted) {
		return true
	}
	client, ok := parseAddress(clientAddress(remoteAddr, header.Values("X-Forwarded-For"), trusted))
	return ok && client.IsLoopback()
}

func requireSecureBootstrap(ctx context.Context) error {
	if insecureBootstrapAllowed() {
		return nil
	}
	callInfo, ok := connect.CallInfoForServerContext(ctx)
	if !ok {
		return connect.NewError(connect.CodeFailedPrecondition, bootstrapInsecureHint)
	}
	// Connect v2 puts the TCP peer on CallInfo.PeerAddr. TransportInfo is
	// *connecthttp.ServerInfo and does not expose RemoteAddr().
	remoteAddr := callInfo.PeerAddr
	tlsActive := false
	if info, ok := connecthttp.ServerInfoForContext(ctx); ok && info.TLS() != nil {
		tlsActive = true
	}
	if BootstrapTransportAllowed(remoteAddr, callInfo.RequestHeader(), tlsActive, trustedProxies()) {
		return nil
	}
	return connect.NewError(connect.CodeFailedPrecondition, bootstrapInsecureHint)
}
