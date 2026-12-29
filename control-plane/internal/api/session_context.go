package api

import (
	"context"
	"fmt"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func contextWithSession(ctx context.Context, identity auth.SessionIdentity) context.Context {
	return context.WithValue(ctx, sessionContextKey{}, identity)
}

func SessionFromContext(ctx context.Context) (auth.SessionIdentity, bool) {
	identity, ok := ctx.Value(sessionContextKey{}).(auth.SessionIdentity)
	return identity, ok
}

type sessionContextKey struct{}

// findActiveSession never returns a session that is only for enrolling a second factor.
func findActiveSession(ctx context.Context, pool *pgxpool.Pool, tokenHash []byte) (auth.SessionIdentity, error) {
	return findSession(ctx, pool, tokenHash, false)
}

// findSessionFor also accepts an enrollment session, but only to enrol.
func findSessionFor(ctx context.Context, pool *pgxpool.Pool, procedure string, tokenHash []byte) (auth.SessionIdentity, error) {
	enrolls := procedure == "/v1.TeamService/EnableTOTP" || procedure == "/v1.TeamService/VerifyTOTP"
	return findSession(ctx, pool, tokenHash, enrolls)
}

func findSession(ctx context.Context, pool *pgxpool.Pool, tokenHash []byte, allowEnrollment bool) (auth.SessionIdentity, error) {
	var identity auth.SessionIdentity
	err := pool.QueryRow(ctx, `
		SELECT s.user_id::text, s.organization_id::text, u.email, u.name, u.role, s.expires_at
		FROM sessions s
		JOIN users u ON u.id = s.user_id AND u.organization_id = s.organization_id
		WHERE s.token_hash = $1
		  AND ($2 OR NOT s.totp_enrollment)
		  AND s.revoked_at IS NULL
		  AND s.expires_at > NOW()`, tokenHash, allowEnrollment).Scan(
		&identity.UserID,
		&identity.OrganizationID,
		&identity.Email,
		&identity.Name,
		&identity.Role,
		&identity.ExpiresAt,
	)
	if err != nil {
		return auth.SessionIdentity{}, fmt.Errorf("lookup active session: %w", err)
	}
	if identity.ExpiresAt.Before(time.Now().UTC()) {
		return auth.SessionIdentity{}, fmt.Errorf("session expired: %w", pgx.ErrNoRows)
	}
	return identity, nil
}
