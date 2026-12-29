package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestTeamMembers(t *testing.T) {
	f := newAPIFixture(t)
	_, owner := f.login(f.org, "owner")
	email, member := f.login(f.org, "member")
	other := f.newOrg("second")
	stranger, _ := f.login(other, "owner")
	team, err := db.CreateTeam(f.ctx, f.app, f.org, "core", "")
	f.must(err)
	foreign, err := db.CreateTeam(f.ctx, f.app, other, "core", "")
	f.must(err)

	people := func() (count int) {
		f.must(f.system.QueryRow(f.ctx, `SELECT count(*) FROM users WHERE organization_id = ANY($1::uuid[])`, []string{f.org, other}).Scan(&count))
		return count
	}
	before := people()
	add := func(token, team, email, role string) (int, string) {
		return f.call(token, "TeamService/AddTeamMember", `{"teamId":"`+team+`","userEmail":"`+email+`","role":"`+role+`"}`)
	}
	for _, role := range []string{"member", "admin"} {
		if code, body := add(owner, team.ID, strings.ToUpper(email), role); code != 200 || !strings.Contains(body, role) {
			t.Fatalf("add as %s: %d %s", role, code, body)
		}
	}
	members, err := db.ListTeamMembers(f.ctx, f.app, f.org, team.ID)
	f.must(err)
	if len(members) != 1 || members[0].Role != "admin" {
		t.Fatalf("members = %+v", members)
	}
	// The email of somebody else's organization gets the same answer as one that does not exist.
	for _, email := range []string{"nobody@example.com", stranger} {
		if code, body := add(owner, team.ID, email, "member"); code != 404 || !strings.Contains(body, "invite them first") {
			t.Errorf("add %s: %d %s", email, code, body)
		}
	}
	if code, _ := add(member, team.ID, email, "admin"); code != 403 {
		t.Errorf("a member adds people: %d", code)
	}
	if code, _ := add(owner, foreign.ID, email, "admin"); code == 200 {
		t.Error("added to a team of another organization")
	}
	if after := people(); after != before {
		t.Errorf("people: %d, before %d", after, before)
	}
}

func TestTeamQuotaStopsTheApp(t *testing.T) {
	f := newAPIFixture(t)
	_, owner := f.login(f.org, "owner")
	_, member := f.login(f.org, "member")
	project, err := db.CreateProject(f.ctx, f.app, f.org, "shop", db.AuditActor{})
	f.must(err)
	var team string
	f.must(f.system.QueryRow(f.ctx, `SELECT team_id::text FROM projects WHERE id = $1::uuid`, project.ID).Scan(&team))
	limit := func(token, limits string) (int, string) {
		return f.call(token, "TeamService/SetTeamQuota", `{"quota":{"teamId":"`+team+`",`+limits+`}}`)
	}
	create := func(name, extra string) (int, string) {
		return f.call(owner, "WorkloadService/CreateWorkload", `{"workload":{"projectId":"`+project.ID+`","name":"`+name+
			`","imageOrSource":"nginx:1","containerPort":80,"memoryLimitMb":"128"`+extra+`}}`)
	}

	if code, _ := limit(member, `"maxWorkloads":100`); code != 403 {
		t.Errorf("a member changes the limits: %d", code)
	}
	if code, body := limit(owner, `"maxWorkloads":-1`); code != 400 || !strings.Contains(body, "negative") {
		t.Errorf("negative limit: %d %s", code, body)
	}
	if code, body := limit(owner, `"maxWorkloads":2,"maxMemoryMb":"300"`); code != 200 {
		t.Fatalf("set the limits: %d %s", code, body)
	}
	if code, body := create("web", ""); code != 200 {
		t.Fatalf("inside the limits: %d %s", code, body)
	}
	// Two copies of 128 MB and the first app are 384 MB.
	if code, body := create("big", `,"replicaCount":2`); code != 400 || !strings.Contains(body, "failed_precondition") || !strings.Contains(body, "memory quota") {
		t.Errorf("too much memory: %d %s", code, body)
	}
	if code, body := create("api", ""); code != 200 {
		t.Fatalf("second app: %d %s", code, body)
	}
	if code, body := limit(owner, `"maxWorkloads":2`); code != 200 {
		t.Fatalf("set the limits: %d %s", code, body)
	}
	if code, body := create("third", ""); code != 400 || !strings.Contains(body, "workload quota") {
		t.Errorf("third app: %d %s", code, body)
	}
	code, body := f.call(member, "TeamService/GetTeamUsage", `{"teamId":"`+team+`"}`)
	var got struct {
		Usage struct{ WorkloadsUsed, ReplicasUsed int }
		Quota struct{ MaxWorkloads int }
	}
	f.must(json.Unmarshal([]byte(body), &got))
	if code != 200 || got.Usage.WorkloadsUsed != 2 || got.Usage.ReplicasUsed != 2 || got.Quota.MaxWorkloads != 2 {
		t.Errorf("usage: %d %s", code, body)
	}
}

func TestAccessTokenIsShownOnceAndEnds(t *testing.T) {
	f := newAPIFixture(t)
	_, owner := f.login(f.org, "owner")
	create := func(session, extra string) (id, plain string) {
		t.Helper()
		code, body := f.call(session, "AuthService/CreatePersonalAccessToken", `{"name":"laptop"`+extra+`}`)
		var created struct {
			Plaintext string
			Token     struct{ Id string }
		}
		f.must(json.Unmarshal([]byte(body), &created))
		if code != 200 || !strings.HasPrefix(created.Plaintext, "norix_pat_") || strings.Count(body, created.Plaintext) != 1 {
			t.Fatalf("create: %d", code)
		}
		return created.Token.Id, created.Plaintext
	}
	id, all := create(owner, "")
	_, read := create(owner, `,"scopes":["read"]`)
	list := func(token string) (int, string) { return f.call(token, "AuthService/ListPersonalAccessTokens", `{}`) }
	code, body := list(all)
	if code != 200 || !strings.Contains(body, id) || strings.Contains(body, all) || strings.Contains(body, read) {
		t.Fatalf("list: %d, or it has the value of a token", code)
	}
	if code, _ := f.call(read, "TeamService/ListTeams", `{}`); code != 200 {
		t.Errorf("a token that can only look does not look: %d", code)
	}
	if code, body := f.call(read, "TeamService/CreateTeam", `{"name":"x"}`); code != 403 || !strings.Contains(body, "only look") {
		t.Errorf("a token that can only look changes things: %d %s", code, body)
	}
	if code, _ := f.call(all, "AuthService/RevokePersonalAccessToken", `{"id":"`+id+`"}`); code != 200 {
		t.Fatalf("revoke: %d", code)
	}
	if code, _ := list(all); code != 401 {
		t.Errorf("a revoked token works: %d", code)
	}
	_, err := f.system.Exec(f.ctx, `UPDATE user_api_tokens SET expires_at = NOW() - INTERVAL '1 second' WHERE organization_id = $1::uuid`, f.org)
	f.must(err)
	if code, _ := list(read); code != 401 {
		t.Errorf("an expired token works: %d", code)
	}
}
