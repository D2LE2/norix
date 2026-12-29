package gitssrf

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestHTTPClientChecksTheConnection(t *testing.T) {
	private := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("secret"))
	}))
	defer private.Close()

	// A redirect from an allowed name to a private address.
	public := httptest.NewServer(http.RedirectHandler(private.URL, http.StatusFound))
	defer public.Close()
	name := strings.Replace(public.URL, "127.0.0.1", "localhost", 1)

	policy := Policy{Allowlist: []string{"localhost"}}
	if resp, err := policy.HTTPClient(5 * time.Second).Get(name); err == nil {
		resp.Body.Close()
		t.Fatal("followed a redirect to a private address")
	} else if !strings.Contains(err.Error(), "loopback") {
		t.Fatalf("other error: %v", err)
	}
	// A name that is not allowed and points to this machine.
	if resp, err := (Policy{}).HTTPClient(5 * time.Second).Get(name); err == nil {
		resp.Body.Close()
		t.Fatal("connected to this machine")
	}
	policy.Allowlist = append(policy.Allowlist, "127.0.0.1")
	resp, err := policy.HTTPClient(5 * time.Second).Get(name)
	if err != nil {
		t.Fatalf("an allowed address: %v", err)
	}
	resp.Body.Close()

	internal := Policy{}.WithPrivateNetworks().Allowlist
	for host, want := range map[string]bool{"10.1.2.3": true, "192.168.1.1": true, "127.0.0.1": false, "169.254.169.254": false, "100.100.100.200": false, "fd00:ec2::254": false} {
		if err := (Policy{Allowlist: internal}).validateResolvedHost(host); (err == nil) != want {
			t.Errorf("%s: %v", host, err)
		}
	}
}

// An allowlist can open the network of a cloud, but never the address that gives the keys of the server.
func TestMetadataIsNeverAllowed(t *testing.T) {
	policy := Policy{Allowlist: []string{"169.254.0.0/16", "100.64.0.0/10"}}
	if err := policy.validateResolvedHost("169.254.1.1"); err != nil {
		t.Error(err)
	}
	for _, host := range []string{"169.254.169.254", "100.100.100.200", "::ffff:169.254.169.254"} {
		if policy.validateResolvedHost(host) == nil {
			t.Errorf("%s is allowed", host)
		}
	}
}

func TestOnlyTheProxyItselfIsAProxy(t *testing.T) {
	for proxy, want := range map[string]string{"http://10.0.0.9:3128": "10.0.0.9:3128", "http://10.0.0.9": "10.0.0.9:80", "https://10.0.0.9": "10.0.0.9:443"} {
		address, err := url.Parse(proxy)
		if err != nil {
			t.Fatal(err)
		}
		if got := proxyAddress(address); got != want {
			t.Errorf("%s = %s", proxy, got)
		}
	}
}
