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

// domainStays is how many days a name stays with its organization after its sandbox ended. The DNS of its owner still
// points to this server, and another organization could answer there.
const domainStays = 30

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
	if err := lockHostnames(ctx, tx, names...); err != nil {
		return err
	}
	for _, port := range ports {
		if port.Domain == "" {
			continue
		}
		var used bool
		var app string
		if err := tx.QueryRow(ctx, `SELECT domain_of_an_app($1), COALESCE((SELECT w.name FROM domain_routes d JOIN workloads w ON w.id = d.workload_id
			WHERE same_visitors(d.hostname, $1) LIMIT 1), (SELECT c.name FROM compose_stacks c, jsonb_each_text(c.domains) d WHERE same_visitors(d.value, $1) LIMIT 1), '')`, port.Domain).Scan(&used, &app); err != nil {
			return err
		}
		if app != "" {
			return SandboxProblemf(SandboxInvalid, "%s is the domain of the app %q: remove it there first", port.Domain, app)
		}
		if used {
			return SandboxProblemf(SandboxInvalid, "%s is the domain of an app: remove it there first", port.Domain)
		}
		waits, err := needsProof(ctx, tx, item.OrganizationID, port.Domain)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO sandbox_domains (hostname, organization_id, sandbox_id, port, waits_proof) VALUES ($1, $2::uuid, $3::uuid, $4, $5)
			ON CONFLICT (hostname) DO UPDATE SET port = EXCLUDED.port, sandbox_id = EXCLUDED.sandbox_id, freed_at = NULL,
			-- One that opens goes on.
			waits_proof = EXCLUDED.waits_proof AND (sandbox_domains.waits_proof OR sandbox_domains.freed_at IS NOT NULL) WHERE sandbox_domains.sandbox_id = EXCLUDED.sandbox_id OR sandbox_domains.freed_at IS NOT NULL`, port.Domain, item.OrganizationID, item.ID, port.Port, waits)
		var refused *pgconn.PgError
		if errors.As(err, &refused) && refused.Code == "42501" || err == nil && tag.RowsAffected() == 0 {
			return SandboxProblemf(SandboxInvalid, "%s is of another sandbox. One that ends keeps its names for its organization for %d days, because the DNS can still point here", port.Domain, domainStays)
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
	if isPanelAddress(hostname) || slices.Contains(reserved, hostname) {
		return SandboxProblemf(SandboxInvalid, "%s is the address of the panel: what answers in a sandbox cannot be there", hostname)
	}
	return nil
}

func isPanelAddress(hostname string) bool {
	for _, name := range []string{"NORIX_PUBLIC_URL", "NORIX_PANEL_ADDRESS", "NORIX_WEB_ORIGIN", "CORS_ALLOWED_ORIGINS"} {
		for address := range strings.SplitSeq(os.Getenv(name), ",") {
			if panel, err := url.Parse(strings.TrimSpace(address)); err == nil && strings.EqualFold(panel.Hostname(), hostname) {
				return true
			}
		}
	}
	return strings.EqualFold(strings.TrimSpace(os.Getenv("NORIX_PANEL_DOMAIN")), hostname)
}

// SandboxOfDomain finds the sandbox and the port of a name, for a visitor, who has no organization.
func SandboxOfDomain(ctx context.Context, systemPool *pgxpool.Pool, hostname string) (id string, port int32, err error) {
	err = systemPool.QueryRow(ctx, `SELECT sandbox_id::text, port FROM sandbox_domains WHERE hostname = $1 AND freed_at IS NULL AND NOT waits_proof`, hostname).Scan(&id, &port)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrSandboxNotFound
	}
	return id, port, err
}
