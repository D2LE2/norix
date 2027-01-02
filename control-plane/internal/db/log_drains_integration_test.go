package db_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestLogDrains(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	one := func(query string, args ...any) (id string) {
		t.Helper()
		if err := pools.admin.QueryRow(ctx, query, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	stamp := time.Now().Format("150405.000000") + "@example.com"
	type tenant struct{ org, project, app, node string }
	seed := func(name string) (s tenant) {
		s.org, _ = seedTenant(t, ctx, pools.admin, "Drains "+name, "drains-"+name+stamp)
		s.project = one(`INSERT INTO projects (organization_id, name) VALUES ($1::uuid, 'shop') RETURNING id::text`, s.org)
		environment := one(`INSERT INTO environments (organization_id, project_id, name, slug) VALUES ($1::uuid, $2::uuid, 'Production', 'production') RETURNING id::text`, s.org, s.project)
		s.app = one(`INSERT INTO workloads (organization_id, project_id, environment_id, name, runtime, image_or_source) VALUES ($1::uuid, $2::uuid, $3::uuid, 'web', 'container', 'nginx') RETURNING id::text`, s.org, s.project, environment)
		s.node = one(`INSERT INTO nodes (organization_id, name, token_hash, status, docker_socket) VALUES ($1::uuid, 'n1', decode(md5($2), 'hex'), 'online', TRUE) RETURNING id::text`, s.org, name+stamp)
		one(`INSERT INTO workload_replicas (organization_id, workload_id, replica_index, assigned_node_id) VALUES ($1::uuid, $2::uuid, 0, $3::uuid) RETURNING id::text`, s.org, s.app, s.node)
		return s
	}
	a, b := seed("a"), seed("b")
	actor := db.AuditActor{Email: "drains@example.com"}
	config := func(address string) db.LogDrainConfig {
		return db.LogDrainConfig{Address: address, Headers: map[string]string{"Authorization": "Bearer s3cret"}}
	}

	saved, secret, err := db.SaveLogDrain(ctx, pools.app, a.org, db.LogDrain{
		Name: "loki", Kind: "http", Logs: true, Enabled: true, Config: config("https://203.0.113.5/in?key=hidden"),
	}, false, actor)
	if err != nil || secret == "" || saved.Target != "https://203.0.113.5" {
		t.Fatalf("saved %+v, secret %q, %v", saved, secret, err)
	}
	var stored string
	if err := pools.admin.QueryRow(ctx, `SELECT row_to_json(d)::text || encode(config_ciphertext, 'escape') FROM log_drains d WHERE id::text = $1`, saved.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	for _, hidden := range []string{"s3cret", "key=hidden", secret} {
		if strings.Contains(stored, hidden) {
			t.Errorf("%q is saved in clear text", hidden)
		}
	}

	// Without an address: the one before, with its key.
	saved.Name, saved.Config = "loki 2", db.LogDrainConfig{}
	if _, again, err := db.SaveLogDrain(ctx, pools.app, a.org, saved, false, actor); err != nil || again != "" {
		t.Fatalf("secret %q, %v", again, err)
	}
	drains, apps, err := db.LogDrainsOfNode(ctx, pools.app, a.org, a.node)
	if err != nil || len(drains) != 1 || drains[0].Config.SigningSecret != secret || drains[0].Config.Headers["Authorization"] != "Bearer s3cret" {
		t.Fatalf("the node gets %+v, %v", drains, err)
	}
	if len(apps) != 1 || apps[0].Name != "web" || apps[0].ProjectName != "shop" || apps[0].EnvironmentName != "Production" {
		t.Fatalf("apps = %+v", apps)
	}

	// Another organization.
	if list, err := db.ListLogDrains(ctx, pools.app, b.org, ""); err != nil || len(list) != 0 {
		t.Fatalf("the other organization sees %v, %v", list, err)
	}
	if drains, _, err := db.LogDrainsOfNode(ctx, pools.app, b.org, b.node); err != nil || len(drains) != 0 {
		t.Fatalf("the node of the other organization gets %v, %v", drains, err)
	}
	if found, err := db.HasLogDrains(ctx, pools.app, b.org); err != nil || found {
		t.Fatalf("found = %v, %v", found, err)
	}
	stolen := saved
	stolen.Config = config("https://203.0.113.9")
	if _, _, err := db.SaveLogDrain(ctx, pools.app, b.org, stolen, false, actor); !errors.Is(err, db.ErrLogDrainNotFound) {
		t.Fatalf("the other organization changed it: %v", err)
	}
	if err := db.DeleteLogDrain(ctx, pools.app, b.org, saved.ID, actor); !errors.Is(err, db.ErrLogDrainNotFound) {
		t.Fatalf("the other organization deleted it: %v", err)
	}
	for _, foreign := range []db.LogDrain{{ProjectID: a.project}, {ProjectID: b.project, WorkloadID: a.app}} {
		foreign.Name, foreign.Kind, foreign.Logs, foreign.Config = "x", "otlp", true, config("https://203.0.113.9")
		if _, _, err := db.SaveLogDrain(ctx, pools.app, b.org, foreign, false, actor); !errors.Is(err, db.ErrLogDrainNotFound) {
			t.Fatalf("a drain on what belongs to another organization: %v", err)
		}
	}
	if err := db.ReportLogDrains(ctx, pools.app, b.org, b.node, map[string]db.LogDrainNode{saved.ID: {Sent: 99}}); err != nil {
		t.Fatal(err)
	}

	// The reports add up.
	for range 2 {
		if err := db.ReportLogDrains(ctx, pools.app, a.org, a.node, map[string]db.LogDrainNode{saved.ID: {Sent: 5, Dropped: 1, LastError: "boom"}}); err != nil {
			t.Fatal(err)
		}
	}
	list, err := db.ListLogDrains(ctx, pools.app, a.org, a.project)
	if err != nil || len(list) != 1 || len(list[0].Nodes) != 1 {
		t.Fatalf("%+v, %v", list, err)
	}
	if n := list[0].Nodes[0]; n.Sent != 10 || n.Dropped != 2 || n.LastError != "boom" || n.NodeName != "n1" {
		t.Fatalf("node = %+v", n)
	}

	// The traces: only the apps of the project, and the ones of the app win.
	if _, _, err := db.SaveLogDrain(ctx, pools.app, a.org, db.LogDrain{
		Name: "traces", Kind: "otlp", ProjectID: a.project, Traces: true, Enabled: true, Config: config("https://203.0.113.7/otlp/"),
	}, false, actor); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		own  map[string]string
		want string
	}{
		{nil, "https://203.0.113.7/otlp/v1/traces"},
		{map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": "http://mine:4318"}, ""},
	} {
		tx, err := pools.app.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.WithTenant(ctx, tx, a.org); err != nil {
			t.Fatal(err)
		}
		env, err := db.ResolveWorkloadEnv(ctx, tx, db.ResolveWorkloadEnvInput{OrganizationID: a.org, ProjectID: a.project, WorkloadID: a.app, WorkloadEnv: test.own})
		if err != nil || env["OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"] != test.want {
			t.Fatalf("env = %v, %v", env, err)
		}
		if test.want != "" && env["OTEL_EXPORTER_OTLP_TRACES_HEADERS"] != "Authorization=Bearer%20s3cret" {
			t.Fatalf("headers = %q", env["OTEL_EXPORTER_OTLP_TRACES_HEADERS"])
		}
		_ = tx.Rollback(ctx)
	}
	// A version of the app does not keep them: after a rollback they would be of the app for ever.
	app, err := db.GetWorkload(ctx, pools.app, a.org, a.app)
	if err != nil || app.Environment["OTEL_EXPORTER_OTLP_TRACES_HEADERS"] == "" {
		t.Fatalf("the app has %v, %v", app.Environment, err)
	}
	app.Environment["OWN"] = "1"
	release, err := db.RecordWorkloadRelease(ctx, pools.app, a.org, app, "", "deploy")
	if err != nil || len(release.Environment) != 1 || release.Environment["OWN"] != "1" {
		t.Fatalf("the version keeps %v, %v", release.Environment, err)
	}
	// The sandboxes: only for who asks for them, and also one that ended a moment ago.
	one(`INSERT INTO sandboxes (organization_id, project_id, name, expires_at, node_id, state) VALUES ($1::uuid, $2::uuid, 'lab', NOW(), $3::uuid, 'deleted') RETURNING id::text`, a.org, a.project, a.node)
	one(`INSERT INTO sandboxes (organization_id, project_id, name, expires_at, node_id, state, updated_at) VALUES ($1::uuid, $2::uuid, 'old', NOW(), $3::uuid, 'deleted', NOW() - INTERVAL '1 hour') RETURNING id::text`, a.org, a.project, a.node)
	if _, err := pools.admin.Exec(ctx, `DELETE FROM workload_replicas WHERE workload_id = $1::uuid`, a.app); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.SaveLogDrain(ctx, pools.app, a.org, db.LogDrain{
		Name: "sandboxes", Kind: "syslog", Sandboxes: true, Enabled: true, Config: db.LogDrainConfig{Address: "203.0.113.7:6514"},
	}, false, actor); err != nil {
		t.Fatal(err)
	}
	drains, apps, err = db.LogDrainsOfNode(ctx, pools.app, a.org, a.node)
	if err != nil || len(drains) != 1 || !drains[0].Sandboxes || len(apps) != 1 || apps[0].Name != "lab" || !apps[0].Sandbox {
		t.Fatalf("a node with only sandboxes gets %+v, %+v, %v", drains, apps, err)
	}
	if _, _, err := db.SaveLogDrain(ctx, pools.app, a.org, db.LogDrain{
		Name: "what they do", Kind: "otlp", SandboxTraces: true, Enabled: true, Config: db.LogDrainConfig{Address: "https://203.0.113.7"},
	}, false, actor); err != nil {
		t.Fatal(err)
	}
	drains, _, err = db.LogDrainsOfNode(ctx, pools.app, a.org, a.node)
	if err != nil || len(drains) != 2 || !drains[1].SandboxTraces || drains[1].Sandboxes {
		t.Fatalf("with the traces of its sandboxes, it gets %+v, %v", drains, err)
	}
	// A drain of only traces asks nothing of the nodes.
	drains, _, err = db.LogDrainsOfNode(ctx, pools.app, a.org, a.node)
	if err != nil || slices.ContainsFunc(drains, func(d db.LogDrain) bool { return d.Name == "traces" }) {
		t.Fatalf("%+v, %v", drains, err)
	}
}

func TestLogDrainRefuses(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	org, _ := seedTenant(t, ctx, pools.admin, "Drains bad", "drains-bad"+time.Now().Format("150405.000000")+"@example.com")
	good := db.LogDrain{Name: "x", Kind: "http", Logs: true}
	for name, change := range map[string]func(*db.LogDrain, *db.LogDrainConfig){
		"no name":                func(d *db.LogDrain, _ *db.LogDrainConfig) { d.Name = " " },
		"nothing to send":        func(d *db.LogDrain, _ *db.LogDrainConfig) { d.Logs = false },
		"metrics by http":        func(d *db.LogDrain, _ *db.LogDrainConfig) { d.Metrics = true },
		"traces of all":          func(d *db.LogDrain, _ *db.LogDrainConfig) { d.Kind, d.Traces = "otlp", true },
		"sandbox traces by http": func(d *db.LogDrain, _ *db.LogDrainConfig) { d.SandboxTraces = true },
		"sandbox traces of an app": func(d *db.LogDrain, _ *db.LogDrainConfig) {
			d.Kind, d.SandboxTraces, d.ProjectID, d.WorkloadID = "otlp", true, org, org
		},
		"sandboxes of an app": func(d *db.LogDrain, _ *db.LogDrainConfig) {
			d.Sandboxes, d.ProjectID, d.WorkloadID = true, org, org
		},
		"this machine":        func(_ *db.LogDrain, c *db.LogDrainConfig) { c.Address = "http://127.0.0.1:9200" },
		"private network":     func(_ *db.LogDrain, c *db.LogDrainConfig) { c.Address = "http://10.0.0.4" },
		"cloud metadata":      func(_ *db.LogDrain, c *db.LogDrainConfig) { c.Address = "http://169.254.169.254/latest" },
		"password in the URL": func(_ *db.LogDrain, c *db.LogDrainConfig) { c.Address = "https://a:b@203.0.113.5" },
		"another scheme":      func(_ *db.LogDrain, c *db.LogDrainConfig) { c.Address = "file:///etc/passwd" },
		"syslog with a path":  func(d *db.LogDrain, c *db.LogDrainConfig) { d.Kind, c.Address = "syslog", "203.0.113.5:6514/x" },
		"syslog to itself":    func(d *db.LogDrain, c *db.LogDrainConfig) { d.Kind, c.Address = "syslog", "127.0.0.1:6514" },
		"header of the agent": func(_ *db.LogDrain, c *db.LogDrainConfig) { c.Headers = map[string]string{"Host": "x"} },
		"header in two lines": func(_ *db.LogDrain, c *db.LogDrainConfig) { c.Headers = map[string]string{"X": "a\r\nY: b"} },
	} {
		drain, config := good, db.LogDrainConfig{Address: "https://203.0.113.5"}
		change(&drain, &config)
		drain.Config = config
		if _, _, err := db.SaveLogDrain(ctx, pools.app, org, drain, false, db.AuditActor{}); !errors.Is(err, db.ErrLogDrain) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
