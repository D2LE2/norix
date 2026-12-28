package db

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// HostedModeEnv makes the panel run nothing from its users on its own server (#677): no apps, builds,
// databases or sandboxes, and no copies of their repositories. All of it goes to the connected nodes.
const HostedModeEnv = "NORIX_HOSTED_MODE"

// HostedMode reports whether the panel runs nothing from its users on its own server.
func HostedMode() bool { return envOn(HostedModeEnv) }

func envOn(name string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

var (
	// ErrHostedSandbox: sandboxes only run on the server of the panel until v1.1.0.
	ErrHostedSandbox = errors.New("sandboxes are off: this panel runs nothing on its own server, and they cannot run on the nodes yet")
	// ErrHostedClone: reading a Compose file before it is deployed needs a copy of the repository.
	ErrHostedClone = errors.New("this panel does not copy repositories to its own server: deploy the Compose file without looking at its services first")
	// ErrPanelServerNode: its agent came with the installation of the panel.
	ErrPanelServerNode = errors.New("this node is the server of the panel, which runs nothing from its users")
)

// ErrHostedNoNode tells what to do when there is nowhere to run something.
const ErrHostedNoNode = "unschedulable: this panel runs nothing on its own server and no other node is connected; connect one in Nodes"

// installerTokenHash is the key of the agent that the installer puts next to the panel, or nil.
func installerTokenHash() []byte {
	if plain := strings.TrimSpace(os.Getenv(BootstrapJoinTokenEnv)); plain != "" {
		return auth.HashSessionToken(plain)
	}
	return nil
}

// onPanelServer is true for a node n on the server of the panel: its own row, or the agent that
// joined with the key $1 of the installer. Joining creates the node and uses the key at once.
const onPanelServer = `(n.is_local OR EXISTS (
	SELECT 1 FROM join_tokens j WHERE j.token_hash = $1 AND j.organization_id = n.organization_id
	  AND n.created_at BETWEEN j.consumed_at - INTERVAL '2 seconds' AND j.consumed_at + INTERVAL '2 seconds'))`

// PanelServerNode is a node on the server of the panel, and how many things it still has.
type PanelServerNode struct {
	ID, Name string
	Things   int
}

func panelServerNodes(ctx context.Context, tx pgx.Tx) ([]PanelServerNode, error) {
	rows, err := tx.Query(ctx, `
		SELECT n.id::text, n.name,
		       (SELECT COUNT(DISTINCT workload_id) FROM workload_replicas WHERE assigned_node_id = n.id)
		       + (SELECT COUNT(*) FROM managed_databases WHERE node_id = n.id)
		       + (SELECT COUNT(*) FROM compose_stacks WHERE assigned_node_id = n.id)
		FROM nodes n WHERE `+onPanelServer, installerTokenHash())
	if err != nil {
		return nil, fmt.Errorf("nodes on the server of the panel: %w", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (node PanelServerNode, err error) {
		return node, row.Scan(&node.ID, &node.Name, &node.Things)
	})
}

// PauseNodesOnPanelServer stops the scheduler from choosing them in hosted mode. What they already
// have stays as it is. It returns the ones that still have something.
func PauseNodesOnPanelServer(ctx context.Context, pool *pgxpool.Pool, tenantID string) (inUse []PanelServerNode, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		nodes, err := panelServerNodes(ctx, tx)
		if err != nil {
			return err
		}
		for _, node := range nodes {
			if node.Things > 0 {
				inUse = append(inUse, node)
			}
			if _, err := tx.Exec(ctx, `
				UPDATE nodes SET cordoned = TRUE, docker_socket = docker_socket AND NOT is_local,
				       containerd_socket = containerd_socket AND NOT is_local, updated_at = NOW()
				WHERE id = $1::uuid`, node.ID); err != nil {
				return err
			}
		}
		return nil
	})
	return inUse, err
}

// refusePanelServer fails when hosted mode is on and the node is on the server of the panel.
func refusePanelServer(ctx context.Context, tx pgx.Tx, nodeID string) error {
	if !HostedMode() {
		return nil
	}
	nodes, err := panelServerNodes(ctx, tx)
	if err != nil {
		return err
	}
	for _, node := range nodes {
		if node.ID == nodeID {
			return ErrPanelServerNode
		}
	}
	return nil
}
