package api

import (
	"context"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

type names map[string]string

func (n names) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	switch value := n[host]; value {
	case "":
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	case "broken":
		return nil, errors.New("timeout")
	default:
		return []netip.Addr{netip.MustParseAddr(value)}, nil
	}
}

func TestWhereADomainPoints(t *testing.T) {
	resolver := names{"good.example.com.": "203.0.113.9", "cdn.example.com.": "198.51.100.1", "home.example.com.": "10.0.0.4", "slow.example.com.": "broken"}
	panel := netip.MustParseAddr("203.0.113.1")
	own := []netip.Prefix{netip.MustParsePrefix("172.18.0.0/16")}
	for _, test := range []struct {
		host, node, address string
		dns, want           string
		found               int
	}{
		{"good.example.com", "fra-1", "203.0.113.9", "ok", "203.0.113.9", 1},
		{"cdn.example.com", "fra-1", "203.0.113.9", "other", "203.0.113.9", 1},
		{"new.example.com", "fra-1", "203.0.113.9", "missing", "203.0.113.9", 0},
		{"slow.example.com", "fra-1", "203.0.113.9", "unknown", "203.0.113.9", 0},
		{"home.example.com", "fra-1", "203.0.113.9", "other", "203.0.113.9", 0}, // it does not show a private address
		{"new.example.com", "local", "172.18.0.5", "missing", "203.0.113.1", 0}, // Docker address: the server of the panel
		{"new.example.com", "local", "127.0.0.1", "missing", "203.0.113.1", 0},
		{"new.example.com", "", "", "missing", "", 0}, // the app has no node yet
		{"app.localhost", "local", "127.0.0.1", "local", "203.0.113.1", 0},
	} {
		got := checkDNS(context.Background(), resolver, db.DomainPage{Hostname: test.host, Node: test.node, NodeAddress: test.address}, panel, own)
		if got.DNS != test.dns || got.Address != test.want || len(got.Found) != test.found {
			t.Errorf("%s on %q: %s, %q, %v", test.host, test.address, got.DNS, got.Address, got.Found)
		}
	}
	got := checkDNS(context.Background(), resolver, db.DomainPage{Hostname: "good.example.com", Node: "local", NodeAddress: "127.0.0.1"}, netip.Addr{}, own)
	if got.DNS != "unknown" || got.Address != "" {
		t.Errorf("without a public address: %+v", got)
	}
}

func TestCertificateNeedsDNS(t *testing.T) {
	pages := []db.DomainPage{{Hostname: "a.localhost", TLSMode: "internal"}, {Hostname: "new.example.com", TLSMode: "acme", Node: "fra-1", NodeAddress: "203.0.113.9"}}
	got := checkDomains(context.Background(), names{}, pages, netip.Addr{}, nil)
	if got[0].Certificate != "internal" || got[1].Certificate != "unknown" || got[1].Hostname != "new.example.com" {
		t.Errorf("%+v", got)
	}
}

func TestPanelAddress(t *testing.T) {
	resolver := names{"panel.example.com.": "203.0.113.1"}
	for value, want := range map[string]string{
		"https://panel.example.com": "203.0.113.1", "http://203.0.113.2:8080": "203.0.113.2",
		"http://localhost:8080": "invalid IP", "http://127.0.0.1:8080": "invalid IP", "": "invalid IP", "https://gone.example.com": "invalid IP",
	} {
		t.Setenv("NORIX_PUBLIC_URL", value)
		if got := panelAddress(context.Background(), resolver).String(); got != want {
			t.Errorf("%q: %s, want %s", value, got, want)
		}
	}
}

func TestCertificateState(t *testing.T) {
	server := httptest.NewTLSServer(http.NotFoundHandler())
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	address := server.Listener.Addr().String()
	if got := certificateState(context.Background(), address, "example.com", roots); got != "ok" {
		t.Errorf("valid: %s", got)
	}
	if got := certificateState(context.Background(), address, "other.test", roots); got != "waiting" {
		t.Errorf("another name: %s", got)
	}
	if got := certificateState(context.Background(), address, "example.com", x509.NewCertPool()); got != "waiting" {
		t.Errorf("nobody trusts it: %s", got)
	}
	server.Close()
	if got := certificateState(context.Background(), address, "example.com", roots); got != "closed" {
		t.Errorf("no answer: %s", got)
	}
}
