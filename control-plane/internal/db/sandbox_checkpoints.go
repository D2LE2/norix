package db

import (
	"context"
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// MaxCheckpoints is how many one sandbox can have. They also count in the space of the copies.
const MaxCheckpoints = 50

// AddCheckpoint saves that a sandbox is making one (#487). The caller makes it, and calls EndSandboxSnapshot.
func AddCheckpoint(ctx context.Context, pool *pgxpool.Pool, tenantID string, item Sandbox, label string, metadata map[string]string, memory bool) (SandboxSnapshot, error) {
	size := 0
	for name, value := range metadata {
		size += len(name) + len(value)
	}
	if utf8.RuneCountInString(label) > 200 || strings.Contains(label, "\x00") || len(metadata) > 20 || size > 4096 {
		return SandboxSnapshot{}, SandboxProblemf(SandboxInvalid, "the label has at most 200 letters, and the metadata 20 values with 4 KB together")
	}
	return addSnapshot(ctx, pool, tenantID, item, "checkpoint "+rand.Text(), memory, false, maxSnapshotSeconds, func(tx pgx.Tx, id string) error {
		var count int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM sandbox_snapshots WHERE sandbox_id = $1::uuid AND checkpoint AND state <> 'failed'`, item.ID).Scan(&count); err != nil {
			return err
		}
		if count >= MaxCheckpoints {
			return SandboxProblemf(SandboxQuota, "this sandbox has %d checkpoints, and that is the most: delete some, or say how many to keep", count)
		}
		_, err := tx.Exec(ctx, `UPDATE sandbox_snapshots SET checkpoint = TRUE, label = $2, metadata = $3, parent_id = (SELECT checkpoint_id FROM sandboxes WHERE id = $4::uuid) WHERE id = $1::uuid`,
			id, label, nonNilMap(metadata), item.ID)
		return err
	})
}

// EndCheckpoint puts the sandbox on a checkpoint that was made, and deletes the oldest ones if somebody said how many
// to keep.
func EndCheckpoint(ctx context.Context, pool *pgxpool.Pool, tenantID string, made SandboxSnapshot, keep int32) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE sandboxes SET checkpoint_id = $2::uuid WHERE id = $1::uuid`, made.SandboxID, made.ID); err != nil {
			return err
		}
		if keep <= 0 {
			return nil
		}
		rows, err := tx.Query(ctx, `SELECT id::text FROM sandbox_snapshots WHERE sandbox_id = $1::uuid AND checkpoint AND state <> 'creating' ORDER BY state = 'failed', created_at DESC OFFSET $2`, made.SandboxID, keep)
		if err != nil {
			return err
		}
		old, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, id := range old {
			if err := dropCheckpoint(ctx, tx, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// dropCheckpoint leaves the ones after it after the one before it.
func dropCheckpoint(ctx context.Context, tx pgx.Tx, id string) error {
	for _, sql := range []string{
		`UPDATE sandbox_snapshots c SET parent_id = o.parent_id FROM sandbox_snapshots o WHERE o.id = $1::uuid AND c.parent_id = o.id`,
		`UPDATE sandboxes s SET checkpoint_id = o.parent_id FROM sandbox_snapshots o WHERE o.id = $1::uuid AND s.checkpoint_id = o.id`,
		`DELETE FROM sandbox_snapshots WHERE id = $1::uuid`,
	} {
		if _, err := tx.Exec(ctx, sql, id); err != nil {
			return err
		}
	}
	return nil
}

// endCheckpoints deletes the ones of the sandboxes that ended.
func endCheckpoints(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `DELETE FROM sandbox_snapshots c WHERE c.checkpoint AND NOT EXISTS (SELECT 1 FROM sandboxes s WHERE s.id = c.sandbox_id AND s.state NOT IN ('expired', 'deleted'))
		AND NOT EXISTS (SELECT 1 FROM sandboxes s WHERE s.snapshot_id = c.id AND s.state = 'creating')`)
	return err
}

// ListCheckpoints has the oldest first.
func ListCheckpoints(ctx context.Context, pool *pgxpool.Pool, tenantID, sandboxID string) (found []SandboxSnapshot, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		found, err = querySnapshots(ctx, tx, `WHERE c.checkpoint AND c.sandbox_id::text = $1 ORDER BY c.created_at, c.id`, sandboxID)
		return err
	})
	return found, err
}

func oneCheckpoint(ctx context.Context, tx pgx.Tx, id string) (SandboxSnapshot, error) {
	found, err := querySnapshots(ctx, tx, `WHERE c.checkpoint AND c.id::text = $1`, id)
	if err == nil && len(found) == 0 {
		err = SandboxProblemf(SandboxNotFound, "this checkpoint does not exist")
	}
	if err != nil {
		return SandboxSnapshot{}, err
	}
	return found[0], nil
}

func DeleteCheckpoint(ctx context.Context, pool *pgxpool.Pool, tenantID, id string) (gone SandboxSnapshot, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if gone, err = oneCheckpoint(ctx, tx, id); err != nil {
			return err
		}
		if gone.State == SnapshotCreating {
			return SandboxProblemf(SandboxNotRunning, "this checkpoint is being made: wait until it ends")
		}
		var using bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sandboxes WHERE snapshot_id = $1::uuid AND state = 'creating')`, id).Scan(&using); err != nil {
			return err
		}
		if using {
			return SandboxProblemf(SandboxNotRunning, "a sandbox is starting from this checkpoint: wait until it runs")
		}
		return dropCheckpoint(ctx, tx, gone.ID)
	})
	return gone, err
}

// CheckpointOf is one of this sandbox that can be used. Empty: the one where the sandbox is.
func CheckpointOf(ctx context.Context, pool *pgxpool.Pool, tenantID string, item Sandbox, id string) (found SandboxSnapshot, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		found, err = checkpointOf(ctx, tx, item, id)
		return err
	})
	return found, err
}

func checkpointOf(ctx context.Context, tx pgx.Tx, item Sandbox, id string) (SandboxSnapshot, error) {
	if id == "" {
		if id = item.CheckpointID; id == "" {
			return SandboxSnapshot{}, SandboxProblemf(SandboxNotFound, "the sandbox %s has no checkpoint", item.Name)
		}
	}
	found, err := oneCheckpoint(ctx, tx, id)
	if err == nil && found.SandboxID != item.ID {
		err = SandboxProblemf(SandboxNotFound, "this checkpoint does not exist")
	}
	if err == nil && found.State != SnapshotReady {
		err = SandboxProblemf(SandboxNotRunning, "this checkpoint cannot be used: it is %s", found.State)
	}
	return found, err
}

// RestoreCheckpoint sends a sandbox back. Its node does it once, with the next list.
func RestoreCheckpoint(ctx context.Context, pool *pgxpool.Pool, tenantID, sandboxID, id string) (item Sandbox, to SandboxSnapshot, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if item, err = oneSandbox(ctx, tx, sandboxID); err != nil {
			return err
		}
		if to, err = checkpointOf(ctx, tx, item, id); err != nil {
			return err
		}
		states := []string{SandboxRunning, SandboxStopped, SandboxPaused, SandboxFailed}
		if !slices.Contains(states, item.State) {
			return SandboxProblemf(SandboxNotRunning, "the sandbox %s is %s, and it cannot go back now", item.Name, item.State)
		}
		if item.State != SandboxRunning {
			if err := checkRoomToStart(ctx, tx, tenantID, item.ID); err != nil {
				return err
			}
		}
		var knows, there bool
		if err := tx.QueryRow(ctx, `SELECT n.sandbox_restores, EXISTS (SELECT 1 FROM sandbox_snapshot_nodes h WHERE h.snapshot_id = $2::uuid AND h.node_id = n.id AND h.ready) FROM nodes n WHERE n.id::text = $1`,
			item.NodeID, to.ID).Scan(&knows, &there); err != nil {
			return fmt.Errorf("the node of the sandbox: %w", err)
		}
		if !knows {
			return SandboxProblemf(SandboxUnsupported, "the agent of the node %s is from before the checkpoints: update it in Nodes", item.NodeName)
		}
		if !there {
			return SandboxProblemf(SandboxNotFound, "this checkpoint is on another node, and the sandbox is now on %s", item.NodeName)
		}
		tag, err := tx.Exec(ctx, `
			UPDATE sandboxes SET state = 'creating', state_message = '', pool_ready = FALSE, updated_at = NOW(), last_active_at = NOW(),
				snapshot_id = $2::uuid, checkpoint_id = $2::uuid, generation = generation + 1, restore_generation = generation + 1
			WHERE id = $1::uuid AND state = ANY($3) AND expires_at > NOW()`, item.ID, to.ID, states)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return SandboxProblemf(SandboxNotRunning, "the sandbox %s changed in the meantime: try again", item.Name)
		}
		item, err = oneSandbox(ctx, tx, item.ID)
		return err
	})
	return item, to, err
}
