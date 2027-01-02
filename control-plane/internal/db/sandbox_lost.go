package db

import (
	"context"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// sandboxNodeLoss is NORIX_SANDBOX_NODE_LOSS_MINUTES: how long a node can be silent before its sandboxes start
// again in another one, without their files (#413). 0, the default: they wait for it.
func sandboxNodeLoss() time.Duration {
	minutes, _ := strconv.Atoi(os.Getenv("NORIX_SANDBOX_NODE_LOSS_MINUTES"))
	return time.Duration(max(minutes, 0)) * time.Minute
}

// MoveLostSandboxes starts again, in the connected nodes, what was running in the ones that are lost. The old
// node may be alive without the panel: when it comes back, it removes what is not in its list.
func MoveLostSandboxes(ctx context.Context, pool *pgxpool.Pool, tenantID string, connected []string) (moved []Sandbox, err error) {
	loss := sandboxNodeLoss()
	if loss == 0 || len(connected) == 0 {
		return nil, nil
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('sandbox ' || $1))`, tenantID); err != nil {
			return err
		}
		lost, err := querySandboxes(ctx, tx, `JOIN nodes lost ON lost.id = s.node_id
			WHERE s.state IN ('creating', 'running') AND s.expires_at > NOW() AND lost.status = 'offline'
			  AND lost.last_seen_at < NOW() - make_interval(secs => $1) AND NOT lost.id::text = ANY($2)
			  AND s.prepared_for IS NULL AND s.volumes = '[]' AND s.session_id IS NULL -- They, and the others of its session, are in the lost node.
			ORDER BY s.created_at LIMIT 100`, loss.Seconds(), connected)
		if err != nil || len(lost) == 0 {
			return err
		}
		for _, item := range lost {
			nodes, err := sandboxNodes(ctx, tx, connected)
			if err != nil {
				return err
			}
			// The same isolation as it had: who created it saw that one.
			for i := range nodes {
				if !slices.Contains(nodes[i].Tiers, item.Tier) {
					nodes[i].Usable = false
				} else {
					nodes[i].Tiers = []string{item.Tier}
				}
			}
			var problem *SandboxProblem
			if strings.HasPrefix(item.Template, SandboxAgentPrefix) || item.SnapshotID == "" && !slices.Contains(builtInTemplates, strings.ToLower(item.Template)) {
				continue // Its agent would not be there, or what it started from does not exist any more.
			}
			if item.SnapshotID != "" {
				if nodes, err = nodesOfSnapshot(ctx, tx, nodes, &item); errors.As(err, &problem) {
					continue // It waits: a node can get the copy later.
				} else if err != nil {
					return err
				}
			}
			node, _, err := ChooseSandboxNode(nodes, item, false)
			if errors.As(err, &problem) {
				continue // It waits: a node can have room later.
			}
			if err != nil {
				return err
			}
			// Generation 1 is what lets a node make its container (WantedSandbox.Fresh).
			if _, err := tx.Exec(ctx, `UPDATE sandboxes SET node_id = $2::uuid, state = 'creating', generation = 1, restore_generation = 0, pool_ready = FALSE, updated_at = NOW(),
				state_message = '' WHERE id = $1::uuid`, item.ID, node.ID); err != nil {
				return err
			}
			if err := writeAudit(ctx, tx, tenantID, "sandbox.moved", "sandbox", item.ID, AuditActor{}, map[string]string{"name": item.Name, "from": item.NodeName, "to": node.Name}); err != nil {
				return err
			}
			item.NodeID, item.NodeName = node.ID, node.Name
			moved = append(moved, item)
		}
		return nil
	})
	return moved, err
}
