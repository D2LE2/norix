package db_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestSandboxVolumes(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	one := func(query string, args ...any) (id string) {
		t.Helper()
		if err := pools.admin.QueryRow(ctx, query, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	refused := func(err error, reason db.SandboxReason, text string) {
		t.Helper()
		var problem *db.SandboxProblem
		if !errors.As(err, &problem) || problem.Reason != reason || !strings.Contains(problem.Message, text) {
			t.Errorf("%v, and not %q", err, text)
		}
	}
	stamp := time.Now().Format("150405.000000")
	org, _ := seedTenant(t, ctx, pools.admin, "Volumes", "volumes-"+stamp+"@example.com")
	stranger, _ := seedTenant(t, ctx, pools.admin, "Stranger", "stranger-"+stamp+"@example.com")
	project := one(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'shop') RETURNING id::text`, org)
	other := one(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'other') RETURNING id::text`, org)
	node := func(name, tiers string) string {
		return one(`INSERT INTO nodes (organization_id, name, token_hash, status, docker_socket, sandbox_tiers, sandbox_network, memory_total_mb, memory_free_mb, last_seen_at)
			VALUES ($1::uuid, $2, decode(md5($3), 'hex'), 'online', TRUE, $4::text[], TRUE, 8000, 8000, NOW()) RETURNING id::text`, org, name, name+stamp, tiers)
	}
	strong, weak := node("strong", "{container,gvisor,microvm}"), node("weak", "{container}")
	nodes := []string{strong, weak}
	volume := func(name, isolation, from string) (db.SandboxVolume, error) {
		return db.AddSandboxVolume(ctx, pools.app, org, db.SandboxVolume{ProjectID: project, Name: name}, isolation, from, nodes)
	}
	create := func(name, isolation, project string, mounts ...db.SandboxMount) (db.Sandbox, error) {
		wanted, err := db.NormalizeSandbox(db.Sandbox{ProjectID: project, Name: name, Isolation: isolation, Volumes: mounts})
		if err != nil {
			return wanted, err
		}
		return db.CreateSandboxOnNode(ctx, pools.app, org, wanted, nil, nodes)
	}

	// It is on the node that a sandbox like that would have.
	data, err := volume("data", "require-microvm", "")
	must(err)
	if data.NodeID != strong || data.Tier != "microvm" || data.SizeMB != 1024 || data.State != "creating" {
		t.Errorf("volume: %+v", data)
	}
	mount := db.SandboxMount{Name: "data", Path: "/data"}
	_, err = create("early", "", project, mount)
	refused(err, db.SandboxNotRunning, "it is creating")
	must(db.EndSandboxVolume(ctx, pools.app, org, data.ID, true))
	if _, err := volume("data", "", ""); !errors.Is(err, db.ErrInvalidSandbox) {
		t.Errorf("the same name: %v", err)
	}
	for _, bad := range []string{"", "Data", "a b", "../x", "-a"} {
		if _, err := volume(bad, "", ""); !errors.Is(err, db.ErrInvalidSandbox) {
			t.Errorf("the name %q: %v", bad, err)
		}
	}
	for _, bad := range []string{"", "data", "/", "/etc", "/etc/x", "/usr", "/var", "/proc/1", "/a/../b", "/a//b", "/a/", "/a:b", "/a b", "/var/run/norix"} {
		if _, err := create("bad", "", project, db.SandboxMount{Name: "data", Path: bad}); !errors.Is(err, db.ErrInvalidSandbox) {
			t.Errorf("the folder %q: %v", bad, err)
		}
	}

	_, err = create("weak", "require-gvisor", project, mount)
	if err != nil {
		var problem *db.SandboxProblem
		if !errors.As(err, &problem) {
			t.Errorf("another isolation: %v", err)
		}
	}
	if err == nil { // require-gvisor accepts something stronger.
		item, _ := db.ListSandboxes(ctx, pools.app, org, project)
		must(db.DestroySandbox(ctx, pools.app, org, item[0].ID))
	}
	_, err = create("elsewhere", "", other, mount)
	refused(err, db.SandboxNotFound, "no volume")
	_, err = create("twice", "", project, mount, db.SandboxMount{ID: data.ID, Path: "/again"})
	refused(err, db.SandboxInvalid, "twice")

	lab, err := create("lab", "", project, mount)
	must(err)
	if lab.NodeID != strong || lab.Tier != "microvm" || len(lab.Volumes) != 1 || lab.Volumes[0] != (db.SandboxMount{ID: data.ID, Name: "data", Path: "/data"}) {
		t.Errorf("sandbox: %+v", lab)
	}
	wanted, err := db.WantedSandboxes(ctx, pools.app, org, strong)
	must(err)
	if len(wanted) != 1 || len(wanted[0].Volumes) != 1 || wanted[0].Volumes[0].ID != data.ID {
		t.Errorf("the list of the node: %+v", wanted)
	}
	// One sandbox at a time, and nobody deletes or copies it meanwhile.
	_, err = create("second", "", project, mount)
	refused(err, db.SandboxNotRunning, "is in the sandbox lab")
	_, err = db.StartDeletingVolume(ctx, pools.app, org, data.ID)
	refused(err, db.SandboxNotRunning, "is in the sandbox lab")
	_, err = volume("backup", "", "data")
	refused(err, db.SandboxNotRunning, "is in the sandbox lab")
	must(db.DestroySandbox(ctx, pools.app, org, lab.ID))

	backup, err := volume("backup", "", "data")
	must(err)
	if backup.NodeID != strong || backup.Tier != "microvm" || backup.FromID != data.ID {
		t.Errorf("copy: %+v", backup)
	}
	_, err = create("third", "", project, mount)
	refused(err, db.SandboxNotRunning, "is being copied")
	must(db.EndSandboxVolume(ctx, pools.app, org, backup.ID, true))

	soft, err := volume("soft", "allow-container", "")
	must(err)
	must(db.EndSandboxVolume(ctx, pools.app, org, soft.ID, true))
	if soft.Tier == "microvm" {
		_, err = create("two", "", project, mount, db.SandboxMount{Name: "soft", Path: "/soft"})
		must(err)
	}

	// Another organization sees nothing.
	all, err := db.ListSandboxVolumes(ctx, pools.app, stranger, "")
	must(err)
	if len(all) != 0 {
		t.Errorf("another organization sees %+v", all)
	}
	_, err = db.StartDeletingVolume(ctx, pools.app, stranger, backup.ID)
	refused(err, db.SandboxNotFound, "does not exist")
	for range 2 { // Again, when the node did not answer.
		_, err = db.StartDeletingVolume(ctx, pools.app, org, backup.ID)
		must(err)
	}
	must(db.ForgetSandboxVolume(ctx, pools.app, org, backup.ID))
	if all, _ = db.ListSandboxVolumes(ctx, pools.app, org, project); len(all) != 2 || all[0].Name != "data" {
		t.Errorf("volumes: %+v", all)
	}
}
