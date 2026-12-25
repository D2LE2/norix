package api

import (
	"net/netip"
	"testing"
)

func TestAppEndpoint(t *testing.T) {
	own := []netip.Prefix{netip.MustParsePrefix("172.18.0.0/16"), netip.MustParsePrefix("10.0.0.5/32")}
	for _, c := range []struct {
		name, address string
		port          int32
		want          string
	}{
		{"another server", "10.0.0.7", 20000, "http://10.0.0.7:20000"},
		{"IPv6", "2001:db8::7", 20000, "http://[2001:db8::7]:20000"},
		{"agent in a container next to the panel", "172.18.0.4", 20000, "http://127.0.0.1:20000"},
		{"agent on the server of the panel", "10.0.0.5", 20000, "http://127.0.0.1:20000"},
		{"loopback", "127.0.0.1", 20000, "http://127.0.0.1:20000"},
		{"not known yet", "", 20000, "http://127.0.0.1:20000"},
		{"not an address", "x/../y", 20000, "http://127.0.0.1:20000"},
		{"no port", "10.0.0.7", 0, ""},
	} {
		if got := appEndpoint(c.address, c.port, own); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
