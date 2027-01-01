package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// The option of an app that stops without visits, and what its node says (#357).
func TestIdleApps(t *testing.T) {
	f := newAPIFixture(t)
	_, owner := f.login(f.org, "owner")
	_, member := f.login(f.org, "member")
	_, stranger := f.login(f.newOrg("second"), "owner")
	project, _ := f.project("shop")
	var node string
	f.must(f.system.QueryRow(f.ctx, `
		INSERT INTO nodes (organization_id, name, token_hash, status, last_seen_at, docker_socket, memory_total_mb, memory_free_mb, cpu_cores)
		VALUES ($1::uuid, 'n1', decode(md5(random()::text), 'hex'), 'online', NOW(), TRUE, 8192, 8192, 4) RETURNING id::text`, f.org).Scan(&node))
	created, err := db.CreateWorkload(f.ctx, f.app, f.org, db.Workload{ProjectID: project, Name: "web", ImageOrSource: "nginx:1", Runtime: "container", MemoryLimitMB: 64, ContainerPort: 80}, db.AuditActor{})
	f.must(err)
	id := created.ID

	do := func(token, procedure, body string, want int, says string) {
		t.Helper()
		if status, answer := f.call(token, "WorkloadService/"+procedure, body); status != want || !strings.Contains(answer, says) {
			t.Fatalf("%s %s = %d %s, want %d %q", procedure, body, status, answer, want, says)
		}
	}
	set := func(token string, seconds, want int, says string) {
		t.Helper()
		do(token, "SetWorkloadIdle", fmt.Sprintf(`{"workloadId":%q,"seconds":%d}`, id, seconds), want, says)
	}
	type state struct {
		Status, LastError string
		Idle              struct {
			Seconds                     int
			Blocked, State, LastVisitAt string
			WakesToday                  int
		}
	}
	app := func() state {
		t.Helper()
		_, answer := f.call(owner, "WorkloadService/ListWorkloads", fmt.Sprintf(`{"projectId":%q}`, project))
		var out struct{ Workloads []state }
		f.must(json.Unmarshal([]byte(answer), &out))
		return out.Workloads[0]
	}
	plan := func() db.DesiredWorkload {
		t.Helper()
		items, err := db.ListDesiredWorkloadsForNode(f.ctx, f.app, f.org, node)
		f.must(err)
		if len(items) != 1 {
			t.Fatalf("plan = %+v", items)
		}
		return items[0]
	}
	report := func(idle *db.ObservedIdle) {
		t.Helper()
		item := plan()
		f.must(db.ApplyObservedWorkloads(f.ctx, f.app, f.org, node, []db.ObservedWorkload{{
			ID: item.ID, Status: "running", ContainerID: "c1", ObservedGeneration: item.DesiredGeneration, HostPort: item.HostPort, Ready: true, Idle: idle,
		}}))
	}
	sql := func(query string, args ...any) {
		t.Helper()
		_, err := f.system.Exec(f.ctx, query, args...)
		f.must(err)
	}

	_, _, err = db.DeployWorkloadReplicas(f.ctx, f.app, f.org, id, 80, db.AuditActor{})
	f.must(err)
	report(nil)
	if item := plan(); item.IdleSeconds != 0 || app().Idle.Seconds != 0 || app().Status != "running" {
		t.Fatalf("an app is not always on: %+v", item)
	}

	// Who and what cannot.
	set(member, 900, 403, "")
	set(stranger, 900, 404, "")
	do(member, "WakeWorkload", fmt.Sprintf(`{"workloadId":%q}`, id), 403, "")
	do(stranger, "WakeWorkload", fmt.Sprintf(`{"workloadId":%q}`, id), 404, "")
	set(owner, -1, 400, "60")
	set(owner, 59, 400, "60")
	set(owner, 90000, 400, "86400")
	set(owner, 900, 400, "older version")
	if got := app().Idle.Blocked; got != "node" {
		t.Fatalf("blocked = %q", got)
	}
	sql(`UPDATE nodes SET idle_apps = TRUE WHERE id = $1::uuid`, node)
	for reason, change := range map[string]string{
		"volume":   `volume_mounts = '[{"name":"data","mount_path":"/data"}]'`,
		"replicas": `replica_count = 2`,
		"compose":  `compose_service = 'web'`,
		"runtime":  `runtime = 'microvm'`,
	} {
		sql(`UPDATE workloads SET `+change+` WHERE id = $1::uuid`, id)
		if got := app().Idle.Blocked; got != reason {
			t.Errorf("blocked = %q, want %q", got, reason)
		}
		set(owner, 900, 400, "cannot stop without visits")
		sql(`UPDATE workloads SET volume_mounts = '[]', replica_count = 1, compose_service = '', runtime = 'container' WHERE id = $1::uuid`, id)
	}

	// Turning it on deploys the app once. Changing its time does not.
	before := plan().DesiredGeneration
	set(owner, 900, 200, "900")
	if item := plan(); item.IdleSeconds != 900 || item.DesiredGeneration != before+1 || item.Action != "run" {
		t.Fatalf("plan = %+v", item)
	}
	report(&db.ObservedIdle{State: "awake", LastVisitAt: 1})
	set(owner, 300, 200, "300")
	if item := plan(); item.IdleSeconds != 300 || item.DesiredGeneration != before+1 || item.Action != "none" {
		t.Fatalf("plan = %+v", item)
	}

	// Asleep is not stopped and not a problem, and the plan still has the app, so that it can wake up.
	home := func() db.Home {
		t.Helper()
		home, err := db.GetHome(f.ctx, f.app, f.org)
		f.must(err)
		return home
	}
	report(&db.ObservedIdle{State: "asleep", Since: 20, LastVisitAt: 10, WakesToday: 2})
	if got := app(); got.Status != "asleep" || got.Idle.WakesToday != 2 || got.Idle.LastVisitAt != "10" {
		t.Fatalf("app = %+v", got)
	}
	if home := home(); len(home.Attention) != 0 || home.Projects[0].Running != 1 {
		t.Fatalf("home = %+v", home)
	}
	wake := plan().Wake
	do(owner, "WakeWorkload", fmt.Sprintf(`{"workloadId":%q}`, id), 200, "")
	if item := plan(); item.Wake != wake+1 || item.Action != "none" {
		t.Fatalf("plan = %+v", item)
	}

	// It does not wake up: one notice, also when the node says it again.
	sql(`INSERT INTO notification_channels (organization_id, project_id, name, kind, events, target_ciphertext, target_nonce)
		VALUES ($1::uuid, $2::uuid, 'c', 'webhook', '["wake.failed"]', '\x00', '\x00')`, f.org, project)
	for since := range int64(3) { // A visit tries again every 30 seconds.
		report(&db.ObservedIdle{State: "waking", Since: 30 + since*30})
		report(&db.ObservedIdle{State: "failed", Since: 31 + since*30, Error: "the app ended with the code 1"})
	}
	if got := app(); got.Status != "failed" || got.LastError != "the app ended with the code 1" {
		t.Fatalf("app = %+v", got)
	}
	if home := home(); len(home.Attention) != 1 || home.Attention[0].Kind != "asleep" || home.Projects[0].Failing != 1 || home.Projects[0].Running != 0 {
		t.Fatalf("home = %+v", home)
	}
	report(&db.ObservedIdle{State: "failed", Since: 1 << 62}) // No date is that late.
	home()
	var notices int
	f.must(f.system.QueryRow(f.ctx, `SELECT COUNT(*) FROM notification_outbox WHERE organization_id = $1::uuid AND event_kind = 'wake.failed'`, f.org).Scan(&notices))
	if notices != 1 {
		t.Fatalf("%d notices", notices)
	}

	// With the option on, it cannot get what it cannot have.
	update := `{"workload":{"id":%q,"name":"web","imageOrSource":"nginx:1","containerPort":80,%s}}`
	do(owner, "UpdateWorkload", fmt.Sprintf(update, id, `"replicaCount":2`), 400, "more than one replica")
	do(owner, "UpdateWorkload", fmt.Sprintf(update, id, `"volumeMounts":[{"name":"data","mountPath":"/data"}]`), 400, "volume")

	// The node goes back to an older version: the app stays on, and the panel says it.
	sql(`UPDATE nodes SET idle_apps = FALSE WHERE id = $1::uuid`, node)
	if item := plan(); item.IdleSeconds != 0 || app().Idle.Blocked != "node" || app().Idle.Seconds != 300 {
		t.Fatalf("plan = %+v, app = %+v", item, app())
	}
	set(owner, 0, 200, "")
	if item := plan(); item.IdleSeconds != 0 || item.Action != "run" {
		t.Fatalf("plan = %+v", item)
	}
}
