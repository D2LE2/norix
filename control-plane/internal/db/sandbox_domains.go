package db

import (
	"context"
	"errors"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// setSandboxDomains makes the names of a sandbox the ones of its ports (#437). The caller has the row of the
// sandbox locked.
func setSandboxDomains(ctx context.Context, tx pgx.Tx, item Sandbox, ports []SandboxPort) error {
	names := []string{}
	for _, port := range ports {
		if port.Domain != "" {
			names = append(names, port.Domain)
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sandbox_domains WHERE sandbox_id = $1::uuid AND NOT hostname = ANY($2)`, item.ID, names); err != nil {
		return err
	}
	for _, port := range ports {
		if port.Domain == "" {
			continue
		}
		var app bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM domain_routes WHERE hostname = $1)`, port.Domain).Scan(&app); err != nil {
			return err
		}
		if app {
			return SandboxProblemf(SandboxInvalid, "%s is the domain of an app: remove it there first", port.Domain)
		}
		tag, err := tx.Exec(ctx, `INSERT INTO sandbox_domains (hostname, organization_id, sandbox_id, port) VALUES ($1, $2::uuid, $3::uuid, $4)
			ON CONFLICT (hostname) DO UPDATE SET port = EXCLUDED.port WHERE sandbox_domains.sandbox_id = EXCLUDED.sandbox_id`, port.Domain, item.OrganizationID, item.ID, port.Port)
		var refused *pgconn.PgError
		if errors.As(err, &refused) && refused.Code == "42501" || err == nil && tag.RowsAffected() == 0 {
			return SandboxProblemf(SandboxInvalid, "another sandbox already has %s", port.Domain)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// CheckSandboxDomain says if a person can use this name for a port.
func CheckSandboxDomain(hostname string, reserved ...string) error {
	if len(hostname) > 253 || !validHostname.MatchString(hostname) || !strings.Contains(hostname, ".") {
		return SandboxProblemf(SandboxInvalid, "%q is not a domain, such as demo.example.com", hostname)
	}
	if public, err := url.Parse(strings.TrimSpace(os.Getenv("NORIX_PUBLIC_URL"))); err == nil {
		reserved = append(reserved, public.Hostname())
	}
	reserved = append(reserved, strings.ToLower(strings.TrimSpace(os.Getenv("NORIX_PANEL_DOMAIN"))))
	if slices.Contains(reserved, hostname) {
		return SandboxProblemf(SandboxInvalid, "%s is the address of the panel: what answers in a sandbox cannot be there", hostname)
	}
	return nil
}

// SandboxOfDomain finds the sandbox and the port of a name, for a visitor, who has no organization.
func SandboxOfDomain(ctx context.Context, systemPool *pgxpool.Pool, hostname string) (id string, port int32, err error) {
	err = systemPool.QueryRow(ctx, `SELECT sandbox_id::text, port FROM sandbox_domains WHERE hostname = $1`, hostname).Scan(&id, &port)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrSandboxNotFound
	}
	return id, port, err
}
