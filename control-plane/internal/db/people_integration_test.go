package db_test

import (
	"errors"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
)

func (f *adoptFixture) teamRole(user string) (role string) {
	f.t.Helper()
	f.must(f.admin.QueryRow(f.ctx, `SELECT role FROM team_members WHERE user_id = $1::uuid`, user).Scan(&role))
	return role
}

func TestInvitationWorksOnce(t *testing.T) {
	f := newAdoptFixture(t)
	actor := db.AuditActor{Email: "owner@example.com"}
	email := "New." + time.Now().Format("150405.000000") + "@Example.com"
	old, err := db.CreateInvitation(f.ctx, f.app, f.admin, f.org, email, "member", actor)
	f.must(err)
	token, err := db.CreateInvitation(f.ctx, f.app, f.admin, f.org, email, "admin", actor)
	f.must(err)
	if _, err := db.FindInvitation(f.ctx, f.admin, old); !errors.Is(err, db.ErrInvitationInvalid) {
		t.Fatalf("the replaced link still works: %v", err)
	}
	other, _ := seedTenant(t, f.ctx, f.admin, "other"+t.Name(), "other"+email)
	if items, err := db.ListInvitations(f.ctx, f.app, other); err != nil || len(items) != 0 {
		t.Fatalf("another organization sees %v, %v", items, err)
	}
	f.must(db.AcceptInvitation(f.ctx, f.admin, token, "New", "hash"))
	if err := db.AcceptInvitation(f.ctx, f.admin, token, "Again", "hash"); !errors.Is(err, db.ErrInvitationInvalid) {
		t.Fatalf("the link works twice: %v", err)
	}
	user, err := db.FindUserByEmail(f.ctx, f.admin, email)
	f.must(err)
	if user.OrganizationID != f.org || user.Role != "admin" || f.teamRole(user.ID) != "admin" {
		t.Fatalf("user = %+v", user)
	}
	for _, org := range []string{f.org, other} {
		if _, err := db.CreateInvitation(f.ctx, f.app, f.admin, org, email, "member", actor); !errors.Is(err, db.ErrAccountExists) {
			t.Fatalf("an email with an account was invited: %v", err)
		}
	}
}

func TestInvitationExpiresAndIsCancelled(t *testing.T) {
	f := newAdoptFixture(t)
	email := "late." + time.Now().Format("150405.000000") + "@example.com"
	token, err := db.CreateInvitation(f.ctx, f.app, f.admin, f.org, email, "member", db.AuditActor{})
	f.must(err)
	items, err := db.ListInvitations(f.ctx, f.app, f.org)
	f.must(err)
	if len(items) != 1 || items[0].Expired {
		t.Fatalf("invitations = %+v", items)
	}
	f.exec(`UPDATE organization_invitations SET expires_at = NOW() WHERE id = $1::uuid`, items[0].ID)
	if err := db.AcceptInvitation(f.ctx, f.admin, token, "Late", "hash"); !errors.Is(err, db.ErrInvitationInvalid) {
		t.Fatalf("an expired link works: %v", err)
	}
	f.must(db.DeleteInvitation(f.ctx, f.app, f.org, items[0].ID, db.AuditActor{}))
	if err := db.DeleteInvitation(f.ctx, f.app, f.org, items[0].ID, db.AuditActor{}); !errors.Is(err, db.ErrInvitationInvalid) {
		t.Fatalf("cancelled twice: %v", err)
	}
}

func TestChangeAndRemovePerson(t *testing.T) {
	f := newAdoptFixture(t)
	var owner string
	f.must(f.admin.QueryRow(f.ctx, `SELECT id::text FROM users WHERE organization_id = $1::uuid`, f.org).Scan(&owner))
	// Someone who enters with SSO is a member, also in the default team.
	person, err := db.FindOrCreateSSOUser(f.ctx, f.admin, f.org, "sso."+time.Now().Format("150405.000000")+"@example.com", "Sso")
	f.must(err)
	if person.Role != "member" || f.teamRole(person.ID) != "member" {
		t.Fatalf("role = %s, in the team = %s", person.Role, f.teamRole(person.ID))
	}
	actor := db.AuditActor{UserID: owner}
	f.must(db.ChangeRole(f.ctx, f.app, f.org, person.ID, "admin", actor))
	if role := f.teamRole(person.ID); role != "admin" {
		t.Fatalf("role in the team = %s", role)
	}
	// Who loses the role cannot come back with a link that they made.
	invite := func(by string) string {
		token, err := db.CreateInvitation(f.ctx, f.app, f.admin, f.org, "back."+time.Now().Format("150405.000000000")+"@example.com", "admin", db.AuditActor{Email: by})
		f.must(err)
		return token
	}
	gone := func(token string) {
		t.Helper()
		if _, err := db.FindInvitation(f.ctx, f.admin, token); !errors.Is(err, db.ErrInvitationInvalid) {
			t.Fatalf("the link still works: %v", err)
		}
	}
	mine, kept := invite(person.Email), invite("owner@example.com")
	f.must(db.ChangeRole(f.ctx, f.app, f.org, person.ID, "member", actor))
	gone(mine)
	if _, err := db.FindInvitation(f.ctx, f.admin, kept); err != nil {
		t.Fatalf("the link of another person: %v", err)
	}
	f.must(db.ChangeRole(f.ctx, f.app, f.org, person.ID, "admin", actor))
	mine = invite(person.Email)
	for who, by := range map[string]string{owner: person.ID, person.ID: person.ID} {
		if err := db.RemovePerson(f.ctx, f.app, f.org, who, db.AuditActor{UserID: by}); !errors.Is(err, db.ErrPersonProtected) {
			t.Fatalf("the owner or oneself was removed: %v", err)
		}
	}
	other, _ := seedTenant(t, f.ctx, f.admin, "other"+t.Name(), "o"+person.Email)
	if err := db.RemovePerson(f.ctx, f.app, other, person.ID, actor); !errors.Is(err, db.ErrPersonNotFound) {
		t.Fatalf("another organization removed the person: %v", err)
	}
	_, hash, err := auth.NewSessionToken()
	f.must(err)
	f.must(db.CreateSession(f.ctx, f.admin, f.org, person.ID, hash, time.Now().Add(time.Hour)))
	f.must(db.RemovePerson(f.ctx, f.app, f.org, person.ID, actor))
	gone(mine)
	var left int
	f.must(f.admin.QueryRow(f.ctx, `SELECT (SELECT count(*) FROM sessions WHERE user_id = $1::uuid) + (SELECT count(*) FROM team_members WHERE user_id = $1::uuid)`, person.ID).Scan(&left))
	people, err := db.ListPeople(f.ctx, f.app, f.org)
	f.must(err)
	if left != 0 || len(people) != 1 || people[0].ID != owner {
		t.Fatalf("left = %d, people = %+v", left, people)
	}
}
