package db

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// What starts a sandbox alone (#495). A trigger has a batch that never gets to its end: each delivery adds an item to
// it, and the same worker runs it.

const (
	maxTriggers        = 100
	maxTriggerWaiting  = 100
	maxTriggerValue    = 32 << 10
	triggerRunsWhole   = 500 // The older ones lose what they wrote, and stay to know a delivery that comes twice.
	maxResultAttempts  = 6
	sandboxResultsOnce = 20
)

const (
	TriggerWebhook = "webhook"
	TriggerCron    = "cron"
	TriggerNats    = "nats"
)

type SandboxTrigger struct {
	ID, OrganizationID, ProjectID, BatchID, Name, Kind string
	Paused                                             bool
	Variables                                          map[string]string
	Events                                             []string
	Schedule, TimeZone                                 string
	NextAt                                             *time.Time
	QueueAddress, QueueStream, QueueSubject            string
	ResultURL                                          string
	LastAt                                             *time.Time
	LastError                                          string
	CreatedAt                                          time.Time
	Batch                                              SandboxBatch
}

// TriggerSecrets are shown once.
type TriggerSecrets struct{ Delivery, Result string }

// newSigningSecret has the form of Standard Webhooks.
func newSigningSecret() (string, error) {
	key := make([]byte, 32)
	_, err := rand.Read(key)
	return "whsec_" + base64.StdEncoding.EncodeToString(key), err
}

func (t *SandboxTrigger) check() error {
	t.Name = strings.TrimSpace(t.Name)
	if t.Name == "" || len(t.Name) > 100 {
		return SandboxProblemf(SandboxInvalid, "write a name of up to 100 letters")
	}
	for name, path := range t.Variables {
		if strings.HasPrefix(name, "NORIX_") || path == "" || len(path) > 200 {
			return SandboxProblemf(SandboxInvalid, "the variable %s: write where its value is in the delivery, such as issue.title. Its name cannot start with NORIX_", name)
		}
	}
	if err := CheckSandboxVariables(t.Variables); err != nil {
		return err
	}
	switch t.Kind {
	case TriggerCron:
		t.Schedule, t.TimeZone = strings.Join(strings.Fields(t.Schedule), " "), strings.TrimSpace(t.TimeZone)
		if t.TimeZone == "" {
			t.TimeZone = "UTC"
		}
		times, err := JobTimes(t.Schedule, t.TimeZone, time.Now(), 1)
		if err != nil {
			return SandboxProblemf(SandboxInvalid, "%v", err)
		}
		if len(times) == 0 {
			return SandboxProblemf(SandboxInvalid, "the schedule %q never happens", t.Schedule)
		}
		t.NextAt = &times[0]
	case TriggerNats:
		if t.QueueStream == "" || strings.ContainsAny(t.QueueStream+t.QueueSubject, " \t\r\n") || len(t.QueueStream)+len(t.QueueSubject) > 500 {
			return SandboxProblemf(SandboxInvalid, "write the name of the stream of JetStream, and the subject without spaces")
		}
	}
	return nil
}

func CreateSandboxTrigger(ctx context.Context, pool *pgxpool.Pool, tenantID string, t SandboxTrigger, sandbox []byte, queueKey string, actor AuditActor) (made SandboxTrigger, secrets TriggerSecrets, err error) {
	if t.Batch.MaxConcurrency == 0 {
		t.Batch.MaxConcurrency = 1
	}
	t.Batch.Name, t.Batch.CreatedBy = t.Name, actor.UserID
	if err := t.check(); err != nil {
		return made, secrets, err
	}
	if len(t.Batch.Command) == 0 {
		return made, secrets, SandboxProblemf(SandboxInvalid, "the command is missing")
	}
	if err := t.Batch.check(nil); err != nil {
		return made, secrets, err
	}
	t.ProjectID = t.Batch.ProjectID
	if t.Kind == TriggerWebhook {
		if secrets.Delivery, err = newSigningSecret(); err != nil {
			return made, secrets, err
		}
	}
	if t.ResultURL != "" {
		if secrets.Result, err = newSigningSecret(); err != nil {
			return made, secrets, err
		}
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if len(t.Batch.Artifacts) > 0 {
			if _, err := sandboxStore(ctx, tx); err != nil {
				return err
			}
		}
		var count int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM sandbox_triggers`).Scan(&count); err != nil {
			return err
		}
		if count >= maxTriggers {
			return SandboxProblemf(SandboxQuota, "there are %d triggers, and that is the most: delete some", count)
		}
		batchID, err := insertBatch(ctx, tx, tenantID, t.Batch, sandbox)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE sandbox_batches SET for_trigger = TRUE, finished_at = NOW() WHERE id = $1::uuid`, batchID); err != nil {
			return err
		}
		variables, err := json.Marshal(t.Variables)
		if err != nil {
			return err
		}
		if t.Variables == nil {
			variables = []byte("{}")
		}
		sealed := [6][]byte{}
		for i, plain := range []string{secrets.Delivery, secrets.Result, queueKey} {
			if plain != "" {
				if sealed[2*i], sealed[2*i+1], err = sealVariableValue(plain); err != nil {
					return err
				}
			}
		}
		var id string
		err = tx.QueryRow(ctx, `
			INSERT INTO sandbox_triggers (organization_id, project_id, batch_id, name, kind, variables, events, schedule, time_zone, next_at, queue_address, queue_stream, queue_subject, result_url,
			                              secret_ciphertext, secret_nonce, result_ciphertext, result_nonce, queue_ciphertext, queue_nonce)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20) RETURNING id::text`,
			tenantID, t.ProjectID, batchID, t.Name, t.Kind, variables, nonNil(t.Events), t.Schedule, t.TimeZone, t.NextAt, t.QueueAddress, t.QueueStream, t.QueueSubject, t.ResultURL,
			sealed[0], sealed[1], sealed[2], sealed[3], sealed[4], sealed[5]).Scan(&id)
		var conflict *pgconn.PgError
		if errors.As(err, &conflict) && conflict.Code == "23505" {
			return SandboxProblemf(SandboxInvalid, "this project already has a trigger called %s", t.Name)
		}
		if err != nil {
			return err
		}
		if made, err = oneTrigger(ctx, tx, id); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "sandbox.trigger_created", "sandbox_trigger", id, actor, map[string]string{"name": t.Name, "kind": t.Kind})
	})
	return made, secrets, err
}

func queryTriggers(ctx context.Context, tx pgx.Tx, where string, args ...any) ([]SandboxTrigger, error) {
	rows, err := tx.Query(ctx, `
		SELECT t.id::text, t.organization_id::text, t.project_id::text, t.batch_id::text, t.name, t.kind, t.paused, t.variables, t.events, t.schedule, t.time_zone, t.next_at,
		       t.queue_address, t.queue_stream, t.queue_subject, t.result_url, t.last_at, t.last_error, t.created_at FROM sandbox_triggers t `+where, args...)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (t SandboxTrigger, err error) {
		return t, row.Scan(&t.ID, &t.OrganizationID, &t.ProjectID, &t.BatchID, &t.Name, &t.Kind, &t.Paused, &t.Variables, &t.Events, &t.Schedule, &t.TimeZone, &t.NextAt,
			&t.QueueAddress, &t.QueueStream, &t.QueueSubject, &t.ResultURL, &t.LastAt, &t.LastError, &t.CreatedAt)
	})
	if err != nil || len(all) == 0 {
		return all, err
	}
	ids := make([]string, len(all))
	for i, t := range all {
		ids[i] = t.BatchID
	}
	batches, err := queryBatches(ctx, tx, `WHERE b.id = ANY($1::uuid[])`, ids)
	for _, b := range batches {
		for i := range all {
			if all[i].BatchID == b.ID {
				all[i].Batch = b
			}
		}
	}
	return all, err
}

func oneTrigger(ctx context.Context, tx pgx.Tx, id string) (SandboxTrigger, error) {
	found, err := queryTriggers(ctx, tx, `WHERE t.id::text = $1`, id)
	if err == nil && len(found) == 0 {
		err = SandboxProblemf(SandboxNotFound, "this trigger does not exist")
	}
	if err != nil {
		return SandboxTrigger{}, err
	}
	return found[0], nil
}

func ListSandboxTriggers(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID string) (all []SandboxTrigger, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		all, err = queryTriggers(ctx, tx, `WHERE $1 = '' OR t.project_id::text = $1 ORDER BY t.name, t.id`, projectID)
		return err
	})
	return all, err
}

// PauseSandboxTrigger also starts it again. The times that passed meanwhile do not come back.
func PauseSandboxTrigger(ctx context.Context, pool *pgxpool.Pool, tenantID, id string, paused bool, actor AuditActor) (found SandboxTrigger, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if found, err = oneTrigger(ctx, tx, id); err != nil {
			return err
		}
		var next *time.Time
		if found.Kind == TriggerCron && !paused {
			if times, err := JobTimes(found.Schedule, found.TimeZone, time.Now(), 1); err == nil && len(times) == 1 {
				next = &times[0]
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE sandbox_triggers SET paused = $2, next_at = $3, last_error = '' WHERE id = $1::uuid`, id, paused, next); err != nil {
			return err
		}
		if found, err = oneTrigger(ctx, tx, id); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, map[bool]string{true: "sandbox.trigger_paused", false: "sandbox.trigger_resumed"}[paused], "sandbox_trigger", id, actor, map[string]string{"name": found.Name})
	})
	return found, err
}

func RenewTriggerSecrets(ctx context.Context, pool *pgxpool.Pool, tenantID, id string, actor AuditActor) (secrets TriggerSecrets, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		found, err := oneTrigger(ctx, tx, id)
		if err != nil {
			return err
		}
		if found.Kind != TriggerWebhook && found.ResultURL == "" {
			return SandboxProblemf(SandboxInvalid, "the trigger %s has no secret", found.Name)
		}
		for column, it := range map[string]struct {
			has  bool
			into *string
		}{"secret": {found.Kind == TriggerWebhook, &secrets.Delivery}, "result": {found.ResultURL != "", &secrets.Result}} {
			if !it.has {
				continue
			}
			if *it.into, err = newSigningSecret(); err != nil {
				return err
			}
			ciphertext, nonce, err := sealVariableValue(*it.into)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE sandbox_triggers SET `+column+`_ciphertext = $2, `+column+`_nonce = $3 WHERE id = $1::uuid`, id, ciphertext, nonce); err != nil {
				return err
			}
		}
		return writeAudit(ctx, tx, tenantID, "sandbox.trigger_secrets_renewed", "sandbox_trigger", id, actor, map[string]string{"name": found.Name})
	})
	return secrets, err
}

// DeleteSandboxTrigger returns the sandboxes that were running: the caller destroys them.
func DeleteSandboxTrigger(ctx context.Context, pool *pgxpool.Pool, tenantID, id string, actor AuditActor) (sandboxes []string, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		found, err := oneTrigger(ctx, tx, id)
		if err != nil {
			return err
		}
		if sandboxes, err = stopBatch(ctx, tx, found.BatchID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, forgetRunFiles+`batch_id = $1::uuid`, found.BatchID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sandbox_batches WHERE id = $1::uuid`, found.BatchID); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "sandbox.trigger_deleted", "sandbox_trigger", id, actor, map[string]string{"name": found.Name})
	})
	return sandboxes, err
}

// HookTrigger is a trigger that gets webhooks, for somebody who did not say who they are yet. The pool is the one of
// the system.
func HookTrigger(ctx context.Context, pool *pgxpool.Pool, id string) (t SandboxTrigger, secret string, err error) {
	var ciphertext, nonce []byte
	err = pool.QueryRow(ctx, `SELECT id::text, organization_id::text, paused, events, secret_ciphertext, secret_nonce FROM sandbox_triggers WHERE id = $1::uuid AND kind = 'webhook'`, id).
		Scan(&t.ID, &t.OrganizationID, &t.Paused, &t.Events, &ciphertext, &nonce)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, "", SandboxProblemf(SandboxNotFound, "this trigger does not exist")
	}
	if err == nil {
		secret, err = openVariableValue(ciphertext, nonce)
	}
	return t, secret, err
}

// valueAt finds commits.0.id in a JSON. A text comes as it is, and the rest as JSON.
func valueAt(body any, path string) (string, error) {
	for part := range strings.SplitSeq(path, ".") {
		switch inside := body.(type) {
		case map[string]any:
			body = inside[part]
		case []any:
			at, err := strconv.Atoi(part)
			if err != nil || at < 0 || at >= len(inside) {
				return "", nil
			}
			body = inside[at]
		default:
			return "", nil
		}
	}
	text, isText := body.(string)
	if !isText && body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return "", err
		}
		text = string(encoded)
	}
	if text = strings.ReplaceAll(text, "\x00", ""); len(text) > maxTriggerValue {
		return "", SandboxProblemf(SandboxInvalid, "%s has more than 32 KiB, and a variable cannot have it: read it from the standard input", path)
	}
	return text, nil
}

// Delivery is what came. With the same ID as another one, nothing happens.
type Delivery struct {
	ID    string
	Input []byte
	Env   map[string]string // Apart from the ones that the trigger takes from the input.
}

// ErrTriggerPaused and ErrTriggerFull are for who can try again later.
var (
	ErrTriggerPaused = errors.New("this trigger is paused")
	ErrTriggerFull   = errors.New("too many deliveries wait: try again later")
)

// Deliver adds a run to a trigger. `fresh` is false when this delivery was here before.
func Deliver(ctx context.Context, pool *pgxpool.Pool, tenantID, triggerID string, in Delivery) (runID string, fresh bool, err error) {
	if len(in.Input) > MaxRunInput {
		return "", false, SandboxProblemf(SandboxInvalid, "a delivery has at most 256 KiB")
	}
	var full error
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		// One at a time: two with the same ID, or the last place, can come together.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM sandbox_triggers WHERE id::text = $1 FOR UPDATE`, triggerID); err != nil {
			return err
		}
		t, err := oneTrigger(ctx, tx, triggerID)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `SELECT id::text FROM sandbox_runs WHERE batch_id = $1::uuid AND delivery_id = $2`, t.BatchID, in.ID).Scan(&runID)
		if err == nil || !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if t.Paused {
			return ErrTriggerPaused
		}
		if t.Batch.Summary.Waiting >= maxTriggerWaiting {
			full = ErrTriggerFull
			_, err := tx.Exec(ctx, `UPDATE sandbox_triggers SET last_error = $2 WHERE id = $1::uuid`, t.ID, ErrTriggerFull.Error())
			return err
		}
		env := map[string]string{"NORIX_TRIGGER_ID": t.ID, "NORIX_DELIVERY_ID": in.ID}
		for name, value := range in.Env {
			env[name] = value
		}
		if len(t.Variables) > 0 {
			var body any
			if err := json.Unmarshal(in.Input, &body); err != nil && len(in.Input) > 0 {
				return SandboxProblemf(SandboxInvalid, "the delivery is not JSON, and this trigger takes variables from it")
			}
			for name, path := range t.Variables {
				if env[name], err = valueAt(body, path); err != nil {
					return err
				}
			}
		}
		encoded, err := json.Marshal(env)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO sandbox_runs (organization_id, batch_id, position, name, command, env, input, delivery_id)
			SELECT $1::uuid, $2::uuid, n, n::text, '{}', $3, $4, $5 FROM (SELECT COALESCE(MAX(position), 0) + 1 AS n FROM sandbox_runs WHERE batch_id = $2::uuid) x RETURNING id::text`,
			tenantID, t.BatchID, encoded, nonNilBytes(in.Input), in.ID).Scan(&runID); err != nil {
			return err
		}
		fresh = true
		if _, err := tx.Exec(ctx, `UPDATE sandbox_batches SET finished_at = NULL WHERE id = $1::uuid`, t.BatchID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE sandbox_triggers SET last_at = NOW(), last_error = '' WHERE id = $1::uuid`, t.ID)
		return err
	})
	if err == nil {
		err = full
	}
	return runID, fresh, err
}

// SandboxWorkDue is the only question while nobody uses batches or triggers. The pool is the one of the system.
func SandboxWorkDue(ctx context.Context, pool *pgxpool.Pool) (batches, triggers, results bool, err error) {
	err = pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sandbox_batches WHERE finished_at IS NULL), EXISTS (SELECT 1 FROM sandbox_triggers WHERE next_at <= NOW()),
		EXISTS (SELECT 1 FROM sandbox_runs WHERE result_state = 'waiting' AND result_next_at <= NOW())`).Scan(&batches, &triggers, &results)
	return batches, triggers, results, err
}

// FireDueTriggers is for the ones with a time. The times that passed while the panel was off count once. The pool is
// the one of the system.
func FireDueTriggers(ctx context.Context, system, app *pgxpool.Pool) error {
	rows, err := system.Query(ctx, `SELECT id::text, organization_id::text, schedule, time_zone, next_at FROM sandbox_triggers WHERE next_at <= NOW() ORDER BY next_at LIMIT 100`)
	if err != nil {
		return err
	}
	due, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (t SandboxTrigger, err error) {
		return t, row.Scan(&t.ID, &t.OrganizationID, &t.Schedule, &t.TimeZone, &t.NextAt)
	})
	if err != nil {
		return err
	}
	var failed error
	for _, t := range due {
		at := t.NextAt.UTC().Format(time.RFC3339)
		_, _, err := Deliver(ctx, app, t.OrganizationID, t.ID, Delivery{ID: "time:" + at, Env: map[string]string{"NORIX_SCHEDULED_AT": at}})
		if err != nil && !errors.Is(err, ErrTriggerFull) && !errors.Is(err, ErrTriggerPaused) { // Those two wait for the next time.
			failed = errors.Join(failed, err)
			continue
		}
		var next *time.Time
		if times, err := JobTimes(t.Schedule, t.TimeZone, time.Now(), 1); err == nil && len(times) == 1 {
			next = &times[0]
		}
		if _, err := system.Exec(ctx, `UPDATE sandbox_triggers SET next_at = $3 WHERE id = $1::uuid AND next_at = $2`, t.ID, t.NextAt, next); err != nil {
			failed = errors.Join(failed, err)
		}
	}
	return failed
}

// QueueTrigger is what is needed to read its queue.
type QueueTrigger struct {
	ID, OrganizationID, Address, Stream, Subject, Key string
	CreatedAt                                         time.Time
}

// QueueTriggers are the ones that read a queue now. The pool is the one of the system.
func QueueTriggers(ctx context.Context, pool *pgxpool.Pool) ([]QueueTrigger, error) {
	rows, err := pool.Query(ctx, `SELECT id::text, organization_id::text, queue_address, queue_stream, queue_subject, created_at, queue_ciphertext, queue_nonce FROM sandbox_triggers WHERE kind = 'nats' AND NOT paused`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (q QueueTrigger, err error) {
		var ciphertext, nonce []byte
		if err := row.Scan(&q.ID, &q.OrganizationID, &q.Address, &q.Stream, &q.Subject, &q.CreatedAt, &ciphertext, &nonce); err != nil || ciphertext == nil {
			return q, err
		}
		if q.Key, err = openVariableValue(ciphertext, nonce); err != nil {
			q.Key = "" // The queue says that it does not let it in, and the rest goes on.
		}
		return q, nil
	})
}

// SetTriggerError says why a trigger does not work. Empty: it does.
func SetTriggerError(ctx context.Context, pool *pgxpool.Pool, tenantID, id, problem string) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE sandbox_triggers SET last_error = $2 WHERE id = $1::uuid AND last_error <> $2`, id, problem)
		return err
	})
}

// RunResult is a result that somebody waits for.
type RunResult struct {
	Run                                            SandboxRun
	OrganizationID, TriggerID, TriggerName, Secret string
	URL                                            string
	Attempts                                       int
}

// DueRunResults takes the ones to send now, for two minutes. The pool is the one of the system.
func DueRunResults(ctx context.Context, pool *pgxpool.Pool) ([]RunResult, error) {
	rows, err := pool.Query(ctx, `
		UPDATE sandbox_runs SET result_next_at = NOW() + INTERVAL '2 minutes', result_attempts = result_attempts + 1
		WHERE id IN (SELECT id FROM sandbox_runs WHERE result_state = 'waiting' AND result_next_at <= NOW() ORDER BY result_next_at LIMIT $1 FOR UPDATE SKIP LOCKED) RETURNING id::text`, sandboxResultsOnce)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	var out []RunResult
	for _, id := range ids {
		var it RunResult
		var ciphertext, nonce []byte
		if err := pool.QueryRow(ctx, `SELECT t.organization_id::text, t.id::text, t.name, t.result_url, t.result_ciphertext, t.result_nonce, r.result_attempts
			FROM sandbox_runs r JOIN sandbox_triggers t ON t.batch_id = r.batch_id WHERE r.id = $1::uuid`, id).
			Scan(&it.OrganizationID, &it.TriggerID, &it.TriggerName, &it.URL, &ciphertext, &nonce, &it.Attempts); err != nil {
			if errors.Is(err, pgx.ErrNoRows) { // Somebody deleted it now.
				continue
			}
			return nil, err
		}
		if it.Secret, err = openVariableValue(ciphertext, nonce); err != nil {
			it.Secret = ""
		}
		rows, err := pool.Query(ctx, `SELECT `+runColumns+` FROM sandbox_runs WHERE id = $1::uuid`, id)
		if err != nil {
			return nil, err
		}
		if it.Run, err = pgx.CollectExactlyOneRow(rows, scanRun); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, nil
}

// EndRunResult says if the message arrived. It tries for some five hours.
func EndRunResult(ctx context.Context, pool *pgxpool.Pool, it RunResult, problem string) error {
	state, wait := "sent", time.Duration(0)
	if problem != "" {
		state, wait = "waiting", []time.Duration{10 * time.Second, time.Minute, 10 * time.Minute, time.Hour, 4 * time.Hour}[min(max(it.Attempts, 1), maxResultAttempts-1)-1]
		if it.Attempts >= maxResultAttempts {
			state = "failed"
		}
	}
	return withTenantTx(ctx, pool, it.OrganizationID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE sandbox_runs SET result_state = $2, result_error = $3, result_next_at = NOW() + $4::interval WHERE id = $1::uuid AND result_state = 'waiting'`, it.Run.ID, state, problem, wait)
		return err
	})
}

// cleanTriggerRuns forgets what came more than 30 days ago, and what the old ones wrote.
func cleanTriggerRuns(ctx context.Context, tx pgx.Tx) error {
	const old = `id IN (SELECT r.id FROM sandbox_runs r JOIN sandbox_batches b ON b.id = r.batch_id AND b.for_trigger WHERE r.finished_at < NOW() - INTERVAL '30 days' LIMIT 1000)`
	if _, err := tx.Exec(ctx, forgetRunFiles+old); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sandbox_runs WHERE `+old); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		UPDATE sandbox_runs r SET stdout = '', stderr = '', input = '', env = '{}', output_cut = TRUE
		FROM sandbox_batches b, LATERAL (SELECT MAX(position) AS last FROM sandbox_runs WHERE batch_id = b.id) m
		WHERE b.for_trigger AND r.batch_id = b.id AND r.position <= m.last - $1 AND r.finished_at IS NOT NULL AND r.result_state <> 'waiting' AND (r.stdout <> '' OR r.stderr <> '' OR r.input <> '')`, triggerRunsWhole)
	return err
}
