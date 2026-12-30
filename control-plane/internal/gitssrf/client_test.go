package gitssrf

import (
	"context"
	"net"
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
	for host, want := range map[string]bool{"10.1.2.3": true, "192.168.1.1": true, "127.0.0.1": false, "169.254.169.254": false, "100.100.100.200": false, "fd00:ec2::254": false, "fd00::1": true} {
		if err := (Policy{Allowlist: internal}).validateResolvedHost(host); (err == nil) != want {
			t.Errorf("%s: %v", host, err)
		}
	}
}

// #678: a repository that moved keeps working, and git stays at the address that Norix checked.
func TestGitRemote(t *testing.T) {
	var place string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/old") {
			http.Redirect(w, r, place+"/new/repo.git/info/refs?"+r.URL.RawQuery, http.StatusMovedPermanently)
		}
	}))
	defer server.Close()
	place = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	http.DefaultTransport.(*http.Transport).TLSClientConfig = server.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	http.DefaultTransport.(*http.Transport).TLSClientConfig.InsecureSkipVerify = true
	defer func() { http.DefaultTransport.(*http.Transport).TLSClientConfig = nil }()

	policy := Policy{Allowlist: []string{"localhost"}, Resolver: mapResolver{"localhost": {net.ParseIP("127.0.0.1")}}}
	remote, options, err := policy.GitRemote(context.Background(), strings.Replace(place, "://", "://me:key@", 1)+"/old/")
	port := place[strings.LastIndex(place, ":")+1:]
	if want := strings.Replace(place, "://", "://me:key@", 1) + "/new/repo.git"; err != nil || remote != want {
		t.Fatalf("remote = %s, %v", remote, err)
	}
	if text := strings.Join(options, " "); !strings.Contains(text, "http.followRedirects=false") || !strings.Contains(text, "http.curloptResolve=localhost:"+port+":127.0.0.1") {
		t.Errorf("options = %s", text)
	}
	if remote, options, err := policy.GitRemote(context.Background(), place+"/new/repo.git"); err != nil || remote != place+"/new/repo.git" || len(options) != 4 {
		t.Errorf("a repository in its place: %s %v %v", remote, options, err)
	}
}

// An allowlist can open the network of a cloud, but not the address that gives the keys of the server.
func TestARangeDoesNotOpenTheMetadata(t *testing.T) {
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
