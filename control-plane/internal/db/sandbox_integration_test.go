package db_test

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestNormalizeSandbox(t *testing.T) {
	base := db.Sandbox{ProjectID: "p", Name: "s"}
	got, err := db.NormalizeSandbox(base)
	if err != nil || got.CPU != 1 || got.MemoryMB != 512 || got.TTLSeconds != 3600 || got.EgressMode != "restricted" {
		t.Fatalf("defaults: %+v %v", got, err)
	}
	for name, change := range map[string]func(*db.Sandbox){
		"no name": func(s *db.Sandbox) { s.Name = " " },
		"cpu":     func(s *db.Sandbox) { s.CPU = -1 },
		"memory":  func(s *db.Sandbox) { s.MemoryMB = -5 },
		"ttl":     func(s *db.Sandbox) { s.TTLSeconds = 8 * 86400 },
		"egress":  func(s *db.Sandbox) { s.EgressMode = "everything" },
	} {
		item := base
		change(&item)
		if _, err := db.NormalizeSandbox(item); !errors.Is(err, db.ErrInvalidSandbox) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// sandboxFixture needs a real Docker: what matters is what stays on the server.
func sandboxFixture(t *testing.T) (*adoptFixture, func(db.Sandbox) db.Sandbox) {
	t.Helper()
	if exec.Command("docker", "info").Run() != nil {
		t.Skip("Docker required")
	}
	f := newAdoptFixture(t)
	var project string
	f.must(f.admin.QueryRow(f.ctx, `SELECT project_id::text FROM workloads WHERE id = $1::uuid`, f.workload).Scan(&project))
	return f, func(want db.Sandbox) db.Sandbox {
		t.Helper()
		want.ProjectID, want.MemoryMB = project, 64
		item, err := db.CreateSandbox(f.ctx, f.app, f.org, want)
		f.must(err)
		t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", db.SandboxContainerName(item.ID)).Run() })
		return item
	}
}

func sandboxExists(item db.Sandbox) bool {
	return exec.Command("docker", "inspect", db.SandboxContainerName(item.ID)).Run() == nil
}

func TestSandboxRunsCommandsWithLimits(t *testing.T) {
	f, create := sandboxFixture(t)
	item := create(db.Sandbox{Name: "lab"})
	run := func(timeout time.Duration, argv ...string) (string, int32) {
		t.Helper()
		out, code, err := db.ExecInSandbox(f.ctx, item, argv, timeout)
		f.must(err)
		return out, code
	}
	if out, code := run(time.Minute, "echo", "hello"); code != 0 || strings.TrimSpace(out) != "hello" {
		t.Fatalf("%q %d", out, code)
	}
	if _, code := run(time.Minute, "sh", "-c", "exit 7"); code != 7 {
		t.Fatalf("exit code %d", code)
	}
	if _, code := run(time.Second, "sleep", "987"); code != 124 {
		t.Fatalf("timeout: code %d", code)
	}
	if out, _ := run(time.Minute, "ps"); strings.Contains(out, "sleep 987") {
		t.Fatalf("the command still runs:\n%s", out)
	}
	if out, _ := run(time.Minute, "head", "-c", "3000000", "/dev/zero"); len(out) > 1<<20+100 || !strings.Contains(out, "cut at") {
		t.Fatalf("%d bytes of output", len(out))
	}
	if out, _ := run(time.Minute, "grep", "CapEff", "/proc/self/status"); !strings.Contains(out, "00000000000000eb") {
		t.Fatalf("more privileges than expected: %s", out)
	}
}

// Every control of the baseline, as the kernel and Docker see it (#388).
func TestSandboxBaseline(t *testing.T) {
	f, create := sandboxFixture(t)
	t.Setenv("NORIX_SANDBOX_DISK_MB", "20")
	item := create(db.Sandbox{Name: "baseline"})
	name := db.SandboxContainerName(item.ID)
	for control, want := range map[string]string{
		"{{.HostConfig.Privileged}}":                           "false",
		"{{len .Mounts}} {{len .HostConfig.Binds}}":            "0 0",
		"{{len .HostConfig.Devices}}":                          "0",
		"{{.HostConfig.NetworkMode}}":                          "none",
		"{{.HostConfig.PidMode}}|{{.HostConfig.UTSMode}}":      "|",
		"{{.HostConfig.IpcMode}} {{.HostConfig.CgroupnsMode}}": "private private",
		"{{.HostConfig.PidsLimit}} {{.HostConfig.NanoCpus}}":   "512 1000000000",
		"{{.HostConfig.Memory}} {{.HostConfig.MemorySwap}}":    "67108864 67108864",
	} {
		out, err := exec.Command("docker", "inspect", "-f", control, name).CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != want {
			t.Errorf("%s = %s, want %s", control, out, want)
		}
	}
	run := func(script string) (string, int32) {
		t.Helper()
		out, code, err := db.ExecInSandbox(f.ctx, item, []string{"sh", "-c", script}, time.Minute)
		f.must(err)
		return out, code
	}
	status, _ := run("cat /proc/self/status")
	// CHOWN, DAC_OVERRIDE, FOWNER, KILL, SETGID and SETUID.
	for _, want := range []string{"NoNewPrivs:\t1", "Seccomp:\t2", "CapEff:\t00000000000000eb", "CapBnd:\t00000000000000eb"} {
		if !strings.Contains(status, want) {
			t.Errorf("no %q in:\n%s", want, status)
		}
	}
	for what, script := range map[string]string{
		"the Docker socket":     "ls /var/run/docker.sock /run/docker.sock",
		"mount":                 "mount -t tmpfs none /mnt",
		"the clock":             "date -s 2020-01-01; [ $(date +%Y) = 2020 ]",
		"a device of the disk":  "mknod /tmp/disk b 8 0",
		"the kernel settings":   "echo 1 > /proc/sys/kernel/panic",
		"the network":           "ping -c 1 -W 1 1.1.1.1",
		"a file over the limit": "head -c 30000000 /dev/zero > /big && [ $(wc -c < /big) = 30000000 ]",
	} {
		if out, code := run(script); code == 0 {
			t.Errorf("a sandbox can use %s: %s", what, out)
		}
	}
	if out, code := run("apk --version && touch /etc/test /root/test /tmp/test"); code != 0 {
		t.Errorf("normal use: %d %s", code, out)
	}

	// Many files that are small enough.
	small := create(db.Sandbox{Name: "small"})
	run("rm -f /big; for i in 1 2 3; do head -c 10000000 /dev/zero > /big$i; done")
	removed, err := db.RemoveSandboxesOverDisk(f.ctx, f.app, f.org)
	f.must(err)
	if len(removed) != 1 || removed[0] != "baseline" || sandboxExists(item) || !sandboxExists(small) {
		t.Fatalf("removed %v", removed)
	}

	t.Setenv("NORIX_SANDBOX_READ_ONLY", "1")
	item = create(db.Sandbox{Name: "read-only"})
	if out, code := run("touch /tmp/a /root/a && ! touch /etc/a && ! touch /usr/bin/a"); code != 0 {
		t.Errorf("read-only: %d %s", code, out)
	}
}

func TestSandboxesLeaveNoContainers(t *testing.T) {
	f, create := sandboxFixture(t)
	cancelled, cancel := context.WithCancel(f.ctx)
	cancel()

	expired := create(db.Sandbox{Name: "expired"})
	_, err := f.admin.Exec(f.ctx, `UPDATE sandboxes SET expires_at = NOW() - INTERVAL '1 second' WHERE id = $1::uuid`, expired.ID)
	f.must(err)
	alive := create(db.Sandbox{Name: "alive"})
	if n, err := db.GCExpiredSandboxes(f.ctx, f.app, f.org); err != nil || n != 1 {
		t.Fatalf("expired %d, %v", n, err)
	}
	if n, err := db.RemoveSandboxLeftovers(f.ctx, f.app, f.org); err != nil || n != 1 {
		t.Fatalf("removed %d, %v", n, err)
	}
	if sandboxExists(expired) || !sandboxExists(alive) {
		t.Fatal("wrong container removed")
	}

	f.must(db.DestroySandbox(context.WithoutCancel(cancelled), f.app, f.org, alive.ID))
	if sandboxExists(alive) {
		t.Fatal("destroyed sandbox still has a container")
	}
	// The name is free again, and the container ends without the control plane.
	short := create(db.Sandbox{Name: "alive", TTLSeconds: 1})
	for range 50 {
		if !sandboxExists(short) {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("the container outlived its sandbox")
}

func TestWarmSandboxIsWhatTheUserAsked(t *testing.T) {
	f, create := sandboxFixture(t)
	warm := create(db.Sandbox{Name: "warm-1", TTLSeconds: 86400})
	if got := create(db.Sandbox{Name: "other", CPU: 2}); got.ID == warm.ID {
		t.Fatal("got a started sandbox with other limits")
	}
	if got := create(db.Sandbox{Name: "same"}); got.ID != warm.ID || got.Name != "same" {
		t.Fatalf("did not use the started sandbox: %+v", got)
	}
	// Without the setting, none stays started.
	extra := create(db.Sandbox{Name: "warm-2", TTLSeconds: 86400})
	f.must(db.EnsureSandboxWarmPool(f.ctx, f.app, f.org))
	if sandboxExists(extra) {
		t.Fatal("started sandbox not removed")
	}
}

func TestSandboxPlaceAndName(t *testing.T) {
	f := newAdoptFixture(t)
	asked := db.Sandbox{ProjectID: "any", Name: "any", MemoryMB: 512}
	if _, err := db.SandboxPlace(f.ctx, f.app, f.org, asked, nil); err == nil || !strings.Contains(err.Error(), "no node can run sandboxes") {
		t.Fatalf("without a node: %v", err)
	}
	f.exec(`UPDATE nodes SET sandbox_tiers = '{container}', memory_total_mb = 4000, memory_free_mb = 3000 WHERE id = $1::uuid`, f.node)
	places, err := db.SandboxPlace(f.ctx, f.app, f.org, asked, []string{f.node})
	if err != nil || len(places) != 1 || !places[0].Chosen || places[0].Name != "node-1" || places[0].Tier != db.SandboxTierContainer {
		t.Fatalf("%+v %v", places, err)
	}
	var project string
	f.must(f.admin.QueryRow(f.ctx, `SELECT project_id::text FROM workloads WHERE id = $1::uuid`, f.workload).Scan(&project))
	wanted, err := db.NormalizeSandbox(db.Sandbox{ProjectID: project, Name: "lab"})
	f.must(err)
	_, err = db.CreateSandboxOnNode(f.ctx, f.app, f.org, wanted, nil, []string{f.node})
	f.must(err)
	if _, err = db.CreateSandboxOnNode(f.ctx, f.app, f.org, wanted, nil, []string{f.node}); !errors.Is(err, db.ErrInvalidSandbox) || !strings.Contains(err.Error(), "already has a sandbox called lab") {
		t.Fatalf("the same name twice: %v", err)
	}
	// Its secrets end with it.
	for name, end := range map[string]func(id string){
		"deleted": func(id string) { _, err := db.MoveSandbox(f.ctx, f.app, f.org, id, db.SandboxDeleted); f.must(err) },
		"expired": func(id string) {
			f.exec(`UPDATE sandboxes SET expires_at = NOW() - INTERVAL '1 minute' WHERE id = $1::uuid`, id)
			_, err := db.GCExpiredSandboxes(f.ctx, f.app, f.org)
			f.must(err)
		},
		"node": func(string) {
			_, err := db.DestroySandboxesOfNode(f.ctx, f.app, f.org, f.node, db.AuditActor{})
			f.must(err)
		},
	} {
		wanted.Name = "secret-" + name
		item, err := db.CreateSandboxOnNode(f.ctx, f.app, f.org, wanted, map[string]string{"API_KEY": "k"}, []string{f.node})
		f.must(err)
		end(item.ID)
		if item, err = db.GetSandbox(f.ctx, f.app, f.org, item.ID); err != nil || len(item.SecretNames) != 0 || db.SandboxWanted(item.State) != "" {
			t.Fatalf("%s: %+v, %v", name, item, err)
		}
	}
	other, _ := seedTenant(t, f.ctx, f.admin, "other", t.Name()+f.org+"@example.com")
	if _, err := db.SandboxPlace(f.ctx, f.app, other, asked, []string{f.node}); err == nil {
		t.Fatal("another organization would use the node")
	}
}
