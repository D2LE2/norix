package db

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/sandboxkits"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SandboxTemplate is what sandboxes start with, made once (#424): an image, some commands, and in a micro-VM also
// a program that is already running. A version never changes.
type SandboxTemplate struct {
	ID         string
	ProjectID  string
	Name       string
	Version    int32
	State      string // building, ready or failed.
	Message    string
	Base       string // blank, python, node, go, another template, or an image.
	Steps      []string
	Start      string
	Ready      string
	Log        string
	SnapshotID string
	Env        map[string]string // Of its copy, as the next ones.
	Tier       string
	CPU        int32
	MemoryMB   int32
	DiskMB     int32
	SizeBytes  int64
	NodeName   string
	Outside    bool // Its copy is also in the S3 of the organization.
	CreatedAt  time.Time
}

const (
	TemplateBuilding = "building"
	TemplateReady    = "ready"
	TemplateFailed   = "failed"

	// SandboxImagePrefix goes before an image in the template of a sandbox. Only the builds of templates have it.
	SandboxImagePrefix = "image:"

	templateVersions = 3 // That stay of each template.
	// TemplateTime is what a build can take.
	TemplateTime = 55 * time.Minute
)

var (
	sandboxImage     = regexp.MustCompile(`^[a-z0-9][A-Za-z0-9._:/@-]{0,254}$`)
	builtInTemplates = []string{"", "blank", "alpine", "python", "python3", "node", "nodejs", "go", "golang"}
)

func (t SandboxTemplate) Label() string { return fmt.Sprintf("%s@%d", t.Name, t.Version) }

func queryTemplates(ctx context.Context, tx pgx.Tx, rest string, args ...any) ([]SandboxTemplate, error) {
	rows, err := tx.Query(ctx, `
		SELECT t.id::text, t.project_id::text, t.name, t.version, t.state, t.message, t.base, t.steps, t.start_command, t.ready_command, t.log,
			COALESCE(t.snapshot_id::text, ''), COALESCE(c.tier, ''), COALESCE(c.cpu, 0), COALESCE(c.memory_mb, 0), COALESCE(c.disk_mb, 0), COALESCE(c.size_bytes, 0),
			COALESCE(n.name, ''), t.created_at, t.outside, COALESCE(c.env_vars, '{}'::jsonb)
		FROM sandbox_templates t LEFT JOIN sandbox_snapshots c ON c.id = t.snapshot_id LEFT JOIN nodes n ON n.id = c.node_id `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (t SandboxTemplate, err error) {
		return t, row.Scan(&t.ID, &t.ProjectID, &t.Name, &t.Version, &t.State, &t.Message, &t.Base, &t.Steps, &t.Start, &t.Ready, &t.Log,
			&t.SnapshotID, &t.Tier, &t.CPU, &t.MemoryMB, &t.DiskMB, &t.SizeBytes, &t.NodeName, &t.CreatedAt, &t.Outside, &t.Env)
	})
}

// maxTemplates are the ones of an organization, by name.
const maxTemplates = 100

// findTemplate returns the copy that a sandbox starts from: name, the last version, or name@version. Empty for the
// ones that Norix has.
func findTemplate(ctx context.Context, tx pgx.Tx, projectID, text string) (snapshotID string, err error) {
	text = strings.TrimSpace(text)
	if slices.Contains(builtInTemplates, strings.ToLower(text)) || strings.HasPrefix(text, SandboxAgentPrefix) {
		return "", nil
	}
	if strings.HasPrefix(text, SandboxImagePrefix) {
		return "", SandboxProblemf(SandboxInvalid, "a sandbox does not start from an image: build a template from it, with norix sandbox template build --from %s", text)
	}
	name, number, pinned := strings.Cut(text, "@")
	version, err := strconv.Atoi(number)
	if pinned && err != nil {
		return "", SandboxProblemf(SandboxInvalid, "a version is a number: %s@2", name)
	}
	found, err := queryTemplates(ctx, tx, `WHERE t.project_id::text = $1 AND t.name = $2 AND t.state = 'ready' AND t.snapshot_id IS NOT NULL
		AND ($3 = 0 OR t.version = $3) ORDER BY t.version DESC LIMIT 1`, projectID, name, version)
	if err != nil {
		return "", err
	}
	if _, kitErr := sandboxkits.ByID(name); len(found) == 0 && kitErr == nil {
		return "", SandboxProblemf(SandboxNotFound, "prepare %s first, once in this project: norix sandbox kit prepare %s", name, name)
	}
	if len(found) == 0 {
		return "", SandboxProblemf(SandboxNotFound, "this project has no template %s that is ready. Norix has blank, python, node and go", text)
	}
	return found[0].SnapshotID, nil
}

func FindSandboxTemplate(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID, text string) (snapshotID string, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if snapshotID, err = findTemplate(ctx, tx, projectID, text); err != nil || snapshotID == "" {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE sandbox_templates SET used_at = NOW() WHERE snapshot_id = $1::uuid`, snapshotID)
		return err
	})
	return snapshotID, err
}

// AddSandboxTemplate saves that a new version is being built.
func AddSandboxTemplate(ctx context.Context, pool *pgxpool.Pool, tenantID string, t SandboxTemplate) (made SandboxTemplate, err error) {
	t.Name, t.Base = strings.TrimSpace(t.Name), firstNonEmpty(strings.TrimSpace(t.Base), "blank")
	image, isImage := strings.CutPrefix(t.Base, SandboxImagePrefix)
	switch {
	case !volumeName.MatchString(t.Name) || slices.Contains(builtInTemplates, t.Name):
		return made, fmt.Errorf("%w: the name of a template has small letters, numbers and dashes, and it cannot be one of Norix", ErrInvalidSandbox)
	case isImage && !sandboxImage.MatchString(image):
		return made, fmt.Errorf("%w: this is not the name of an image", ErrInvalidSandbox)
	case strings.HasPrefix(t.Base, SandboxAgentPrefix):
		return made, fmt.Errorf("%w: a template cannot start with a coding agent", ErrInvalidSandbox)
	case len(t.Steps) > 50 || len(strings.Join(t.Steps, ""))+len(t.Start)+len(t.Ready) > 64<<10:
		return made, fmt.Errorf("%w: a template has at most 50 commands and 64 KiB", ErrInvalidSandbox)
	case t.Ready != "" && t.Start == "":
		return made, fmt.Errorf("%w: ready_command is for the program of start_command", ErrInvalidSandbox)
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('sandbox ' || $1))`, tenantID); err != nil {
			return err
		}
		if !isImage {
			if _, err := findTemplate(ctx, tx, t.ProjectID, t.Base); err != nil {
				return err
			}
		}
		var count int
		if err := tx.QueryRow(ctx, `SELECT COUNT(DISTINCT (project_id, name)) FROM sandbox_templates WHERE (project_id, name) <> ($1::uuid, $2)`, t.ProjectID, t.Name).Scan(&count); err != nil {
			return err
		}
		if count >= maxTemplates {
			return SandboxProblemf(SandboxQuota, "there are %d templates, and the most is %d: delete some", count, maxTemplates)
		}
		var building bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sandbox_templates WHERE project_id = $1::uuid AND name = $2 AND state = 'building')`, t.ProjectID, t.Name).Scan(&building); err != nil {
			return err
		}
		if building {
			return SandboxProblemf(SandboxNotRunning, "the template %s is being built: wait until it ends", t.Name)
		}
		var id string
		if err := tx.QueryRow(ctx, `
			INSERT INTO sandbox_templates (organization_id, project_id, name, version, base, steps, start_command, ready_command, outside)
			VALUES ($1::uuid, $2::uuid, $3, (SELECT COALESCE(MAX(version), 0) + 1 FROM sandbox_templates WHERE project_id = $2::uuid AND name = $3), $4, $5, $6, $7, $8) RETURNING id::text`,
			tenantID, t.ProjectID, t.Name, t.Base, nonNil(t.Steps), t.Start, t.Ready, t.Outside).Scan(&id); err != nil {
			return err
		}
		made, err = oneTemplate(ctx, tx, id)
		return err
	})
	return made, err
}

func oneTemplate(ctx context.Context, tx pgx.Tx, id string) (SandboxTemplate, error) {
	found, err := queryTemplates(ctx, tx, `WHERE t.id::text = $1`, id)
	if err == nil && len(found) == 0 {
		err = SandboxProblemf(SandboxNotFound, "this template does not exist")
	}
	if err != nil {
		return SandboxTemplate{}, err
	}
	return found[0], nil
}

func GetSandboxTemplate(ctx context.Context, pool *pgxpool.Pool, tenantID, id string) (found SandboxTemplate, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		found, err = oneTemplate(ctx, tx, id)
		return err
	})
	return found, err
}

func ListSandboxTemplates(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID string) (found []SandboxTemplate, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		found, err = queryTemplates(ctx, tx, `WHERE $1 = '' OR t.project_id::text = $1 ORDER BY t.name, t.version DESC`, projectID)
		return err
	})
	return found, err
}

func LogSandboxTemplate(ctx context.Context, pool *pgxpool.Pool, tenantID, id, log string) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE sandbox_templates SET log = $2 WHERE id::text = $1 AND state = 'building'`, id, log)
		return err
	})
}

// EndSandboxTemplate saves how a build ended. With a new version, the oldest ones and the failed ones go away.
func EndSandboxTemplate(ctx context.Context, pool *pgxpool.Pool, tenantID, id, snapshotID, failed string) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if failed != "" {
			_, err := tx.Exec(ctx, `UPDATE sandbox_templates SET state = 'failed', message = $2 WHERE id::text = $1 AND state = 'building'`, id, truncateText(failed, 500))
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE sandbox_templates SET state = 'ready', snapshot_id = $2::uuid WHERE id::text = $1 AND state = 'building'`, id, snapshotID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return SandboxProblemf(SandboxNotFound, "somebody deleted the template during its build")
		}
		t, err := oneTemplate(ctx, tx, id)
		if err != nil {
			return err
		}
		// What starts from it says so. It ends with its template, and not at a time.
		if _, err := tx.Exec(ctx, `UPDATE sandbox_snapshots SET for_template = TRUE, template = $2, expires_at = NOW() + INTERVAL '100 years' WHERE id = $1::uuid`, snapshotID, t.Label()); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			DELETE FROM sandbox_templates t WHERE t.project_id = $1::uuid AND t.name = $2 AND t.id <> $3::uuid
			  AND (t.state = 'failed' OR t.version < (SELECT MIN(version) FROM (SELECT version FROM sandbox_templates
			    WHERE project_id = $1::uuid AND name = $2 AND state = 'ready' ORDER BY version DESC LIMIT $4) newest))
			  AND NOT EXISTS (SELECT 1 FROM sandbox_pools p WHERE p.project_id = t.project_id AND p.template = t.name || '@' || t.version)`,
			t.ProjectID, t.Name, id, templateVersions)
		return err
	})
}

// DeleteSandboxTemplate deletes one version, or all of them with 0. What started from it does not change.
func DeleteSandboxTemplate(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID, name string, version int32) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('sandbox ' || $1))`, tenantID); err != nil {
			return err
		}
		var pools int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM sandbox_pools WHERE project_id::text = $1 AND (template = $2 AND $3 = 0 OR split_part(template, '@', 1) = $2 AND split_part(template, '@', 2) = $3::text OR $3 = 0 AND split_part(template, '@', 1) = $2)`,
			projectID, name, version).Scan(&pools); err != nil {
			return err
		}
		if pools > 0 {
			return SandboxProblemf(SandboxNotRunning, "there are sandboxes that are kept ready from the template %s: set their number to 0 first", name)
		}
		tag, err := tx.Exec(ctx, `DELETE FROM sandbox_templates WHERE project_id::text = $1 AND name = $2 AND ($3 = 0 OR version = $3)`, projectID, name, version)
		if err == nil && tag.RowsAffected() == 0 {
			err = SandboxProblemf(SandboxNotFound, "this project has no such template")
		}
		return err
	})
}

// cleanTemplates ends the builds that lost their panel, and the copies that lost their template.
func cleanTemplates(ctx context.Context, tx pgx.Tx) error {
	_, err1 := tx.Exec(ctx, `UPDATE sandbox_templates SET state = 'failed', message = 'the panel stopped during the build: build it again' WHERE state = 'building' AND created_at < NOW() - make_interval(secs => $1)`,
		(TemplateTime + SandboxTransferTime + 5*time.Minute).Seconds())
	_, err2 := tx.Exec(ctx, `DELETE FROM sandbox_snapshots c WHERE c.for_template AND NOT EXISTS (SELECT 1 FROM sandbox_templates t WHERE t.snapshot_id = c.id)
		AND NOT EXISTS (SELECT 1 FROM sandboxes s WHERE s.snapshot_id = c.id AND s.state = 'creating')`)
	_, err3 := tx.Exec(ctx, `DELETE FROM sandbox_approvals WHERE until < NOW()`)
	return errors.Join(err1, err2, err3)
}

// TemplateIsUsed says if it is worth having a template in the nodes before somebody asks (#428): there are sandboxes
// that are kept ready from it, or somebody used it in the last week.
func TemplateIsUsed(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID, name string) (used bool, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sandbox_pools WHERE project_id::text = $1 AND split_part(template, '@', 1) = $2)
			OR EXISTS (SELECT 1 FROM sandbox_templates WHERE project_id::text = $1 AND name = $2 AND used_at > NOW() - INTERVAL '7 days')`, projectID, name).Scan(&used)
	})
	return used, err
}
