package db_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestSandboxRecordings(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	t.Setenv("NORIX_SANDBOX_RECORDINGS_MB", "12")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	stamp := time.Now().Format("150405.000000")
	org, owner := seedTenant(t, ctx, pools.admin, "Recordings", "recordings-"+stamp+"@example.com")
	other, _ := seedTenant(t, ctx, pools.admin, "Other", "other-recordings-"+stamp+"@example.com")
	boss := db.AuditActor{UserID: owner, Email: "boss@example.com"}
	insert := func(sql string, args ...any) (id string) {
		t.Helper()
		must(pools.admin.QueryRow(ctx, sql, args...).Scan(&id))
		return id
	}
	project := insert(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'lab') RETURNING id::text`, org)
	node := insert(`INSERT INTO nodes (organization_id, name, token_hash) VALUES ($1::uuid, 'one', decode(md5(random()::text), 'hex')) RETURNING id::text`, org)
	second := insert(`INSERT INTO nodes (organization_id, name, token_hash) VALUES ($1::uuid, 'two', decode(md5(random()::text), 'hex')) RETURNING id::text`, org)
	sandbox := func(name string, record bool) string {
		return insert(`INSERT INTO sandboxes (organization_id, project_id, name, expires_at, node_id, state, record) VALUES ($1::uuid, $2::uuid, $3, NOW() + INTERVAL '1 hour', $4::uuid, 'running', $5) RETURNING id::text`, org, project, name, node, record)
	}
	yes, no := sandbox("recorded", true), sandbox("not recorded", false)
	save := func(in db.RecordingPart) bool {
		t.Helper()
		if in.NodeID == "" {
			in.NodeID = node
		}
		if in.SandboxID == "" {
			in.SandboxID = yes
		}
		in.StartedAt = time.Now().Add(-time.Minute)
		full, err := db.SaveRecordingPart(ctx, pools.app, org, in)
		must(err)
		return full
	}
	id := func(i int) string { return fmt.Sprintf("%032x", time.Now().UnixNano()+int64(i)) }
	list := func(tenant, sandbox, after string, limit int) []db.SandboxRecording {
		t.Helper()
		all, _, err := db.ListSandboxRecordings(ctx, pools.app, tenant, "", sandbox, after, limit)
		must(err)
		return all
	}

	// Only of a sandbox that says so, and from its own node.
	if !save(db.RecordingPart{ID: id(1), SandboxID: no, Command: "x"}) || !save(db.RecordingPart{ID: id(2), NodeID: second}) || len(list(org, "", "", 10)) != 0 {
		t.Errorf("a recording that nobody asked for: %+v", list(org, "", "", 10))
	}
	first := id(3)
	if save(db.RecordingPart{ID: first, Data: []byte("head\n"), Command: "echo"}) || save(db.RecordingPart{ID: first, Part: 1, Data: []byte("one\n")}) || save(db.RecordingPart{ID: first, Part: 1, Data: []byte("one\n")}) {
		t.Error("the first parts do not fit")
	}
	if save(db.RecordingPart{ID: first, NodeID: second, Part: 2, Data: []byte("not mine")}) != true {
		t.Error("another node writes in it")
	}
	if got := list(org, yes, "", 10)[0]; got.State != "recording" || got.EndedAt != nil {
		t.Errorf("while it goes on: %+v", got)
	}
	save(db.RecordingPart{ID: first, Part: 2, Data: []byte("two\n"), Ended: true, ExitCode: 3, Duration: 2 * time.Second})
	if !save(db.RecordingPart{ID: first, Part: 3, Data: []byte("after the end")}) {
		t.Error("it goes on after its end")
	}
	found, data, next, err := db.ReadSandboxRecording(ctx, pools.app, org, list(org, yes, "", 10)[0].ID, 0)
	must(err)
	if string(data) != "head\none\ntwo\n" || next != 0 || found.State != "done" || found.ExitCode != 3 || found.Cut != "" || found.EndedAt.Sub(found.StartedAt) != 2*time.Second || found.Command != "echo" {
		t.Errorf("the whole one: %+v %q %d", found, data, next)
	}
	// A part that is missing, and a node that says nothing.
	lost := id(4)
	save(db.RecordingPart{ID: lost, Data: []byte("head\n")})
	if !save(db.RecordingPart{ID: lost, Part: 2, Data: []byte("late\n")}) {
		t.Error("with a hole it goes on")
	}
	_, err = pools.admin.Exec(ctx, `UPDATE sandbox_recordings SET updated_at = NOW() - INTERVAL '10 minutes' WHERE id = $1::uuid`, lost)
	must(err)
	all := list(org, "", "", 10)
	if len(all) != 2 || all[0].Cut != "panel" || all[0].State != "interrupted" {
		t.Errorf("without a part: %+v", all)
	}
	if rest := list(org, "", all[0].ID, 10); len(rest) != 1 || rest[0].ID != all[1].ID {
		t.Errorf("the next page: %+v", rest)
	}
	// In pieces of about 1 MiB, and never more than its limits.
	big := id(5)
	megabyte := []byte(strings.Repeat("x", 1<<20))
	var full bool
	for part := int32(0); part < 12 && !full; part++ {
		full = save(db.RecordingPart{ID: big, Part: part, Data: megabyte})
	}
	if got := list(org, "", "", 1)[0]; !full || got.Cut != "size" || got.Bytes != 10<<20 {
		t.Errorf("a big one: %+v", got)
	}
	if _, data, next, err := db.ReadSandboxRecording(ctx, pools.app, org, list(org, "", "", 1)[0].ID, 9); err != nil || len(data) != 1<<20 || next != 0 {
		t.Errorf("its last piece: %d %d %v", len(data), next, err)
	}
	if _, data, next, err := db.ReadSandboxRecording(ctx, pools.app, org, list(org, "", "", 1)[0].ID, 0); err != nil || len(data) != 1<<20 || next != 1 {
		t.Errorf("its first piece: %d %d %v", len(data), next, err)
	}
	more := id(6)
	save(db.RecordingPart{ID: more, Data: megabyte})
	if !save(db.RecordingPart{ID: more, Part: 1, Data: megabyte}) || list(org, "", "", 1)[0].Cut != "space" {
		t.Errorf("more than the room of the organization: %+v", list(org, "", "", 1))
	}
	// It is of its organization, it stays without its sandbox, and its days end.
	if len(list(other, "", "", 10)) != 0 {
		t.Error("another organization sees it")
	}
	if _, _, _, err := db.ReadSandboxRecording(ctx, pools.app, other, found.ID, 0); err == nil {
		t.Error("another organization reads it")
	}
	if err := db.DeleteSandboxRecording(ctx, pools.app, other, found.ID, boss); err == nil {
		t.Error("another organization deletes it")
	}
	must(db.DeleteSandboxRecording(ctx, pools.app, org, all[0].ID, boss))
	_, err = pools.admin.Exec(ctx, `DELETE FROM sandboxes WHERE id = $1::uuid`, yes)
	must(err)
	must(db.ForgetOldRecordings(ctx, pools.app, org))
	if len(list(org, yes, "", 10)) != 3 {
		t.Errorf("without its sandbox: %+v", list(org, yes, "", 10))
	}
	_, err = pools.admin.Exec(ctx, `UPDATE sandbox_recordings SET started_at = NOW() - INTERVAL '31 days' WHERE id = $1::uuid`, found.ID)
	must(err)
	must(db.ForgetOldRecordings(ctx, pools.app, org))
	if len(list(org, yes, "", 10)) != 2 {
		t.Error("an old one stays")
	}

	// The rules: who does not know about the recordings does not stop them.
	on := true
	_, err = db.SetSandboxPolicy(ctx, pools.app, org, db.SandboxPolicy{ProjectID: project, Record: &on}, false, boss)
	must(err)
	_, err = db.SetSandboxPolicy(ctx, pools.app, org, db.SandboxPolicy{ProjectID: project}, false, boss)
	must(err)
	if recorded, err := db.SandboxIsRecorded(ctx, pools.app, org, project); err != nil || !recorded {
		t.Errorf("the rules of the project: %v %v", recorded, err)
	}
	if recorded, err := db.SandboxIsRecorded(ctx, pools.app, org, org); err != nil || recorded {
		t.Errorf("another project: %v %v", recorded, err)
	}
	// A node from before this is not for a sandbox that has to be recorded.
	nodes := []db.SandboxNode{{ID: node, Name: "one", Usable: true, Network: true, Tiers: []string{"container"}, FreeMB: 4096, FreeCPU: 4}}
	want := db.Sandbox{CPU: 1, MemoryMB: 64, Isolation: db.SandboxAllowContainer, Record: true}
	if _, _, err := db.ChooseSandboxNode(nodes, want, false); err == nil || !strings.Contains(err.Error(), "update its agent") {
		t.Errorf("an old agent: %v", err)
	}
	nodes[0].Recordings = true
	if _, _, err := db.ChooseSandboxNode(nodes, want, false); err != nil {
		t.Errorf("a new agent: %v", err)
	}
}
