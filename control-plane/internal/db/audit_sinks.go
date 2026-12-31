package db

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	maxAuditSinks = 5
	auditBatch    = 500
	// S3 gets one object for each batch: it waits to have more events in it.
	auditS3Wait = 5 * time.Minute
	// Somebody has to know it when the oldest event that waits is this old.
	auditLate = 15 * time.Minute
)

// ErrAuditSink says what is wrong with a sink. Its text is for the user.
var ErrAuditSink = errors.New("")

var ErrAuditSinkNotFound = errors.New("audit sink not found")

func auditSinkError(format string, args ...any) error {
	return fmt.Errorf("%w"+format, append([]any{ErrAuditSink}, args...)...)
}

// AuditSink is a system outside of Norix that receives the audit log as it is written (#485).
type AuditSink struct {
	ID, Name, Kind, Target string
	Enabled                bool
	Config                 AuditSinkConfig
	Sent                   int64
	Waiting                int64
	OldestWaiting          *time.Time
	LastError              string
	LastSentAt             *time.Time
	OrganizationID         string
	cursor                 int64
	failures               int32
}

// AuditSinkConfig is saved encrypted.
type AuditSinkConfig struct {
	// webhook: a URL. syslog: host:port. s3: the address of the service, without the bucket.
	Address       string `json:"address"`
	SigningSecret string `json:"signing_secret,omitempty"`
	Bucket        string `json:"bucket,omitempty"`
	Prefix        string `json:"prefix,omitempty"`
	AccessKeyID   string `json:"access_key_id,omitempty"`
	SecretKey     string `json:"secret_key,omitempty"`
	Region        string `json:"region,omitempty"`
}

func (c AuditSinkConfig) store() *backupStore {
	return &backupStore{service: "other", endpoint: c.Address, bucket: c.Bucket, accessKey: c.AccessKeyID, secretKey: c.SecretKey,
		region: c.Region, prefixFolder: c.Prefix, pathStyle: true}
}

// PutAuditObject saves one file of events.
func (c AuditSinkConfig) PutAuditObject(ctx context.Context, name string, body []byte) error {
	store := c.store()
	_, err := store.call(ctx, http.MethodPut, strings.TrimPrefix(c.Prefix+"/"+name, "/"), nil, body)
	if err != nil {
		return store.explain("write", err)
	}
	return nil
}

func (c *AuditSinkConfig) check(ctx context.Context, kind string) (target string, err error) {
	c.Address = strings.TrimSpace(c.Address)
	switch kind {
	case "webhook":
		if err := gitssrf.PolicyFromEnv().ValidateWebhookURL(c.Address); err != nil {
			return "", auditSinkError("the address cannot be used: %v", err)
		}
		parsed, err := url.Parse(c.Address)
		if err != nil || parsed.Scheme != "https" && !gitssrf.PolicyFromEnv().Allows(parsed.Hostname()) {
			return "", auditSinkError("the address needs https")
		}
		return parsed.Scheme + "://" + parsed.Host, nil
	case "syslog":
		host, port, err := net.SplitHostPort(c.Address)
		if number, portErr := strconv.Atoi(port); err != nil || portErr != nil || host == "" || number < 1 || number > 65535 {
			return "", auditSinkError("the address of syslog is like logs.example.com:6514")
		}
		if err := gitssrf.PolicyFromEnv().ValidateWebhookURL("https://" + c.Address); err != nil {
			return "", auditSinkError("the address cannot be used: %v", err)
		}
		return c.Address, nil
	case "s3":
		if c.Address, err = cleanEndpoint(c.Address); err != nil {
			return "", auditSinkError("%v", err)
		}
		if !bucketName.MatchString(c.Bucket) || c.AccessKeyID == "" || c.SecretKey == "" {
			return "", auditSinkError("write the bucket, the id of the key and the secret key")
		}
		c.Prefix = strings.Trim(c.Prefix, "/")
		if strings.ContainsFunc(c.Prefix, func(r rune) bool { return r <= ' ' || r > '~' || r == '?' || r == '#' || r == '%' }) || strings.Contains(c.Prefix, "..") {
			return "", auditSinkError("the folder is not valid")
		}
		if c.Region == "" {
			c.Region = regionOf("other", c.Address)
		}
		store := c.store()
		if err := store.check(ctx); err != nil {
			return "", auditSinkError("%v", err)
		}
		c.Region = store.region // it can learn another one
		return c.Address + "/" + c.Bucket, nil
	}
	return "", auditSinkError("the kind is webhook, syslog or s3")
}

const auditSinkColumns = `s.id::text, s.name, s.kind, s.target_hint, s.enabled, s.config_ciphertext, s.config_nonce, s.sent, s.last_error, s.last_sent_at, s.organization_id::text, s.cursor, s.failures`

func scanAuditSink(row pgx.CollectableRow) (AuditSink, error) {
	var s AuditSink
	var ciphertext, nonce []byte
	if err := row.Scan(&s.ID, &s.Name, &s.Kind, &s.Target, &s.Enabled, &ciphertext, &nonce, &s.Sent, &s.LastError, &s.LastSentAt, &s.OrganizationID, &s.cursor, &s.failures); err != nil {
		return s, err
	}
	plain, err := openVariableValue(ciphertext, nonce)
	if err == nil {
		err = json.Unmarshal([]byte(plain), &s.Config)
	}
	if err != nil {
		return s, auditSinkError("the sink %q cannot be read: it was saved with another NORIX_BUILD_SECRETS_KEY. Delete it and add it again", s.Name)
	}
	return s, nil
}

func ListAuditSinks(ctx context.Context, pool *pgxpool.Pool, tenantID string) (sinks []AuditSink, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+auditSinkColumns+` FROM audit_sinks s ORDER BY s.created_at`)
		if err != nil {
			return err
		}
		if sinks, err = pgx.CollectRows(rows, scanAuditSink); err != nil {
			return err
		}
		for i := range sinks {
			if err := waitingEvents(ctx, tx, &sinks[i]); err != nil {
				return err
			}
		}
		return nil
	})
	return sinks, err
}

// waitingEvents counts what has not arrived, also what has no place yet.
func waitingEvents(ctx context.Context, tx pgx.Tx, sink *AuditSink) error {
	return tx.QueryRow(ctx, `
		SELECT count(*), min(created_at) FROM audit_events
		WHERE organization_id = $1::uuid AND (position > $2 OR position IS NULL AND id > (SELECT first_event FROM audit_sinks WHERE id = $3::uuid))`,
		sink.OrganizationID, sink.cursor, sink.ID).Scan(&sink.Waiting, &sink.OldestWaiting)
}

// SaveAuditSink creates a sink, or changes one. Without an address it keeps the configuration of before. A new
// one starts with what happens from now on. The key of the signature comes back only when it is new.
func SaveAuditSink(ctx context.Context, pool *pgxpool.Pool, tenantID string, in AuditSink, actor AuditActor) (out AuditSink, secret string, err error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 80 {
		return in, "", auditSinkError("write a name of 80 characters at most")
	}
	changed := in.ID == "" || in.Config.Address != ""
	if changed {
		// Before the transaction: it goes to the network.
		if in.Target, err = in.Config.check(ctx, in.Kind); err != nil {
			return in, "", err
		}
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('audit_sinks:' || $1, 0))`, tenantID); err != nil {
			return err
		}
		if in.ID == "" {
			var count int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM audit_sinks`).Scan(&count); err != nil {
				return err
			}
			if count >= maxAuditSinks {
				return auditSinkError("%d sinks at most", maxAuditSinks)
			}
		} else {
			rows, err := tx.Query(ctx, `SELECT `+auditSinkColumns+` FROM audit_sinks s WHERE s.id::text = $1 FOR UPDATE`, in.ID)
			if err != nil {
				return err
			}
			old, err := pgx.CollectExactlyOneRow(rows, scanAuditSink)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrAuditSinkNotFound
			}
			if err != nil && !(changed && errors.Is(err, ErrAuditSink)) {
				return err
			}
			if !changed {
				if old.Kind != in.Kind {
					return auditSinkError("write the address when you change the kind")
				}
				in.Target, in.Config = old.Target, old.Config
			}
			in.Config.SigningSecret = old.Config.SigningSecret
		}
		if in.Kind != "webhook" {
			in.Config.SigningSecret = ""
		} else if in.Config.SigningSecret == "" {
			secret = "norix_sig_" + rand.Text()
			in.Config.SigningSecret = secret
		}
		plain, err := json.Marshal(in.Config)
		if err != nil {
			return err
		}
		ciphertext, nonce, err := sealVariableValue(string(plain))
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO audit_sinks (id, organization_id, name, kind, target_hint, config_ciphertext, config_nonce, enabled, first_event, cursor)
			VALUES (COALESCE(NULLIF($1, '')::uuid, gen_random_uuid()), $2::uuid, $3, $4, $5, $6, $7, $8,
				COALESCE((SELECT max(id) FROM audit_events WHERE organization_id = $2::uuid), 0),
				COALESCE((SELECT max(position) FROM audit_events WHERE organization_id = $2::uuid), 0))
			ON CONFLICT (id) DO UPDATE SET name = excluded.name, kind = excluded.kind, target_hint = excluded.target_hint,
				config_ciphertext = excluded.config_ciphertext, config_nonce = excluded.config_nonce, enabled = excluded.enabled,
				next_try_at = NOW(), failures = 0, updated_at = NOW()
			RETURNING id::text`, in.ID, tenantID, in.Name, in.Kind, in.Target, ciphertext, nonce, in.Enabled).Scan(&in.ID); err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "audit_sink.saved", "audit_sink", in.ID, actor, map[string]string{
			"name": in.Name, "kind": in.Kind, "target": in.Target, "enabled": strconv.FormatBool(in.Enabled),
		})
	})
	return in, secret, err
}

func DeleteAuditSink(ctx context.Context, pool *pgxpool.Pool, tenantID, id string, actor AuditActor) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		var name string
		err := tx.QueryRow(ctx, `DELETE FROM audit_sinks WHERE id::text = $1 RETURNING name`, id).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrAuditSinkNotFound
		}
		if err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "audit_sink.deleted", "audit_sink", id, actor, map[string]string{"name": name})
	})
}

// DueAuditSinks lists the sinks whose turn it is, of all the organizations. The pool is the one of the system.
func DueAuditSinks(ctx context.Context, systemPool *pgxpool.Pool) (sinks []AuditSink, err error) {
	rows, err := systemPool.Query(ctx, `SELECT DISTINCT organization_id::text FROM audit_sinks WHERE enabled AND next_try_at <= NOW()`)
	if err != nil {
		return nil, err
	}
	tenants, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	for _, tenant := range tenants {
		if err := withTenantTx(ctx, systemPool, tenant, func(tx pgx.Tx) error {
			if err := placeAuditEvents(ctx, tx, tenant); err != nil {
				return err
			}
			rows, err := tx.Query(ctx, `SELECT `+auditSinkColumns+` FROM audit_sinks s WHERE s.enabled AND s.next_try_at <= NOW()`)
			if err != nil {
				return err
			}
			found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (AuditSink, error) {
				sink, err := scanAuditSink(row)
				if errors.Is(err, ErrAuditSink) {
					return AuditSink{}, nil // the list of the panel says why
				}
				return sink, err
			})
			sinks = append(sinks, slices.DeleteFunc(found, func(s AuditSink) bool { return s.ID == "" })...)
			return err
		}); err != nil {
			return nil, err
		}
	}
	return sinks, nil
}

// placeAuditEvents gives a place to the events that are saved and have none. Two panels at once wait for each
// other: with the lock, a place that a sink can see never has an empty one before it.
func placeAuditEvents(ctx context.Context, tx pgx.Tx, tenantID string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('audit_position:' || $1, 0))`, tenantID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		UPDATE audit_events e SET position = placed.position FROM (
			SELECT id, nextval('audit_position_seq') AS position FROM (
				SELECT id FROM audit_events WHERE organization_id = $1::uuid AND position IS NULL
				  AND id > (SELECT min(first_event) FROM audit_sinks) ORDER BY id LIMIT 5000
			) waiting
		) placed WHERE e.id = placed.id`, tenantID)
	return err
}

// AuditBatch returns the next events of a sink, or none when it is better to wait.
func AuditBatch(ctx context.Context, systemPool *pgxpool.Pool, sink AuditSink) (events []AuditExportEvent, last int64, err error) {
	err = withTenantTx(ctx, systemPool, sink.OrganizationID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, COALESCE(actor_user_id::text, ''), COALESCE(actor_email, ''), action, resource_type, COALESCE(resource_id, ''), metadata, created_at, position
			FROM audit_events WHERE organization_id = $1::uuid AND position > $2 ORDER BY position LIMIT $3`, sink.OrganizationID, sink.cursor, auditBatch)
		if err != nil {
			return err
		}
		events, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (e AuditExportEvent, err error) {
			return e, row.Scan(&e.ID, &e.ActorUserID, &e.ActorEmail, &e.Action, &e.ResourceType, &e.ResourceID, &e.Metadata, &e.CreatedAt, &last)
		})
		return err
	})
	if sink.Kind == "s3" && len(events) > 0 && len(events) < auditBatch && time.Since(events[0].CreatedAt) < auditS3Wait {
		return nil, 0, err
	}
	return events, last, err
}

// AuditArrived moves the cursor. If another panel moved it before, those events arrived twice, and nothing is lost.
func AuditArrived(ctx context.Context, systemPool *pgxpool.Pool, sink *AuditSink, last int64, count int) error {
	return withTenantTx(ctx, systemPool, sink.OrganizationID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE audit_sinks SET cursor = $2, sent = sent + $3, failures = 0, last_error = '', last_sent_at = NOW(), next_try_at = NOW(), alerted_at = NULL
			WHERE id = $1::uuid AND cursor < $2`, sink.ID, last, count)
		sink.cursor, sink.failures = last, 0
		return err
	})
}

// AuditFailed tries again later, and tells people once when it is late.
func AuditFailed(ctx context.Context, systemPool *pgxpool.Pool, sink AuditSink, problem string) error {
	wait := min(5*time.Second<<min(sink.failures, 10), 10*time.Minute)
	return withTenantTx(ctx, systemPool, sink.OrganizationID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			UPDATE audit_sinks SET failures = failures + 1, last_error = $2, next_try_at = NOW() + make_interval(secs => $3) WHERE id = $1::uuid`,
			sink.ID, truncate(problem, 300), wait.Seconds()); err != nil {
			return err
		}
		if err := waitingEvents(ctx, tx, &sink); err != nil {
			return err
		}
		if sink.OldestWaiting == nil || time.Since(*sink.OldestWaiting) < auditLate {
			return nil
		}
		tag, err := tx.Exec(ctx, `UPDATE audit_sinks SET alerted_at = NOW() WHERE id = $1::uuid AND alerted_at IS NULL`, sink.ID)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		message := fmt.Sprintf("the audit log does not arrive at %q: %d events wait. %s", sink.Name, sink.Waiting, problem)
		if _, err := tx.Exec(ctx, `INSERT INTO ops_alert_events (organization_id, kind, severity, message, resource_type, resource_id)
			VALUES ($1::uuid, 'export.late', 'warning', $2, 'audit_sink', $3)`, sink.OrganizationID, message, sink.ID); err != nil {
			return err
		}
		return EnqueueNotification(ctx, tx, sink.OrganizationID, "", "export.late", fmt.Sprintf("export.late:%s:%d", sink.ID, sink.OldestWaiting.Unix()), map[string]string{
			"event": "export.late", "message": message,
		})
	})
}
