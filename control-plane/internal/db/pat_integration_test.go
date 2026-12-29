package db_test

import (
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestScopeOfAnAccessToken(t *testing.T) {
	f := newAdoptFixture(t)
	var userID string
	f.must(f.admin.QueryRow(f.ctx, `UPDATE users SET role = 'owner' WHERE organization_id = $1::uuid RETURNING id::text`, f.org).Scan(&userID))
	create := func(scopes ...string) (string, error) {
		_, plain, err := db.CreateUserAPIToken(f.ctx, f.app, f.org, userID, "test", scopes, nil, db.AuditActor{UserID: userID})
		return plain, err
	}
	check := func(plain, role string, readOnly bool) {
		t.Helper()
		found, err := db.FindIdentityByPATHash(f.ctx, f.admin, auth.HashSessionToken(plain))
		f.must(err)
		if found.Role != role || found.ReadOnly != readOnly {
			t.Fatalf("role = %q, read only = %v", found.Role, found.ReadOnly)
		}
	}

	all, err := create()
	f.must(err)
	check(all, "owner", false)
	read, err := create(db.ScopeRead)
	f.must(err)
	check(read, "member", true)
	for _, scopes := range [][]string{{"write"}, {"read", "*"}} {
		if _, err := create(scopes...); err == nil {
			t.Fatalf("created a token with %v", scopes)
		}
	}
	// Before, the API saved any word and no code looked at it.
	_, err = f.admin.Exec(f.ctx, `UPDATE user_api_tokens SET scopes = '{deploy}' WHERE token_hash = $1`, auth.HashSessionToken(all))
	f.must(err)
	check(all, "member", true)
}
