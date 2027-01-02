package db

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DomainPage is a domain with the app that it opens and the node that receives its visits (#302).
type DomainPage struct {
	ID        string `json:"id"`
	Hostname  string `json:"hostname"`
	Status    string `json:"status"`
	LastError string `json:"last_error"`
	TLSMode   string `json:"tls_mode"`
	URL       string `json:"url"`
	AppID     string `json:"app_id"`
	AppName   string `json:"app_name"`
	AppStatus string `json:"app_status"`
	ProjectID string `json:"project_id"`
	Node      string `json:"node"`     // empty until the app has a node
	NoProxy   bool   `json:"no_proxy"` // that node has nothing that receives the visits

	NodeAddress string       `json:"-"`
	Proof       *DomainProof `json:"-"` // nil: it does not wait for a code
}

// ListDomainPages gives every domain, or only the one with this id.
func ListDomainPages(ctx context.Context, pool *pgxpool.Pool, tenantID, domainID string) ([]DomainPage, error) {
	out := []DomainPage{}
	err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		// The id comes from the address of the browser, so it may be anything.
		rows, err := tx.Query(ctx, `
			SELECT d.id::text, d.hostname, d.status, d.last_error, d.tls_mode,
			       w.id::text, w.name, w.status, w.project_id::text,
			       COALESCE(n.name, ''), COALESCE(n.edge_state = 'missing', FALSE), COALESCE(n.address, ''), p.domain, p.code
			FROM domain_routes d JOIN workloads w ON w.id = d.workload_id `+waitingProofSQL+`
			LEFT JOIN nodes n ON n.id = `+edgeNode+`
			WHERE $1 = '' OR d.id::text = $1
			ORDER BY d.hostname`, domainID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (d DomainPage, err error) {
			var domain, code *string
			err = row.Scan(&d.ID, &d.Hostname, &d.Status, &d.LastError, &d.TLSMode,
				&d.AppID, &d.AppName, &d.AppStatus, &d.ProjectID, &d.Node, &d.NoProxy, &d.NodeAddress, &domain, &code)
			d.Proof = waitingProof(domain, code)
			d.URL = DomainPublicURL(d.Hostname)
			d.NoProxy = d.NoProxy || strings.HasPrefix(d.LastError, NoProxyError)
			return d, err
		})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list domains: %w", err)
	}
	return out, nil
}
