package db_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

type volumeFixture struct {
	*adoptFixture
	sum string
}

func newVolumeFixture(t *testing.T) *volumeFixture {
	for _, key := range []string{"NORIX_BACKUP_S3_BUCKET", "AWS_S3_BUCKET", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY"} {
		t.Setenv(key, "")
	}
	f := &volumeFixture{newAdoptFixture(t), strings.Repeat("a", 64)}
	f.exec(`UPDATE workloads SET volume_mounts = '[{"name":"data","mount_path":"/data"},{"name":"logs","mount_path":"/logs"}]' WHERE id = $1::uuid`, f.workload)
	return f
}

func (f *volumeFixture) volumePlan() []db.VolumeOperation {
	f.t.Helper()
	plan, err := db.ListDesiredVolumeOperations(f.ctx, f.app, f.org, f.node)
	f.must(err)
	return plan
}

func (f *volumeFixture) report(id, status, message string) {
	f.t.Helper()
	f.must(db.ApplyVolumeOperation(f.ctx, f.app, f.org, f.node, db.ObservedVolumeOperation{
		ID: id, Status: status, Error: message, SHA256: f.sum, SizeBytes: 7, ETags: []string{`"e1"`, `"e2"`},
	}))
}

func (f *volumeFixture) operations() []db.VolumeOperation {
	f.t.Helper()
	list, _, err := db.ListVolumeOperations(f.ctx, f.app, f.org, f.workload)
	f.must(err)
	return list
}

func (f *volumeFixture) backup(volume string) string {
	f.t.Helper()
	id, err := db.StartVolumeBackup(f.ctx, f.app, f.org, f.workload, volume, db.AuditActor{})
	f.must(err)
	return id
}

func (f *volumeFixture) refused(err error, want string) {
	f.t.Helper()
	if !errors.Is(err, db.ErrVolumeOperation) || !strings.Contains(err.Error(), want) {
		f.t.Fatalf("got %v, want %q", err, want)
	}
}

// A backup that stays on the node, and its restore in a stopped app or in a new volume (#484).
func TestVolumeBackupAndRestore(t *testing.T) {
	f := newVolumeFixture(t)
	restore := func(volume, backup string, fresh bool) (string, error) {
		return db.RestoreVolume(f.ctx, f.app, f.org, f.workload, volume, backup, db.RestoreHow{NewVolume: fresh}, db.AuditActor{})
	}
	_, err := db.StartVolumeBackup(f.ctx, f.app, f.org, f.workload, "other", db.AuditActor{})
	f.refused(err, "no volume")

	id := f.backup("data")
	_, err = db.StartVolumeBackup(f.ctx, f.app, f.org, f.workload, "data", db.AuditActor{})
	f.refused(err, "another operation")
	_, err = db.EnqueueVolumeDelete(f.ctx, f.app, f.org, f.workload, "data", db.AuditActor{})
	if err == nil || !strings.Contains(err.Error(), "already pending") {
		t.Fatalf("a volume was deleted during its backup: %v", err)
	}
	plan := f.volumePlan()
	if len(plan) != 1 || plan[0].ID != id || plan[0].Kind != "backup" || plan[0].Remote || plan[0].Volume != "data" {
		t.Fatalf("plan: %+v", plan)
	}
	// The page of the app says it with what it already had.
	if app, err := db.GetWorkload(f.ctx, f.app, f.org, f.workload); err != nil || !strings.Contains(app.VolumePendingOpJSON, `"op": "backup"`) {
		t.Fatalf("pending in the app: %q %v", app.VolumePendingOpJSON, err)
	}
	other := newVolumeFixture(t)
	other.must(db.ApplyVolumeOperation(other.ctx, other.app, other.org, other.node, db.ObservedVolumeOperation{ID: id, Status: "failed"}))
	f.report(id, "running", "")
	f.report(id, "done", "")
	f.report(id, "failed", "late") // repeated: nothing changes
	got := f.operations()[0]
	if got.Status != "done" || got.SHA256 != f.sum || got.SizeBytes != 7 || got.FinishedAt == nil {
		t.Fatalf("backup: %+v", got)
	}
	if app, _ := db.GetWorkload(f.ctx, f.app, f.org, f.workload); app.VolumePendingOpJSON != "" || !strings.Contains(app.VolumeBackupsJSON, id) {
		t.Fatalf("in the app: %q %q", app.VolumePendingOpJSON, app.VolumeBackupsJSON)
	}
	if list, err := db.ListWorkloads(f.ctx, f.app, f.org, f.home().Projects[0].ID, ""); err != nil || len(list) != 1 || !strings.Contains(list[0].VolumeBackupsJSON, id) {
		t.Fatalf("in the list: %+v %v", list, err)
	}

	_, err = restore("data", id, false)
	f.refused(err, "stop the app first")
	_, err = restore("data", id, true)
	f.refused(err, "already uses")
	_, err = restore("bad/name", id, true)
	f.refused(err, "not valid")
	_, err = restore("copy", "nothing", true)
	f.refused(err, "does not exist")
	_, err = db.RestoreVolume(other.ctx, other.app, other.org, other.workload, "copy", id, db.RestoreHow{NewVolume: true}, db.AuditActor{})
	f.refused(err, "does not exist")

	// To a new volume, with the app running.
	copied, err := restore("copy", id, true)
	f.must(err)
	if plan := f.volumePlan(); len(plan) != 1 || plan[0].Kind != "restore" || !plan[0].NewVolume || plan[0].SHA256 != f.sum || plan[0].Volume != "copy" {
		t.Fatalf("plan: %+v", plan)
	}
	if len(f.plan(f.node)) == 0 {
		t.Fatal("a restore to a new volume took the app out of the plan")
	}
	f.refused(db.DeleteVolumeBackup(f.ctx, f.app, f.org, f.workload, id, db.AuditActor{}), "is using it")
	f.report(copied, "done", "")

	// A restore that has not ended its transaction holds the backup too.
	tx, err := f.admin.Begin(f.ctx)
	f.must(err)
	defer tx.Rollback(f.ctx)
	_, err = tx.Exec(f.ctx, `SELECT 1 FROM volume_operations WHERE id = $1::uuid FOR SHARE`, id)
	f.must(err)
	_, err = tx.Exec(f.ctx, `INSERT INTO volume_operations (organization_id, workload_id, volume, kind, backup_id, node_id, file, new_volume, status)
		SELECT organization_id, workload_id, 'late', 'restore', id, node_id, file, true, 'pending' FROM volume_operations WHERE id = $1::uuid`, id)
	f.must(err)
	deleted := make(chan error, 1)
	go func() { deleted <- db.DeleteVolumeBackup(f.ctx, f.app, f.org, f.workload, id, db.AuditActor{}) }()
	time.Sleep(300 * time.Millisecond)
	f.must(tx.Commit(f.ctx))
	f.refused(<-deleted, "is using it")
	f.exec(`DELETE FROM volume_operations WHERE volume = 'late'`)

	// In place: only a stopped app, and it does not start until the data is there.
	f.must(db.StopWorkload(f.ctx, f.app, f.org, f.workload, db.AuditActor{}))
	_, err = restore("data", id, false)
	f.refused(err, "wait until it has stopped")
	f.ack("stopped", "c1")
	inPlace, err := restore("data", id, false)
	f.must(err)
	f.deploy()
	if plan := f.plan(f.node); len(plan) != 0 {
		t.Fatalf("the app starts in the middle of a restore: %+v", plan)
	}
	f.report(inPlace, "failed", "the backup is damaged")
	if plan := f.plan(f.node); len(plan) != 1 || plan[0].Action != "run" {
		t.Fatalf("after the restore: %+v", plan)
	}

	// An agent that does not know these operations.
	late := f.backup("logs")
	f.volumePlan()
	f.exec(`UPDATE volume_operations SET sent_at = NOW() - INTERVAL '5 minutes' WHERE id = $1::uuid`, late)
	f.must(db.RunVolumeBackups(f.ctx, f.app, f.org))
	if got := f.operations()[0]; got.Status != "failed" || !strings.Contains(got.Error, "update the agent") {
		t.Fatalf("an old agent: %+v", got)
	}

	// The file goes from the node first.
	f.must(db.DeleteVolumeBackup(f.ctx, f.app, f.org, f.workload, id, db.AuditActor{}))
	if plan := f.volumePlan(); len(plan) != 1 || plan[0].Kind != "delete" || plan[0].ID != id {
		t.Fatalf("plan: %+v", plan)
	}
	f.report(id, "failed", "busy")
	if len(f.volumePlan()) != 1 {
		t.Fatal("the node did not delete the file, and Norix forgot it")
	}
	f.report(id, "done", "")
	if len(f.volumePlan()) != 0 {
		t.Fatal("the file is asked again")
	}
}

// One backup for each turn, only the last ones stay, and a failure is not silent (#484).
func TestScheduledVolumeBackups(t *testing.T) {
	f := newVolumeFixture(t)
	set := func(volume, schedule string, keep int32) (db.VolumeBackupPlan, error) {
		return db.SetVolumeBackupPlan(f.ctx, f.app, f.org, f.workload, volume, schedule, keep, db.AuditActor{})
	}
	_, err := set("data", "every day", 0)
	f.refused(err, "5 fields")
	_, err = set("data", "0 3 * * *", 101)
	f.refused(err, "1 to 100")
	_, err = set("nothing", "0 3 * * *", 3)
	f.refused(err, "no volume")
	plan, err := set("data", "0  3 * * *", 2)
	f.must(err)
	if plan.Schedule != "0 3 * * *" || plan.Keep != 2 || plan.NextAt == nil {
		t.Fatalf("plan: %+v", plan)
	}
	if plan, err = set("data", "0 4 * * *", 0); err != nil || plan.Keep != 2 {
		t.Fatalf("keep = 0 changed it: %+v %v", plan, err)
	}
	due := func() {
		t.Helper()
		f.exec(`UPDATE volume_backup_plans SET next_at = NOW() - INTERVAL '3 days' WHERE workload_id = $1::uuid`, f.workload)
		f.must(db.RunVolumeBackups(f.ctx, f.app, f.org))
	}
	byHand := f.backup("data")
	due() // it waits for the one by hand
	if n := len(f.operations()); n != 1 {
		t.Fatalf("operations: %d", n)
	}
	f.report(byHand, "done", "")
	for range 4 {
		due()
		f.must(db.RunVolumeBackups(f.ctx, f.app, f.org)) // another turn: the time is already in the future
		active := f.volumePlan()
		for _, op := range active {
			f.report(op.ID, "done", "")
		}
	}
	done := 0
	for _, op := range f.operations() {
		if op.Status == "done" && op.Scheduled {
			done++
		}
		if op.ID == byHand && op.Status != "done" {
			t.Fatal("a backup made by hand was deleted")
		}
	}
	if done != 2 {
		t.Fatalf("%d automatic backups stay, not 2", done)
	}

	alerts := func() (n int) {
		t.Helper()
		f.must(f.admin.QueryRow(f.ctx, `SELECT count(*) FROM ops_alert_events WHERE organization_id = $1::uuid AND kind = 'backup.failed'`, f.org).Scan(&n))
		return n
	}
	for _, op := range f.volumePlan() {
		f.report(op.ID, "done", "")
	}
	due()
	f.report(f.volumePlan()[0].ID, "failed", "no space left")
	if n := alerts(); n != 1 {
		t.Fatalf("alerts: %d", n)
	}
	f.exec(`UPDATE nodes SET status = 'offline' WHERE id = $1::uuid`, f.node)
	due()
	if got := f.operations()[0]; got.Status != "failed" || !strings.Contains(got.Error, "offline") || alerts() != 2 {
		t.Fatalf("offline: %+v, %d alerts", got, alerts())
	}
	f.exec(`UPDATE nodes SET status = 'online' WHERE id = $1::uuid`, f.node)

	// The app does not have the volume any more: the plan goes.
	f.exec(`UPDATE workloads SET volume_mounts = '[]' WHERE id = $1::uuid`, f.workload)
	due()
	if _, plans, err := db.ListVolumeOperations(f.ctx, f.app, f.org, f.workload); err != nil || len(plans) != 0 {
		t.Fatalf("plans: %+v %v", plans, err)
	}
}

// The control plane starts, joins and cancels the upload. The agent only gets one URL for each part.
func TestVolumeBackupInS3(t *testing.T) {
	f := newVolumeFixture(t)
	var mu sync.Mutex
	var calls []string
	broken := false
	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		query := r.URL.Query()
		mu.Lock()
		defer mu.Unlock()
		switch {
		case query.Has("uploads"):
			calls = append(calls, "start")
			_, _ = io.WriteString(w, `<InitiateMultipartUploadResult><UploadId>up&amp;1</UploadId></InitiateMultipartUploadResult>`)
		case r.Method == http.MethodPost && broken:
			_, _ = io.WriteString(w, `<Error><Code>InternalError</Code></Error>`)
		case r.Method == http.MethodPost:
			calls = append(calls, "finish "+query.Get("uploadId")+" "+string(body))
		case r.Method == http.MethodDelete && query.Has("uploadId"):
			calls = append(calls, "abort")
		case r.Method == http.MethodDelete:
			calls = append(calls, "delete")
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer s3.Close()
	t.Setenv("NORIX_BACKUP_S3_BUCKET", "bucket")
	_, err := db.StartVolumeBackup(f.ctx, f.app, f.org, f.workload, "data", db.AuditActor{})
	f.refused(err, "S3 is not set up correctly")
	t.Setenv("NORIX_BACKUP_S3_ENDPOINT", s3.URL)
	t.Setenv("NORIX_BACKUP_S3_ACCESS_KEY_ID", "key")
	t.Setenv("NORIX_BACKUP_S3_SECRET_ACCESS_KEY", "secret")

	id := f.backup("data")
	part := func(node string, number int32) (string, error) {
		return db.VolumeUploadPart(f.ctx, f.app, f.org, node, id, number)
	}
	_, err = part(f.addNode("node-2"), 1)
	f.refused(err, "is not making this backup")
	_, err = part(f.node, 2)
	f.refused(err, "has not started")
	_, err = part(f.node, 10001)
	f.refused(err, "too large")
	url, err := part(f.node, 1)
	f.must(err)
	if !strings.Contains(url, "partNumber=1") || !strings.Contains(url, "uploadId=up%261") || !strings.Contains(url, "X-Amz-Signature=") || strings.Contains(url, "secret") {
		t.Fatalf("url: %s", url)
	}
	f.report(id, "done", "")
	if got := f.operations()[0]; got.Status != "done" || !got.Remote {
		t.Fatalf("backup: %+v", got)
	}
	want := `start finish up&1 <CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>&#34;e1&#34;</ETag></Part><Part><PartNumber>2</PartNumber><ETag>&#34;e2&#34;</ETag></Part></CompleteMultipartUpload>`
	if got := strings.Join(calls, " "); got != want {
		t.Fatalf("calls:\n%s\n%s", got, want)
	}

	// Another app, on another node, can read it.
	restored, err := db.RestoreVolume(f.ctx, f.app, f.org, f.workload, "copy", id, db.RestoreHow{NewVolume: true}, db.AuditActor{})
	f.must(err)
	if plan := f.volumePlan(); len(plan) != 1 || !strings.Contains(plan[0].DownloadURL, "/volumes/"+f.workload+"/") {
		t.Fatalf("plan: %+v", plan)
	}
	f.report(restored, "done", "")

	// S3 refuses the parts: the backup failed, and nothing stays there.
	broken, calls = true, nil
	id = f.backup("data")
	_, err = part(f.node, 1)
	f.must(err)
	f.report(id, "done", "")
	if got := f.operations()[0]; got.Status != "failed" || !strings.Contains(got.Error, "InternalError") {
		t.Fatalf("a refused file: %+v", got)
	}
	if got := strings.Join(calls, " "); got != "start abort" {
		t.Fatalf("calls: %s", got)
	}
	calls = nil
	f.must(db.DeleteVolumeBackup(f.ctx, f.app, f.org, f.workload, f.operations()[2].ID, db.AuditActor{}))
	f.must(db.RunVolumeBackups(f.ctx, f.app, f.org))
	if got := strings.Join(calls, " "); got != "delete" || len(f.operations()) != 2 {
		t.Fatalf("calls: %s, operations %d", got, len(f.operations()))
	}
}
