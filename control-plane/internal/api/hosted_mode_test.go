package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// Hosted mode, through the API: the panel starts no program for its users (#677).
func TestHostedModeRunsNothingOnThePanel(t *testing.T) {
	f := newAPIFixture(t)
	_, owner := f.login(f.org, "owner")
	project, _ := f.project("hosted")
	t.Setenv(db.HostedModeEnv, "1")
	// Programs that say that they ran.
	bin, ran := t.TempDir(), filepath.Join(t.TempDir(), "ran")
	for _, name := range []string{"docker", "nerdctl", "git", "npm", "railpack", "wasmtime"} {
		f.must(os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\necho "+name+" \"$@\" >>"+ran+"\n"), 0o755))
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))

	var sandbox string
	f.must(f.system.QueryRow(f.ctx, `INSERT INTO sandboxes (organization_id, project_id, name, template, state, ttl_seconds, cpu, memory_mb, egress_mode, expires_at)
		VALUES ($1::uuid, $2::uuid, 'before', 'blank', 'running', 3600, 1, 64, 'restricted', NOW() + INTERVAL '1 hour') RETURNING id::text`, f.org, project).Scan(&sandbox))
	app, err := db.CreateWorkload(f.ctx, f.app, f.org, db.Workload{ProjectID: project, Name: "web", ImageOrSource: "nginx:1",
		Runtime: "container", MemoryLimitMB: 64, ContainerPort: 80, ReplicaCount: 1}, db.AuditActor{})
	f.must(err)
	for _, test := range []struct{ procedure, body, want string }{
		{"SandboxService/CreateSandbox", `{"projectId":"` + project + `","name":"lab"}`, "no node can run sandboxes"},
		{"SandboxService/RunSandbox", `{"projectId":"` + project + `","command":["true"]}`, "no node can run sandboxes"},
		{"SandboxService/ExecSandbox", `{"id":"` + sandbox + `","command":["true"]}`, "sandboxes are off"},
		{"WorkloadService/AnalyzeComposeFromGit", `{"gitUrl":"https://github.com/D2LE2/norix.git"}`, "does not copy repositories"},
		{"WorkloadService/DeployFromGit", `{"workloadId":"` + app.ID + `","gitUrl":"https://github.com/D2LE2/norix.git","containerPort":80}`, "connect one in Nodes"},
		{"DatabaseService/CreateManagedDatabase", `{"projectId":"` + project + `","name":"orders","engine":"MANAGED_DATABASE_ENGINE_POSTGRES"}`, "connect one in Nodes"},
		{"WorkloadService/CreateComposeStack", `{"projectId":"` + project + `","name":"todo","gitUrl":"https://github.com/D2LE2/norix.git"}`, "connect one in Nodes"},
	} {
		code, body := f.call(owner, test.procedure, test.body)
		if code != 400 || !strings.Contains(body, "failed_precondition") || !strings.Contains(body, test.want) {
			t.Errorf("%s: %d %s", test.procedure, code, body)
		}
	}
	if code, body := f.call(owner, "SandboxService/DestroySandbox", `{"id":"`+sandbox+`"}`); code != 200 {
		t.Errorf("a sandbox from before cannot be deleted: %d %s", code, body)
	}
	if code, body := f.call(owner, "AgentService/ListNodes", `{}`); code != 200 || strings.Contains(body, "isLocal") {
		t.Errorf("nodes: %d %s", code, body)
	}
	if out, err := os.ReadFile(ran); err == nil {
		t.Errorf("the panel ran: %s", out)
	}
}
