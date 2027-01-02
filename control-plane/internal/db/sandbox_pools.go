package db

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SandboxPool keeps some sandboxes of a project started, for the next one who asks for the same (#402, #425). They
// never ran anything of anybody. They use memory, so there is none until a person asks.
type SandboxPool struct {
	ID        string
	ProjectID string
	Template  string
	Isolation string
	CPU       int32
	MemoryMB  int32
	DiskMB    int32
	Size      int32
	Ready     int32
	Message   string
	Hits      int64
	Misses    int64
}

const (
	maxPoolSize = 32
	// They start again after it, so the time of the one who takes it is whole.
	preparedSeconds = 86400
)

func queryPools(ctx context.Context, tx pgx.Tx, rest string, args ...any) ([]SandboxPool, error) {
	rows, err := tx.Query(ctx, `
		SELECT p.id::text, p.project_id::text, p.template, p.isolation, p.cpu, p.memory_mb, p.disk_mb, p.size,
			(SELECT COUNT(*) FROM sandboxes s WHERE s.prepared_for = p.id AND s.state = 'running')::int, p.message, p.hits, p.misses
		FROM sandbox_pools p `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (p SandboxPool, err error) {
		return p, row.Scan(&p.ID, &p.ProjectID, &p.Template, &p.Isolation, &p.CPU, &p.MemoryMB, &p.DiskMB, &p.Size, &p.Ready, &p.Message, &p.Hits, &p.Misses)
	})
}

func ListSandboxPools(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID string) (found []SandboxPool, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		found, err = queryPools(ctx, tx, `WHERE $1 = '' OR p.project_id::text = $1 ORDER BY p.created_at`, projectID)
		return err
	})
	return found, err
}

// SetSandboxPool saves how many are kept ready like this one. With 0 there is no pool any more.
func SetSandboxPool(ctx context.Context, pool *pgxpool.Pool, tenantID string, like Sandbox, template string, size int32) error {
	if size < 0 || size > maxPoolSize {
		return fmt.Errorf("%w: size must be between 0 and %d", ErrInvalidSandbox, maxPoolSize)
	}
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		shape := []any{like.ProjectID, template, like.Isolation, like.CPU, like.MemoryMB, like.DiskMB}
		if size == 0 {
			_, err := tx.Exec(ctx, `DELETE FROM sandbox_pools WHERE project_id = $1::uuid AND template = $2 AND isolation = $3 AND cpu = $4 AND memory_mb = $5 AND disk_mb = $6`, shape...)
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO sandbox_pools (project_id, template, isolation, cpu, memory_mb, disk_mb, size, organization_id) VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8::uuid)
			ON CONFLICT (project_id, template, isolation, cpu, memory_mb, disk_mb) DO UPDATE SET size = EXCLUDED.size, message = ''`, append(shape, size, tenantID)...)
		return err
	})
}

const dropPrepared = `UPDATE sandboxes SET state = 'deleted', state_message = '', pool_ready = FALSE, updated_at = NOW() WHERE prepared_for IS NOT NULL AND state NOT IN ('expired', 'deleted') AND `

// FillSandboxPools makes the pools as they have to be, and returns the nodes that have something new to do.
func FillSandboxPools(ctx context.Context, pool *pgxpool.Pool, tenantID string, connected []string) (nodes []string, err error) {
	var pools []SandboxPool
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		// The builds of templates are prepared too.
		rows, err := tx.Query(ctx, dropPrepared+`prepared_for NOT IN (SELECT id FROM sandbox_pools) AND prepared_for NOT IN (SELECT id FROM sandbox_templates WHERE state = 'building') RETURNING COALESCE(node_id::text, '')`)
		if err != nil {
			return err
		}
		if nodes, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		pools, err = queryPools(ctx, tx, `ORDER BY p.created_at`)
		return err
	})
	for _, it := range pools {
		changed, fillErr := fillPool(ctx, pool, tenantID, it, connected)
		nodes, err = append(nodes, changed...), errors.Join(err, fillErr)
	}
	slices.Sort(nodes)
	return slices.Compact(nodes), err
}

func countPrepared(ctx context.Context, tx pgx.Tx, id string, count *int32) error {
	return tx.QueryRow(ctx, `SELECT COUNT(*) FROM sandboxes WHERE prepared_for = $1::uuid AND state IN ('creating', 'running')`, id).Scan(count)
}

func fillPool(ctx context.Context, pool *pgxpool.Pool, tenantID string, it SandboxPool, connected []string) (nodes []string, err error) {
	// Before the lock, and never with a connection in the hand: the quota needs others, and there are few.
	var there, fit int32
	if err := withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		return countPrepared(ctx, tx, it.ID, &there)
	}); err != nil {
		return nil, err
	}
	var full error
	for there+fit < it.Size && full == nil {
		if full = CheckProjectQuota(ctx, pool, tenantID, it.ProjectID, QuotaDelta{
			AdditionalCPU: it.CPU * (fit + 1), AdditionalMemoryMB: int64(it.MemoryMB) * int64(fit+1), AdditionalSandboxes: fit + 1,
		}); full == nil {
			fit++
		}
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('sandbox ' || $1))`, tenantID); err != nil {
			return err
		}
		like := Sandbox{ProjectID: it.ProjectID, Template: it.Template, Isolation: it.Isolation, CPU: it.CPU, MemoryMB: it.MemoryMB, DiskMB: it.DiskMB,
			TTLSeconds: preparedSeconds, EgressMode: "restricted", PreparedFor: it.ID}
		missing := func() error {
			if like.SnapshotID, err = findTemplate(ctx, tx, it.ProjectID, it.Template); err != nil {
				return err
			}
			all, err := sandboxNodes(ctx, tx, connected)
			if err != nil {
				return err
			}
			usable := []string{}
			for _, node := range all {
				if node.Usable {
					usable = append(usable, node.ID)
				}
			}
			rows, err := tx.Query(ctx, dropPrepared+`prepared_for = $1::uuid AND (state NOT IN ('creating', 'running') OR expires_at < NOW() + INTERVAL '1 hour'
				OR COALESCE(snapshot_id::text, '') <> $2 OR NOT node_id::text = ANY($3)
				OR id IN (SELECT id FROM sandboxes WHERE prepared_for = $1::uuid AND state IN ('creating', 'running') ORDER BY created_at OFFSET $4)) RETURNING node_id::text`,
				it.ID, like.SnapshotID, usable, it.Size)
			if err != nil {
				return err
			}
			if nodes, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
				return err
			}
			if err := countPrepared(ctx, tx, it.ID, &there); err != nil {
				return err
			}
			for added := int32(1); there+added <= it.Size; added++ {
				if added > fit {
					if full != nil {
						return SandboxProblemf(SandboxQuota, "%v", full)
					}
					return nil // Somebody took one in the meantime: the next time.
				}
				if all, err = sandboxNodes(ctx, tx, connected); err != nil {
					return err
				}
				if like.SnapshotID != "" {
					if all, err = nodesOfSnapshot(ctx, tx, all, &like); err != nil {
						return err
					}
				}
				// It leaves room for another one: who asks for a sandbox comes before.
				room := like
				room.MemoryMB *= 2
				node, tier, err := ChooseSandboxNode(all, room, HostedMode())
				if err != nil {
					return err
				}
				next := like
				next.NodeID, next.Tier, next.Name = node.ID, tier, "ready-"+strings.ToLower(rand.Text())
				if _, err := insertSandbox(ctx, tx, tenantID, next, time.Now().UTC().Add(preparedSeconds*time.Second)); err != nil {
					return err
				}
				nodes = append(nodes, node.ID)
			}
			return nil
		}()
		message := ""
		var problem *SandboxProblem
		if errors.As(missing, &problem) {
			message = problem.Message
		} else if missing != nil {
			return missing
		}
		_, err := tx.Exec(ctx, `UPDATE sandbox_pools SET message = $2 WHERE id = $1::uuid AND message <> $2`, it.ID, message)
		return err
	})
	return nodes, err
}

// takePrepared gives one that is ready, as the one that somebody asks for. Without it, the pool only counts it.
func takePrepared(ctx context.Context, tx pgx.Tx, nodes []SandboxNode, want Sandbox) (item Sandbox, found bool, err error) {
	if len(want.Volumes) > 0 || want.IdentityAudience != "" || want.SessionID != "" || want.PreparedFor != "" {
		return item, false, nil // They are part of its start.
	}
	usable := []string{}
	for _, node := range nodes {
		if node.Usable && (node.Network || !want.needsNetwork()) && (node.Models || want.ModelID == "") && (node.Recordings || !want.Record) {
			usable = append(usable, node.ID)
		}
	}
	base, _, _ := strings.Cut(want.Template, "@")
	shape := []any{want.ProjectID, want.Isolation, want.CPU, want.MemoryMB, want.DiskMB}
	var id string
	err = tx.QueryRow(ctx, `
		UPDATE sandboxes SET name = $8, ttl_seconds = $9, expires_at = NOW() + $9::int * INTERVAL '1 second', egress_mode = $10, egress_allow = $11, env_vars = $12, secrets = $13::jsonb,
			idle_timeout_seconds = $14, idle_action = $15, agent_allow = $16, credentials = $18::jsonb, credential_values = $19::jsonb, model_id = NULLIF($20, '')::uuid, record = $21, git = NULL, ports = '[]', prepared_for = NULL, created_at = NOW(), updated_at = NOW(), last_active_at = NOW()
		WHERE id = (SELECT s.id FROM sandboxes s JOIN sandbox_pools p ON p.id = s.prepared_for
			WHERE s.project_id = $1::uuid AND s.isolation = $2 AND s.cpu = $3 AND s.memory_mb = $4 AND s.disk_mb = $5 AND s.state = 'running'
			  AND CASE WHEN $6 = '' THEN s.snapshot_id IS NULL AND s.template = $17 ELSE s.snapshot_id::text = $6 END AND s.node_id::text = ANY($7)
			ORDER BY s.created_at LIMIT 1)
		RETURNING id::text`, append(shape, want.SnapshotID, usable, want.Name, want.TTLSeconds, want.EgressMode, nonNil(want.EgressAllow), nonNilMap(want.Env),
		firstNonEmpty(want.secrets, "{}"), want.IdleSeconds, firstNonEmpty(want.IdleAction, "stop"), want.AgentAllow, want.Template, append([]SandboxCredential{}, want.Credentials...), firstNonEmpty(want.credentialValues, "{}"), want.ModelID, want.Record)...).Scan(&id)
	found = err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return item, false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE sandbox_pools SET hits = hits + $7, misses = misses + 1 - $7
		WHERE project_id = $1::uuid AND isolation = $2 AND cpu = $3 AND memory_mb = $4 AND disk_mb = $5 AND template = ANY($6)`,
		append(shape, []string{want.Template, base}, map[bool]int{true: 1}[found])...); err != nil {
		return item, false, err
	}
	if !found {
		return item, false, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE sandbox_usage SET sandbox_name = $2 WHERE sandbox_id = $1::uuid`, id, want.Name); err != nil {
		return item, false, err
	}
	item, err = oneSandbox(ctx, tx, id)
	return item, err == nil, err
}

// makeRoom ends the ones that wait, when somebody needs their memory.
func makeRoom(ctx context.Context, tx pgx.Tx) (bool, error) {
	tag, err := tx.Exec(ctx, dropPrepared+`prepared_for IN (SELECT id FROM sandbox_pools)`)
	return tag.RowsAffected() > 0, err
}
