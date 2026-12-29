package db_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/jackc/pgx/v5/pgxpool"
)

// bucketServer is a small S3 that keeps the objects in memory. `refuse` answers instead of it.
type bucketServer struct {
	*httptest.Server
	mu      sync.Mutex
	objects map[string][]byte
	parts   map[string][]byte
	refuse  func(r *http.Request) (status int, body string)
}

func newBucketServer(t *testing.T) *bucketServer {
	s := &bucketServer{objects: map[string][]byte{}, parts: map[string][]byte{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.refuse != nil {
			if status, text := s.refuse(r); status != 0 {
				w.WriteHeader(status)
				_, _ = io.WriteString(w, text)
				return
			}
		}
		key, query := r.URL.Path, r.URL.Query()
		switch {
		case query.Has("uploads"):
			s.parts[key] = nil
			_, _ = io.WriteString(w, `<R><UploadId>u1</UploadId></R>`)
		case r.Method == http.MethodPut && query.Has("uploadId"):
			s.parts[key] = append(s.parts[key], body...)
			w.Header().Set("ETag", `"e`+query.Get("partNumber")+`"`)
		case r.Method == http.MethodPost:
			s.objects[key] = s.parts[key]
		case r.Method == http.MethodPut:
			s.objects[key] = body
		case r.Method == http.MethodGet && s.objects[key] != nil:
			_, _ = w.Write(s.objects[key])
		case r.Method == http.MethodGet:
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodDelete:
			delete(s.objects, key)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *bucketServer) keys() (keys []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key := range s.objects {
		keys = append(keys, key)
	}
	return keys
}

func (f *volumeFixture) destination(endpoint, bucket, secret string) (db.BackupDestination, error) {
	return db.SaveBackupDestination(f.ctx, f.app, f.org, db.BackupDestination{Service: "other", Endpoint: endpoint, Bucket: bucket, AccessKeyID: "key-1", SecretKey: secret}, db.AuditActor{})
}

func (f *volumeFixture) notSaved(err error, want string) {
	f.t.Helper()
	if !errors.Is(err, db.ErrBackupDestination) || !strings.Contains(err.Error(), want) {
		f.t.Fatalf("got %v, want %q", err, want)
	}
}

// #484: nothing is saved before a file goes there and comes back, and the secret key never comes out.
func TestBackupDestinationIsCheckedAndEncrypted(t *testing.T) {
	t.Setenv("NORIX_BUILD_SECRETS_KEY", strings.Repeat("ab", 32))
	f, s3 := newVolumeFixture(t), newBucketServer(t)

	_, err := f.destination(s3.URL, "mine", "very-secret")
	f.notSaved(err, "does not answer, or it is not allowed") // this machine
	t.Setenv("NORIX_GIT_SSRF_ALLOWLIST", "127.0.0.1")
	for text, want := range map[string]string{
		"": "address is not valid", "ftp://x": "address is not valid", s3.URL + "/bucket": "address is not valid", "https://user:pass@example.com": "address is not valid",
	} {
		_, err := f.destination(text, "mine", "very-secret")
		f.notSaved(err, want)
	}
	_, err = f.destination(s3.URL, "../x", "very-secret")
	f.notSaved(err, "name of the bucket")
	_, err = f.destination(s3.URL, "mine", "")
	f.notSaved(err, "write the secret key")

	for code, want := range map[string]string{
		"SignatureDoesNotMatch": "secret key is not right", "NoSuchBucket": `"mine" does not exist`, "AccessDenied": "cannot write files",
	} {
		s3.refuse = func(*http.Request) (int, string) { return 403, "<Error><Code>" + code + "</Code></Error>" }
		_, err := f.destination(s3.URL, "mine", "very-secret")
		f.notSaved(err, want)
	}
	// What another server answers is not shown.
	s3.refuse = func(*http.Request) (int, string) { return 500, "internal-password=hunter2" }
	if _, err := f.destination(s3.URL, "mine", "very-secret"); err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("the answer of the server: %v", err)
	}
	s3.refuse = func(r *http.Request) (int, string) {
		if r.Method == http.MethodDelete {
			return 403, "<Error><Code>AccessDenied</Code></Error>"
		}
		return 0, ""
	}
	_, err = f.destination(s3.URL, "mine", "very-secret")
	f.notSaved(err, "cannot delete files")
	if got, err := db.GetBackupDestination(f.ctx, f.app, f.org); err != nil || got.Source != "" {
		t.Fatalf("it was saved: %+v %v", got, err)
	}
	// S3 says that the bucket is in another region.
	s3.refuse = func(r *http.Request) (int, string) {
		if !strings.Contains(r.URL.Query().Get("X-Amz-Credential"), "/eu-south-2/") {
			return 400, "<Error><Code>AuthorizationHeaderMalformed</Code><Region>eu-south-2</Region></Error>"
		}
		return 0, ""
	}
	if _, err = f.destination(s3.URL+"/", "mine", "very-secret"); err != nil {
		t.Fatal(err)
	}
	if left := s3.keys(); len(left) != 1 { // the one that could not be deleted before
		t.Fatalf("files of the check: %v", left)
	}

	got, err := db.GetBackupDestination(f.ctx, f.app, f.org)
	f.must(err)
	if got.Source != "panel" || got.Bucket != "mine" || got.Endpoint != s3.URL || got.AccessKeyID != "key-1" || got.SecretKey != "" {
		t.Fatalf("saved: %+v", got)
	}
	var plain bool
	f.must(f.admin.QueryRow(f.ctx, `SELECT position('very-secret'::bytea IN secret_ciphertext) > 0 FROM backup_destinations WHERE organization_id = $1::uuid`, f.org).Scan(&plain))
	if plain {
		t.Fatal("the secret key is not encrypted")
	}
	// The same key, without writing its secret again.
	if _, err := f.destination(s3.URL, "mine", ""); err != nil {
		t.Fatal(err)
	}
	f.must(db.CheckBackupDestination(f.ctx, f.app, f.org))

	other := newVolumeFixture(t)
	if got, err := db.GetBackupDestination(other.ctx, other.app, other.org); err != nil || got.Source != "" {
		t.Fatalf("another organization sees it: %+v %v", got, err)
	}
}

// A backup is read from the place where it was saved, also after the destination changes.
func TestBackupsStayWhereTheyWereSaved(t *testing.T) {
	t.Setenv("NORIX_BUILD_SECRETS_KEY", strings.Repeat("ab", 32))
	t.Setenv("NORIX_GIT_SSRF_ALLOWLIST", "127.0.0.1")
	f := newVolumeFixture(t)
	old, next := newBucketServer(t), newBucketServer(t)
	_, err := f.destination(old.URL, "one", "s")
	f.must(err)
	save := func() string {
		id := f.backup("data")
		_, err := db.VolumeUploadPart(f.ctx, f.app, f.org, f.node, id, 1)
		f.must(err)
		f.report(id, "done", "")
		return id
	}
	first := save()
	_, err = f.destination(next.URL, "two", "s")
	f.must(err)
	second := save()
	if len(old.keys()) != 1 || len(next.keys()) != 1 {
		t.Fatalf("objects: %v %v", old.keys(), next.keys())
	}
	for id, server := range map[string]*bucketServer{first: old, second: next} {
		restore, err := db.RestoreVolume(f.ctx, f.app, f.org, f.workload, "copy-"+id[:4], id, db.RestoreHow{NewVolume: true}, db.AuditActor{})
		f.must(err)
		if plan := f.volumePlan(); len(plan) != 1 || !strings.HasPrefix(plan[0].DownloadURL, server.URL) {
			t.Fatalf("plan: %+v", plan)
		}
		f.report(restore, "done", "")
		f.must(db.DeleteVolumeBackup(f.ctx, f.app, f.org, f.workload, id, db.AuditActor{}))
	}
	f.must(db.RunVolumeBackups(f.ctx, f.app, f.org))
	if len(old.keys()) != 0 || len(next.keys()) != 0 {
		t.Fatalf("not deleted: %v %v", old.keys(), next.keys())
	}
}

// The backup of the panel goes there too, and comes back when this server lost its file.
func TestPanelBackupGoesOutside(t *testing.T) {
	t.Setenv("NORIX_BUILD_SECRETS_KEY", strings.Repeat("ab", 32))
	t.Setenv("NORIX_GIT_SSRF_ALLOWLIST", "127.0.0.1")
	dir := t.TempDir()
	t.Setenv("NORIX_BACKUP_DIR", dir)
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("MIGRATION_DATABASE_URL", "")
	// 40 MB: three parts.
	tool := filepath.Join(dir, "pg_dump")
	script := "#!/bin/sh\nfor a; do case $a in --file=*) head -c 40000000 /dev/zero > \"${a#--file=}\"; echo end >> \"${a#--file=}\";; esac; done\n"
	if err := os.WriteFile(tool, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NORIX_PG_DUMP", tool)
	f, s3 := newVolumeFixture(t), newBucketServer(t)
	make := func() db.Backup {
		backup, err := db.CreatePostgresBackup(f.ctx, f.app, f.org, "ana@example.com")
		f.must(err)
		return backup
	}
	if backup := make(); backup.Remote || backup.Status != "completed" {
		t.Fatalf("without a destination: %+v", backup)
	}
	_, err := f.destination(s3.URL, "mine", "s")
	f.must(err)
	backup := make()
	if keys := s3.keys(); !backup.Remote || len(keys) != 1 || !strings.HasSuffix(keys[0], "/panel/"+backup.Filename) || int64(len(s3.objects[keys[0]])) != backup.SizeBytes {
		t.Fatalf("outside: %+v %v", backup, keys)
	}
	path := filepath.Join(dir, backup.Filename)
	f.must(os.Remove(path))
	saved, err := db.GetBackup(f.ctx, f.app, f.org, backup.ID)
	f.must(err)
	got, err := db.BackupFile(f.ctx, f.app, f.org, saved)
	f.must(err)
	info, err := os.Stat(got)
	f.must(err)
	if got != path || info.Size() != backup.SizeBytes || info.Mode().Perm() != 0o600 {
		t.Fatalf("brought back: %s %v", got, info)
	}
	// Somebody who can write there changes it: it does not come back, so psql never reads it (#678).
	f.must(os.Remove(path))
	key := s3.keys()[0]
	s3.objects[key] = append([]byte("x"), s3.objects[key][1:]...)
	if _, err := db.RestorePostgresBackup(f.ctx, f.app, f.org, backup.ID); err == nil || !strings.Contains(err.Error(), "is not the one that Norix saved") {
		t.Fatalf("a changed file: %v", err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("the changed file is in the directory of the backups")
	}
	// Without the destination, the backup is still good here.
	s3.refuse = func(*http.Request) (int, string) { return 503, "" }
	if backup := make(); backup.Remote || backup.Status != "completed" || !strings.Contains(backup.Message, "only on this server") {
		t.Fatalf("with the destination down: %+v", backup)
	}
}

// #484: in its place, with an app that is running. What was there is saved before anything is replaced.
func TestRestoreInPlaceStopsTheAppAndSavesItsData(t *testing.T) {
	f := newVolumeFixture(t)
	system, err := db.OpenSystem(f.ctx, os.Getenv("NORIX_TEST_DATABASE_URL"))
	f.must(err)
	t.Cleanup(system.Close)
	backup := f.backup("data")
	f.report(backup, "done", "")
	turn := func(pool *pgxpool.Pool) {
		t.Helper()
		_, err := db.AdvanceVolumeRestores(f.ctx, pool)
		f.must(err)
	}
	start := func() string {
		t.Helper()
		id, err := db.RestoreVolume(f.ctx, f.app, f.org, f.workload, "data", backup, db.RestoreHow{StopApp: true}, db.AuditActor{})
		f.must(err)
		return id
	}
	operation := func(id string) db.VolumeOperation {
		t.Helper()
		for _, op := range f.operations() {
			if op.ID == id {
				return op
			}
		}
		t.Fatal("no operation " + id)
		return db.VolumeOperation{}
	}
	stopped := func() {
		t.Helper()
		if row := f.row(); row.Action != "stop" {
			t.Fatalf("the app does not stop: %+v", row)
		}
		f.ack("stopped", "")
	}

	id := start()
	turn(system)
	if len(f.volumePlan()) != 0 || operation(id).Status != "waiting" {
		t.Fatal("something started before the app stopped")
	}
	stopped()
	turn(system)
	plan := f.volumePlan()
	if len(plan) != 1 || plan[0].Kind != "backup" || plan[0].ID != operation(id).SafetyID {
		t.Fatalf("the data that is there: %+v", plan)
	}
	safety := plan[0].ID
	// Somebody starts the app: it waits for the end.
	_, _, err = db.DeployWorkloadReplicas(f.ctx, f.app, f.org, f.workload, 80, db.AuditActor{})
	f.must(err)
	if desired, err := db.ListDesiredWorkloadsForNode(f.ctx, f.app, f.org, f.node); err != nil || len(desired) != 0 {
		t.Fatalf("the app starts in the middle: %+v %v", desired, err)
	}
	f.report(safety, "done", "")
	turn(system)
	if plan := f.volumePlan(); len(plan) != 1 || plan[0].Kind != "restore" || plan[0].ID != id {
		t.Fatalf("restore: %+v", plan)
	}
	f.report(id, "done", "")
	turn(system)
	if row := f.row(); operation(id).Status != "done" || row.Action != "run" {
		t.Fatalf("the app does not start again: %+v", row)
	}
	f.ack("running", "c2")

	// If the data cannot be saved, nothing is replaced, and the app comes back.
	id = start()
	stopped()
	turn(system)
	f.report(operation(id).SafetyID, "failed", "no space left")
	turn(system)
	if op, row := operation(id), f.row(); op.Status != "failed" || !strings.Contains(op.Error, "could not be saved") || !strings.Contains(op.Error, "no space left") || row.Action != "run" {
		t.Fatalf("after the failure: %+v %+v", op, row)
	}
	f.ack("running", "c3")
	tasks, err := db.ListTasks(f.ctx, f.app, f.org)
	f.must(err)
	if text := fmt.Sprintf("%+v", tasks); !strings.Contains(text, "Kind:volume_restore Step:failed Fail:true") {
		t.Fatalf("tasks: %s", text)
	}

	// Half replaced files are worse than an app that is stopped.
	id = start()
	stopped()
	turn(system)
	f.report(operation(id).SafetyID, "done", "")
	turn(system)
	f.report(id, "failed", "the files are half replaced: restore again before you start the app")
	turn(system)
	if row := f.row(); row.Action == "run" {
		t.Fatalf("the app starts with half of its files: %+v", row)
	}
	// An app that was already stopped stays like that.
	id = start()
	turn(system)
	f.report(operation(id).SafetyID, "done", "")
	turn(system)
	f.report(id, "done", "")
	turn(system)
	if row := f.row(); operation(id).Status != "done" || row.Action == "run" {
		t.Fatalf("a stopped app started: %+v", row)
	}
}
