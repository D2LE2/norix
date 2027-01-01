package db_test

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestSandboxActivity(t *testing.T) {
	ctx, pools := openRuntimePools(t)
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
	type tenant struct{ org, project, node, sandbox string }
	seed := func(name string) (s tenant) {
		s.org, _ = seedTenant(t, ctx, pools.admin, "Activity "+name, "activity-"+name+stamp+"@example.com")
		s.project = one(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'shop') RETURNING id::text`, s.org)
		s.node = one(`INSERT INTO nodes (organization_id, name, token_hash, status, docker_socket) VALUES ($1::uuid, 'n1', decode(md5($2), 'hex'), 'online', TRUE) RETURNING id::text`, s.org, name+stamp)
		s.sandbox = one(`INSERT INTO sandboxes (organization_id, project_id, name, template, ttl_seconds, cpu, memory_mb, egress_mode, expires_at, node_id, state, tier)
			VALUES ($1::uuid, $2::uuid, 'lab', 'blank', 600, 2, 128, 'restricted', NOW() + INTERVAL '10 minutes', $3::uuid, 'creating', 'gvisor') RETURNING id::text`, s.org, s.project, s.node)
		return s
	}
	a, b := seed("a"), seed("b")
	must(db.ReportSandbox(ctx, pools.app, a.org, a.node, a.sandbox, 1, "running", ""))

	// Its micro-VM ended by itself: everybody sees it, and it is not a new one (#802).
	must(db.ReportSandbox(ctx, pools.app, a.org, a.node, a.sandbox, 1, db.SandboxRestarting, "its micro-VM ended by itself"))
	must(db.ReportSandbox(ctx, pools.app, a.org, a.node, a.sandbox, 1, "running", "")) // Of before.
	if item, err := db.GetSandbox(ctx, pools.app, a.org, a.sandbox); err != nil || item.State != "creating" || item.Generation != 2 || item.StateMessage != "its micro-VM ended by itself" {
		t.Errorf("one that starts again: %+v %v", item, err)
	}
	must(db.ReportSandbox(ctx, pools.app, a.org, a.node, a.sandbox, 2, "running", ""))
	if item, _ := db.GetSandbox(ctx, pools.app, a.org, a.sandbox); item.State != "running" || item.StateMessage != "" {
		t.Errorf("one that started again: %+v", item)
	}

	save := func(use db.SandboxUse) []string {
		t.Helper()
		stopped, err := db.SaveSandboxUse(ctx, pools.app, a.org, a.node, use)
		must(err)
		return stopped
	}
	sample := func(cpu, sent int64) db.SandboxUse {
		return db.SandboxUse{Samples: []db.SandboxSample{{ID: a.sandbox, CPUUs: cpu, Memory: 100 << 20, Disk: 10 << 20, Sent: sent, Received: 5}, {ID: b.sandbox, CPUUs: 1}}}
	}
	later := func() {
		_, err := pools.admin.Exec(ctx, `UPDATE sandbox_samples SET sampled_at = sampled_at - INTERVAL '20 seconds' WHERE sandbox_id = $1::uuid`, a.sandbox)
		must(err)
	}
	save(sample(1_000_000, 100))
	later()
	save(sample(21_000_000, 300)) // 20 seconds of processor in 20 seconds, of 2 processors.
	now, err := db.SandboxesNow(ctx, pools.app, a.org, a.sandbox)
	if err != nil || len(now) != 1 || now[0].CPUPercent < 45 || now[0].CPUPercent > 55 || now[0].Memory != 100<<20 {
		t.Errorf("now: %+v %v", now, err)
	}
	later()
	save(sample(500_000, 50)) // It started again.
	usage := func(org, by string) []db.SandboxUsage {
		t.Helper()
		usage, err := db.ListSandboxUsage(ctx, pools.app, org, "", time.Now().AddDate(0, 0, -1), time.Now(), by)
		must(err)
		return usage
	}
	for _, by := range []string{"sandbox", "project", "day"} {
		all := usage(a.org, by)
		if len(all) != 1 || all[0].CPUSeconds != 21.5 || all[0].SentBytes != 350 || all[0].RunningSeconds < 39 || all[0].RunningSeconds > 42 || all[0].MemoryMBSeconds < 3900 {
			t.Errorf("by %s: %+v", by, all)
		}
	}
	if all := usage(b.org, ""); len(all) != 0 {
		t.Errorf("a node writes in another organization: %+v", all)
	}

	reached := func(to string, port int32, allowed bool, count int64) db.SandboxReached {
		return db.SandboxReached{ID: a.sandbox, To: to, Port: port, Allowed: allowed, Count: count, Bytes: 10}
	}
	save(db.SandboxUse{Reached: []db.SandboxReached{reached("example.com", 443, true, 2), reached("evil.test", 0, false, 1), reached("bad", 70000, true, 1), {ID: b.sandbox, To: "x", Port: 1, Count: 1}}})
	save(db.SandboxUse{Reached: []db.SandboxReached{reached("example.com", 443, true, 3)}})
	all, err := db.ListSandboxReached(ctx, pools.app, a.org, a.sandbox, false)
	if err != nil || len(all) != 2 || all[0].To != "example.com" || all[0].Count != 5 || all[0].Bytes != 20 {
		t.Errorf("reached: %+v %v", all, err)
	}
	if denied, _ := db.ListSandboxReached(ctx, pools.app, a.org, a.sandbox, true); len(denied) != 1 || denied[0].To != "evil.test" {
		t.Errorf("denied: %+v", denied)
	}

	signal := db.SandboxUse{Signals: []db.SandboxSignal{{ID: a.sandbox, Kind: "scan", Detail: "400 destinations"}}}
	if stopped := save(signal); stopped != nil {
		t.Errorf("the default only watches: %v", stopped)
	}
	actor := db.AuditActor{Email: "activity@example.com"}
	if err := db.SetSandboxLimits(ctx, pools.app, a.org, db.SandboxLimits{Mode: "ban"}, actor); err == nil {
		t.Error("a mode that does not exist")
	}
	must(db.SetSandboxLimits(ctx, pools.app, a.org, db.SandboxLimits{Mode: "stop", Connections: 5}, actor))
	if limits, _ := db.GetSandboxLimits(ctx, pools.app, a.org); !limits.Enforce || limits.Connections != 5 {
		t.Errorf("limits: %+v", limits)
	}
	if limits, _ := db.GetSandboxLimits(ctx, pools.app, b.org); limits.Enforce || limits.Connections != 1000 {
		t.Errorf("the limits of another: %+v", limits)
	}
	if stopped := save(signal); len(stopped) != 1 {
		t.Errorf("stopped: %v", stopped)
	}
	must(db.AddSandboxEvent(ctx, pools.app, a.org, a.sandbox, "command", "python: exit 0"))
	events, err := db.ListSandboxEvents(ctx, pools.app, a.org, a.sandbox, 0, 0)
	must(err)
	var kinds []string
	for _, event := range events {
		kinds = append(kinds, event.Kind)
	}
	if got := strings.Join(kinds, " "); got != "command stopping signal signal running creating running creating" {
		t.Errorf("events: %s", got)
	}
	if older, _ := db.ListSandboxEvents(ctx, pools.app, a.org, a.sandbox, events[3].ID, 1); len(older) != 1 || older[0].Kind != "running" {
		t.Errorf("older events: %+v", older)
	}

	// They stay after the sandbox, and not for ever.
	_, err = pools.admin.Exec(ctx, `DELETE FROM sandboxes WHERE id = $1::uuid`, a.sandbox)
	must(err)
	if events, _ := db.ListSandboxEvents(ctx, pools.app, a.org, a.sandbox, 0, 0); len(events) != 8 {
		t.Errorf("after the sandbox: %+v", events)
	}
	_, err = pools.admin.Exec(ctx, `UPDATE sandbox_events SET created_at = NOW() - INTERVAL '31 days' WHERE sandbox_id = $1::uuid`, a.sandbox)
	must(err)
	must(db.ForgetOldSandboxActivity(ctx, pools.app, a.org))
	if events, _ := db.ListSandboxEvents(ctx, pools.app, a.org, a.sandbox, 0, 0); len(events) != 0 {
		t.Errorf("old events stay: %+v", events)
	}
}

// Many at the same time: no node gets more than it has, and they are spread (#411).
func TestManySandboxesAtOnce(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	one := func(query string, args ...any) (id string) {
		t.Helper()
		if err := pools.admin.QueryRow(ctx, query, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	stamp := time.Now().Format("150405.000000")
	org, _ := seedTenant(t, ctx, pools.admin, "Many", "many-"+stamp+"@example.com")
	project := one(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'shop') RETURNING id::text`, org)
	var nodes []string
	for i := range 3 {
		nodes = append(nodes, one(`INSERT INTO nodes (organization_id, name, token_hash, status, docker_socket, sandbox_tiers, cpu_cores, memory_total_mb, memory_free_mb)
			VALUES ($1::uuid, $2, decode(md5($3), 'hex'), 'online', TRUE, '{container,microvm}', 2, 1300, 1300) RETURNING id::text`, org, fmt.Sprint("n", i), fmt.Sprint(i, stamp)))
	}
	var all sync.WaitGroup
	var mu sync.Mutex
	made, refused := map[string]int{}, 0
	for i := range 40 {
		all.Go(func() {
			item, err := db.CreateSandboxOnNode(ctx, pools.app, org, db.Sandbox{ProjectID: project, Name: fmt.Sprint("s", i), Template: "blank", CPU: 1, MemoryMB: 128, DiskMB: 64,
				TTLSeconds: 600, EgressMode: "restricted", Isolation: "require-microvm"}, nil, nodes)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				refused++
				if !strings.Contains(err.Error(), "has room") {
					t.Error(err)
				}
				return
			}
			made[item.NodeName]++
		})
	}
	all.Wait()
	// 1300 MB have room for 10 of 128.
	if refused != 10 || made["n0"] != 10 || made["n1"] != 10 || made["n2"] != 10 {
		t.Errorf("made %v, refused %d", made, refused)
	}
	t.Setenv("NORIX_SANDBOX_CPU_FACTOR", "1")
	choices, err := db.SandboxPlace(ctx, pools.app, org, db.Sandbox{CPU: 1, MemoryMB: 1, Isolation: "require-microvm"}, nodes)
	if err == nil || len(choices) != 3 || !strings.Contains(choices[0].Reason, "processors") {
		t.Errorf("without processors: %+v %v", choices, err)
	}
}
