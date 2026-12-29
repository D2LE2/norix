package db_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func (f *adoptFixture) disk(freeMB, totalMB int64) (alert string) {
	f.t.Helper()
	f.must(db.RecordHeartbeat(f.ctx, f.app, f.org, f.node, "online", nil, 1, 100, freeMB, totalMB, nil, nil))
	node, err := db.GetNode(f.ctx, f.app, f.org, f.node)
	f.must(err)
	if totalMB > 0 && (node.DiskFreeMB != freeMB || node.DiskTotalMB != totalMB) {
		f.t.Fatalf("disk = %d of %d", node.DiskFreeMB, node.DiskTotalMB)
	}
	return node.DiskAlert
}

// #732: one message when the disk gets low, one when it is urgent, and none for each check-in.
func TestDiskAlertIsSaidOnce(t *testing.T) {
	t.Setenv("NORIX_BUILD_SECRETS_KEY", strings.Repeat("ab", 32))
	f := newAdoptFixture(t)
	_, err := db.UpsertNotificationChannel(f.ctx, f.app, f.org, db.NotificationChannelInput{
		Name: "team", Kind: "email", Target: "team@example.com", Events: []string{"node.disk_low"}, Enabled: true}, db.AuditActor{})
	f.must(err)
	messages := func() (said []string) {
		t.Helper()
		rows, err := f.admin.Query(f.ctx, `SELECT payload->>'message' FROM notification_outbox WHERE organization_id = $1::uuid AND event_kind = 'node.disk_low' ORDER BY created_at`, f.org)
		f.must(err)
		defer rows.Close()
		for rows.Next() {
			var text string
			f.must(rows.Scan(&text))
			said = append(said, text)
		}
		return said
	}
	for i, step := range []struct {
		free, total int64
		alert       string
		said        int
	}{
		{0, 0, "", 0}, // an old agent
		{50_000, 100_000, "", 0},
		{15_000, 100_000, "", 0},
		{14_999, 100_000, "low", 1},
		{14_000, 100_000, "low", 1},
		{16_000, 100_000, "low", 1}, // next to the limit
		{14_000, 100_000, "low", 1},
		{4_000, 100_000, "critical", 2},
		{6_000, 100_000, "critical", 2},
		{4_900, 100_000, "critical", 2},
		{12_000, 100_000, "low", 2},
		{0, 0, "low", 2}, // it does not know
		{60_000, 100_000, "", 2},
		{10_000, 100_000, "low", 3},
	} {
		alert, said := f.disk(step.free, step.total), messages()
		if alert != step.alert || len(said) != step.said {
			t.Fatalf("step %d: alert %q, messages %q", i, alert, said)
		}
	}
	if first := messages()[0]; !strings.Contains(first, "14.6 GB") || !strings.Contains(first, "norix nodes clean node-1") {
		t.Errorf("message = %s", first)
	}
	if urgent := messages()[1]; !strings.HasPrefix(urgent, "Urgent") {
		t.Errorf("message = %s", urgent)
	}
	var alerts int
	f.must(f.admin.QueryRow(f.ctx, `SELECT count(*) FROM ops_alert_events WHERE organization_id = $1::uuid AND kind = 'node.disk_low' AND resource_id = $2`, f.org, f.node).Scan(&alerts))
	if alerts != 3 {
		t.Errorf("alerts = %d", alerts)
	}
}

// #732: an agent measures what fills the disk from time to time, and not with each check-in.
func TestDiskUseStaysUntilTheNextMeasure(t *testing.T) {
	f := newAdoptFixture(t)
	use := func(sent *db.DiskUse) *db.DiskUse {
		f.must(db.RecordHeartbeat(f.ctx, f.app, f.org, f.node, "online", nil, 1, 100, 50_000, 100_000, sent, nil))
		nodes, err := db.ListNodes(f.ctx, f.app, f.org)
		f.must(err)
		return nodes[slices.IndexFunc(nodes, func(n db.Node) bool { return n.ID == f.node })].DiskUse
	}
	if got := use(nil); got != nil {
		t.Fatalf("an old agent: %+v", got)
	}
	want := db.DiskUse{DataMB: 10, ImagesMB: 20, RemovableMB: 30}
	for _, sent := range []*db.DiskUse{&want, nil} {
		if got := use(sent); got == nil || *got != want {
			t.Fatalf("use = %+v", got)
		}
	}
}

// #732: with 10 versions kept, 15 deployments leave 10 images. The others can go, and going back still works.
func TestImagesToKeep(t *testing.T) {
	t.Setenv("NORIX_BUILD_SECRETS_KEY", strings.Repeat("ab", 32))
	t.Setenv("NORIX_REGISTRY", "none")
	f := newAdoptFixture(t)
	old := func(status string) (id, image string) {
		f.must(f.admin.QueryRow(f.ctx, `INSERT INTO builds (organization_id, workload_id, git_url, git_ref, status, updated_at)
			VALUES ($1::uuid, $2::uuid, 'https://example.com/a.git', 'main', $3, NOW() - INTERVAL '2 days') RETURNING id::text`, f.org, f.workload, status).Scan(&id))
		image = db.ImageTagFor("web", id)
		if status == "succeeded" {
			f.exec(`UPDATE builds SET image = $2 WHERE id = $1::uuid`, id, image)
		}
		return id, image
	}
	var images []string
	for range 15 {
		_, image := old("succeeded")
		images = append(images, image)
		f.exec(`UPDATE workloads SET image_or_source = $2 WHERE id = $1::uuid`, f.workload, image)
		f.deploy()
	}
	_, building := old("building")
	_, failed := old("failed")
	f.exec(`INSERT INTO scheduled_jobs (organization_id, project_id, environment_id, name, image, schedule)
		SELECT organization_id, project_id, environment_id, 'night', 'alpine:3', '0 3 * * *' FROM workloads WHERE id = $1::uuid`, f.workload)
	found, err := db.ListImagesToKeep(f.ctx, f.app, f.org, f.node)
	f.must(err)
	for i, image := range images {
		if kept, built := slices.Contains(found.Keep, image), slices.Contains(found.Built, image); kept != (i >= 5) || built != (i < 5) {
			t.Errorf("deployment %d: kept %v, can go %v", i+1, kept, built)
		}
	}
	for _, image := range []string{building, "alpine:3", "postgres:16-alpine"} {
		if !slices.Contains(found.Keep, image) {
			t.Errorf("%s is not kept", image)
		}
	}
	if !slices.Contains(found.Built, failed) || found.Automatic || found.BuildCacheMB != 10240 {
		t.Errorf("found = %+v", found)
	}
	// Two apps with the same image, and one goes.
	second := f.addWorkload("second")
	f.exec(`UPDATE workloads SET image_or_source = 'shared:1' WHERE id IN ($1::uuid, $2::uuid)`, f.workload, second)
	f.exec(`DELETE FROM workloads WHERE id = $1::uuid`, second)
	f.must(db.SetImageCleanup(f.ctx, f.app, f.org, f.node, true, db.AuditActor{}))
	t.Setenv("NORIX_BUILD_CACHE_MB", "0")
	found, err = db.ListImagesToKeep(f.ctx, f.app, f.org, f.node)
	f.must(err)
	if !slices.Contains(found.Keep, "shared:1") || !found.Automatic || found.BuildCacheMB != 0 {
		t.Errorf("found = %+v", found)
	}
}

func TestImageCleanup(t *testing.T) {
	f := newAdoptFixture(t)
	start := func(list string) (db.ImageCleanup, error) {
		return db.StartImageCleanup(f.ctx, f.app, f.org, f.node, list, db.AuditActor{})
	}
	refused := func(list, want string) {
		t.Helper()
		if _, err := start(list); !errors.Is(err, db.ErrImageCleanupRefused) || !strings.Contains(err.Error(), want) {
			t.Fatalf("got %v, want %q", err, want)
		}
	}
	refused("", "update it first") // an old agent
	f.disk(50_000, 100_000)
	refused(f.workload, "ask for the list again")
	list, err := start("")
	f.must(err)
	refused("", "has not ended")
	asked, err := db.PendingImageCleanup(f.ctx, f.app, f.org, f.node)
	f.must(err)
	if asked == nil || asked.ID != list.ID || !asked.ListOnly {
		t.Fatalf("asked = %+v", asked)
	}
	report := func(node string, item db.ImageCleanup) {
		t.Helper()
		f.must(db.ApplyImageCleanup(f.ctx, f.app, f.org, node, item))
	}
	read := func(id string) db.ImageCleanup {
		t.Helper()
		found, err := db.ListImageCleanups(f.ctx, f.app, f.org, f.node, id)
		f.must(err)
		return found[0]
	}
	other := f.addNode("node-2")
	report(other, db.ImageCleanup{ID: list.ID})
	if got := read(list.ID); got.Status != "pending" {
		t.Fatalf("another node answered: %+v", got)
	}
	f.exec(`INSERT INTO builds (organization_id, workload_id, git_url, git_ref, status, image) VALUES ($1::uuid, $2::uuid, 'https://example.com/a.git', 'main', 'succeeded', 'norix/web:01234567')`, f.org, f.workload)
	report(f.node, db.ImageCleanup{ID: list.ID, Images: []db.NodeImage{{Name: "nginx:1", SizeBytes: 7}, {Name: "norix/web:01234567", SizeBytes: 9}}})
	images := read(list.ID).Images
	if images[0].AppID != "" || images[1].AppID != f.workload || images[1].AppName != "web" {
		t.Fatalf("apps of the images: %+v", images)
	}
	if _, err := db.StartImageCleanup(f.ctx, f.app, f.org, other, list.ID, db.AuditActor{}); !errors.Is(err, db.ErrImageCleanupRefused) {
		t.Fatalf("the list of another node: %v", err)
	}
	clean, err := start(list.ID)
	f.must(err)
	tasks := func() (kinds []string) {
		t.Helper()
		found, err := db.ListTasks(f.ctx, f.app, f.org)
		f.must(err)
		for _, task := range found {
			if task.Kind == "cleanup" {
				kinds = append(kinds, task.Step)
			}
		}
		return kinds
	}
	if got := tasks(); !slices.Equal(got, []string{"cleaning"}) {
		t.Fatalf("tasks = %v", got)
	}
	if clean.ListOnly || !slices.Equal(clean.Images, images) {
		t.Fatalf("clean = %+v", clean)
	}
	images[0].Removed = true
	report(f.node, db.ImageCleanup{ID: clean.ID, Images: images, FreedBytes: 5})
	report(f.node, db.ImageCleanup{ID: clean.ID, Error: "late"})
	if got := read(clean.ID); got.Status != "done" || got.FreedBytes != 5 || !got.Images[0].Removed || got.FinishedAt == nil {
		t.Fatalf("done = %+v", got)
	}
	if got := tasks(); len(got) != 0 {
		t.Fatalf("tasks at the end = %v", got)
	}
	// The daily one.
	report(f.node, db.ImageCleanup{Images: images})
	if got := read(""); !got.Automatic || got.Status != "done" {
		t.Fatalf("automatic = %+v", got)
	}
	// A node that never answers does not block the next one.
	lost, err := start("")
	f.must(err)
	f.exec(`UPDATE image_cleanups SET created_at = NOW() - INTERVAL '1 hour' WHERE id = $1::uuid`, lost.ID)
	if got := read(lost.ID); got.Status != "failed" {
		t.Fatalf("lost = %+v", got)
	}
	if _, err := start(""); err != nil {
		t.Fatal(err)
	}
	f.exec(`UPDATE image_cleanups SET created_at = NOW() - INTERVAL '2 hours', finished_at = NOW() - INTERVAL '2 hours', status = 'done' WHERE node_id = $1::uuid`, f.node)
	refused(list.ID, "ask for the list again")
}
