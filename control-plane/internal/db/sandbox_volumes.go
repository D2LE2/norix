package db

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SandboxVolume has files that stay when their sandbox ends (#404). It is a disk in one node, and one sandbox at
// a time has it.
type SandboxVolume struct {
	ID        string
	ProjectID string
	Name      string
	NodeID    string
	NodeName  string
	Tier      string // microvm, or container for the others.
	SizeMB    int32
	State     string
	FromID    string // The volume that it copies.
	UsedBy    string // The name of its sandbox.
	CreatedAt time.Time
}

// SandboxMount is a volume in a sandbox. Whoever asks can write the name or the id.
type SandboxMount struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

const (
	defaultVolumeMB = 1024
	maxVolumeMB     = 1 << 20
	maxVolumes      = 100 // In each organization.
	maxMounts       = 8   // In each sandbox.

	// Not finished after this: the panel stopped in the middle. An order to a node ends before.
	volumeTime = 30 * time.Minute
)

var (
	volumeName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	mountPath  = regexp.MustCompile(`^(/[A-Za-z0-9._-]+)+$`)
	// Of the system, or of Norix.
	notForMounts = []string{"/bin", "/boot", "/dev", "/etc", "/lib", "/lib64", "/own", "/proc", "/run", "/sbin", "/sys", "/usr/bin", "/usr/lib", "/var/run"}
)

func queryVolumes(ctx context.Context, tx pgx.Tx, rest string, args ...any) ([]SandboxVolume, error) {
	rows, err := tx.Query(ctx, `
		SELECT v.id::text, v.project_id::text, v.name, v.node_id::text, n.name, v.tier, v.size_mb, v.state, COALESCE(v.from_id::text, ''), v.created_at,
			COALESCE((SELECT s.name FROM sandboxes s WHERE s.state NOT IN ('expired', 'deleted') AND s.volumes @> jsonb_build_array(jsonb_build_object('id', v.id::text)) LIMIT 1), '')
		FROM sandbox_volumes v JOIN nodes n ON n.id = v.node_id `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (v SandboxVolume, err error) {
		return v, row.Scan(&v.ID, &v.ProjectID, &v.Name, &v.NodeID, &v.NodeName, &v.Tier, &v.SizeMB, &v.State, &v.FromID, &v.CreatedAt, &v.UsedBy)
	})
}

// freeVolume finds one of the project, by its name or its id, that nobody uses. The caller has the lock.
func freeVolume(ctx context.Context, tx pgx.Tx, projectID, ref, sessionID string) (SandboxVolume, error) {
	found, err := queryVolumes(ctx, tx, `WHERE v.project_id::text = $1 AND (v.id::text = $2 OR v.name = $2)`, projectID, ref)
	if err == nil && len(found) == 0 {
		err = SandboxProblemf(SandboxNotFound, "this project has no volume %s", ref)
	}
	if err != nil {
		return SandboxVolume{}, err
	}
	volume := found[0]
	var copying bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sandbox_volumes WHERE from_id = $1::uuid AND created_at > NOW() - make_interval(secs => $2))`, volume.ID, volumeTime.Seconds()).Scan(&copying); err != nil {
		return volume, err
	}
	if volume.UsedBy != "" && sessionID != "" {
		var others bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sandboxes s WHERE s.state NOT IN ('expired', 'deleted') AND s.volumes @> jsonb_build_array(jsonb_build_object('id', $1::text)) AND s.session_id::text IS DISTINCT FROM $2)`, volume.ID, sessionID).Scan(&others); err != nil {
			return volume, err
		}
		// Two systems that write in the same disk break it.
		if !others && volume.Tier == SandboxTierMicroVM {
			return volume, SandboxProblemf(SandboxInvalid, "the volume %s is in the sandbox %s, and micro-VMs cannot share one: send the files by the network of the session", volume.Name, volume.UsedBy)
		}
		if !others {
			volume.UsedBy = ""
		}
	}
	switch {
	case volume.UsedBy != "":
		return volume, SandboxProblemf(SandboxNotRunning, "the volume %s is in the sandbox %s: destroy that sandbox first, and the volume stays", volume.Name, volume.UsedBy)
	case volume.State != "ready":
		return volume, SandboxProblemf(SandboxNotRunning, "the volume %s cannot be used now: it is %s", volume.Name, volume.State)
	case copying:
		return volume, SandboxProblemf(SandboxNotRunning, "the volume %s is being copied: wait until it ends", volume.Name)
	}
	return volume, nil
}

func normalizeMounts(mounts []SandboxMount) ([]SandboxMount, error) {
	if len(mounts) > maxMounts {
		return nil, fmt.Errorf("%w: a sandbox can have at most %d volumes", ErrInvalidSandbox, maxMounts)
	}
	inside := func(one, other string) bool { return one == other || strings.HasPrefix(one, other+"/") }
	for i, mount := range mounts {
		if !mountPath.MatchString(mount.Path) || path.Clean(mount.Path) != mount.Path {
			return nil, fmt.Errorf("%w: a volume needs a folder such as /data, with letters, numbers, dots and dashes", ErrInvalidSandbox)
		}
		if slices.ContainsFunc(notForMounts, func(own string) bool { return inside(mount.Path, own) || inside(own, mount.Path) }) {
			return nil, fmt.Errorf("%w: a volume cannot be in %s: the system of the sandbox uses it", ErrInvalidSandbox, mount.Path)
		}
		for _, other := range mounts[:i] {
			if inside(mount.Path, other.Path) || inside(other.Path, mount.Path) {
				return nil, fmt.Errorf("%w: the volumes in %s and %s are one inside the other", ErrInvalidSandbox, other.Path, mount.Path)
			}
		}
	}
	return mounts, nil
}

// nodesOfVolumes leaves only the node that has the volumes, with an isolation that can use them. It also
// completes the ones of the sandbox.
func nodesOfVolumes(ctx context.Context, tx pgx.Tx, nodes []SandboxNode, sandbox *Sandbox) ([]SandboxNode, error) {
	var first SandboxVolume
	seen := map[string]bool{}
	mounts := slices.Clone(sandbox.Volumes)
	for i, mount := range mounts {
		volume, err := freeVolume(ctx, tx, sandbox.ProjectID, firstNonEmpty(mount.ID, mount.Name), sandbox.SessionID)
		if err != nil {
			return nil, err
		}
		if seen[volume.ID] {
			return nil, SandboxProblemf(SandboxInvalid, "the volume %s is there twice", volume.Name)
		}
		seen[volume.ID] = true
		if i == 0 {
			first = volume
		}
		if volume.NodeID != first.NodeID || volume.Tier != first.Tier {
			return nil, SandboxProblemf(SandboxInvalid, "the volumes %s and %s cannot be together: they are on another node, or for another isolation", first.Name, volume.Name)
		}
		mounts[i].ID, mounts[i].Name = volume.ID, volume.Name
	}
	sandbox.Volumes = mounts
	var out []SandboxNode
	for _, node := range nodes {
		if node.ID != first.NodeID {
			continue
		}
		if !node.Usable {
			return nil, SandboxProblemf(SandboxNodeOffline, "the volume %s is on the node %s, which cannot take sandboxes now", first.Name, node.Name)
		}
		node.Tiers = slices.DeleteFunc(slices.Clone(node.Tiers), func(tier string) bool {
			return (tier == SandboxTierMicroVM) != (first.Tier == SandboxTierMicroVM)
		})
		if node.best(SandboxTiers(sandbox.Isolation, HostedMode())) == "" {
			kind := "containers and gVisor"
			if first.Tier == SandboxTierMicroVM {
				kind = "micro-VMs"
			}
			return nil, SandboxProblemf(SandboxIsolation, "the volume %s is for %s on the node %s, and this sandbox cannot run there with the isolation that it asks for", first.Name, kind, node.Name)
		}
		out = append(out, node)
	}
	return out, nil
}

// AddSandboxVolume chooses its node and saves that it is being made. The caller asks the node for it, and calls
// EndSandboxVolume.
func AddSandboxVolume(ctx context.Context, pool *pgxpool.Pool, tenantID string, asked SandboxVolume, isolation, from string, connected []string) (made SandboxVolume, err error) {
	asked.Name = strings.TrimSpace(asked.Name)
	if !volumeName.MatchString(asked.Name) {
		return made, fmt.Errorf("%w: the name of a volume has small letters, numbers and dashes", ErrInvalidSandbox)
	}
	if from == "" && asked.SizeMB == 0 {
		asked.SizeMB = defaultVolumeMB
	}
	if from == "" && (asked.SizeMB < 16 || asked.SizeMB > maxVolumeMB) {
		return made, fmt.Errorf("%w: size_mb must be between 16 and %d", ErrInvalidSandbox, maxVolumeMB)
	}
	if from != "" && (asked.SizeMB != 0 || isolation != "") {
		return made, fmt.Errorf("%w: a copy has the size and the isolation of its volume", ErrInvalidSandbox)
	}
	like, err := normalizeOnNode(Sandbox{Isolation: isolation})
	if err != nil {
		return made, err
	}
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('sandbox ' || $1))`, tenantID); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM sandbox_volumes`).Scan(&count); err != nil {
			return err
		}
		if count >= maxVolumes {
			return SandboxProblemf(SandboxQuota, "there are %d volumes, and that is the most: delete some", count)
		}
		if from != "" {
			source, err := freeVolume(ctx, tx, asked.ProjectID, from, "")
			if err != nil {
				return err
			}
			asked.NodeID, asked.Tier, asked.SizeMB, asked.FromID = source.NodeID, source.Tier, source.SizeMB, source.ID
		} else {
			nodes, err := sandboxNodes(ctx, tx, connected)
			if err != nil {
				return err
			}
			node, tier, err := ChooseSandboxNode(nodes, like, HostedMode())
			if err != nil {
				return err
			}
			if tier != SandboxTierMicroVM {
				tier = SandboxTierContainer
			}
			asked.NodeID, asked.Tier = node.ID, tier
		}
		var id string
		err := tx.QueryRow(ctx, `
			INSERT INTO sandbox_volumes (organization_id, project_id, name, node_id, tier, size_mb, from_id)
			VALUES ($1::uuid, $2::uuid, $3, $4::uuid, $5, $6, NULLIF($7, '')::uuid) RETURNING id::text`,
			tenantID, asked.ProjectID, asked.Name, asked.NodeID, asked.Tier, asked.SizeMB, asked.FromID).Scan(&id)
		var conflict *pgconn.PgError
		if errors.As(err, &conflict) && conflict.Code == "23505" {
			return fmt.Errorf("%w: this project already has a volume called %s", ErrInvalidSandbox, asked.Name)
		}
		if err != nil {
			return err
		}
		found, err := queryVolumes(ctx, tx, `WHERE v.id = $1::uuid`, id)
		if err == nil {
			made = found[0]
		}
		return err
	})
	return made, err
}

// EndSandboxVolume says that it can be used, or that it is not whole and has to go away.
func EndSandboxVolume(ctx context.Context, pool *pgxpool.Pool, tenantID, id string, whole bool) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE sandbox_volumes SET state = CASE WHEN $2 THEN 'ready' ELSE 'deleting' END, from_id = NULL WHERE id::text = $1 AND state = 'creating'`, id, whole)
		return err
	})
}

func ListSandboxVolumes(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID string) (found []SandboxVolume, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		found, err = queryVolumes(ctx, tx, `WHERE $1 = '' OR v.project_id::text = $1 ORDER BY v.name`, projectID)
		return err
	})
	return found, err
}

// StartDeletingVolume is before its node deletes the files, so no sandbox can take it. Asking again after an error is fine.
func StartDeletingVolume(ctx context.Context, pool *pgxpool.Pool, tenantID, id string) (volume SandboxVolume, err error) {
	err = withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('sandbox ' || $1))`, tenantID); err != nil {
			return err
		}
		found, err := queryVolumes(ctx, tx, `WHERE v.id::text = $1`, id)
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return SandboxProblemf(SandboxNotFound, "this volume does not exist")
		}
		volume = found[0]
		if volume.State == "deleting" || volume.State == "creating" && time.Since(volume.CreatedAt) > volumeTime {
			return nil
		}
		if _, err := freeVolume(ctx, tx, volume.ProjectID, id, ""); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE sandbox_volumes SET state = 'deleting' WHERE id::text = $1`, id)
		return err
	})
	return volume, err
}

// ForgetSandboxVolume is after its node deleted the files.
func ForgetSandboxVolume(ctx context.Context, pool *pgxpool.Pool, tenantID, id string) error {
	return withTenantTx(ctx, pool, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM sandbox_volumes WHERE id::text = $1`, id)
		return err
	})
}
