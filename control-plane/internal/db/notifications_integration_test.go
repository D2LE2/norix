package db_test

import (
	"errors"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/jackc/pgx/v5"
)

func TestAChannelForEveryProject(t *testing.T) {
	f := newAdoptFixture(t)
	var project, second string
	f.must(f.admin.QueryRow(f.ctx, `SELECT project_id::text FROM workloads WHERE id = $1::uuid`, f.workload).Scan(&project))
	f.must(f.admin.QueryRow(f.ctx, `INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'second') RETURNING id::text`, f.org).Scan(&second))
	actor := db.AuditActor{}
	const token = "123456:ABCdefGhIJKlmNoPQRsTUVwxyZ_-12"
	failed := []string{"deploy.failed"}
	save := func(in db.NotificationChannelInput) db.NotificationChannel {
		t.Helper()
		in.Events, in.Enabled = failed, true
		item, err := db.UpsertNotificationChannel(f.ctx, f.app, f.org, in, actor)
		f.must(err)
		return item
	}
	list := func(project string) []db.NotificationChannel {
		t.Helper()
		items, err := db.ListNotificationChannels(f.ctx, f.app, f.org, project)
		f.must(err)
		return items
	}

	all := save(db.NotificationChannelInput{Name: "guard", Kind: "telegram", Target: token + " 42"})
	one := save(db.NotificationChannelInput{ProjectID: project, Name: "shop", Kind: "email", Target: "shop@example.com"})
	if all.ProjectID != "" || all.TargetHint != "42" || one.ProjectID != project {
		t.Fatalf("saved %+v and %+v", all, one)
	}
	if len(list("")) != 2 || len(list(project)) != 2 || len(list(second)) != 1 {
		t.Fatalf("lists: %d, %d, %d", len(list("")), len(list(project)), len(list(second)))
	}

	send := func(project, key string) {
		t.Helper()
		tx, err := f.app.BeginTx(f.ctx, pgx.TxOptions{})
		f.must(err)
		defer tx.Rollback(f.ctx)
		f.must(db.WithTenant(f.ctx, tx, f.org))
		f.must(db.EnqueueNotification(f.ctx, tx, f.org, project, "deploy.failed", key, map[string]string{"event": "deploy.failed"}))
		f.must(tx.Commit(f.ctx))
	}
	send(second, "a")
	due, err := db.ClaimDueNotifications(f.ctx, f.app, f.org, 10)
	f.must(err)
	if len(due) != 1 || due[0].Kind != "telegram" || due[0].Target != token+" 42" {
		t.Fatalf("a project without channels of its own: %+v", due)
	}

	// The reason of a failure is in the list until a message arrives.
	f.must(db.CompleteNotification(f.ctx, f.app, f.org, due[0].ID, due[0].Attempts, errors.New("the destination answered 401")))
	if got := list(second)[0].LastError; got != "the destination answered 401" {
		t.Fatalf("last error %q", got)
	}
	f.must(db.NotificationArrived(f.ctx, f.app, f.org, all.ID))
	if got := list(second)[0].LastError; got != "" {
		t.Fatalf("after a message that arrived: %q", got)
	}

	// Without a target it keeps the one that it has, also in another project.
	moved := save(db.NotificationChannelInput{ID: all.ID, ProjectID: second, Name: "guard", Kind: "telegram"})
	if moved.ProjectID != second || moved.TargetHint != "42" || len(list(project)) != 1 {
		t.Fatalf("moved %+v", moved)
	}

	other, _ := seedTenant(t, f.ctx, f.admin, "other", t.Name()+f.org+"@example.com")
	if _, _, err := db.NotificationTarget(f.ctx, f.app, other, all.ID); !errors.Is(err, db.ErrNotificationNotFound) {
		t.Fatalf("another organization reads the target: %v", err)
	}
	if _, err := db.UpsertNotificationChannel(f.ctx, f.app, other, db.NotificationChannelInput{
		ProjectID: project, Name: "x", Kind: "email", Target: "x@example.com",
	}, actor); !errors.Is(err, db.ErrNotificationNotFound) {
		t.Fatalf("a channel in the project of another organization: %v", err)
	}
}
