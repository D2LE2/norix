package db_test

import (
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestSSOSecretIsEncrypted(t *testing.T) {
	f := newAdoptFixture(t)
	provider := db.SSOProvider{Name: "company", Kind: "oidc", IssuerURL: "https://id.example.com", ClientID: "norix", Enabled: true}
	check := func(want string) {
		t.Helper()
		var id, stored string
		f.must(f.admin.QueryRow(f.ctx, `SELECT id::text, client_secret_enc FROM sso_providers WHERE organization_id = $1::uuid`, f.org).Scan(&id, &stored))
		if strings.Contains(stored, want) {
			t.Fatalf("the database has the plain secret: %q", stored)
		}
		found, err := db.GetSSOProviderByID(f.ctx, f.admin, id)
		f.must(err)
		if found.ClientSecret != want {
			t.Fatalf("secret = %q, want %q", found.ClientSecret, want)
		}
	}
	save := func(secret string) {
		t.Helper()
		_, err := db.UpsertSSOProvider(f.ctx, f.app, f.org, provider, secret, db.AuditActor{})
		f.must(err)
	}

	save("first-secret")
	check("first-secret")
	// The panel says "leave it empty to keep the one that is saved".
	save("")
	check("first-secret")
	save("second-secret")
	check("second-secret")

	// A row of an older version.
	_, err := f.admin.Exec(f.ctx, `UPDATE sso_providers SET client_secret_enc = 'old-secret', client_secret_nonce = NULL WHERE organization_id = $1::uuid`, f.org)
	f.must(err)
	encrypted, err := db.BackfillEncryptSSOSecrets(f.ctx, f.admin)
	f.must(err)
	if encrypted < 1 {
		t.Fatal("the old secret was not encrypted")
	}
	check("old-secret")
	again, err := db.BackfillEncryptSSOSecrets(f.ctx, f.admin)
	f.must(err)
	if again != 0 {
		t.Fatalf("encrypted %d rows twice", again)
	}
}
