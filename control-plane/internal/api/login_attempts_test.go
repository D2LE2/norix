package api

import (
	"context"
	"os"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

// Guessing one account is limited, and the answers do not say which emails exist (#366).
func TestLoginAttempts(t *testing.T) {
	ownerURL, appURL := os.Getenv("NORIX_TEST_DATABASE_URL"), os.Getenv("NORIX_TEST_APP_DATABASE_URL")
	if ownerURL == "" || appURL == "" {
		t.Skip("NORIX_TEST_DATABASE_URL and NORIX_TEST_APP_DATABASE_URL required")
	}
	ctx := context.Background()
	if err := db.Migrate(ownerURL); err != nil {
		t.Fatal(err)
	}
	appPool, err := db.Open(ctx, appURL)
	if err != nil {
		t.Fatal(err)
	}
	defer appPool.Close()
	systemPool, err := db.OpenSystem(ctx, ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer systemPool.Close()

	const password = "integration-test-password"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().Format("150405.000000") + "@example.com"
	var orgs [2]string
	for i := range orgs {
		if err := systemPool.QueryRow(ctx, `INSERT INTO organizations (name, slug) VALUES ('Login', $1) RETURNING id::text`, string(rune('a'+i))+stamp).Scan(&orgs[i]); err != nil {
			t.Fatal(err)
		}
	}
	addUser := func(org, email, hash string) {
		t.Helper()
		if _, err := systemPool.Exec(ctx, `
			INSERT INTO users (organization_id, email, email_normalized, name, role, password_hash)
			VALUES ($1::uuid, $2, $2, 'U', 'member', $3)`, org, email, hash); err != nil {
			t.Fatal(err)
		}
	}
	addUser(orgs[0], "user"+stamp, hash)
	addUser(orgs[0], "sso"+stamp, db.SSOPasswordPlaceholder)
	addUser(orgs[0], "both"+stamp, hash)
	addUser(orgs[1], "both"+stamp, hash)

	service := NewAuthService(appPool, systemPool)
	login := func(email, password string) error {
		_, err := service.Login(ctx, &paasv1.LoginRequest{Email: email, Password: password})
		return err
	}
	for range 2 * authAttemptLimit {
		if err := login("user"+stamp, password); err != nil {
			t.Fatalf("right password: %v", err)
		}
	}
	wrong := login("user"+stamp, "wrong").Error()
	for _, email := range []string{"nobody" + stamp, "sso" + stamp, "both" + stamp} {
		if err := login(email, "wrong"); err == nil || err.Error() != wrong {
			t.Errorf("%s: %v, want the same answer as a wrong password: %s", email, err, wrong)
		}
	}
	if err := login("both"+stamp, password); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("email in two organizations: %v, want an explicit error", err)
	}

	for _, email := range []string{"user" + stamp, "nobody" + stamp} {
		for range authAttemptLimit - 1 {
			if err := login(email, "wrong"); connect.CodeOf(err) != connect.CodeUnauthenticated {
				t.Fatalf("%s: %v", email, err)
			}
		}
		if err := login(email, password); connect.CodeOf(err) != connect.CodeResourceExhausted {
			t.Errorf("%s after %d failures: %v, want locked", email, authAttemptLimit, err)
		}
	}
}
