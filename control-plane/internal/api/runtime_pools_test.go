package api

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	paasv1 "github.com/D2LE2/norix/control-plane/internal/gen/v1"
)

// These paths start without a tenant, so they need the system pool. With the app pool, RLS hides
// the join token, the user and the session, and nobody could sign in or add a node (#365).
func TestRuntimeSystemPathsWorkUnderRLS(t *testing.T) {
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

	email := "pools" + time.Now().Format("150405.000000") + "@example.com"
	password := "integration-test-password"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	var org string
	if err := systemPool.QueryRow(ctx, `INSERT INTO organizations (name, slug) VALUES ('Pools', $1) RETURNING id::text`, email).Scan(&org); err != nil {
		t.Fatal(err)
	}
	if _, err := systemPool.Exec(ctx, `
		INSERT INTO users (organization_id, email, email_normalized, name, role, password_hash)
		VALUES ($1::uuid, $2, $2, 'Owner', 'owner', $3)`, org, email, hash); err != nil {
		t.Fatal(err)
	}

	login, err := NewAuthService(appPool, systemPool).Login(ctx, &paasv1.LoginRequest{Email: email, Password: password})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	identity, err := findActiveSession(ctx, systemPool, auth.HashSessionToken(login.GetToken()))
	if err != nil || identity.OrganizationID != org {
		t.Fatalf("session org=%q err=%v, want %q", identity.OrganizationID, err, org)
	}

	agents := NewAgentService(appPool, systemPool)
	join, err := agents.CreateJoinToken(contextWithSession(ctx, identity), &paasv1.CreateJoinTokenRequest{NodeName: "n1", TtlSeconds: 600})
	if err != nil {
		t.Fatalf("join token: %v", err)
	}
	node, err := agents.EnrollNode(ctx, &paasv1.EnrollNodeRequest{JoinToken: join.GetToken(), NodeName: "n1"})
	if err != nil {
		t.Fatalf("enroll: %v", err)
	}
	if found, err := db.FindNodeByTokenHash(ctx, systemPool, auth.HashSessionToken(node.GetNodeToken())); err != nil || found.OrganizationID != org {
		t.Fatalf("node org=%q err=%v, want %q", found.OrganizationID, err, org)
	}
}
