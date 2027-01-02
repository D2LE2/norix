package db

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The same work many times (#494). The leader takes the items in order, and runs each one in its own sandbox
// (api/sandbox_batches.go).

const (
	MaxBatchItems      = 1000
	MaxRunInput        = 256 << 10
	maxBatchInput      = 8 << 20
	MaxRunArtifacts    = 100 << 20
	maxOpenBatches     = 100
	maxBatchesKept     = 200
	maxBatchNext       = 50
	usualBatchNext     = 5
	usualRunSeconds    = 600
	sandboxRunLease    = time.Minute
	sandboxRunPatience = 7 * 24 * time.Hour // What an item waits for room.
)

type SandboxBatch struct {
	ID, OrganizationID, ProjectID, Name, Template string
	Command, Artifacts                            []string
	MaxConcurrency, Attempts, TimeoutSeconds      int32
	CreatedBy                                     string
	CreatedAt                                     time.Time
	CancelledAt, FinishedAt                       *time.Time
	Summary                                       SandboxBatchSummary
}

type SandboxBatchSummary struct {
	Total, Waiting, Running, Succeeded, Failed, Timeout, Cancelled int32
	TotalMS, AverageMS                                             int64
	WaitingFor                                                     string
}

const (
	RunWaiting   = "waiting"
	RunRunning   = "running"
	RunSucceeded = "succeeded"
	RunFailed    = "failed"
	RunTimeout   = "timeout"
	RunCancelled = "cancelled"
)

type SandboxRun struct {
	ID, BatchID, Name, State string
	Position, Attempt        int32
	Command                  []string
	Env                      map[string]string
	Input                    []byte
	ExitCode                 int32
	Stdout, Stderr           string
	Cut                      bool
	Message, SandboxID       string
	StartedAt, FinishedAt    *time.Time
	ArtifactsBytes           int64

	// Only of a trigger (#495).
	DeliveryID, ResultState, ResultError string
}

// check fills in what is missing and says what is wrong.
func (b *SandboxBatch) check(items []SandboxRun) error {
	b.Name = strings.TrimSpace(b.Name)
	for value, usual := range map[*int32]int32{&b.MaxConcurrency: usualBatchNext, &b.Attempts: 1, &b.TimeoutSeconds: usualRunSeconds} {
		if *value == 0 {
			*value = usual
		}
	}
	switch {
	case b.Name == "" || len(b.Name) > 100:
		return SandboxProblemf(SandboxInvalid, "write a name of up to 100 letters")
	case b.MaxConcurrency < 1 || b.MaxConcurrency > maxBatchNext:
		return SandboxProblemf(SandboxInvalid, "between 1 and %d can run at the same time", maxBatchNext)
	case b.Attempts < 1 || b.Attempts > 5:
		return SandboxProblemf(SandboxInvalid, "each item can have from 1 to 5 attempts")
	case b.TimeoutSeconds < 1 || b.TimeoutSeconds > 86400:
		return SandboxProblemf(SandboxInvalid, "the time of an item is from 1 second to 24 hours")
	case len(b.Artifacts) > 20:
		return SandboxProblemf(SandboxInvalid, "at most 20 files or folders can be kept: put them in one folder")
	}
	for _, path := range b.Artifacts {
		if !strings.HasPrefix(path, "/") || path == "/" || len(path) > 1000 || strings.ContainsRune(path, 0) {
			return SandboxProblemf(SandboxInvalid, "what to keep is a whole path, such as /root/report")
		}
	}
	size := 0
	for i := range items {
		item := &items[i]
		if item.Name == "" {
			item.Name = strconv.Itoa(i + 1)
		}
		size += len(item.Input)
		switch {
		case len(item.Name) > 200 || strings.ContainsAny(item.Name, "\x00\n\r"):
			return SandboxProblemf(SandboxInvalid, "the name of the item %d is too long, or has several lines", i+1)
		case len(item.Command) == 0 && len(b.Command) == 0:
			return SandboxProblemf(SandboxInvalid, "the item %s has no command, and the batch neither", item.Name)
		case len(item.Input) > MaxRunInput || size > maxBatchInput:
			return SandboxProblemf(SandboxInvalid, "the input is up to 256 KiB for an item and 8 MiB for all of them: put the data in a template")
		}
		if err := CheckSandboxVariables(item.Env); err != nil {
			return err
		}
	}
	return nil
}

func insertBatch(ctx context.Context, tx pgx.Tx, tenantID string, b SandboxBatch, sandbox []byte) (id string, err error) {
	ciphertext, nonce, err := sealVariableValue(string(sandbox))
	if err != nil {
		return "", err
	}
	var known bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM projects WHERE id::text = $1)`, b.ProjectID).Scan(&known); err != nil {
		return "", err
	}
	if !known {
		return "", SandboxProblemf(SandboxNotFound, "this project does not exist")
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO sandbox_batches (organization_id, project_id, name, template, command, max_concurrency, attempts, timeout_seconds, artifacts, sandbox_ciphertext, sandbox_nonce, created_by)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12::uuid) RETURNING id::text`,
		tenantID, b.ProjectID, b.Name, b.Template, nonNil(b.Command), b.MaxConcurrency, b.Attempts, b.TimeoutSeconds, nonNil(b.Artifacts), ciphertext, nonce, b.CreatedBy).Scan(&id)
	return id, err
}

// CreateSandboxBatch saves the work. `sandbox` is how to create each one, and only RunOfBatch reads it.
func CreateSandboxBatch(ctx context.Context, pool *pgxpool.Pool, tenantID string, b SandboxBatch, items []SandboxRun, sandbox []byte, actor AuditActor) (made SandboxBatch, err error) {
	if len(items) == 0 || len(items) > MaxBatchItems {
		return made, SandboxProblemf(SandboxInvalid, "a batch has from 1 to %d items", MaxBatchItems)
	}
	if err := b.check(items); err != nil {
		return made, err
	}
	b.CreatedBy = actor.UserID
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if len(b.Artifacts) > 0 {
			if _, err := sandboxStore(ctx, tx); err != nil {
				return err
			}
		}
		var open int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM sandbox_batches WHERE finished_at IS NULL AND NOT for_trigger`).Scan(&open); err != nil {
			return err
		}
		if open >= maxOpenBatches {
			return SandboxProblemf(SandboxQuota, "%d batches did not end, and that is the most: wait or cancel some", open)
		}
		id, err := insertBatch(ctx, tx, tenantID, b, sandbox)
		if err != nil {
			return err
		}
		rows := make([][]any, len(items))
		for i, item := range items {
			env, err := json.Marshal(item.Env)
			if err != nil {
				return err
			}
			if item.Env == nil {
				env = []byte("{}")
			}
			rows[i] = []any{id, i + 1, item.Name, nonNil(item.Command), env, nonNilBytes(item.Input)}
		}
		batch := &pgx.Batch{} // COPY does not work with row security.
		for _, row := range rows {
			batch.Queue(`INSERT INTO sandbox_runs (organization_id, batch_id, position, name, command, env, input)
				VALUES (current_setting('app.current_tenant_id')::uuid, $1::uuid, $2, $3, $4, $5, $6)`, row...)
		}
		if err := tx.SendBatch(ctx, batch).Close(); err != nil {
			return err
		}
		if made, err = oneBatch(ctx, tx, id); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "sandbox.batch_created", "sandbox_batch", id, actor, map[string]string{"name": b.Name, "items": strconv.Itoa(len(items))})
	})
	return made, err
}

func nonNilBytes(data []byte) []byte {
	if data == nil {
		return []byte{}
	}
	return data
}

func queryBatches(ctx context.Context, tx pgx.Tx, where string, args ...any) ([]SandboxBatch, error) {
	rows, err := tx.Query(ctx, `
		SELECT b.id::text, b.organization_id::text, b.project_id::text, b.name, b.template, b.command, b.artifacts, b.max_concurrency, b.attempts, b.timeout_seconds,
		       COALESCE(b.created_by::text, ''), b.created_at, b.cancelled_at, b.finished_at,
		       r.total, r.waiting, r.running, r.succeeded, r.failed, r.timeout, r.cancelled, r.total_ms, r.average_ms,
		       CASE WHEN r.waiting = 0 THEN '' ELSE COALESCE((SELECT message FROM sandbox_runs WHERE batch_id = b.id AND state = 'waiting' AND message <> '' ORDER BY position LIMIT 1), '') END
		FROM sandbox_batches b CROSS JOIN LATERAL (
		    SELECT COUNT(*) AS total, COUNT(*) FILTER (WHERE state = 'waiting') AS waiting, COUNT(*) FILTER (WHERE state = 'running') AS running,
		           COUNT(*) FILTER (WHERE state = 'succeeded') AS succeeded, COUNT(*) FILTER (WHERE state = 'failed') AS failed,
		           COUNT(*) FILTER (WHERE state = 'timeout') AS timeout, COUNT(*) FILTER (WHERE state = 'cancelled') AS cancelled,
		           COALESCE(SUM(EXTRACT(EPOCH FROM finished_at - started_at) * 1000), 0)::bigint AS total_ms,
		           COALESCE(AVG(EXTRACT(EPOCH FROM finished_at - started_at) * 1000), 0)::bigint AS average_ms
		    FROM sandbox_runs WHERE batch_id = b.id) r `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (b SandboxBatch, err error) {
		s := &b.Summary
		return b, row.Scan(&b.ID, &b.OrganizationID, &b.ProjectID, &b.Name, &b.Template, &b.Command, &b.Artifacts, &b.MaxConcurrency, &b.Attempts, &b.TimeoutSeconds,
			&b.CreatedBy, &b.CreatedAt, &b.CancelledAt, &b.FinishedAt,
			&s.Total, &s.Waiting, &s.Running, &s.Succeeded, &s.Failed, &s.Timeout, &s.Cancelled, &s.TotalMS, &s.AverageMS, &s.WaitingFor)
	})
}

func oneBatch(ctx context.Context, tx pgx.Tx, id string) (SandboxBatch, error) {
	found, err := queryBatches(ctx, tx, `WHERE b.id::text = $1 AND NOT b.for_trigger`, id)
	if err == nil && len(found) == 0 {
		err = SandboxProblemf(SandboxNotFound, "this batch does not exist")
	}
	if err != nil {
		return SandboxBatch{}, err
	}
	return found[0], nil
}

func GetSandboxBatch(ctx context.Context, pool *pgxpool.Pool, tenantID, id string) (found SandboxBatch, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		found, err = oneBatch(ctx, tx, id)
		return err
	})
	return found, err
}

func ListSandboxBatches(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID string) (all []SandboxBatch, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		all, err = queryBatches(ctx, tx, `WHERE ($1 = '' OR b.project_id::text = $1) AND NOT b.for_trigger ORDER BY b.created_at DESC, b.id LIMIT $2`, projectID, maxBatchesKept)
		return err
	})
	return all, err
}

// wantsResult is the message with the result of a run that ended.
const wantsResult = `result_state = CASE WHEN EXISTS (SELECT 1 FROM sandbox_triggers t WHERE t.batch_id = sandbox_runs.batch_id AND t.result_url <> '') THEN 'waiting' ELSE '' END, result_next_at = NOW()`

const runColumns = `id::text, batch_id::text, position, name, state, attempt, command, env, exit_code, stdout, stderr, output_cut, message, sandbox_id, started_at, finished_at, stored_bytes, delivery_id, result_state, result_error`

func scanRun(row pgx.CollectableRow) (r SandboxRun, err error) {
	return r, row.Scan(&r.ID, &r.BatchID, &r.Position, &r.Name, &r.State, &r.Attempt, &r.Command, &r.Env, &r.ExitCode, &r.Stdout, &r.Stderr, &r.Cut, &r.Message, &r.SandboxID, &r.StartedAt, &r.FinishedAt, &r.ArtifactsBytes, &r.DeliveryID, &r.ResultState, &r.ResultError)
}

// RunsAsked says which ones to list: of a batch or of a trigger.
type RunsAsked struct {
	BatchID, TriggerID, State string
	After, Limit              int32
	Newest                    bool // The last ones first, before After.
}

func ListSandboxRuns(ctx context.Context, pool *pgxpool.Pool, tenantID string, asked RunsAsked) (runs []SandboxRun, err error) {
	if asked.Limit <= 0 {
		asked.Limit = 50
	}
	which := `position > $2 AND ($3 = '' OR state = $3) ORDER BY position`
	if asked.Newest {
		which = `($2 = 0 OR position < $2) AND ($3 = '' OR state = $3) ORDER BY position DESC`
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if asked.TriggerID != "" {
			trigger, err := oneTrigger(ctx, tx, asked.TriggerID)
			if err != nil {
				return err
			}
			asked.BatchID = trigger.BatchID
		} else if _, err := oneBatch(ctx, tx, asked.BatchID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+runColumns+` FROM sandbox_runs WHERE batch_id = $1::uuid AND `+which+` LIMIT $4`, asked.BatchID, asked.After, asked.State, min(asked.Limit, 100))
		if err != nil {
			return err
		}
		runs, err = pgx.CollectRows(rows, scanRun)
		return err
	})
	return runs, err
}

// stopBatch returns the sandboxes that were running.
func stopBatch(ctx context.Context, tx pgx.Tx, id string) (sandboxes []string, err error) {
	if _, err := tx.Exec(ctx, `UPDATE sandbox_batches SET cancelled_at = NOW(), finished_at = NOW() WHERE id = $1::uuid`, id); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		UPDATE sandbox_runs r SET state = 'cancelled', message = '', finished_at = NOW(), lease_until = NULL, sandbox_id = ''
		FROM sandbox_runs old WHERE old.id = r.id AND r.batch_id = $1::uuid AND r.state IN ('waiting', 'running') RETURNING old.sandbox_id`, id)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, pgx.RowTo[string])
	for _, sandbox := range all {
		if sandbox != "" {
			sandboxes = append(sandboxes, sandbox)
		}
	}
	return sandboxes, err
}

// CancelSandboxBatch returns also the sandboxes that were running: the caller destroys them.
func CancelSandboxBatch(ctx context.Context, pool *pgxpool.Pool, tenantID, id string, actor AuditActor) (found SandboxBatch, sandboxes []string, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if found, err = oneBatch(ctx, tx, id); err != nil || found.FinishedAt != nil {
			return err
		}
		if sandboxes, err = stopBatch(ctx, tx, id); err != nil {
			return err
		}
		if found, err = oneBatch(ctx, tx, id); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "sandbox.batch_cancelled", "sandbox_batch", id, actor, map[string]string{"name": found.Name})
	})
	return found, sandboxes, err
}

const forgetRunFiles = `INSERT INTO sandbox_stored_gone (organization_id, stored_key, stored_in)
	SELECT organization_id, stored_key, stored_in FROM sandbox_runs WHERE stored_key <> '' AND `

func DeleteSandboxBatch(ctx context.Context, pool *pgxpool.Pool, tenantID, id string, actor AuditActor) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		found, err := oneBatch(ctx, tx, id)
		if err != nil {
			return err
		}
		if found.FinishedAt == nil {
			return SandboxProblemf(SandboxInvalid, "the batch %s did not end: cancel it first", found.Name)
		}
		if _, err := tx.Exec(ctx, forgetRunFiles+`batch_id = $1::uuid`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sandbox_batches WHERE id = $1::uuid`, id); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "sandbox.batch_deleted", "sandbox_batch", id, actor, map[string]string{"name": found.Name})
	})
}

// SandboxRunsAtOnce is NORIX_SANDBOX_RUNS: how many items of batches an organization runs at the same time.
func SandboxRunsAtOnce() int {
	if most, err := strconv.Atoi(os.Getenv("NORIX_SANDBOX_RUNS")); err == nil && most > 0 {
		return min(most, 500)
	}
	return 20
}

// RunTicket is an item that this panel runs now. With another attempt, it is not its ticket any more.
type RunTicket struct {
	RunID, BatchID, OrganizationID, SandboxID string
	Attempt                                   int32
}

// TakeSandboxRuns gives the next items to the panel that leads: never more at once than what the batch says, and the
// organization gives one place to each of its batches before a second one to any. The pool is the one of the system.
func TakeSandboxRuns(ctx context.Context, pool *pgxpool.Pool) ([]RunTicket, error) {
	if _, err := pool.Exec(ctx, `UPDATE sandbox_runs SET state = 'failed', finished_at = NOW(), message = 'it waited 7 days: ' || message, `+wantsResult+`
		WHERE state = 'waiting' AND created_at < NOW() - $1::interval AND batch_id IN (SELECT id FROM sandbox_batches WHERE finished_at IS NULL)`, sandboxRunPatience); err != nil {
		return nil, err
	}
	if _, err := pool.Exec(ctx, `UPDATE sandbox_batches b SET finished_at = NOW()
		WHERE finished_at IS NULL AND NOT EXISTS (SELECT 1 FROM sandbox_runs WHERE batch_id = b.id AND state IN ('waiting', 'running'))`); err != nil {
		return nil, err
	}
	rows, err := pool.Query(ctx, `
		WITH next AS (
		    SELECT q.id, b.organization_id, b.created_at, busy.count + ROW_NUMBER() OVER (PARTITION BY b.id ORDER BY q.position) AS place
		    FROM sandbox_batches b
		    CROSS JOIN LATERAL (SELECT COUNT(*) FROM sandbox_runs WHERE batch_id = b.id AND state = 'running') busy
		    CROSS JOIN LATERAL (SELECT id, position FROM sandbox_runs WHERE batch_id = b.id AND state = 'waiting' AND next_at <= NOW()
		                        ORDER BY position LIMIT GREATEST(b.max_concurrency - busy.count, 0)) q
		    WHERE b.finished_at IS NULL
		), fair AS (
		    SELECT n.id, ROW_NUMBER() OVER (PARTITION BY n.organization_id ORDER BY n.place, n.created_at, n.id)
		           + (SELECT COUNT(*) FROM sandbox_runs r JOIN sandbox_batches b ON b.id = r.batch_id
		              WHERE b.finished_at IS NULL AND r.state = 'running' AND r.organization_id = n.organization_id) AS place
		    FROM next n
		)
		UPDATE sandbox_runs r SET state = 'running', attempt = attempt + 1, started_at = NOW(), finished_at = NULL, lease_until = NOW() + $2::interval, sandbox_id = ''
		FROM fair WHERE fair.id = r.id AND fair.place <= $1 AND r.state = 'waiting'
		RETURNING r.id::text, r.batch_id::text, r.organization_id::text, r.sandbox_id, r.attempt`, SandboxRunsAtOnce(), sandboxRunLease)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[RunTicket])
}

// KeepSandboxRuns says that they are still running here, and returns the ones that are not any more: somebody
// cancelled them.
func KeepSandboxRuns(ctx context.Context, pool *pgxpool.Pool, mine []RunTicket) (gone []RunTicket, err error) {
	if len(mine) == 0 {
		return nil, nil
	}
	ids, attempts := make([]string, len(mine)), make([]int32, len(mine))
	for i, it := range mine {
		ids[i], attempts[i] = it.RunID, it.Attempt
	}
	rows, err := pool.Query(ctx, `UPDATE sandbox_runs r SET lease_until = NOW() + $3::interval FROM UNNEST($1::uuid[], $2::int[]) m(id, attempt)
		WHERE r.id = m.id AND r.attempt = m.attempt AND r.state = 'running' RETURNING r.id::text`, ids, attempts, sandboxRunLease)
	if err != nil {
		return nil, err
	}
	kept, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	still := map[string]bool{}
	for _, id := range kept {
		still[id] = true
	}
	for _, it := range mine {
		if !still[it.RunID] {
			gone = append(gone, it)
		}
	}
	return gone, nil
}

// LostSandboxRuns are the ones of a panel that stopped. The caller destroys their sandboxes and returns them.
func LostSandboxRuns(ctx context.Context, pool *pgxpool.Pool) ([]RunTicket, error) {
	rows, err := pool.Query(ctx, `SELECT r.id::text, r.batch_id::text, r.organization_id::text, r.sandbox_id, r.attempt
		FROM sandbox_runs r JOIN sandbox_batches b ON b.id = r.batch_id WHERE b.finished_at IS NULL AND r.state = 'running' AND r.lease_until < NOW()`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[RunTicket])
}

// RunOfBatch is all that is needed to run an item. The person has the role that they have now.
func RunOfBatch(ctx context.Context, pool *pgxpool.Pool, ticket RunTicket) (run SandboxRun, batch SandboxBatch, sandbox []byte, email, role string, err error) {
	err = withTenantTx(ctx, pool, ticket.OrganizationID, func(tx pgx.Tx) error {
		found, err := queryBatches(ctx, tx, `WHERE b.id::text = $1`, ticket.BatchID) // Also the one of a trigger.
		if err != nil || len(found) == 0 {
			return errors.Join(err, pgx.ErrNoRows)
		}
		batch = found[0]
		rows, err := tx.Query(ctx, `SELECT `+runColumns+` FROM sandbox_runs WHERE id = $1::uuid`, ticket.RunID)
		if err != nil {
			return err
		}
		if run, err = pgx.CollectExactlyOneRow(rows, scanRun); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT input FROM sandbox_runs WHERE id = $1::uuid`, ticket.RunID).Scan(&run.Input); err != nil {
			return err
		}
		var ciphertext, nonce []byte
		if err := tx.QueryRow(ctx, `SELECT sandbox_ciphertext, sandbox_nonce FROM sandbox_batches WHERE id = $1::uuid`, ticket.BatchID).Scan(&ciphertext, &nonce); err != nil {
			return err
		}
		plain, err := openVariableValue(ciphertext, nonce)
		if err != nil {
			return SandboxProblemf(SandboxStart, "the batch was saved with another key of the panel: create it again")
		}
		sandbox = []byte(plain)
		err = tx.QueryRow(ctx, `SELECT email, role FROM users WHERE id::text = $1`, batch.CreatedBy).Scan(&email, &role)
		if errors.Is(err, pgx.ErrNoRows) {
			return SandboxProblemf(SandboxPolicyRefuses, "the person who made this is not in the organization any more")
		}
		return err
	})
	return run, batch, sandbox, email, role, err
}

// SetRunSandbox is false when the run is not ours any more: its sandbox has to end.
func SetRunSandbox(ctx context.Context, pool *pgxpool.Pool, ticket RunTicket, sandboxID string) (ours bool, err error) {
	err = withTenantTx(ctx, pool, ticket.OrganizationID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE sandbox_runs SET sandbox_id = $3, message = '' WHERE id = $1::uuid AND attempt = $2 AND state = 'running'`, ticket.RunID, ticket.Attempt, sandboxID)
		ours = tag.RowsAffected() > 0
		return err
	})
	return ours, err
}

// WaitSandboxRun gives its place to another one until `wait` passes. It was not its fault, so it is not an attempt.
func WaitSandboxRun(ctx context.Context, pool *pgxpool.Pool, ticket RunTicket, why string, wait time.Duration) error {
	return withTenantTx(ctx, pool, ticket.OrganizationID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE sandbox_runs SET state = 'waiting', attempt = attempt - 1, started_at = NULL, lease_until = NULL, sandbox_id = '', message = $3, next_at = NOW() + $4::interval
			WHERE id = $1::uuid AND attempt = $2 AND state = 'running'`, ticket.RunID, ticket.Attempt, why, wait)
		return err
	})
}

// EndSandboxRun saves how an attempt ended. If it was not good and there are more, it waits for the next one.
func EndSandboxRun(ctx context.Context, pool *pgxpool.Pool, ticket RunTicket, attempts int32, end SandboxRun, files *RunFiles) error {
	state, again := end.State, false
	if (state == RunFailed || state == RunTimeout) && ticket.Attempt < attempts {
		state, again = RunWaiting, true
	}
	if files == nil {
		files = &RunFiles{}
	}
	return withTenantTx(ctx, pool, ticket.OrganizationID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, forgetRunFiles+`id = $1::uuid`, ticket.RunID); err != nil { // Of the attempt before.
			return err
		}
		tag, err := tx.Exec(ctx, `
			UPDATE sandbox_runs SET state = $3, message = $4, exit_code = $5, stdout = $6, stderr = $7, output_cut = $8, finished_at = NOW(), lease_until = NULL, sandbox_id = '',
			       stored_key = $9, stored_in = NULLIF($10, '')::uuid, stored_bytes = $11, next_at = NOW() + CASE WHEN $12 THEN attempt * INTERVAL '5 seconds' ELSE INTERVAL '0' END
			WHERE id = $1::uuid AND attempt = $2 AND state = 'running'`,
			ticket.RunID, ticket.Attempt, state, end.Message, end.ExitCode, end.Stdout, end.Stderr, end.Cut, files.key, files.storeID, files.Bytes, again)
		if err == nil && tag.RowsAffected() > 0 && !again {
			_, err = tx.Exec(ctx, `UPDATE sandbox_runs SET `+wantsResult+` WHERE id = $1::uuid`, ticket.RunID)
		}
		if err == nil && tag.RowsAffected() == 0 && files.key != "" {
			_, err = tx.Exec(ctx, `INSERT INTO sandbox_stored_gone (organization_id, stored_key, stored_in) VALUES ($1::uuid, $2, NULLIF($3, '')::uuid)`, ticket.OrganizationID, files.key, files.storeID)
		}
		return err
	})
}

// RunFiles is where the files that an item left are.
type RunFiles struct {
	key, storeID string
	Bytes        int64
}

func SaveRunFiles(ctx context.Context, pool *pgxpool.Pool, ticket RunTicket, content io.Reader, size int64) (*RunFiles, error) {
	var store *backupStore
	if err := withTenantTx(ctx, pool, ticket.OrganizationID, func(tx pgx.Tx) (err error) {
		store, err = sandboxStore(ctx, tx)
		return err
	}); err != nil {
		return nil, err
	}
	key := store.prefixFolder + "/sandbox-runs/" + ticket.RunID + "-" + strconv.Itoa(int(ticket.Attempt)) + ".tar.gz"
	answer, err := store.open(ctx, http.MethodPut, key, nil, content, size)
	if err != nil {
		return nil, SandboxProblemf(SandboxStart, "%v", store.explain("keep the files", err))
	}
	_ = answer.Body.Close()
	return &RunFiles{key: key, storeID: store.id, Bytes: size}, nil
}

// OpenRunFiles is a .tar.gz.
func OpenRunFiles(ctx context.Context, pool *pgxpool.Pool, tenantID, runID string) (content io.ReadCloser, name string, err error) {
	var store *backupStore
	var key string
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		var storeID string
		err := tx.QueryRow(ctx, `SELECT name, stored_key, COALESCE(stored_in::text, '') FROM sandbox_runs WHERE id::text = $1`, runID).Scan(&name, &key, &storeID)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && key == "" {
			return SandboxProblemf(SandboxNotFound, "this item has no files")
		}
		if err == nil {
			store, err = storeOf(ctx, tx, storeID)
		}
		return err
	})
	if err != nil {
		return nil, "", err
	}
	answer, err := store.open(ctx, http.MethodGet, key, nil, nil, 0)
	if err != nil {
		return nil, "", SandboxProblemf(SandboxStart, "%v", store.explain("read the files", err))
	}
	return answer.Body, name, nil
}

// CleanSandboxBatches forgets the old ones: after 30 days, or when there are 200 newer. The pool is the one of the system.
func CleanSandboxBatches(ctx context.Context, pool *pgxpool.Pool) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := cleanTriggerRuns(ctx, tx); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `
		SELECT id::text FROM (SELECT id, finished_at, ROW_NUMBER() OVER (PARTITION BY organization_id ORDER BY created_at DESC) AS place FROM sandbox_batches WHERE NOT for_trigger) b
		WHERE finished_at IS NOT NULL AND (finished_at < NOW() - INTERVAL '30 days' OR place > $1) LIMIT 100`, maxBatchesKept)
	if err != nil {
		return err
	}
	old, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, forgetRunFiles+`batch_id = ANY($1::uuid[])`, old); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sandbox_batches WHERE id = ANY($1::uuid[])`, old); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
