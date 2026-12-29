package api

import (
	"log/slog"
	"net/netip"
	"os"
	"strings"
	"sync"
)

// TrustedProxiesEnv lists the addresses (CIDR or IP, comma separated) of the proxies in front of
// Norix. Only they may say who the client is with X-Forwarded-For. Loopback is always trusted.
const TrustedProxiesEnv = "NORIX_TRUSTED_PROXIES"

var trustedProxies = sync.OnceValue(func() []netip.Prefix {
	return parseTrustedProxies(os.Getenv(TrustedProxiesEnv))
})

func parseTrustedProxies(value string) []netip.Prefix {
	prefixes := []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")}
	for _, entry := range strings.Split(value, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if ip, err := netip.ParseAddr(entry); err == nil {
			prefixes = append(prefixes, netip.PrefixFrom(ip, ip.BitLen()))
			continue
		}
		prefix, err := netip.ParsePrefix(entry)
		if err != nil {
			slog.Warn("ignoring invalid trusted proxy", "env", TrustedProxiesEnv, "value", entry)
			continue
		}
		prefixes = append(prefixes, prefix)
	}
	return prefixes
}

// clientAddress returns the IP of the client. A proxy appends the address it saw to the end of
// X-Forwarded-For, so it reads from the right and stops at the first address that is not a trusted
// proxy: what comes before it was written by the client.
func clientAddress(peerAddr string, forwardedFor []string, trusted []netip.Prefix) string {
	address, ok := parseAddress(peerAddr)
	if !ok {
		return "unknown"
	}
	hops := strings.Split(strings.Join(forwardedFor, ","), ",")
	for i := len(hops) - 1; i >= 0 && isTrusted(address, trusted); i-- {
		next, ok := parseAddress(hops[i])
		if !ok {
			break
		}
		address = next
	}
	return address.String()
}

func parseAddress(value string) (netip.Addr, bool) {
	value = strings.TrimSpace(value)
	if withPort, err := netip.ParseAddrPort(value); err == nil {
		return withPort.Addr().Unmap().WithZone(""), true
	}
	address, err := netip.ParseAddr(strings.Trim(value, "[]"))
	return address.Unmap().WithZone(""), err == nil
}

func isTrusted(address netip.Addr, trusted []netip.Prefix) bool {
	for _, prefix := range trusted {
		if prefix.Contains(address) {
			return true
		}
	}
	return false
}

// addressGroup is what the limiter counts: one IPv4, or one IPv6 /64, since a single client usually
// owns a whole /64.
func addressGroup(address string) string {
	ip, err := netip.ParseAddr(address)
	if err != nil || ip.Is4() {
		return address
	}
	prefix, err := ip.Prefix(64)
	if err != nil {
		return address
	}
	return prefix.String()
}
