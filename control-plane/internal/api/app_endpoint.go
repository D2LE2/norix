package api

import (
	"context"
	"net"
	"net/netip"
	"os"
	"strconv"
	"sync"

	"connectrpc.com/connect/v2"
)

// nodeAddress returns the IP that the panel sees for the node of this call, or nothing.
func nodeAddress(ctx context.Context) string {
	callInfo, ok := connect.CallInfoForServerContext(ctx)
	if !ok {
		return ""
	}
	address, ok := parseAddress(clientAddress(callInfo.PeerAddr, callInfo.RequestHeader().Values("X-Forwarded-For"), trustedProxies()))
	if !ok {
		return ""
	}
	return address.String()
}

// appEndpoint returns the URL of an application on the port of its server (#571). 127.0.0.1 means the
// server of the panel, or not known: the panel then uses the address that the browser has.
func appEndpoint(address string, port int32, own []netip.Prefix) string {
	if port <= 0 {
		return ""
	}
	host := "127.0.0.1"
	if ip, ok := parseAddress(address); ok && !ip.IsLoopback() && !isTrusted(ip, own) {
		host = ip.String()
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(int(port)))
}

// ownPrefixes returns the networks of the container of the panel: an agent there is on the same server,
// and its address is only for Docker. Without a container, its neighbours are other servers, so only
// its own addresses count.
var ownPrefixes = sync.OnceValue(func() []netip.Prefix {
	_, err := os.Stat("/.dockerenv")
	container := err == nil
	addresses, _ := net.InterfaceAddrs()
	prefixes := make([]netip.Prefix, 0, len(addresses))
	for _, address := range addresses {
		prefix, err := netip.ParsePrefix(address.String())
		if err != nil {
			continue
		}
		if !container {
			prefix = netip.PrefixFrom(prefix.Addr(), prefix.Addr().BitLen())
		}
		prefixes = append(prefixes, prefix)
	}
	return prefixes
})
