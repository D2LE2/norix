package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// InvitationLife is how long the link of an invitation works.
const InvitationLife = 7 * 24 * time.Hour

var (
	ErrAccountExists     = errors.New("this email already has an account")
	ErrInvitationInvalid = errors.New("this invitation does not work: it was used, cancelled, or it expired")
	ErrPersonNotFound    = errors.New("this person is not in the organization")
	ErrPersonProtected   = errors.New("nobody can change the owner, or their own role")
)

// Person is someone who can enter the panel.
type Person struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	SSO       bool      `json:"sso"`
	TwoStep   bool      `json:"two_step"`
	CreatedAt time.Time `json:"created_at"`
}

type Invitation struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	InvitedBy string    `json:"invited_by"`
	ExpiresAt time.Time `json:"expires_at"`
	Expired   bool      `json:"expired"`
}

func ListPeople(ctx context.Context, pool *pgxpool.Pool, organizationID string) ([]Person, error) {
	return inTenant(ctx, pool, organizationID, func(tx pgx.Tx) ([]Person, error) {
		rows, err := tx.Query(ctx, `
			SELECT u.id::text, u.name, u.email, u.role, u.password_hash = $2, COALESCE(s.enabled, FALSE), u.created_at
			FROM users u LEFT JOIN user_totp_secrets s ON s.user_id = u.id
			WHERE u.organization_id = $1::uuid
			ORDER BY array_position(ARRAY['owner', 'admin', 'member'], u.role), lower(u.name), u.id`,
			organizationID, SSOPasswordPlaceholder)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowToStructByPos[Person])
	})
}

func ListInvitations(ctx context.Context, pool *pgxpool.Pool, organizationID string) ([]Invitation, error) {
	return inTenant(ctx, pool, organizationID, func(tx pgx.Tx) ([]Invitation, error) {
		rows, err := tx.Query(ctx, `
			SELECT id::text, email_normalized, role, invited_by, expires_at, expires_at <= NOW()
			FROM organization_invitations WHERE organization_id = $1::uuid ORDER BY created_at DESC, id`, organizationID)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowToStructByPos[Invitation])
	})
}

// CreateInvitation returns the token of the link, which is not stored. A new invitation for the
// same email replaces the old one, whose link stops working.
func CreateInvitation(ctx context.Context, appPool, systemPool *pgxpool.Pool, organizationID, email, role string, actor AuditActor) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	// In any organization: with the same email in two of them, nobody can sign in with a password.
	if _, err := FindUserByEmail(ctx, systemPool, email); !errors.Is(err, ErrUserNotFound) {
		if err == nil || errors.Is(err, ErrEmailInSeveralOrganizations) {
			return "", ErrAccountExists
		}
		return "", err
	}
	token, hash, err := auth.NewSessionToken()
	if err != nil {
		return "", err
	}
	return inTenant(ctx, appPool, organizationID, func(tx pgx.Tx) (string, error) {
		var id string
		if err := tx.QueryRow(ctx, `
			INSERT INTO organization_invitations (organization_id, email_normalized, role, token_hash, invited_by, expires_at)
			VALUES ($1::uuid, $2, $3, $4, $5, $6)
			ON CONFLICT (organization_id, email_normalized) DO UPDATE SET role = EXCLUDED.role,
				token_hash = EXCLUDED.token_hash, invited_by = EXCLUDED.invited_by, expires_at = EXCLUDED.expires_at, created_at = NOW()
			RETURNING id::text`, organizationID, email, role, hash, actor.Email, time.Now().UTC().Add(InvitationLife)).Scan(&id); err != nil {
			return "", fmt.Errorf("create invitation: %w", err)
		}
		return token, writeAudit(ctx, tx, organizationID, "user.invited", "invitation", id, actor, map[string]string{"email": email, "role": role})
	})
}

func DeleteInvitation(ctx context.Context, pool *pgxpool.Pool, organizationID, id string, actor AuditActor) error {
	_, err := inTenant(ctx, pool, organizationID, func(tx pgx.Tx) (struct{}, error) {
		var email string
		err := tx.QueryRow(ctx, `DELETE FROM organization_invitations WHERE organization_id = $1::uuid AND id::text = $2 RETURNING email_normalized`,
			organizationID, id).Scan(&email)
		if errors.Is(err, pgx.ErrNoRows) {
			return struct{}{}, ErrInvitationInvalid
		}
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, writeAudit(ctx, tx, organizationID, "user.invitation_cancelled", "invitation", id, actor, map[string]string{"email": email})
	})
	return err
}

// OpenInvitation says who a link is for. Whoever has the token may know it.
type OpenInvitation struct {
	Email        string `json:"email"`
	Organization string `json:"organization"`
	Role         string `json:"role"`
}

func FindInvitation(ctx context.Context, systemPool *pgxpool.Pool, token string) (OpenInvitation, error) {
	var found OpenInvitation
	err := systemPool.QueryRow(ctx, `
		SELECT i.email_normalized, o.name, i.role FROM organization_invitations i JOIN organizations o ON o.id = i.organization_id
		WHERE i.token_hash = $1 AND i.expires_at > NOW()`, auth.HashSessionToken(token)).Scan(&found.Email, &found.Organization, &found.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return OpenInvitation{}, ErrInvitationInvalid
	}
	return found, err
}

// AcceptInvitation creates the account and uses up the link, both or neither.
func AcceptInvitation(ctx context.Context, systemPool *pgxpool.Pool, token, name, passwordHash string) error {
	tx, err := systemPool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var organizationID, email, role string
	err = tx.QueryRow(ctx, `
		DELETE FROM organization_invitations WHERE token_hash = $1 AND expires_at > NOW()
		RETURNING organization_id::text, email_normalized, role`, auth.HashSessionToken(token)).Scan(&organizationID, &email, &role)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvitationInvalid
	}
	if err != nil {
		return fmt.Errorf("use invitation: %w", err)
	}
	// Two organizations can invite the same email: only one of them gets the account.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('norix_account:' || $1))`, email); err != nil {
		return err
	}
	var userID string
	err = tx.QueryRow(ctx, `
		INSERT INTO users (organization_id, email, email_normalized, name, role, password_hash)
		SELECT $1::uuid, $2, $2, $3, $4, $5 WHERE NOT EXISTS (SELECT 1 FROM users WHERE email_normalized = $2)
		RETURNING id::text`, organizationID, email, name, role, passwordHash).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrAccountExists
	}
	if err != nil {
		return fmt.Errorf("create the account: %w", err)
	}
	if err := joinDefaultTeam(ctx, tx, organizationID, userID, role); err != nil {
		return err
	}
	if err := writeAudit(ctx, tx, organizationID, "user.joined", "user", userID, AuditActor{UserID: userID, Email: email}, map[string]string{"role": role}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func joinDefaultTeam(ctx context.Context, tx pgx.Tx, organizationID, userID, role string) error {
	teamID, err := EnsureDefaultTeam(ctx, tx, organizationID, "")
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO team_members (organization_id, team_id, user_id, role) VALUES ($1::uuid, $2::uuid, $3::uuid, $4)
		ON CONFLICT (team_id, user_id) DO NOTHING`, organizationID, teamID, userID, role)
	return err
}

// ChangeRole gives a person the role admin or member, also in the teams where they had the old one.
func ChangeRole(ctx context.Context, pool *pgxpool.Pool, organizationID, userID, role string, actor AuditActor) error {
	return changePerson(ctx, pool, organizationID, userID, actor, func(tx pgx.Tx, email, old string) error {
		if _, err := tx.Exec(ctx, `UPDATE users SET role = $3, updated_at = NOW() WHERE organization_id = $1::uuid AND id = $2::uuid`, organizationID, userID, role); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE team_members SET role = $3 WHERE organization_id = $1::uuid AND user_id = $2::uuid AND role = $4`, organizationID, userID, role, old); err != nil {
			return err
		}
		if role == "member" {
			if err := dropInvitationsOf(ctx, tx, organizationID, email); err != nil {
				return err
			}
		}
		return writeAudit(ctx, tx, organizationID, "user.role_changed", "user", userID, actor, map[string]string{"email": email, "from": old, "to": role})
	})
}

// RemovePerson deletes the account with its sessions and tokens: the person is out at once.
func RemovePerson(ctx context.Context, pool *pgxpool.Pool, organizationID, userID string, actor AuditActor) error {
	return changePerson(ctx, pool, organizationID, userID, actor, func(tx pgx.Tx, email, _ string) error {
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE organization_id = $1::uuid AND user_id = $2::uuid`, organizationID, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM users WHERE organization_id = $1::uuid AND id = $2::uuid`, organizationID, userID); err != nil {
			return err
		}
		if err := dropInvitationsOf(ctx, tx, organizationID, email); err != nil {
			return err
		}
		return writeAudit(ctx, tx, organizationID, "user.removed", "user", userID, actor, map[string]string{"email": email})
	})
}

// dropInvitationsOf cancels the links that a person made: with one of them, a person who is no longer an
// admin could enter again as one (#678).
func dropInvitationsOf(ctx context.Context, tx pgx.Tx, organizationID, email string) error {
	_, err := tx.Exec(ctx, `DELETE FROM organization_invitations WHERE organization_id = $1::uuid AND lower(invited_by) = lower($2)`, organizationID, email)
	return err
}

func changePerson(ctx context.Context, pool *pgxpool.Pool, organizationID, userID string, actor AuditActor, change func(tx pgx.Tx, email, role string) error) error {
	_, err := inTenant(ctx, pool, organizationID, func(tx pgx.Tx) (struct{}, error) {
		var email, role string
		err := tx.QueryRow(ctx, `SELECT email, role FROM users WHERE organization_id = $1::uuid AND id::text = $2 FOR UPDATE`, organizationID, userID).Scan(&email, &role)
		if errors.Is(err, pgx.ErrNoRows) {
			return struct{}{}, ErrPersonNotFound
		}
		if err != nil {
			return struct{}{}, err
		}
		if role == "owner" || userID == actor.UserID {
			return struct{}{}, ErrPersonProtected
		}
		return struct{}{}, change(tx, email, role)
	})
	return err
}

// inTenant runs work in one transaction that only sees the rows of the organization.
func inTenant[T any](ctx context.Context, pool *pgxpool.Pool, organizationID string, work func(tx pgx.Tx) (T, error)) (T, error) {
	var none T
	tx, err := pool.Begin(ctx)
	if err != nil {
		return none, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, organizationID); err != nil {
		return none, err
	}
	result, err := work(tx)
	if err != nil {
		return none, err
	}
	return result, tx.Commit(ctx)
}
