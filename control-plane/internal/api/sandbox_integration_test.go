package api

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// Through the API and with a real Docker, as the CLI and the panel do (#339).
func TestSandboxFromCreateToDestroy(t *testing.T) {
	if exec.Command("docker", "info").Run() != nil {
		t.Skip("Docker required")
	}
	f := newAPIFixture(t)
	_, owner := f.login(f.org, "owner")
	_, member := f.login(f.org, "member")
	_, stranger := f.login(f.newOrg("second"), "owner")
	project, _ := f.project("lab")
	type answer struct {
		Sandbox                 struct{ Id, Status string }
		Output, Runtime, Status string
		ExitCode                int
	}
	call := func(token, method, body string) (int, answer) {
		t.Helper()
		code, raw := f.call(token, "SandboxService/"+method, body)
		var got answer
		f.must(json.Unmarshal([]byte(raw), &got))
		return code, got
	}
	// containers lists the ones of a sandbox, also the stopped ones.
	containers := func(id string) string {
		t.Helper()
		out, err := exec.Command("docker", "ps", "-aq", "--filter", "name="+db.SandboxContainerName(id)).Output()
		f.must(err)
		return strings.TrimSpace(string(out))
	}
	create := `{"projectId":"` + project + `","name":"lab","memoryMb":64}`
	if code, _ := call(member, "CreateSandbox", create); code != 403 {
		t.Errorf("a member creates a sandbox: %d", code)
	}
	code, created := call(owner, "CreateSandbox", create)
	id := created.Sandbox.Id
	if code != 200 || id == "" {
		t.Fatalf("create: %d %+v", code, created)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", db.SandboxContainerName(id)).Run() })
	run := `{"id":"` + id + `","command":["sh","-c","echo norix-$((40+2)); exit 3"]}`
	if code, got := call(owner, "ExecSandbox", run); code != 200 || got.ExitCode != 3 || got.Runtime != "container" || !strings.Contains(got.Output, "\nnorix-42\n") {
		t.Errorf("exec: %d %+v", code, got)
	}
	for name, token := range map[string]string{"a member": member, "another organization": stranger} {
		for _, method := range []string{"ExecSandbox", "DestroySandbox"} {
			if code, _ := call(token, method, run[:strings.Index(run, `,"command"`)]+"}"); code != 403 && code != 404 {
				t.Errorf("%s calls %s: %d", name, method, code)
			}
		}
	}
	if containers(id) == "" {
		t.Fatal("the sandbox has no container")
	}
	if code, _ := call(owner, "DestroySandbox", `{"id":"`+id+`"}`); code != 200 || containers(id) != "" {
		t.Errorf("destroy: %d, containers left: %q", code, containers(id))
	}
	if _, got := call(owner, "ExecSandbox", run); got.ExitCode != 1 || strings.Contains(got.Output, "norix-42\n") {
		t.Errorf("a destroyed sandbox runs commands: %+v", got)
	}

	code, once := call(owner, "RunSandbox", `{"projectId":"`+project+`","memoryMb":64,"command":["echo","hello"]}`)
	if code != 200 || once.ExitCode != 0 || !strings.Contains(once.Output, "\nhello\n") || containers(once.Sandbox.Id) != "" {
		t.Errorf("run: %d %+v, containers left: %q", code, once, containers(once.Sandbox.Id))
	}
}

func TestSandboxOverTheLimitOfTheTeam(t *testing.T) {
	f := newAPIFixture(t)
	_, owner := f.login(f.org, "owner")
	project, team := f.project("lab")
	_, err := db.SetTeamQuota(f.ctx, f.app, f.org, db.TeamQuota{TeamID: team, MaxMemoryMB: 256})
	f.must(err)
	for method, extra := range map[string]string{"CreateSandbox": `"name":"big"`, "RunSandbox": `"command":["true"]`} {
		code, body := f.call(owner, "SandboxService/"+method, `{"projectId":"`+project+`","memoryMb":512,`+extra+`}`)
		if code != 400 || !strings.Contains(body, "failed_precondition") || !strings.Contains(body, "memory quota") {
			t.Errorf("%s: %d %s", method, code, body)
		}
	}
	items, err := db.ListSandboxes(f.ctx, f.app, f.org, project)
	f.must(err)
	if len(items) != 0 {
		t.Errorf("sandboxes = %+v", items)
	}
}
