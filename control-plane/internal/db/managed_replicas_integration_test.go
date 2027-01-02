package db_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// The roles of the two nodes, step by step, with what each one would report (#738).
func TestReplicaTakesThePlaceOfThePrimary(t *testing.T) {
	f := newAdoptFixture(t)
	f.exec(`UPDATE nodes SET cordoned = TRUE WHERE id = $1::uuid`, f.node)
	one := func(query string, args ...any) (value string) {
		t.Helper()
		f.must(f.admin.QueryRow(f.ctx, query, args...).Scan(&value))
		return value
	}
	t.Setenv("NORIX_BUILD_SECRETS_KEY", strings.Repeat("ab", 32))
	actor := db.AuditActor{Email: "a@b.c"}
	created, err := db.CreateProject(f.ctx, f.app, f.org, "replica", actor)
	f.must(err)
	project := created.ID
	node := func(org, name string) string {
		return one(`INSERT INTO nodes (organization_id, name, address, status, docker_socket, network_status, wg_address, last_seen_at, token_hash)
			VALUES ($1::uuid, $2, '10.0.0.1', 'online', TRUE, 'ready', '10.88.0.' || (1 + floor(random() * 200))::int, NOW(), decode(md5(random()::text), 'hex')) RETURNING id::text`, org, name)
	}
	first := node(f.org, "first")
	database, err := db.CreateManagedDatabase(f.ctx, f.app, f.org, project, "", "postgres", "shop", "", 0)
	f.must(err)
	for name, more := range map[string]db.Workload{
		"api":   {Environment: map[string]string{"DATABASE_URL": "postgres://" + db.ManagedDBContainerName(database.ID) + "/shop"}},
		"files": {Environment: map[string]string{"DB_HOST": db.ManagedDBContainerName(database.ID)}, VolumeMounts: []db.VolumeMount{{Name: "data", MountPath: "/data"}}},
		"other": {Environment: map[string]string{"DATABASE_URL": "postgres://elsewhere/shop"}},
	} {
		more.ProjectID, more.Name, more.ImageOrSource, more.Runtime, more.MemoryLimitMB, more.ContainerPort, more.ReplicaCount = project, name, "nginx:1", "container", 64, 80, 1
		_, err := db.CreateWorkload(f.ctx, f.app, f.org, more, actor)
		f.must(err)
	}
	apps, err := db.ListManagedDatabaseApps(f.ctx, f.app, f.org, database)
	f.must(err)
	stays := map[string]bool{}
	for _, app := range apps {
		stays[app.Name] = app.Stays
	}
	if len(stays) != 2 || stays["api"] || !stays["files"] {
		t.Fatalf("the apps of the database: %+v", apps)
	}
	plan := func(node string) *db.DesiredManagedDatabase {
		t.Helper()
		items, err := db.ListDesiredManagedDatabasesForNode(f.ctx, f.app, f.org, node)
		f.must(err)
		for _, item := range items {
			if item.ID == database.ID {
				return &item
			}
		}
		return nil
	}
	report := func(node, status string, r *db.ObservedReplication) {
		t.Helper()
		f.must(db.ApplyObservedManagedDatabases(f.ctx, f.app, f.org, node, []db.ObservedManagedDatabase{{ID: database.ID, Status: status, Replication: r}}))
	}
	replica := func() db.ManagedReplica {
		t.Helper()
		items, err := db.ListManagedReplicas(f.ctx, f.app, f.org, database.ID)
		f.must(err)
		if len(items) != 1 {
			t.Fatalf("replicas: %+v", items)
		}
		return items[0]
	}
	task := func() (found db.Task) {
		t.Helper()
		tasks, err := db.ListTasks(f.ctx, f.app, f.org)
		f.must(err)
		for _, item := range tasks {
			if item.TargetID == database.ID {
				found = item
			}
		}
		return found
	}
	refused := func(err error, want string) {
		t.Helper()
		if !errors.Is(err, db.ErrManagedOperation) || !strings.Contains(err.Error(), want) {
			t.Fatalf("got %v, want %q", err, want)
		}
	}
	if item := plan(first); item.Replication != nil || item.Action != "run" {
		t.Fatalf("a database without a replica changed: %+v", item.Replication)
	}
	report(first, "ready", nil)
	_, err = db.AddManagedReplica(f.ctx, f.app, f.org, database.ID, "", actor)
	refused(err, "another server")
	// Without another server, the network of the only one is not what is missing.
	network := func(status string) {
		_, err := f.admin.Exec(f.ctx, `UPDATE nodes SET network_status = $2 WHERE id = $1::uuid`, first, status)
		f.must(err)
	}
	network("pending")
	_, err = db.AddManagedReplica(f.ctx, f.app, f.org, database.ID, "", actor)
	refused(err, "another server")
	network("ready")
	_, err = db.AddManagedReplica(f.ctx, f.app, f.org, database.ID, first, actor)
	refused(err, "on another server")

	// Another organization sees nothing, and its server is not good for this one.
	other := one(`INSERT INTO organizations (name, slug) VALUES ('other', 'other-' || md5(random()::text)) RETURNING id::text`)
	t.Cleanup(func() { _, _ = f.admin.Exec(f.ctx, `DELETE FROM organizations WHERE id = $1::uuid`, other) })
	foreign := node(other, "foreign")
	_, err = db.AddManagedReplica(f.ctx, f.app, f.org, database.ID, foreign, actor)
	refused(err, "does not exist")

	second := node(f.org, "second")
	network("pending")
	_, err = db.AddManagedReplica(f.ctx, f.app, f.org, database.ID, "", actor)
	refused(err, "private network")
	network("ready")
	_, err = db.AddManagedReplica(f.ctx, f.app, f.org, database.ID, "", actor)
	f.must(err)
	if _, err := db.PromoteManagedReplica(f.ctx, f.app, other, database.ID, true, actor); err == nil {
		t.Fatal("another organization promoted it")
	}
	if items, err := db.ListManagedReplicas(f.ctx, f.app, other, database.ID); err != nil || len(items) != 0 {
		t.Fatalf("another organization sees %v, %v", items, err)
	}
	if copying := task(); copying.Kind != "replica" || copying.Step != "copying" || copying.Fail {
		t.Fatalf("%+v", copying)
	}
	primary, copied := plan(first).Replication, plan(second)
	if primary.Role != "primary" || copied.Replication.Role != "replica" || primary.Generation != copied.Replication.Generation {
		t.Fatalf("roles %q and %q", primary.Role, copied.Replication.Role)
	}
	if primary.PrivateKey == "" || copied.Replication.PrivateKey != "" || primary.Password != copied.Replication.Password {
		t.Fatal("the key of the certificate belongs only to the primary")
	}
	if copied.Image != "" || copied.Replication.Image == "" {
		t.Fatal("an older agent could start an empty database")
	}
	if plain := one(`SELECT encode(secret_ciphertext, 'escape') FROM managed_database_replicas WHERE database_id = $1::uuid`, database.ID); strings.Contains(plain, primary.Password) {
		t.Fatal("the password is not encrypted")
	}
	gen := primary.Generation
	_, err = db.PromoteManagedReplica(f.ctx, f.app, f.org, database.ID, false, actor)
	refused(err, "does not have the data yet")

	// While it makes its first copy, nothing is safe.
	report(first, "ready", &db.ObservedReplication{Generation: gen, State: "primary", LSN: 100, ConfirmedLSN: 100, Connected: true, TakenAt: 1})
	report(first, "ready", &db.ObservedReplication{Generation: gen, State: "primary", LSN: 100, ConfirmedLSN: 100, Connected: true, TakenAt: 2})
	if r := replica(); r.Status != "creating" || r.SafeUntil != nil {
		t.Fatalf("%+v", r)
	}
	report(second, "ready", &db.ObservedReplication{Generation: gen, State: "following", LSN: 100, Connected: true})
	// It has all of the measure before this one, not all of this one.
	before := time.Now()
	report(first, "ready", &db.ObservedReplication{Generation: gen, State: "primary", LSN: 200, ConfirmedLSN: 150, Connected: true, TakenAt: 3})
	r := replica()
	if r.Status != "ready" || r.SafeUntil == nil || r.SafeUntil.After(before) || r.BehindBytes != 50 {
		t.Fatalf("%+v", r)
	}
	// The same measure again says nothing new.
	report(first, "ready", &db.ObservedReplication{Generation: gen, State: "primary", LSN: 200, ConfirmedLSN: 150, Connected: true, TakenAt: 3})
	if again := replica(); !again.SafeUntil.Equal(*r.SafeUntil) {
		t.Fatal("a repeated measure moved the safe moment")
	}

	// Its node does not answer: only a person can say that it is lost.
	f.exec(`UPDATE nodes SET status = 'offline' WHERE id = $1::uuid`, first)
	_, err = db.PromoteManagedReplica(f.ctx, f.app, f.org, database.ID, false, actor)
	refused(err, "can be lost")
	f.exec(`UPDATE nodes SET status = 'online' WHERE id = $1::uuid`, first)

	// The replica lacks data: the main one starts again.
	_, err = db.PromoteManagedReplica(f.ctx, f.app, f.org, database.ID, false, actor)
	f.must(err)
	if moving := task(); moving.Kind != "replica_switch" || moving.Step != "stopping" || moving.From != "first" || moving.To != "second" {
		t.Fatalf("%+v", moving)
	}
	stop := plan(first)
	if stop.Replication.Role != "stop_primary" || plan(second).Replication.Role != "replica" {
		t.Fatalf("%+v", stop.Replication)
	}
	report(first, "ready", nil) // from before the order
	report(first, "stopped", &db.ObservedReplication{Generation: gen, State: "primary_stopped", LSN: 1})
	if r := replica(); r.Status != "stopping_primary" {
		t.Fatalf("an old report moved it: %+v", r)
	}
	report(first, "stopped", &db.ObservedReplication{Generation: stop.Replication.Generation, State: "primary_stopped", LSN: 300})
	promote := plan(second).Replication
	if promote.Role != "promote" || promote.RequiredLSN != 300 || plan(first).Replication.Role != "stop_primary" {
		t.Fatalf("%+v", promote)
	}
	report(second, "ready", &db.ObservedReplication{Generation: promote.Generation, State: "incomplete", Error: "50 bytes are missing"})
	report(second, "ready", &db.ObservedReplication{Generation: plan(second).Replication.Generation, State: "following", LSN: 100, Connected: true})
	// The reason stays when the replica says that it is well.
	if failed := task(); failed.Kind != "replica_switch" || !failed.Fail || !strings.Contains(failed.Detail, "50 bytes") {
		t.Fatalf("%+v", failed)
	}
	if started := task().StartedAt; !started.After(replica().CreatedAt) {
		t.Fatalf("the change has the time of the replica: %v", started)
	}
	if r := replica(); r.Status != "ready" || !strings.Contains(r.SwitchError, "50 bytes") || r.LastError != "" || plan(first).Replication.Role != "primary" {
		t.Fatalf("%+v", r)
	}

	// Somebody removes the replica when it already has the order: it may accept data, so the main one waits.
	_, err = db.PromoteManagedReplica(f.ctx, f.app, f.org, database.ID, false, actor)
	f.must(err)
	report(first, "stopped", &db.ObservedReplication{Generation: plan(first).Replication.Generation, State: "primary_stopped", LSN: 300})
	late := plan(second).Replication.Generation
	f.must(db.RemoveManagedReplica(f.ctx, f.app, f.org, database.ID, replica().ID, actor))
	report(second, "ready", &db.ObservedReplication{Generation: late, State: "promoted"})
	if item := plan(first); item.Replication.Role != "stop_primary" || plan(second).Replication.Role != "remove" {
		t.Fatalf("the main one started before the other said that it stopped: %+v", item.Replication)
	}
	_, err = db.AddManagedReplica(f.ctx, f.app, f.org, database.ID, second, actor)
	refused(err, "already has a replica")
	report(first, "stopped", &db.ObservedReplication{Generation: plan(first).Replication.Generation, State: "primary_stopped", LSN: 300})
	report(second, "ready", &db.ObservedReplication{Generation: plan(second).Replication.Generation, State: "removed", Error: "its data stays here"})
	if r := replica(); r.Status != "old_primary" || !r.Stopped || !strings.Contains(r.LastError, "stays") {
		t.Fatalf("%+v", r)
	}
	if item := plan(first); item.Replication.Role != "" || item.Action != "run" {
		t.Fatalf("the main one does not come back: %+v", item.Replication)
	}
	report(first, "ready", nil)
	_, err = db.AddManagedReplica(f.ctx, f.app, f.org, database.ID, second, actor)
	f.must(err)
	copied, gen = plan(second), plan(first).Replication.Generation
	report(second, "ready", &db.ObservedReplication{Generation: gen, State: "following", LSN: 100, Connected: true})
	report(first, "ready", &db.ObservedReplication{Generation: gen, State: "primary", LSN: 100, ConfirmedLSN: 100, Connected: true, TakenAt: 1})
	report(first, "ready", &db.ObservedReplication{Generation: gen, State: "primary", LSN: 100, ConfirmedLSN: 100, Connected: true, TakenAt: 2})

	// Now it is lost for good.
	f.exec(`UPDATE nodes SET status = 'offline' WHERE id = $1::uuid`, first)
	_, err = db.PromoteManagedReplica(f.ctx, f.app, f.org, database.ID, true, actor)
	f.must(err)
	old := plan(first)
	promote = plan(second).Replication
	if promote.Role != "promote" || promote.RequiredLSN != 0 || old.Replication.Role != "stop_primary" {
		t.Fatalf("%+v", promote)
	}
	report(second, "ready", &db.ObservedReplication{Generation: promote.Generation, State: "promoted"})
	if item := plan(second); item.Action != "run" || item.VolumeName != copied.VolumeName || item.Replication.Generation <= promote.Generation {
		t.Fatalf("the new primary: %+v %+v", item, item.Replication)
	}
	if item := plan(first); item.Action != "stop" || item.EnvVars != nil {
		t.Fatalf("the old primary has to stop: %+v", item)
	}
	// A plan that the old node had in its hands does not bring it back.
	report(first, "ready", nil)
	if item, err := db.GetManagedDatabase(f.ctx, f.app, f.org, database.ID); err != nil || item.NodeID != second {
		t.Fatalf("%+v %v", item, err)
	}
	refused(db.RemoveManagedReplica(f.ctx, f.app, f.org, database.ID, replica().ID, actor), "has not confirmed")
	_, err = db.DeleteManagedDatabase(f.ctx, f.app, f.org, database.ID)
	refused(err, "also has data on first")
	report(first, "stopped", &db.ObservedReplication{State: "primary_stopped"}) // the one of before the change
	if replica().Stopped {
		t.Fatal("its container is still there")
	}
	report(first, "stopped", nil)
	if r := replica(); !r.Stopped || r.VolumeName != db.ManagedDBVolumeName(database.ID) || plan(first) != nil {
		t.Fatalf("%+v", r)
	}
	if got := one(`SELECT string_agg(action, ' ' ORDER BY position) FROM audit_events WHERE resource_id = $1`, database.ID); got != "database.replica_added database.replica_promoting database.replica_promoting database.replica_removed database.replica_added database.replica_promoting database.replica_promoted" {
		t.Fatalf("audit: %s", got)
	}

	// The replica is late: one notice, and only one.
	f.exec(`UPDATE nodes SET status = 'online' WHERE id = $1::uuid`, first)
	report(second, "ready", nil)
	_, err = db.AddManagedReplica(f.ctx, f.app, f.org, database.ID, first, actor)
	f.must(err)
	f.exec(`UPDATE managed_database_replicas SET status = 'ready', safe_until = NOW() - INTERVAL '6 minutes' WHERE database_id = $1::uuid`, database.ID)
	f.must(db.AlertLateReplicas(f.ctx, f.app, f.org))
	f.must(db.AlertLateReplicas(f.ctx, f.app, f.org))
	if got := one(`SELECT count(*)::text FROM ops_alert_events WHERE kind = 'replica.late' AND resource_id = $1`, database.ID); got != "1" {
		t.Fatalf("%s notices", got)
	}
	if names, err := db.AssignedToNode(f.ctx, f.app, f.org, first); err != nil || len(names) != 1 || names[0] != "shop (replica)" {
		t.Fatalf("%v %v", names, err)
	}

	// Without a replica it can be deleted, and its node knows that this order is the last one.
	f.must(db.RemoveManagedReplica(f.ctx, f.app, f.org, database.ID, replica().ID, actor))
	report(first, "ready", &db.ObservedReplication{Generation: plan(first).Replication.Generation, State: "removed"})
	last := plan(second).Replication.Generation
	_, err = db.DeleteManagedDatabase(f.ctx, f.app, f.org, database.ID)
	f.must(err)
	if item := plan(second); item.Action != "stop" || item.Replication == nil || item.Replication.Generation < last {
		t.Fatalf("the order to delete looks old: %+v", item)
	}
	report(second, "stopped", nil)
	if n := one(`SELECT count(*)::text FROM managed_databases WHERE id = $1::uuid`, database.ID); n != "0" {
		t.Fatal("it was not deleted")
	}
}
