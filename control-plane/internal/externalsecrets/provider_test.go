package externalsecrets

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
)

var local = gitssrf.Policy{Allowlist: []string{"127.0.0.1"}}

func TestReferences(t *testing.T) {
	text := "postgres://app:${secret:vault:kv/app#DB_PASSWORD}@db/${secret:aws:arn:aws:secretsmanager:eu-west-1:1:secret:x}"
	refs := Refs(text)
	if len(refs) != 2 || refs[0] != (Ref{"vault", "kv/app", "DB_PASSWORD"}) || refs[1].Path != "arn:aws:secretsmanager:eu-west-1:1:secret:x" || Malformed(text) {
		t.Fatalf("%+v", refs)
	}
	if got := Fill(text, func(r Ref) string { return "<" + r.Store + "$1>" }); got != "postgres://app:<vault$1>@db/<aws$1>" {
		t.Fatal(got)
	}
	for _, bad := range []string{"${secret:vault}", "${secret:Vault:kv/a#b}", "${secret:vault:kv/a#b", "${secret:vault:#b}"} {
		if !Malformed(bad) {
			t.Errorf("%s was accepted", bad)
		}
	}
	for _, other := range []string{"", "${PORT:-80}", "$secret", "{secret:a:b}"} {
		if Malformed(other) || Refs(other) != nil {
			t.Errorf("%s was taken as a reference", other)
		}
	}
}

func TestVault(t *testing.T) {
	logins, valid := 0, ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/auth/approle/login" {
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), `"secret_id":"good"`) {
				http.Error(w, `{"errors":["invalid secret id"]}`, http.StatusBadRequest)
				return
			}
			logins++
			valid = "token-" + strings.Repeat("x", logins)
			_, _ = w.Write([]byte(`{"auth":{"client_token":"` + valid + `","lease_duration":3600}}`))
			return
		}
		if r.Header.Get("X-Vault-Token") != valid || r.Header.Get("X-Vault-Namespace") != "team" {
			http.Error(w, "{}", http.StatusForbidden)
			return
		}
		switch r.URL.EscapedPath() {
		case "/v1/kv/data/my%20app/web":
			_, _ = w.Write([]byte(`{"data":{"data":{"PASSWORD":"p4ss","PORT":5432}}}`))
		case "/v1/kv/data/broken":
			http.Error(w, "", http.StatusServiceUnavailable)
		default:
			http.Error(w, `{"errors":[]}`, http.StatusNotFound)
		}
	}))
	defer server.Close()
	config := Config{Kind: "vault", Address: server.URL, Namespace: "team", RoleID: "r", SecretID: "good"}
	provider := New(config, local, nil)
	for _, test := range []struct {
		path, key, want string
		err             error
	}{
		{"kv/my app/web", "PASSWORD", "p4ss", nil},
		{"kv/my app/web", "PORT", "5432", nil},
		{"kv/my app/web", "OTHER", "", ErrNotFound},
		{"kv/none", "A", "", ErrNotFound},
		{"kv/../sys/x", "A", "", ErrNotFound},
		{"kv/broken", "A", "", ErrDown},
	} {
		if got, err := provider.Get(t.Context(), test.path, test.key); got != test.want || !errors.Is(err, test.err) {
			t.Errorf("%s#%s = %q, %v", test.path, test.key, got, err)
		}
	}
	if logins != 1 {
		t.Errorf("%d logins", logins)
	}
	valid = "somebody ended the token"
	if got, err := provider.Get(t.Context(), "kv/my app/web", "PASSWORD"); got != "p4ss" || err != nil {
		t.Errorf("after the token ended: %q, %v", got, err)
	}
	if err := provider.Enter(t.Context()); err != nil {
		t.Error(err)
	}
	config.SecretID = "bad"
	if err := New(config, local, nil).Enter(t.Context()); !errors.Is(err, ErrDenied) {
		t.Errorf("enter with wrong credentials: %v", err)
	}
	if _, err := New(config, local, nil).Get(t.Context(), "kv/x", "A"); !errors.Is(err, ErrDenied) {
		t.Errorf("wrong credentials: %v", err)
	}
	// The address is checked again in each connection.
	if _, err := New(config, gitssrf.Policy{}, nil).Get(t.Context(), "kv/x", "A"); !errors.Is(err, ErrDown) {
		t.Errorf("a private address: %v", err)
	}
	server.Close()
	if _, err := New(config, local, nil).Get(t.Context(), "kv/x", "A"); !errors.Is(err, ErrDown) {
		t.Errorf("without a server: %v", err)
	}
}

func TestAWS(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(r.Header.Get("Authorization"), "Credential=AKIA1/") || !strings.Contains(r.Header.Get("Authorization"), "/eu-west-1/secretsmanager/aws4_request") {
			http.Error(w, `{"__type":"UnrecognizedClientException"}`, http.StatusBadRequest)
			return
		}
		switch {
		case strings.Contains(string(body), `"prod/db"`):
			_, _ = w.Write([]byte(`{"SecretString":"{\"password\":\"p4ss\"}"}`))
		case strings.Contains(string(body), `"other/db"`), strings.Contains(string(body), `"norix-check"`):
			http.Error(w, `{"__type":"AccessDeniedException"}`, http.StatusBadRequest)
		case strings.Contains(string(body), `"binary"`):
			_, _ = w.Write([]byte(`{"SecretBinary":"AAAA"}`))
		default:
			http.Error(w, `{"__type":"com.amazonaws#ResourceNotFoundException"}`, http.StatusBadRequest)
		}
	}))
	defer server.Close()
	config := Config{Kind: "aws", Address: server.URL, Region: "eu-west-1", AccessKeyID: "AKIA1", SecretAccessKey: "s"}
	provider := New(config, local, nil)
	for _, test := range []struct {
		path, key, want string
		err             error
	}{
		{"prod/db", "password", "p4ss", nil},
		{"prod/db", "", `{"password":"p4ss"}`, nil},
		{"prod/db", "user", "", ErrNotFound},
		{"none", "", "", ErrNotFound},
		{"binary", "", "", ErrNotFound},
	} {
		if got, err := provider.Get(t.Context(), test.path, test.key); got != test.want || !errors.Is(err, test.err) {
			t.Errorf("%s#%s = %q, %v", test.path, test.key, got, err)
		}
	}
	if _, err := provider.Get(t.Context(), "other/db", ""); !errors.Is(err, ErrDenied) {
		t.Errorf("a secret that the policy does not reach: %v", err)
	}
	// AWS knew the key, and that is all that it asks.
	if err := provider.Enter(t.Context()); err != nil {
		t.Error(err)
	}
	config.AccessKeyID = "other"
	if err := New(config, local, nil).Enter(t.Context()); !errors.Is(err, ErrDenied) {
		t.Errorf("enter with wrong credentials: %v", err)
	}
	if _, err := New(config, local, nil).Get(t.Context(), "prod/db", ""); !errors.Is(err, ErrDenied) {
		t.Errorf("wrong credentials: %v", err)
	}
}

func TestCheck(t *testing.T) {
	vault := Config{Kind: "vault", Address: "https://203.0.113.5", RoleID: "r", SecretID: "s"}
	aws := Config{Kind: "aws", Region: "eu-west-1", AccessKeyID: "a", SecretAccessKey: "s"}
	for name, test := range map[string]struct {
		config Config
		change func(*Config)
		ok     bool
	}{
		"vault":            {vault, func(*Config) {}, true},
		"aws":              {aws, func(*Config) {}, true},
		"without tls":      {vault, func(c *Config) { c.Address = "http://203.0.113.5" }, false},
		"allowed, no tls":  {vault, func(c *Config) { c.Address = "http://127.0.0.1:8200" }, true},
		"private":          {vault, func(c *Config) { c.Address = "https://10.0.0.4" }, false},
		"metadata":         {vault, func(c *Config) { c.Address = "https://169.254.169.254" }, false},
		"no secret id":     {vault, func(c *Config) { c.SecretID = "" }, false},
		"identity":         {vault, func(c *Config) { c.RoleID, c.SecretID, c.JWTRole, c.JWTAudience = "", "", "norix", "vault" }, true},
		"identity and key": {vault, func(c *Config) { c.JWTRole, c.JWTAudience = "norix", "vault" }, false},
		"no audience":      {vault, func(c *Config) { c.RoleID, c.SecretID, c.JWTRole = "", "", "norix" }, false},
		"region as a host": {aws, func(c *Config) { c.Region = "x.evil.com/" }, false},
		"another kind":     {aws, func(c *Config) { c.Kind = "file" }, false},
	} {
		config := test.config
		test.change(&config)
		if _, err := config.Check(local); (err == nil) != test.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}
