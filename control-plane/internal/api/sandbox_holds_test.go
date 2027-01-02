package api

import (
	"strings"
	"testing"
)

// A command that waits can have a password: only who can run commands sees all of it (#795).
func TestWhoSeesAHeldCommand(t *testing.T) {
	f := newAPIFixture(t)
	project, _ := f.project("held")
	var sandbox string
	f.must(f.system.QueryRow(f.ctx, `INSERT INTO sandboxes (organization_id, project_id, name, template, state, ttl_seconds, cpu, memory_mb, egress_mode, expires_at)
		VALUES ($1::uuid, $2::uuid, 'lab', 'blank', 'running', 3600, 1, 64, 'restricted', NOW() + INTERVAL '1 hour') RETURNING id::text`, f.org, project).Scan(&sandbox))
	_, err := f.system.Exec(f.ctx, `INSERT INTO sandbox_holds (organization_id, project_id, sandbox_id, kind, what, mark, until) VALUES ($1::uuid, $2::uuid, $3::uuid, 'command', 'curl -u me:the-password', 'x', NOW() + INTERVAL '1 hour')`, f.org, project, sandbox)
	f.must(err)
	for role, whole := range map[string]bool{"owner": true, "admin": true, "member": false} {
		_, token := f.login(f.org, role)
		if status, answer := f.call(token, "SandboxService/ListSandboxHolds", `{}`); status != 200 || strings.Contains(answer, "the-password") != whole || !strings.Contains(answer, "curl") {
			t.Errorf("%s: %d %s", role, status, answer)
		}
	}
}
