package db

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// The node has the same limit.
	maxRecordingBytes = 10 << 20
	// One sandbox cannot take the room of the others.
	maxSandboxRecordings = 100 << 20
	// A short one counts as this, or a loop of them would be without a limit.
	leastRecordingBytes = 4 << 10
	// The node says something each minute.
	recordingSilence = 5 * time.Minute
)

// SandboxRecording is what a command or a terminal of a sandbox wrote (#489).
type SandboxRecording struct {
	ID, ProjectID, SandboxID, SandboxName string
	Terminal                              bool
	Command                               string
	StartedAt                             time.Time
	EndedAt                               *time.Time
	ExitCode                              int32
	Bytes                                 int64
	Cut, State                            string
}

// RecordingPart is a piece of one, from its node.
type RecordingPart struct {
	NodeID, SandboxID, ID string
	Part                  int32
	Data                  []byte
	Terminal              bool
	Command               string
	StartedAt             time.Time
	Ended                 bool
	ExitCode              int32
	Duration              time.Duration
	Cut                   string
}

// RecordingSpace is what the recordings of an organization use.
type RecordingSpace struct {
	Used, Most int64
	Days       int32
}

func recordingSetting(name string, usual, most int64) int64 {
	if value, err := strconv.ParseInt(os.Getenv(name), 10, 64); err == nil && value > 0 {
		return min(value, most)
	}
	return usual
}

func recordingDays() int64 { return recordingSetting("NORIX_SANDBOX_RECORDING_DAYS", 30, 3650) }

func recordingRoom() int64 { return recordingSetting("NORIX_SANDBOX_RECORDINGS_MB", 512, 1<<20) << 20 }

const recordingColumns = `r.id::text, r.project_id::text, r.sandbox_id::text, r.sandbox_name, r.terminal, r.command, r.started_at, r.ended_at, r.exit_code, r.bytes, r.cut,
	CASE WHEN r.ended_at IS NOT NULL THEN 'done' WHEN r.updated_at < NOW() - $1::int * INTERVAL '1 second' THEN 'interrupted' ELSE 'recording' END`

func queryRecordings(ctx context.Context, tx pgx.Tx, rest string, args ...any) ([]SandboxRecording, error) {
	rows, err := tx.Query(ctx, `SELECT `+recordingColumns+` FROM sandbox_recordings r `+rest, append([]any{int(recordingSilence.Seconds())}, args...)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (r SandboxRecording, err error) {
		return r, row.Scan(&r.ID, &r.ProjectID, &r.SandboxID, &r.SandboxName, &r.Terminal, &r.Command, &r.StartedAt, &r.EndedAt, &r.ExitCode, &r.Bytes, &r.Cut, &r.State)
	})
}

// SaveRecordingPart adds a piece to a recording. `full`: there is no room for more, and the node can stop sending.
func SaveRecordingPart(ctx context.Context, pool *pgxpool.Pool, tenantID string, in RecordingPart) (full bool, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if in.Part == 0 {
			// Only of its own sandboxes, and only the ones that are recorded.
			if _, err := tx.Exec(ctx, `
				INSERT INTO sandbox_recordings (id, organization_id, project_id, sandbox_id, sandbox_name, node_id, terminal, command, started_at)
				SELECT $1::uuid, organization_id, project_id, id, name, node_id, $4, $5, LEAST($6, NOW()) FROM sandboxes WHERE id::text = $2 AND node_id = $3::uuid AND record
					AND (SELECT COUNT(*) FROM sandbox_recordings r WHERE r.sandbox_id = sandboxes.id) < $7
				ON CONFLICT (id) DO NOTHING`,
				in.ID, in.SandboxID, in.NodeID, in.Terminal, truncateText(strings.ToValidUTF8(strings.ReplaceAll(in.Command, "\x00", ""), ""), 4000), in.StartedAt, maxSandboxRecordings/leastRecordingBytes); err != nil {
				return err
			}
		}
		var parts int32
		var bytes int64
		var cut string
		err := tx.QueryRow(ctx, `SELECT parts, bytes, cut FROM sandbox_recordings WHERE id = $1::uuid AND node_id = $2::uuid AND sandbox_id::text = $3 AND ended_at IS NULL FOR UPDATE`,
			in.ID, in.NodeID, in.SandboxID).Scan(&parts, &bytes, &cut)
		if errors.Is(err, pgx.ErrNoRows) {
			full = true // It ended, somebody deleted it, or it is not of this node.
			return nil
		}
		if err != nil {
			return err
		}
		if in.Part < parts {
			return nil // The node did not hear the answer.
		}
		size := int64(len(in.Data))
		switch {
		case cut != "":
		case in.Cut != "":
			cut = in.Cut
		case in.Part > parts:
			cut = "panel"
		case bytes+size > maxRecordingBytes:
			cut = "size"
		case size > 0:
			var ofSandbox, ofAll int64
			if err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(GREATEST(bytes, $2)) FILTER (WHERE sandbox_id::text = $1), 0)::bigint, COALESCE(SUM(GREATEST(bytes, $2)), 0)::bigint FROM sandbox_recordings`,
				in.SandboxID, leastRecordingBytes).Scan(&ofSandbox, &ofAll); err != nil {
				return err
			}
			if ofSandbox+size > maxSandboxRecordings || ofAll+size > recordingRoom() {
				cut = "space"
			}
		}
		if cut == "" && size > 0 {
			if _, err := tx.Exec(ctx, `INSERT INTO sandbox_recording_parts (organization_id, recording_id, part, data) VALUES ($1::uuid, $2::uuid, $3, $4)`, tenantID, in.ID, in.Part, in.Data); err != nil {
				return err
			}
			bytes += size
		}
		full = cut != ""
		_, err = tx.Exec(ctx, `
			UPDATE sandbox_recordings SET parts = $2, bytes = $3, cut = $4, updated_at = NOW(), exit_code = $6,
				ended_at = CASE WHEN $5 THEN LEAST(started_at + $7::bigint * INTERVAL '1 millisecond', NOW()) END
			WHERE id = $1::uuid`, in.ID, in.Part+1, bytes, cut, in.Ended, in.ExitCode, max(in.Duration.Milliseconds(), 0))
		return err
	})
	return full, err
}

// ListSandboxRecordings has the newest first. `after` is the last one of the page before.
func ListSandboxRecordings(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID, sandboxID, after string, limit int) (all []SandboxRecording, space RecordingSpace, err error) {
	space.Most, space.Days = recordingRoom(), int32(recordingDays())
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(GREATEST(bytes, $1)), 0)::bigint FROM sandbox_recordings`, leastRecordingBytes).Scan(&space.Used); err != nil {
			return err
		}
		all, err = queryRecordings(ctx, tx, `WHERE ($2 = '' OR r.project_id::text = $2) AND ($3 = '' OR r.sandbox_id::text = $3)
			AND ($4 = '' OR (r.started_at, r.id) < (SELECT l.started_at, l.id FROM sandbox_recordings l WHERE l.id::text = $4))
			ORDER BY r.started_at DESC, r.id DESC LIMIT $5`, projectID, sandboxID, after, limit)
		return err
	})
	return all, space, err
}

// ReadSandboxRecording gives about 1 MiB of it from this part on, and the next part, or 0.
func ReadSandboxRecording(ctx context.Context, pool *pgxpool.Pool, tenantID, id string, part int32) (found SandboxRecording, data []byte, next int32, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		all, err := queryRecordings(ctx, tx, `WHERE r.id::text = $2`, id)
		if err != nil {
			return err
		}
		if len(all) == 0 {
			return SandboxProblemf(SandboxNotFound, "there is no recording with this id")
		}
		found = all[0]
		rows, err := tx.Query(ctx, `SELECT part, data FROM sandbox_recording_parts WHERE recording_id = $1::uuid AND part >= $2 ORDER BY part`, found.ID, part)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var number int32
			var piece []byte
			if err := rows.Scan(&number, &piece); err != nil {
				return err
			}
			if len(data) >= 1<<20 {
				next = number
				break
			}
			data = append(data, piece...)
		}
		rows.Close()
		return rows.Err()
	})
	return found, data, next, err
}

func DeleteSandboxRecording(ctx context.Context, pool *pgxpool.Pool, tenantID, id string, actor AuditActor) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		var sandbox, name string
		err := tx.QueryRow(ctx, `DELETE FROM sandbox_recordings WHERE id::text = $1 RETURNING sandbox_id::text, sandbox_name`, id).Scan(&sandbox, &name)
		if errors.Is(err, pgx.ErrNoRows) {
			return SandboxProblemf(SandboxNotFound, "there is no recording with this id")
		}
		if err != nil {
			return err
		}
		return writeAudit(ctx, tx, tenantID, "sandbox.recording_deleted", "sandbox", sandbox, actor, map[string]string{"name": name, "recording": id})
	})
}

// ForgetOldRecordings deletes the ones that are older than their days.
func ForgetOldRecordings(ctx context.Context, pool *pgxpool.Pool, tenantID string) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM sandbox_recordings WHERE started_at < NOW() - $1::int * INTERVAL '1 day'`, recordingDays())
		return err
	})
}
