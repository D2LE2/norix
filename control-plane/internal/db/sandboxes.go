package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Sandbox struct {
	ID             string
	OrganizationID string
	ProjectID      string
	Name           string
	Template       string
	State          string
	StateMessage   string
	Generation     int64
	NodeID         string // Empty: on the server of the panel, as in 1.0.0.
	NodeName       string
	Isolation      string
	Tier           string
	TTLSeconds     int32
	CPU            int32
	MemoryMB       int32
	EgressMode     string
	EgressAllow    []string
	ExpiresAt      time.Time
	PoolReady      bool
	IdleSeconds    int32
	LastActiveAt   time.Time
	CreatedAt      time.Time
	DiskMB         int32
	Env            map[string]string
	SecretNames    []string
	Ports          []SandboxPort
	SnapshotID     string // The copy that it started from. Empty: its template.
	IdleAction     string // stop or pause.
	Volumes        []SandboxMount
	PreparedFor    string    // Only to create it: a pool or a template.
	DoNotAsk       bool      // Only to create it: the owners do not get a request when the rules refuse it.
	AgentAllow     *[]string // What it reaches when its agent is installed. nil: nothing to install.

	IdentityAudience string // For whom its token is (#491). Empty: it has none.

	Credentials []SandboxCredential // Without their values, unless somebody just wrote them.

	// The model that it uses (#486). Without a name, somebody disconnected it.
	ModelID, ModelName, ModelProvider string

	CheckpointID      string // Where it is in its tree of checkpoints (#487).
	restoreGeneration int64

	// The session that it is in, and its name there (#488).
	SessionID, SessionName string

	NeedsNode bool // Only to create it: never on the server of the panel.
	Spare     bool // Only to create it: it waits when its node would not keep room for the rest (#494).

	Git *SandboxGit // The repository that it started with (#492).

	Record bool // What its commands write is saved (#489).

	HoldAddresses []string // Only for its node: the names that wait for a person (#490).

	secrets, credentialValues string // Encrypted.
}

// SandboxGit is where the code of a sandbox came from.
type SandboxGit struct {
	ConnectionID string `json:"connection_id,omitempty"` // Empty: nobody can propose its changes from here.
	RepositoryID int64  `json:"repository_id,omitempty"`
	Name         string `json:"name"`
	URL          string `json:"url"`
	Ref          string `json:"ref"`
	Commit       string `json:"commit"`
	Path         string `json:"path"`
}

// SetSandboxGit saves it when the code is there.
func SetSandboxGit(ctx context.Context, pool *pgxpool.Pool, tenantID, sandboxID string, git SandboxGit) (item Sandbox, err error) {
	return changeSandbox(ctx, pool, tenantID, sandboxID, `git = $2`, git)
}

// SandboxPort is an address for a port of a sandbox. TokenHash is of the one for access "token".
type SandboxPort struct {
	Port      int32  `json:"port"`
	Access    string `json:"access"`
	TokenHash string `json:"token_hash,omitempty"`
	Domain    string `json:"domain,omitempty"` // Of a person (#437). Empty: only the one of Norix.
}

const sandboxColumns = `s.id::text, s.organization_id::text, s.project_id::text, s.name, s.template, s.state,
	CASE WHEN s.state = 'running' AND EXISTS (SELECT 1 FROM nodes n WHERE n.id = s.node_id AND n.status = 'offline') THEN 'its node does not answer' ELSE s.state_message END, s.generation,
	COALESCE(s.node_id::text, ''), COALESCE((SELECT n.name FROM nodes n WHERE n.id = s.node_id), ''), s.isolation, s.tier,
	s.ttl_seconds, s.cpu, s.memory_mb, s.egress_mode, s.egress_allow, s.expires_at, s.pool_ready, s.idle_timeout_seconds,
	s.last_active_at, s.created_at, s.disk_mb, s.env_vars, COALESCE(s.snapshot_id::text, ''), s.idle_action, s.volumes, s.ports, s.agent_allow, s.identity_audience, s.credentials, s.credential_values::text, s.secrets::text,
	COALESCE(s.model_id::text, ''), COALESCE((SELECT m.name FROM sandbox_models m WHERE m.id = s.model_id), ''), COALESCE((SELECT m.provider FROM sandbox_models m WHERE m.id = s.model_id), ''),
	s.git, COALESCE(s.session_id::text, ''), s.session_name, s.record, COALESCE(s.checkpoint_id::text, ''), s.restore_generation, COALESCE((SELECT array_agg(k ORDER BY k) FROM jsonb_object_keys(COALESCE(s.secrets->'entries', '{}'::jsonb)) k), '{}')`

func scanSandbox(row pgx.CollectableRow) (item Sandbox, err error) {
	err = row.Scan(&item.ID, &item.OrganizationID, &item.ProjectID, &item.Name, &item.Template, &item.State, &item.StateMessage, &item.Generation,
		&item.NodeID, &item.NodeName, &item.Isolation, &item.Tier,
		&item.TTLSeconds, &item.CPU, &item.MemoryMB, &item.EgressMode, &item.EgressAllow, &item.ExpiresAt, &item.PoolReady, &item.IdleSeconds,
		&item.LastActiveAt, &item.CreatedAt, &item.DiskMB, &item.Env, &item.SnapshotID, &item.IdleAction, &item.Volumes, &item.Ports, &item.AgentAllow, &item.IdentityAudience, &item.Credentials, &item.credentialValues, &item.secrets, &item.ModelID, &item.ModelName, &item.ModelProvider, &item.Git, &item.SessionID, &item.SessionName, &item.Record, &item.CheckpointID, &item.restoreGeneration, &item.SecretNames)
	return item, err
}

// querySandboxes ends with the rest of a SELECT over "sandboxes s".
func querySandboxes(ctx context.Context, tx pgx.Tx, rest string, args ...any) ([]Sandbox, error) {
	rows, err := tx.Query(ctx, `SELECT `+sandboxColumns+` FROM sandboxes s `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanSandbox)
}

const (
	defaultSandboxMemoryMB = 512
	MaxSandboxTTLSeconds   = 7 * 86400
)

// ErrInvalidSandbox wraps the reasons why the settings of a sandbox are refused.
var ErrInvalidSandbox = errors.New("invalid sandbox")

// NormalizeSandbox applies the defaults and checks the limits. Use it before the quota, or a sandbox
// without a size would count as zero (#376).
func NormalizeSandbox(sandbox Sandbox) (Sandbox, error) {
	sandbox.Name = strings.TrimSpace(sandbox.Name)
	if sandbox.ProjectID == "" || sandbox.Name == "" {
		return Sandbox{}, fmt.Errorf("%w: project and name are required", ErrInvalidSandbox)
	}
	for _, setting := range []struct {
		name          string
		value         *int32
		initial, high int32
	}{
		{"ttl_seconds", &sandbox.TTLSeconds, 3600, MaxSandboxTTLSeconds},
		{"cpu", &sandbox.CPU, 1, 64},
		{"memory_mb", &sandbox.MemoryMB, defaultSandboxMemoryMB, 262144},
	} {
		if *setting.value == 0 {
			*setting.value = setting.initial
		}
		if *setting.value < 0 || *setting.value > setting.high {
			return Sandbox{}, fmt.Errorf("%w: %s must be between 1 and %d", ErrInvalidSandbox, setting.name, setting.high)
		}
	}
	sandbox.Template = firstNonEmpty(sandbox.Template, "blank")
	switch sandbox.EgressMode {
	case "", "restricted":
		sandbox.EgressMode = "restricted"
	case "allow", "open":
		sandbox.EgressMode = "open"
	case "deny", "none":
		sandbox.EgressMode = "deny"
	default:
		return Sandbox{}, fmt.Errorf("%w: egress_mode must be restricted, open or deny", ErrInvalidSandbox)
	}
	return normalizeOnNode(sandbox)
}

func CreateSandbox(ctx context.Context, pool *pgxpool.Pool, tenantID string, sandbox Sandbox) (Sandbox, error) {
	sandbox, err := NormalizeSandbox(sandbox)
	if err != nil {
		return Sandbox{}, err
	}
	if HostedMode() {
		return Sandbox{}, ErrHostedSandbox
	}
	if !SandboxesAvailable(ctx) {
		return Sandbox{}, ErrNoContainerEngine
	}

	// Prefer claiming a warm-pool sandbox (already pool_ready + container).
	if !strings.HasPrefix(sandbox.Name, warmPoolNamePrefix) {
		if claimed, ok, claimErr := ClaimWarmPoolSandbox(ctx, pool, tenantID, sandbox); claimErr == nil && ok {
			return claimed, nil // The container starts again with the first command, if it is gone.
		}
	}

	expires := time.Now().UTC().Add(time.Duration(sandbox.TTLSeconds) * time.Second)

	tx, err := pool.Begin(ctx)
	if err != nil {
		return Sandbox{}, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return Sandbox{}, err
	}
	// The name of a finished sandbox is free.
	if _, err := tx.Exec(ctx, `
		DELETE FROM sandboxes WHERE project_id = $1::uuid AND name = $2 AND state IN ('deleted', 'expired')`,
		sandbox.ProjectID, sandbox.Name); err != nil {
		return Sandbox{}, err
	}
	created, err := insertSandbox(ctx, tx, tenantID, sandbox, expires)
	if err != nil {
		return Sandbox{}, err
	}
	sandbox = created
	if err := tx.Commit(ctx); err != nil {
		return Sandbox{}, err
	}

	if err := EnsureSandboxContainer(ctx, sandbox); err != nil {
		_ = DestroySandbox(context.WithoutCancel(ctx), pool, tenantID, sandbox.ID)
		return Sandbox{}, err
	}
	if err := MarkSandboxReady(ctx, pool, tenantID, sandbox.ID, true); err != nil {
		return Sandbox{}, err
	}
	sandbox.State, sandbox.Tier = SandboxRunning, SandboxTierContainer
	sandbox.PoolReady = true
	return sandbox, nil
}

func insertSandbox(ctx context.Context, tx pgx.Tx, tenantID string, sandbox Sandbox, expires time.Time) (Sandbox, error) {
	secrets := "{}"
	if sandbox.secrets != "" {
		secrets = sandbox.secrets
	}
	var id string
	if err := tx.QueryRow(ctx, `
		INSERT INTO sandboxes (organization_id, project_id, name, template, ttl_seconds, cpu, memory_mb, egress_mode, egress_allow, expires_at,
			node_id, isolation, tier, idle_timeout_seconds, disk_mb, env_vars, secrets, agent_allow, identity_audience, snapshot_id, idle_action, volumes, prepared_for, credentials, credential_values, model_id, record, session_id, session_name, git)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8, $9, $10, NULLIF($11, '')::uuid, $12, $13, $14, $15, $16, $17::jsonb, $18, $19, NULLIF($20, '')::uuid, $21, COALESCE($22::jsonb, '[]'::jsonb), NULLIF($23, '')::uuid, COALESCE($24::jsonb, '[]'::jsonb), $25::jsonb, NULLIF($26, '')::uuid, $27, NULLIF($28, '')::uuid, $29, $30)
		RETURNING id::text`,
		tenantID, sandbox.ProjectID, sandbox.Name, sandbox.Template, sandbox.TTLSeconds, sandbox.CPU, sandbox.MemoryMB, sandbox.EgressMode,
		nonNil(sandbox.EgressAllow), expires, sandbox.NodeID, sandbox.Isolation, sandbox.Tier, sandbox.IdleSeconds, sandbox.DiskMB,
		nonNilMap(sandbox.Env), secrets, sandbox.AgentAllow, sandbox.IdentityAudience, sandbox.SnapshotID, firstNonEmpty(sandbox.IdleAction, "stop"), sandbox.Volumes, sandbox.PreparedFor, sandbox.Credentials,
		firstNonEmpty(sandbox.credentialValues, "{}"), sandbox.ModelID, sandbox.Record, sandbox.SessionID, sandbox.SessionName, sandbox.Git).Scan(&id); err != nil {
		return Sandbox{}, nameTaken(err, sandbox.Name)
	}
	return oneSandbox(ctx, tx, id)
}

func nameTaken(err error, name string) error {
	var conflict *pgconn.PgError
	if errors.As(err, &conflict) && conflict.Code == "23505" {
		return fmt.Errorf("%w: this project already has a sandbox called %s", ErrInvalidSandbox, name)
	}
	return fmt.Errorf("create sandbox: %w", err)
}

func nonNil(items []string) []string {
	if items == nil {
		return []string{}
	}
	return items
}

func nonNilMap(items map[string]string) map[string]string {
	if items == nil {
		return map[string]string{}
	}
	return items
}

func oneSandbox(ctx context.Context, tx pgx.Tx, id string) (Sandbox, error) {
	found, err := querySandboxes(ctx, tx, `WHERE s.id::text = $1`, id)
	if err != nil {
		return Sandbox{}, fmt.Errorf("get sandbox: %w", err)
	}
	if len(found) == 0 {
		return Sandbox{}, ErrSandboxNotFound
	}
	return found[0], nil
}

// maxEndedSandboxes are the last ones that ended. Somebody who makes one for each task has thousands.
const maxEndedSandboxes = 200

// ListSandboxes has all the ones that live, and the last ones that ended.
func ListSandboxes(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID string) (items []Sandbox, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		items, err = querySandboxes(ctx, tx, `WHERE s.prepared_for IS NULL AND ($1 = '' OR s.project_id::text = $1)
			AND (s.state NOT IN ('expired', 'deleted') OR s.id IN (SELECT id FROM sandboxes WHERE state IN ('expired', 'deleted') AND prepared_for IS NULL
				AND ($1 = '' OR project_id::text = $1) ORDER BY created_at DESC LIMIT $2)) ORDER BY s.created_at DESC`, projectID, maxEndedSandboxes)
		return err
	})
	return items, err
}

func GetSandbox(ctx context.Context, pool *pgxpool.Pool, tenantID, sandboxID string) (item Sandbox, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		// One that waits in a pool is of nobody yet.
		found, err := querySandboxes(ctx, tx, `WHERE s.id::text = $1 AND NOT EXISTS (SELECT 1 FROM sandbox_pools p WHERE p.id = s.prepared_for)`, sandboxID)
		if err != nil {
			return fmt.Errorf("get sandbox: %w", err)
		}
		if len(found) == 0 {
			return ErrSandboxNotFound
		}
		item = found[0]
		return nil
	})
	return item, err
}

// ErrSandboxNotFound is returned when the sandbox does not exist in the tenant.
var ErrSandboxNotFound = errors.New("sandbox not found")

func DestroySandbox(ctx context.Context, pool *pgxpool.Pool, tenantID, sandboxID string) error {
	item, err := MoveSandbox(ctx, pool, tenantID, sandboxID, SandboxDeleted)
	if err != nil {
		return err
	}
	if item.NodeID != "" {
		return nil // Its node removes it.
	}
	// RemoveSandboxLeftovers tries again if this fails.
	return removeSandboxContainer(ctx, SandboxContainerName(sandboxID))
}

// DestroySandboxesOfNode returns the names of the ones that it destroyed. The node removes them.
func DestroySandboxesOfNode(ctx context.Context, pool *pgxpool.Pool, tenantID, nodeID string, actor AuditActor) (names []string, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			UPDATE sandboxes SET state = 'deleted', secrets = '{}', credential_values = '{}', state_message = '', pool_ready = FALSE, updated_at = NOW()
			WHERE node_id = $1::uuid AND state = ANY($2) RETURNING id::text, name`, nodeID, sandboxesThatMove(SandboxDeleted))
		if err != nil {
			return err
		}
		type gone struct{ ID, Name string }
		all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[gone])
		for _, it := range all {
			names = append(names, it.Name)
			if err == nil {
				err = writeAudit(ctx, tx, tenantID, "sandbox.destroyed", "sandbox", it.ID, actor, map[string]string{"name": it.Name})
			}
		}
		return err
	})
	return names, err
}

// MoveSandbox changes the state if the change makes sense. If it does not, the sandbox stays as it is, and
// the caller sees it in the answer: the same order twice is not an error.
func MoveSandbox(ctx context.Context, pool *pgxpool.Pool, tenantID, sandboxID, to string) (item Sandbox, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if to == SandboxCreating {
			if err := checkRoomToStart(ctx, tx, tenantID, sandboxID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE sandboxes SET state = $2, state_message = '', pool_ready = FALSE, updated_at = NOW(), last_active_at = NOW(),
				-- What the node said of it before does not count.
				generation = generation + CASE WHEN $2 IN ('creating', 'pausing') THEN 1 ELSE 0 END,
				credential_values = CASE WHEN $2 = 'deleted' THEN '{}' ELSE credential_values END,
				secrets = CASE WHEN $2 = 'deleted' THEN '{}' ELSE secrets END -- it does not come back
			WHERE id::text = $1 AND state = ANY($3)`, sandboxID, to, sandboxesThatMove(to)); err != nil {
			return err
		}
		if to == SandboxDeleted {
			if err := endCheckpoints(ctx, tx); err != nil {
				return err
			}
		}
		item, err = oneSandbox(ctx, tx, sandboxID)
		return err
	})
	return item, err
}

// checkRoomToStart is for one that was stopped or paused: another one can have its place in the node now.
func checkRoomToStart(ctx context.Context, tx pgx.Tx, tenantID, sandboxID string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('sandbox ' || $1))`, tenantID); err != nil {
		return err
	}
	var name string
	var free, needs int64
	err := tx.QueryRow(ctx, `
		SELECT n.name, n.memory_total_mb - COALESCE((SELECT SUM(o.memory_mb) FROM sandboxes o WHERE o.node_id = n.id AND o.state IN ('creating', 'running')), 0), s.memory_mb
		FROM sandboxes s JOIN nodes n ON n.id = s.node_id WHERE s.id::text = $1 AND s.state = ANY($2) AND n.memory_total_mb > 0`,
		sandboxID, sandboxesThatMove(SandboxCreating)).Scan(&name, &free, &needs)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err == nil && needs > free {
		err = SandboxProblemf(SandboxNoNode, "the node %s has no room for it now: it needs %d MB, and the other sandboxes leave %d MB. Stop another one there", name, needs, max(free, 0))
	}
	return err
}

// GCExpiredSandboxes ends the ones that are out of time, and forgets the ones that ended long ago.
func GCExpiredSandboxes(ctx context.Context, pool *pgxpool.Pool, tenantID string) (count int64, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE sandboxes SET state = 'expired', secrets = '{}', credential_values = '{}', pool_ready = FALSE, updated_at = NOW()
			WHERE state = ANY($1) AND expires_at < NOW()`, sandboxesThatMove(SandboxExpired))
		count = tag.RowsAffected()
		if _, err := tx.Exec(ctx, `UPDATE sandbox_sessions SET ended_at = NOW() WHERE ended_at IS NULL AND expires_at < NOW()`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sandbox_sessions WHERE ended_at < NOW() - make_interval(days => $1)`, SandboxHistory()); err != nil {
			return err
		}
		_, err2 := tx.Exec(ctx, `DELETE FROM sandboxes WHERE state IN ('expired', 'deleted') AND updated_at < NOW() - make_interval(days => $1)`, SandboxHistory())
		_, err3 := tx.Exec(ctx, `DELETE FROM sandbox_domains WHERE freed_at < NOW() - make_interval(days => $1)`, domainStays)
		return errors.Join(err, err2, err3)
	})
	return count, err
}

// RemoveSandboxesOverDisk removes the sandboxes that wrote more than their limit: container engines
// cannot limit it on most file systems (#388).
func RemoveSandboxesOverDisk(ctx context.Context, pool *pgxpool.Pool, tenantID string) (removed []string, err error) {
	items, err := ListSandboxes(ctx, pool, tenantID, "")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, item := range items {
		if item.State == SandboxRunning && item.NodeID == "" {
			names = append(names, SandboxContainerName(item.ID))
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	written, err := writtenBySandboxes(ctx, names)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if written[SandboxContainerName(item.ID)] > sandboxDiskBytes() {
			if err := DestroySandbox(ctx, pool, tenantID, item.ID); err != nil {
				return removed, err
			}
			removed = append(removed, item.Name)
		}
	}
	return removed, nil
}

// RemoveSandboxLeftovers removes the containers of finished sandboxes: after an error, after a stopped
// control plane, or from versions that did not remove them. Containers of other installations on
// the same Docker are not in this database, so they stay.
func RemoveSandboxLeftovers(ctx context.Context, pool *pgxpool.Pool, tenantID string) (int, error) {
	names, err := sandboxContainers(ctx)
	if err != nil || len(names) == 0 {
		return 0, err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if err := WithTenant(ctx, tx, tenantID); err != nil {
		return 0, err
	}
	rows, err := tx.Query(ctx, `
		SELECT found.name FROM unnest($1::text[]) AS found(name)
		JOIN sandboxes s ON starts_with(found.name, 'norix-sandbox-' || left(replace(s.id::text, '-', ''), 12))
		WHERE s.state IN ('deleted', 'expired')`, names)
	if err != nil {
		return 0, err
	}
	leftovers, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, err
	}
	for i, name := range leftovers {
		if err := removeSandboxContainer(ctx, name); err != nil {
			return i, err
		}
	}
	return len(leftovers), nil
}
