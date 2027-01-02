package db

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DomainProof is the TXT record that proves whose a domain is (#829).
type DomainProof struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func proofRecord(domain, code string) DomainProof {
	return DomainProof{Name: "_norix." + domain, Value: "norix-verify=" + code}
}

// domainToProve: whoever has the domain has its wildcard.
func domainToProve(hostname string) string { return strings.TrimPrefix(hostname, "*.") }

// DomainProofWanted says if the new domains of an organization need a code.
func DomainProofWanted(ctx context.Context, pool *pgxpool.Pool, tenantID string) (wanted bool, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT domain_proof FROM organizations WHERE id = $1::uuid`, tenantID).Scan(&wanted)
	})
	return wanted, err
}

// SetDomainProof changes it for the new domains. The ones that open stay and, without it, the ones that wait open too.
func SetDomainProof(ctx context.Context, pool *pgxpool.Pool, tenantID string, wanted bool, actor AuditActor) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE organizations SET domain_proof = $2 WHERE id = $1::uuid AND domain_proof <> $2`, tenantID, wanted)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		action := "domain.proof_on"
		if !wanted {
			action = "domain.proof_off"
			if err := openProvedDomains(ctx, tx, tenantID, ""); err != nil {
				return err
			}
		}
		return writeAudit(ctx, tx, tenantID, action, "organization", tenantID, actor, nil)
	})
}

// needsProof says if a new name has to wait, and then it has a code. A name that only works in a private network
// has no public DNS where the code could be.
func needsProof(ctx context.Context, tx pgx.Tx, tenantID, hostname string) (bool, error) {
	if IsLocalName(hostname) {
		return false, nil
	}
	var needed bool
	if err := tx.QueryRow(ctx, `
		SELECT domain_proof AND NOT EXISTS (SELECT FROM domain_proofs p WHERE p.proved_at IS NOT NULL AND is_below($2, p.domain))
		FROM organizations WHERE id = $1::uuid`, tenantID, hostname).Scan(&needed); err != nil || !needed {
		return false, err
	}
	_, err := tx.Exec(ctx, `INSERT INTO domain_proofs (organization_id, domain, code) VALUES ($1::uuid, $2, $3) ON CONFLICT DO NOTHING`,
		tenantID, domainToProve(hostname), strings.ToLower(rand.Text()))
	return true, err
}

// GetDomainProof gives the record of a name that has to be proved, or nil when it does not.
func GetDomainProof(ctx context.Context, pool *pgxpool.Pool, tenantID, hostname string) (proof *DomainProof, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		needed, err := needsProof(ctx, tx, tenantID, hostname)
		if err != nil || !needed {
			return err
		}
		record, err := readProof(ctx, tx, hostname)
		proof = &record
		return err
	})
	return proof, err
}

func readProof(ctx context.Context, tx pgx.Tx, hostname string) (DomainProof, error) {
	domain, code := domainToProve(hostname), ""
	err := tx.QueryRow(ctx, `SELECT code FROM domain_proofs WHERE domain = $1`, domain).Scan(&code)
	return proofRecord(domain, code), err
}

// ProveDomain compares what its DNS has with the code. Once it is right, this domain and the names below it open.
func ProveDomain(ctx context.Context, pool *pgxpool.Pool, tenantID, hostname string, found []string) (proved bool, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		record, err := readProof(ctx, tx, hostname)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if proved = slices.Contains(found, record.Value); !proved {
			return nil
		}
		domain := domainToProve(hostname)
		tag, err := tx.Exec(ctx, `UPDATE domain_proofs SET proved_at = NOW() WHERE domain = $1 AND proved_at IS NULL`, domain)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if err := openProvedDomains(ctx, tx, tenantID, domain); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "domain.proved", "domain", domain, AuditActor{}, map[string]string{"hostname": domain})
	})
	return proved, err
}

// openProvedDomains lets the names of a domain open, or all of them when it is empty.
func openProvedDomains(ctx context.Context, tx pgx.Tx, tenantID, domain string) error {
	generation, err := nextEdgeGeneration(ctx, tx, tenantID, "domain proved")
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE domain_routes SET waits_proof = FALSE, status = 'pending', edge_generation = $2, updated_at = NOW() WHERE waits_proof AND ($1 = '' OR is_below(hostname, $1))`, domain, generation); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE sandbox_domains SET waits_proof = FALSE WHERE waits_proof AND ($1 = '' OR is_below(hostname, $1))`, domain)
	return err
}

// checkStackDomains looks at the names that a Compose app did not have. It has no page for the code, so a name that
// is not proved is refused, with its record.
func checkStackDomains(ctx context.Context, tx pgx.Tx, tenantID, stackID string, domains map[string]string) error {
	names := []string{}
	for _, name := range domains {
		names = append(names, NormalizeHostname(name))
	}
	if err := lockHostnames(ctx, tx, names...); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT name FROM unnest($2::text[]) name WHERE name <> ''
		AND NOT EXISTS (SELECT FROM compose_stacks c, jsonb_each_text(c.domains) d WHERE c.id = $1::uuid AND lower(d.value) = name)
		ORDER BY name`, stackID, names)
	if err != nil {
		return err
	}
	added, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, name := range added {
		if err := checkFreeName(ctx, tx, tenantID, name); err != nil {
			return err
		}
		needed, err := needsProof(ctx, tx, tenantID, name)
		if err != nil {
			return err
		}
		if needed {
			record, err := readProof(ctx, tx, name)
			if err != nil {
				return err
			}
			return DomainProblem(fmt.Sprintf("%s: prove that it is yours. Create the TXT record %s with the value %s, and save again", name, record.Name, record.Value))
		}
	}
	return nil
}

// WaitingPorts gives the names of a sandbox that wait for their code.
func WaitingPorts(ctx context.Context, pool *pgxpool.Pool, tenantID, sandboxID string) (map[string]DomainProof, error) {
	out := map[string]DomainProof{}
	err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT d.hostname, p.domain, p.code FROM sandbox_domains d JOIN domain_proofs p ON p.domain = regexp_replace(d.hostname, '^\*\.', '')
			WHERE d.sandbox_id = $1::uuid AND d.waits_proof AND d.freed_at IS NULL`, sandboxID)
		if err != nil {
			return err
		}
		var hostname, domain, code string
		_, err = pgx.ForEachRow(rows, []any{&hostname, &domain, &code}, func() error {
			out[hostname] = proofRecord(domain, code)
			return nil
		})
		return err
	})
	return out, err
}
