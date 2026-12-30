package db_test

import (
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func (f *adoptFixture) tasks() []db.Task {
	f.t.Helper()
	tasks, err := db.ListTasks(f.ctx, f.app, f.org)
	f.must(err)
	return tasks
}

// task checks that there is exactly one, and which one.
func (f *adoptFixture) task(kind, step string, failed bool) db.Task {
	f.t.Helper()
	tasks := f.tasks()
	if len(tasks) != 1 || tasks[0].Kind != kind || tasks[0].Step != step || tasks[0].Fail != failed {
		f.t.Fatalf("want only %s/%s failed=%v, got %+v", kind, step, failed, tasks)
	}
	return tasks[0]
}

func (f *adoptFixture) idle() {
	f.t.Helper()
	if tasks := f.tasks(); len(tasks) != 0 {
		f.t.Fatalf("nothing is running, got %+v", tasks)
	}
}

func TestTasksOfADeployment(t *testing.T) {
	f := newAdoptFixture(t)
	f.idle()
	f.deploy()
	running := f.task("deploy", "starting", false)
	if running.Name != "web" || running.TargetID != f.workload || running.Place != "adopt / Production" || running.Total != 1 {
		t.Fatalf("task: %+v", running)
	}
	other, _ := seedTenant(t, f.ctx, f.admin, "other", t.Name()+f.org+"@example.com")
	if tasks, err := db.ListTasks(f.ctx, f.app, other); err != nil || len(tasks) != 0 {
		t.Fatalf("another organization sees %+v, %v", tasks, err)
	}

	f.report("failed", "", f.row().Generation)
	if failed := f.task("deploy", "failed", true); failed.ID != running.ID {
		t.Fatalf("the same deployment has two ids: %s and %s", running.ID, failed.ID)
	}
	f.deploy()
	if again := f.task("deploy", "starting", false); again.ID == running.ID {
		t.Fatal("a new deployment has the id of the previous one")
	}
	f.ack("running", "c2")
	f.idle()
}

func TestTasksWaitForAnOfflineNode(t *testing.T) {
	f := newAdoptFixture(t)
	f.deploy()
	f.setNode(f.node, "offline")
	f.task("deploy", "node_offline", false)
}

func TestTasksOfANodeThatIsEmptied(t *testing.T) {
	f := newAdoptFixture(t)
	_, err := db.SetNodeDrain(f.ctx, f.app, f.org, f.node, true, db.AuditActor{})
	f.must(err)
	f.task("drain", "no_node", true)

	second := f.addNode("node-2")
	f.drain(f.node)
	tasks := f.tasks()
	if len(tasks) != 2 {
		t.Fatalf("want the move and the drain, got %+v", tasks)
	}
	for _, task := range tasks {
		switch task.Kind {
		case "move":
			if task.From != "node-1" || task.To != "node-2" {
				t.Fatalf("move: %+v", task)
			}
		case "drain":
			if task.Step != "moving" || task.Total != 1 || task.Fail {
				t.Fatalf("drain: %+v", task)
			}
		default:
			t.Fatalf("unexpected %+v", task)
		}
	}

	f.reportFrom(second, f.replica, "running", "c2", f.row().Generation)
	f.task("drain", "moving", false) // the old copy is still there
	order := f.mustRemove(f.node, f.replica)
	f.reportFrom(f.node, f.replica, "stopped", "", order.DesiredGeneration)
	f.idle()
}

func TestTasksSayWhichAppsCannotLeaveTheNode(t *testing.T) {
	f := newAdoptFixture(t)
	f.addNode("node-2")
	f.exec(`UPDATE workloads SET volume_mounts = '[{"name":"data","mount_path":"/data"}]' WHERE id = $1::uuid`, f.workload)
	f.drain(f.node)
	if task := f.task("drain", "stays", true); task.Detail != "web" {
		t.Fatalf("detail: %q", task.Detail)
	}
}

func TestTasksOfADatabaseAndADomain(t *testing.T) {
	f := newAdoptFixture(t)
	var database string
	f.must(f.admin.QueryRow(f.ctx, `
		INSERT INTO managed_databases (organization_id, project_id, environment_id, engine, name, status, node_id, container_id)
		SELECT organization_id, project_id, environment_id, 'postgres', 'orders', 'provisioning', $2::uuid, 'c9' FROM workloads WHERE id = $1::uuid
		RETURNING id::text`, f.workload, f.node).Scan(&database))
	f.task("database", "starting", false)
	f.exec(`UPDATE managed_databases SET status = 'ready' WHERE id = $1::uuid`, database)
	f.idle()

	_, err := db.StartManagedOperation(f.ctx, f.app, f.org, database, "backup", "", db.AuditActor{})
	f.must(err)
	if task := f.task("backup", "waiting", false); task.Name != "orders" || task.TargetID != database {
		t.Fatalf("backup: %+v", task)
	}
	f.exec(`UPDATE managed_database_operations SET status = 'failed', error = 'disk full', finished_at = NOW() WHERE database_id = $1::uuid`, database)
	if task := f.task("backup", "failed", true); task.Detail != "disk full" {
		t.Fatalf("failed backup: %+v", task)
	}
	f.exec(`DELETE FROM managed_databases WHERE id = $1::uuid`, database)

	domain := f.domain()
	f.exec(`UPDATE domain_routes SET status = 'provisioning' WHERE id = $1::uuid`, domain)
	f.task("domain", "checking", false)
	f.edge(domain, "active")
	f.idle()
}

func TestTasksOfAVolume(t *testing.T) {
	f := newAdoptFixture(t)
	f.exec(`UPDATE workloads SET volume_pending_op = '{"id":"v1","op":"delete","name":"data"}' WHERE id = $1::uuid`, f.workload)
	if task := f.task("volume", "delete", false); task.Detail != "data" {
		t.Fatalf("volume: %+v", task)
	}
}

func TestTasksOfACompose(t *testing.T) {
	f := newAdoptFixture(t)
	f.exec(`INSERT INTO compose_stacks (organization_id, project_id, environment_id, name, git_url) SELECT organization_id, project_id, environment_id, 'todo', 'https://example.com/a.git' FROM workloads WHERE id = $1::uuid`, f.workload)
	set := func(query string) {
		f.t.Helper()
		f.exec(`UPDATE compose_stacks SET `+query+` WHERE organization_id = $1::uuid`, f.org)
	}
	f.task("compose", "waiting", false)
	f.exec(`UPDATE compose_stacks SET assigned_node_id = $2::uuid, status = 'deploying' WHERE organization_id = $1::uuid`, f.org, f.node)
	if task := f.task("compose", "starting", false); task.Name != "todo" || task.ProjectID == "" {
		t.Fatalf("compose: %+v", task)
	}
	set(`status = 'failed', message = 'no such image'`)
	if task := f.task("compose", "failed", true); task.Detail != "no such image" {
		t.Fatalf("failed: %+v", task)
	}
	set(`status = 'running'`)
	f.idle()
	set(`status = 'removing', desired_action = 'down'`)
	f.task("compose_delete", "deleting", false)
}
