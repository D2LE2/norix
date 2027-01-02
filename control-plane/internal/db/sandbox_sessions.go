package db

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SandboxSession joins sandboxes that work together (#488). They see each other, and nobody else sees them.
type SandboxSession struct {
	ID, ProjectID, Name               string
	MaxSandboxes, MaxCPU, MaxMemoryMB int32
	CreatedAt, ExpiresAt              time.Time
	Members                           []SandboxSessionMember
}

type SandboxSessionMember struct {
	ID, Name, SessionName, State, NodeName string
	CPU, MemoryMB                          int32
}

const (
	usualSessionSandboxes = 10
	maxSessionSandboxes   = 20
	maxSessions           = 100 // In each organization.
)

var notInLabel = regexp.MustCompile(`[^a-z0-9]+`)

// sessionLabel is the name of a sandbox for the DNS.
func sessionLabel(name string) string {
	label := strings.Trim(notInLabel.ReplaceAllString(strings.ToLower(name), "-"), "-")
	return strings.Trim(label[:min(len(label), 63)], "-")
}

func querySessions(ctx context.Context, tx pgx.Tx, rest string, args ...any) ([]SandboxSession, error) {
	rows, err := tx.Query(ctx, `SELECT x.id::text, x.project_id::text, x.name, x.max_sandboxes, x.max_cpu, x.max_memory_mb, x.created_at, x.expires_at
		FROM sandbox_sessions x WHERE x.ended_at IS NULL AND x.expires_at > NOW() `+rest, args...)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (s SandboxSession, err error) {
		return s, row.Scan(&s.ID, &s.ProjectID, &s.Name, &s.MaxSandboxes, &s.MaxCPU, &s.MaxMemoryMB, &s.CreatedAt, &s.ExpiresAt)
	})
	if err != nil {
		return nil, err
	}
	for i := range all {
		rows, err := tx.Query(ctx, `SELECT s.id::text, s.name, s.session_name, s.state, COALESCE(n.name, ''), s.cpu, s.memory_mb FROM sandboxes s LEFT JOIN nodes n ON n.id = s.node_id
			WHERE s.session_id = $1::uuid AND s.state NOT IN ('expired', 'deleted') ORDER BY s.created_at`, all[i].ID)
		if err != nil {
			return nil, err
		}
		if all[i].Members, err = pgx.CollectRows(rows, pgx.RowToStructByPos[SandboxSessionMember]); err != nil {
			return nil, err
		}
	}
	return all, nil
}

func oneSession(ctx context.Context, tx pgx.Tx, id string) (SandboxSession, error) {
	all, err := querySessions(ctx, tx, `AND x.id::text = $1`, id)
	if err == nil && len(all) == 0 {
		err = SandboxProblemf(SandboxNotFound, "this session does not exist, or it ended")
	}
	if err != nil {
		return SandboxSession{}, err
	}
	return all[0], nil
}

func sessionSeconds(seconds int32) (int32, error) {
	if seconds == 0 {
		return 3600, nil
	}
	if seconds < 60 || seconds > MaxSandboxTTLSeconds {
		return 0, SandboxProblemf(SandboxInvalid, "ttl_seconds must be between 60 and %d", MaxSandboxTTLSeconds)
	}
	return seconds, nil
}

func CreateSandboxSession(ctx context.Context, pool *pgxpool.Pool, tenantID string, in SandboxSession, seconds int32, actor AuditActor) (made SandboxSession, err error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.MaxSandboxes == 0 {
		in.MaxSandboxes = usualSessionSandboxes
	}
	if in.Name == "" || len(in.Name) > 100 || in.MaxSandboxes < 1 || in.MaxSandboxes > maxSessionSandboxes || in.MaxCPU < 0 || in.MaxMemoryMB < 0 {
		return made, SandboxProblemf(SandboxInvalid, "a session needs a name of at most 100 letters, and between 1 and %d sandboxes", maxSessionSandboxes)
	}
	if seconds, err = sessionSeconds(seconds); err != nil {
		return made, err
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('sandbox ' || $1))`, tenantID); err != nil {
			return err
		}
		var known bool
		var count int
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM projects WHERE id::text = $1), (SELECT COUNT(*) FROM sandbox_sessions WHERE ended_at IS NULL)`, in.ProjectID).Scan(&known, &count); err != nil {
			return err
		}
		if !known {
			return SandboxProblemf(SandboxNotFound, "this project does not exist")
		}
		if count >= maxSessions {
			return SandboxProblemf(SandboxQuota, "there are %d sessions, and that is the most: end some", count)
		}
		// One that ended by itself a moment ago leaves its name.
		if _, err := tx.Exec(ctx, `UPDATE sandbox_sessions SET ended_at = NOW() WHERE ended_at IS NULL AND expires_at < NOW()`); err != nil {
			return err
		}
		var id string
		err := tx.QueryRow(ctx, `INSERT INTO sandbox_sessions (organization_id, project_id, name, max_sandboxes, max_cpu, max_memory_mb, expires_at)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, NOW() + $7::int * INTERVAL '1 second') RETURNING id::text`,
			tenantID, in.ProjectID, in.Name, in.MaxSandboxes, in.MaxCPU, in.MaxMemoryMB, seconds).Scan(&id)
		var conflict *pgconn.PgError
		if errors.As(err, &conflict) && conflict.Code == "23505" {
			return fmt.Errorf("%w: this project already has a session called %s", ErrInvalidSandbox, in.Name)
		}
		if err == nil {
			made, err = oneSession(ctx, tx, id)
		}
		if err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "sandbox.session_created", "sandbox_session", id, actor, map[string]string{"name": in.Name})
	})
	return made, err
}

func ListSandboxSessions(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID string) (all []SandboxSession, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		all, err = querySessions(ctx, tx, `AND ($1 = '' OR x.project_id::text = $1) ORDER BY x.created_at`, projectID)
		return err
	})
	return all, err
}

// ExtendSandboxSession gives the session, and all that are in it, that many seconds more from now.
func ExtendSandboxSession(ctx context.Context, pool *pgxpool.Pool, tenantID, id string, seconds int32) (found SandboxSession, err error) {
	if seconds, err = sessionSeconds(seconds); err != nil {
		return found, err
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := oneSession(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE sandbox_sessions SET expires_at = NOW() + $2::int * INTERVAL '1 second' WHERE id = $1::uuid`, id, seconds); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE sandboxes SET ttl_seconds = $2, expires_at = NOW() + $2::int * INTERVAL '1 second', updated_at = NOW() WHERE session_id = $1::uuid AND state NOT IN ('expired', 'deleted')`, id, seconds); err != nil {
			return err
		}
		found, err = oneSession(ctx, tx, id)
		return err
	})
	return found, err
}

// EndSandboxSession closes it: no other sandbox can come in. The caller destroys the ones that it had.
func EndSandboxSession(ctx context.Context, pool *pgxpool.Pool, tenantID, id string, actor AuditActor) (found SandboxSession, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('sandbox ' || $1))`, tenantID); err != nil {
			return err
		}
		if found, err = oneSession(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE sandbox_sessions SET ended_at = NOW() WHERE id = $1::uuid`, id); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "sandbox.session_ended", "sandbox_session", id, actor, map[string]string{"name": found.Name, "sandboxes": fmt.Sprint(len(found.Members))})
	})
	return found, err
}

// nodesOfSession leaves the node where the others are, and gives the sandbox its name and its end. The caller has the
// lock, so two of them cannot take the last place.
func nodesOfSession(ctx context.Context, tx pgx.Tx, nodes []SandboxNode, sandbox *Sandbox) ([]SandboxNode, error) {
	all, err := querySessions(ctx, tx, `AND x.project_id::text = $1 AND (x.id::text = $2 OR x.name = $2)`, sandbox.ProjectID, sandbox.SessionID)
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, SandboxProblemf(SandboxNotFound, "this project has no session %s, or it ended", sandbox.SessionID)
	}
	session := all[0]
	label := sessionLabel(sandbox.Name)
	if label == "" {
		return nil, SandboxProblemf(SandboxInvalid, "in a session, the name of a sandbox needs a letter or a number from a to z: the others find it with that name")
	}
	cpu, memory, node := sandbox.CPU, sandbox.MemoryMB, ""
	for _, other := range session.Members {
		if other.SessionName == label {
			return nil, SandboxProblemf(SandboxInvalid, "the session %s already has a sandbox called %s.session", session.Name, label)
		}
		cpu, memory, node = cpu+other.CPU, memory+other.MemoryMB, other.NodeName
	}
	switch {
	case len(session.Members) >= int(session.MaxSandboxes):
		return nil, SandboxProblemf(SandboxQuota, "the session %s has %d sandboxes, and that is its most", session.Name, len(session.Members))
	case session.MaxCPU > 0 && cpu > session.MaxCPU:
		return nil, SandboxProblemf(SandboxQuota, "the session %s can have %d processors, and with this sandbox it would have %d", session.Name, session.MaxCPU, cpu)
	case session.MaxMemoryMB > 0 && memory > session.MaxMemoryMB:
		return nil, SandboxProblemf(SandboxQuota, "the session %s can have %d MB of memory, and with this sandbox it would have %d", session.Name, session.MaxMemoryMB, memory)
	}
	sandbox.SessionID, sandbox.SessionName = session.ID, label
	sandbox.TTLSeconds = max(1, min(sandbox.TTLSeconds, int32(time.Until(session.ExpiresAt).Seconds())))
	if node == "" {
		return nodes, nil
	}
	for _, it := range nodes {
		if it.Name != node {
			continue
		}
		if !it.Usable {
			return nil, SandboxProblemf(SandboxNodeOffline, "the session %s is on the node %s, which cannot take sandboxes now", session.Name, node)
		}
		return []SandboxNode{it}, nil
	}
	return nil, SandboxProblemf(SandboxNodeOffline, "the session %s is on the node %s, which is not here any more", session.Name, node)
}
