package gitssrf

import (
	"net/http"
	"net/http/httptest"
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
	for host, want := range map[string]bool{"10.1.2.3": true, "192.168.1.1": true, "127.0.0.1": false, "169.254.169.254": false} {
		if err := (Policy{Allowlist: internal}).validateResolvedHost(host); (err == nil) != want {
			t.Errorf("%s: %v", host, err)
		}
	}
}
