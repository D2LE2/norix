package api

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"

	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

func TestDeriveBootstrapToken(t *testing.T) {
	// The test scripts compute the same value with openssl: see norix_bootstrap_token.
	if got, want := deriveBootstrapToken(bytes.Repeat([]byte{0xab}, 32)), "6b6422fdad0e3358e09c6eec1b58e811"; got != want {
		t.Fatalf("token = %s, want %s", got, want)
	}
	if deriveBootstrapToken([]byte("a")) == deriveBootstrapToken([]byte("b")) {
		t.Fatal("two keys give the same token")
	}
}

// The first visitor of a new installation cannot take the owner account (#368).
func TestBootstrapNeedsToken(t *testing.T) {
	ownerURL := os.Getenv("NORIX_TEST_EMPTY_DATABASE_URL")
	if ownerURL == "" {
		t.Skip("NORIX_TEST_EMPTY_DATABASE_URL required: a database without an owner")
	}
	t.Setenv(AllowInsecureBootstrapEnv, "1")
	ctx := context.Background()
	if err := db.Migrate(ownerURL); err != nil {
		t.Fatal(err)
	}
	systemPool, err := db.OpenSystem(ctx, ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer systemPool.Close()
	service := NewAuthService(systemPool, systemPool)
	logged := func() string {
		t.Helper()
		var out bytes.Buffer
		if err := service.LogBootstrapToken(ctx, slog.New(slog.NewJSONHandler(&out, nil))); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	create := func(token string) error {
		_, err := service.CreateInitialAdmin(ctx, &paasv1.CreateInitialAdminRequest{
			OrganizationName: "First", AdminName: "First", AdminEmail: "first@example.com",
			AdminPassword: "integration-test-password", BootstrapToken: token,
		})
		return err
	}

	if !strings.Contains(logged(), `"bootstrap_token":"`+bootstrapToken()+`"`) {
		t.Fatal("the log does not have the token")
	}
	for _, token := range []string{"", "wrong", bootstrapToken()[:31]} {
		if err := create(token); connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Fatalf("token %q: %v, want permission denied", token, err)
		}
	}
	if err := create(" " + strings.ToUpper(bootstrapToken()) + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := create(bootstrapToken()); connect.CodeOf(err) != connect.CodeAlreadyExists {
		t.Fatalf("second use: %v, want already exists", err)
	}
	if out := logged(); out != "" {
		t.Fatalf("the token is still logged: %s", out)
	}
}
