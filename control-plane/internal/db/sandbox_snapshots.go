package db

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SandboxSnapshot is a copy of a sandbox, in the node where it was (#403). With its memory, the ones that start
// from it go on where it was (#423).
type SandboxSnapshot struct {
	ID        string
	ProjectID string
	Name      string
	SandboxID string
	NodeID    string
	NodeName  string
	Nodes     []string // The names of the ones that have it.
	Outside   bool     // Also in the S3 of the organization.
	Memory    bool
	Internal  bool
	State     string
	Message   string
	SizeBytes int64
	Tier      string
	Template  string
	CPU       int32
	MemoryMB  int32
	DiskMB    int32
	Env       map[string]string
	ExpiresAt time.Time
	CreatedAt time.Time

	// Of a checkpoint (#487).
	Checkpoint      bool
	Label, ParentID string
	Metadata        map[string]string
}

const (
	SnapshotCreating = "creating"
	SnapshotReady    = "ready"
	SnapshotFailed   = "failed"

	defaultSnapshotSeconds = 30 * 86400
	maxSnapshotSeconds     = 365 * 86400
	maxSnapshots           = 100 // In each organization.
	// What a copy can take to be made. After it, the panel that asked for it is not there any more.
	snapshotTime = 30 * time.Minute
)

const snapshotColumns = `c.id::text, c.project_id::text, c.name, COALESCE(c.sandbox_id::text, ''), COALESCE(c.node_id::text, ''), COALESCE(n.name, ''), c.memory, c.internal, c.state,
	c.message, c.size_bytes, c.tier, c.template, c.cpu, c.memory_mb, c.disk_mb, c.env_vars, c.expires_at, c.created_at, c.stored_key <> '', c.checkpoint, c.label, c.metadata, COALESCE(c.parent_id::text, ''),
	COALESCE((SELECT array_agg(o.name ORDER BY o.name) FROM sandbox_snapshot_nodes h JOIN nodes o ON o.id = h.node_id WHERE h.snapshot_id = c.id AND h.ready), '{}')`

func querySnapshots(ctx context.Context, tx pgx.Tx, rest string, args ...any) ([]SandboxSnapshot, error) {
	rows, err := tx.Query(ctx, `SELECT `+snapshotColumns+` FROM sandbox_snapshots c LEFT JOIN nodes n ON n.id = c.node_id `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (c SandboxSnapshot, err error) {
		return c, row.Scan(&c.ID, &c.ProjectID, &c.Name, &c.SandboxID, &c.NodeID, &c.NodeName, &c.Memory, &c.Internal, &c.State,
			&c.Message, &c.SizeBytes, &c.Tier, &c.Template, &c.CPU, &c.MemoryMB, &c.DiskMB, &c.Env, &c.ExpiresAt, &c.CreatedAt, &c.Outside, &c.Checkpoint, &c.Label, &c.Metadata, &c.ParentID, &c.Nodes)
	})
}

func oneSnapshot(ctx context.Context, tx pgx.Tx, id string) (SandboxSnapshot, error) {
	found, err := querySnapshots(ctx, tx, `WHERE c.id::text = $1`, id)
	if err == nil && len(found) == 0 {
		err = SandboxProblemf(SandboxNotFound, "this copy does not exist")
	}
	if err != nil {
		return SandboxSnapshot{}, err
	}
	return found[0], nil
}

// snapshotLimit is NORIX_SANDBOX_SNAPSHOT_GB: what the copies of an organization can take together.
func snapshotLimit() int64 {
	if gb, err := strconv.ParseInt(os.Getenv("NORIX_SANDBOX_SNAPSHOT_GB"), 10, 64); err == nil && gb > 0 {
		return gb << 30
	}
	return 50 << 30
}

// CheckSandboxCopy says if a sandbox can be copied, and with its memory. What its programs know is in there: a
// copy for somebody else must not have a secret (#426).
func CheckSandboxCopy(item Sandbox, memory bool) error {
	switch {
	case item.NodeID == "":
		return SandboxProblemf(SandboxUnsupported, "a sandbox on the server of the panel cannot be copied: connect a node and create it again")
	case !slices.Contains([]string{SandboxRunning, SandboxStopped, SandboxPaused}, item.State):
		return SandboxProblemf(SandboxNotRunning, "the sandbox %s is %s, and it cannot be copied now", item.Name, item.State)
	case !memory:
		return nil
	case item.Tier != SandboxTierMicroVM:
		return SandboxProblemf(SandboxUnsupported, "only a sandbox in a micro-VM can be copied with its memory: copy its files")
	case item.State != SandboxRunning:
		return SandboxProblemf(SandboxNotRunning, "only a sandbox that is running can be copied with its memory")
	case len(item.Volumes) > 0:
		return SandboxProblemf(SandboxInvalid, "this sandbox has volumes, and its memory cannot go on without them: copy only its files")
	case len(item.SecretNames) > 0 || item.IdentityAudience != "":
		return SandboxProblemf(SandboxInvalid, "this sandbox has secrets, and its memory can have them too: copy only its files, and give the new one its own")
	}
	return nil
}

// AddSandboxSnapshot saves that a copy is being made. The caller asks the node for it, and calls
// EndSandboxSnapshot.
func AddSandboxSnapshot(ctx context.Context, pool *pgxpool.Pool, tenantID string, item Sandbox, name string, memory, internal bool, seconds int32) (made SandboxSnapshot, err error) {
	return addSnapshot(ctx, pool, tenantID, item, name, memory, internal, seconds, nil)
}

// addSnapshot has `more` in its transaction, for what a checkpoint also has.
func addSnapshot(ctx context.Context, pool *pgxpool.Pool, tenantID string, item Sandbox, name string, memory, internal bool, seconds int32, more func(tx pgx.Tx, id string) error) (made SandboxSnapshot, err error) {
	if seconds == 0 {
		seconds = defaultSnapshotSeconds
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 || seconds < 60 || seconds > maxSnapshotSeconds {
		return made, fmt.Errorf("%w: a copy needs a name of at most 100 letters, and ttl_seconds between 60 and %d", ErrInvalidSandbox, maxSnapshotSeconds)
	}
	if err := CheckSandboxCopy(item, memory); err != nil {
		return made, err
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('sandbox ' || $1))`, tenantID); err != nil {
			return err
		}
		var count, bytes int64
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FILTER (WHERE NOT checkpoint), COALESCE(SUM(size_bytes), 0)::bigint FROM sandbox_snapshots WHERE state <> 'failed'`).Scan(&count, &bytes); err != nil {
			return err
		}
		if count >= maxSnapshots || bytes >= snapshotLimit() {
			return SandboxProblemf(SandboxQuota, "there are %d copies of sandboxes with %d MB, and the most is %d copies or %d MB: delete some", count, bytes>>20, maxSnapshots, snapshotLimit()>>20)
		}
		var id string
		err := tx.QueryRow(ctx, `
			INSERT INTO sandbox_snapshots (organization_id, project_id, name, sandbox_id, node_id, memory, internal, tier, template, cpu, memory_mb, disk_mb, env_vars, expires_at)
			VALUES ($1::uuid, $2::uuid, $3, $4::uuid, $5::uuid, $6, $7, $8, $9, $10, $11, $12, $13, NOW() + $14::int * INTERVAL '1 second') RETURNING id::text`,
			tenantID, item.ProjectID, name, item.ID, item.NodeID, memory, internal, item.Tier, item.Template, item.CPU, item.MemoryMB, item.DiskMB,
			nonNilMap(item.Env), seconds).Scan(&id)
		var conflict *pgconn.PgError
		if errors.As(err, &conflict) && conflict.Code == "23505" {
			return fmt.Errorf("%w: this project already has a copy called %s", ErrInvalidSandbox, name)
		}
		if err == nil && more != nil {
			err = more(tx, id)
		}
		if err == nil {
			made, err = oneSnapshot(ctx, tx, id)
		}
		return err
	})
	return made, err
}

// EndSandboxSnapshot saves how it was. An error leaves its reason for the person, and frees its name.
func EndSandboxSnapshot(ctx context.Context, pool *pgxpool.Pool, tenantID, id string, bytes int64, failed string) (made SandboxSnapshot, err error) {
	state := SnapshotReady
	if failed != "" {
		state = SnapshotFailed
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE sandbox_snapshots SET state = $2, size_bytes = $3, message = $4 WHERE id::text = $1 AND state = 'creating'`,
			id, state, max(bytes, 0), truncateText(failed, 500)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO sandbox_snapshot_nodes (organization_id, snapshot_id, node_id, ready)
			SELECT organization_id, id, node_id, TRUE FROM sandbox_snapshots WHERE id::text = $1 AND state = 'ready' AND node_id IS NOT NULL ON CONFLICT DO NOTHING`, id); err != nil {
			return err
		}
		made, err = oneSnapshot(ctx, tx, id)
		return err
	})
	return made, err
}

func GetSandboxSnapshot(ctx context.Context, pool *pgxpool.Pool, tenantID, id string) (found SandboxSnapshot, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		found, err = oneSnapshot(ctx, tx, id)
		return err
	})
	return found, err
}

func ListSandboxSnapshots(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID string) (found []SandboxSnapshot, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		found, err = querySnapshots(ctx, tx, `WHERE NOT c.internal AND NOT c.checkpoint AND ($1 = '' OR c.project_id::text = $1) ORDER BY c.created_at DESC`, projectID)
		return err
	})
	return found, err
}

// DeleteSandboxSnapshot forgets a copy. Its node removes it with the next list; the sandboxes that started from
// it have what they need.
func DeleteSandboxSnapshot(ctx context.Context, pool *pgxpool.Pool, tenantID, id string) (gone SandboxSnapshot, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if gone, err = oneSnapshot(ctx, tx, id); err != nil {
			return err
		}
		if gone.State == SnapshotCreating {
			return SandboxProblemf(SandboxNotRunning, "this copy is being made: wait until it ends")
		}
		var using int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM sandboxes WHERE snapshot_id = $1::uuid AND state = 'creating'`, id).Scan(&using); err != nil {
			return err
		}
		if using > 0 {
			return SandboxProblemf(SandboxNotRunning, "a sandbox is starting from this copy: wait until it runs")
		}
		_, err = tx.Exec(ctx, `DELETE FROM sandbox_snapshots WHERE id = $1::uuid`, id)
		return err
	})
	return gone, err
}

// WantedSnapshots are the copies that a node has to keep. The others go away.
func WantedSnapshots(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string) (ids []string, err error) {
	ids = []string{}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id::text FROM sandbox_snapshots WHERE node_id = $1::uuid AND state = 'creating' UNION SELECT snapshot_id::text FROM sandbox_snapshot_nodes WHERE node_id = $1::uuid`, nodeID)
		if err != nil {
			return err
		}
		ids, err = pgx.AppendRows(ids, rows, pgx.RowTo[string])
		return err
	})
	return ids, err
}

// EndOldSnapshots deletes the ones that are out of time, and the ones that nobody finished.
func EndOldSnapshots(ctx context.Context, pool *pgxpool.Pool, tenantID string) (count int64, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			DELETE FROM sandbox_snapshots c WHERE NOT c.for_template AND NOT EXISTS (SELECT 1 FROM sandbox_templates t JOIN sandboxes b ON b.prepared_for = t.id WHERE b.id = c.sandbox_id AND t.state = 'building')
			  AND (c.expires_at < NOW()
				OR c.state <> 'ready' AND c.created_at < NOW() - make_interval(secs => $1)
				OR c.node_id IS NULL AND c.stored_key = ''
				OR c.checkpoint AND NOT EXISTS (SELECT 1 FROM sandboxes s WHERE s.id = c.sandbox_id AND s.state NOT IN ('expired', 'deleted'))
				OR c.internal AND c.created_at < NOW() - make_interval(secs => $1))
			  AND NOT EXISTS (SELECT 1 FROM sandboxes s WHERE s.snapshot_id = c.id AND s.state = 'creating')`, snapshotTime.Seconds())
		count = tag.RowsAffected()
		return errors.Join(err, cleanTemplates(ctx, tx))
	})
	return count, err
}

// nodesOfSnapshot leaves only what can start a copy: its node, with the isolation that it had. It also gives the
// sandbox the size that the copy needs.
func nodesOfSnapshot(ctx context.Context, tx pgx.Tx, nodes []SandboxNode, sandbox *Sandbox) ([]SandboxNode, error) {
	from, err := oneSnapshot(ctx, tx, sandbox.SnapshotID)
	if err != nil {
		return nil, err
	}
	if from.ProjectID != sandbox.ProjectID {
		return nil, SandboxProblemf(SandboxNotFound, "this copy does not exist in the project")
	}
	if from.State != SnapshotReady || from.ExpiresAt.Before(time.Now()) {
		return nil, SandboxProblemf(SandboxNotRunning, "the copy %s cannot be used: it is not ready, or its time ended", from.Name)
	}
	if from.Memory && (sandbox.CPU != from.CPU || sandbox.MemoryMB != from.MemoryMB) {
		return nil, SandboxProblemf(SandboxInvalid, "a copy with its memory starts with the size that it had: %d processors and %d MB", from.CPU, from.MemoryMB)
	}
	if sandbox.DiskMB != from.DiskMB && from.Tier == SandboxTierMicroVM {
		return nil, SandboxProblemf(SandboxInvalid, "this copy starts with the disk that it had: %d MB", from.DiskMB)
	}
	sandbox.Template = from.Template
	have, err := nodesWithSnapshot(ctx, tx, from.ID)
	if err != nil {
		return nil, err
	}
	var out []SandboxNode
	paused := ""
	for _, node := range onlyTiersOf(nodes, from) {
		if !slices.Contains(have, node.ID) {
			continue
		}
		if node.Usable {
			out = append(out, node)
		} else {
			paused = node.Name
		}
	}
	if len(out) == 0 {
		return nil, SandboxProblemf(SandboxNodeOffline, "the copy %s is on the node %s, which cannot take sandboxes now", from.Name, firstNonEmpty(paused, "that was deleted"))
	}
	return out, nil
}
