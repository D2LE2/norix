package db_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// A copy that is also outside: which node starts from it, and what is deleted. The file itself is in
// test/smoke/sandboxes.sh.
func TestSandboxStorage(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	deleted := ""
	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Query().Has("uploads"):
			fmt.Fprint(w, "<InitiateMultipartUploadResult><UploadId>u1</UploadId></InitiateMultipartUploadResult>")
		case r.Method == http.MethodPost:
			fmt.Fprint(w, "<CompleteMultipartUploadResult/>")
		case r.Method == http.MethodDelete:
			deleted = r.URL.Path
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer s3.Close()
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
	stamp := time.Now().Format("150405.000000")
	org, _ := seedTenant(t, ctx, pools.admin, "Storage", "storage-"+stamp+"@example.com")
	project := one(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'shop') RETURNING id::text`, org)
	node := func(name, tiers string) string {
		return one(`INSERT INTO nodes (organization_id, name, token_hash, status, docker_socket, sandbox_tiers, sandbox_network, memory_total_mb, memory_free_mb, last_seen_at)
			VALUES ($1::uuid, $2, decode(md5($3), 'hex'), 'online', TRUE, $4::text[], TRUE, 8000, 8000, NOW()) RETURNING id::text`, org, name, name+stamp, tiers)
	}
	first, weak, second := node("first", "{container,microvm}"), node("weak", "{container}"), node("second", "{container,microvm}")
	nodes := []string{first, weak, second}
	id := one(`INSERT INTO sandboxes (organization_id, project_id, name, template, ttl_seconds, cpu, memory_mb, disk_mb, egress_mode, expires_at, node_id, state, tier)
		VALUES ($1::uuid, $2::uuid, 'vm', 'python', 600, 1, 128, 64, 'restricted', NOW() + INTERVAL '10 minutes', $3::uuid, 'running', 'microvm') RETURNING id::text`, org, project, first)
	vm, err := db.GetSandbox(ctx, pools.app, org, id)
	must(err)
	made, err := db.AddSandboxSnapshot(ctx, pools.app, org, vm, "base", true, false, 0)
	must(err)
	made, err = db.EndSandboxSnapshot(ctx, pools.app, org, made.ID, 1<<20, "")
	must(err)
	want := db.Sandbox{ProjectID: project, Name: "copy", SnapshotID: made.ID, CPU: 1, MemoryMB: 128, DiskMB: 64, TTLSeconds: 600, EgressMode: "restricted", Isolation: "require-microvm"}

	t.Setenv("NORIX_BACKUP_S3_BUCKET", "")
	if err := db.CheckSandboxStore(ctx, pools.app, org); err == nil || !strings.Contains(err.Error(), "choose one in Backups") {
		t.Errorf("without a place: %v", err)
	}
	t.Setenv("NORIX_BACKUP_S3_BUCKET", "norix")
	t.Setenv("NORIX_BACKUP_S3_ENDPOINT", s3.URL)
	t.Setenv("NORIX_BACKUP_S3_ACCESS_KEY_ID", "a")
	t.Setenv("NORIX_BACKUP_S3_SECRET_ACCESS_KEY", "b")
	if fetch, err := db.StartSandboxFetch(ctx, pools.app, org, want, nodes, nil); fetch != nil || err != nil {
		t.Errorf("one that is not outside: %+v %v", fetch, err)
	}
	up, err := db.StartSandboxUpload(ctx, pools.app, org, made.ID)
	must(err)
	if part, err := up.Part(2); err != nil || !strings.Contains(part, "partNumber=2") || !strings.Contains(part, made.ID) || strings.Contains(part, up.Key) {
		t.Errorf("part: %s %v", part, err)
	}
	if _, err := up.Part(0); err == nil {
		t.Error("the part 0")
	}
	must(up.End(ctx, pools.app, org, made.ID, []string{"x"}, 100))
	var clear bool
	must(pools.admin.QueryRow(ctx, `SELECT position(convert_to($2, 'UTF8') IN stored_secret) > 0 FROM sandbox_snapshots WHERE id::text = $1`, made.ID, up.Key).Scan(&clear))
	if clear {
		t.Error("the key of the copy is not encrypted in the database")
	}

	// The node that has it comes first. Without it, the only one with the same isolation.
	item, err := db.CreateSandboxOnNode(ctx, pools.app, org, want, nil, nodes)
	must(err)
	if item.NodeID != first {
		t.Errorf("it started on %s, and the copy is on the first one", item.NodeName)
	}
	fetch, err := db.StartSandboxFetch(ctx, pools.app, org, want, nodes, nil)
	must(err)
	if fetch == nil || fetch.NodeID != second || fetch.Key != up.Key || fetch.Container || !strings.Contains(fetch.URL, made.ID) {
		t.Fatalf("fetch: %+v", fetch)
	}
	if ids, _ := db.WantedSnapshots(ctx, pools.app, org, second); len(ids) != 1 {
		t.Errorf("the node would remove what it is getting: %v", ids)
	}
	want.Name = "other"
	if _, err := db.CreateSandboxOnNode(ctx, pools.app, org, want, nil, []string{second}); err == nil {
		t.Error("it started before the copy was there")
	}
	must(db.EndSandboxFetch(ctx, pools.app, org, made.ID, second, true))
	if item, err = db.CreateSandboxOnNode(ctx, pools.app, org, want, nil, []string{second}); err != nil || item.NodeID != second {
		t.Errorf("on the second one: %+v %v", item, err)
	}
	if fetch, err := db.StartSandboxFetch(ctx, pools.app, org, want, nodes, nil); fetch != nil || err != nil {
		t.Errorf("no node is left: %+v %v", fetch, err)
	}

	// Its first node is gone, and the copy is not.
	if _, err := pools.admin.Exec(ctx, `DELETE FROM sandboxes WHERE organization_id = $1::uuid`, org); err != nil {
		t.Fatal(err)
	}
	if _, err := pools.admin.Exec(ctx, `DELETE FROM nodes WHERE id = $1::uuid`, first); err != nil {
		t.Fatal(err)
	}
	if _, err := db.EndOldSnapshots(ctx, pools.app, org); err != nil {
		t.Fatal(err)
	}
	all, err := db.ListSandboxSnapshots(ctx, pools.app, org, project)
	must(err)
	if len(all) != 1 || !all[0].Outside || len(all[0].Nodes) != 1 || all[0].Nodes[0] != "second" {
		t.Errorf("without its first node: %+v", all)
	}
	_, err = db.DeleteSandboxSnapshot(ctx, pools.app, org, made.ID)
	must(err)
	must(db.CleanSandboxStore(ctx, pools.app, org))
	if !strings.HasSuffix(deleted, made.ID) {
		t.Errorf("deleted in S3: %q", deleted)
	}
	deleted = ""
	must(db.CleanSandboxStore(ctx, pools.app, org))
	if deleted != "" {
		t.Error("deleted twice")
	}
}
