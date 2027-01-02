package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

const nothing = "00000000-0000-0000-0000-000000000001"

// #678: for another organization, what exists and what does not exist have the same answer.
func TestAnotherOrganizationLearnsNothing(t *testing.T) {
	f := newAPIFixture(t)
	_, owner := f.login(f.org, "owner")
	_, member := f.login(f.org, "member")
	other := f.newOrg("second")
	_, stranger := f.login(other, "owner")
	project, _ := f.project("shop")
	app, err := db.CreateWorkload(f.ctx, f.app, f.org, db.Workload{ProjectID: project, Name: "web", ImageOrSource: "nginx:1", Runtime: "container",
		MemoryLimitMB: 64, ContainerPort: 80, ReplicaCount: 1, VolumeMounts: []db.VolumeMount{{Name: "data", MountPath: "/data"}}}, db.AuditActor{})
	f.must(err)
	insert := func(sql string, args ...any) (id string) {
		t.Helper()
		f.must(f.system.QueryRow(f.ctx, sql, args...).Scan(&id))
		return id
	}
	database := insert(`INSERT INTO managed_databases (organization_id, project_id, environment_id, name, engine, status)
		SELECT $1::uuid, $2::uuid, id, 'orders', 'postgres', 'ready' FROM environments WHERE project_id = $2::uuid LIMIT 1 RETURNING id::text`, f.org, project)
	channel := insert(`INSERT INTO notification_channels (organization_id, project_id, name, kind, target_ciphertext, target_nonce) VALUES ($1::uuid, $2::uuid, 'c', 'webhook', 'x', 'x') RETURNING id::text`, f.org, project)
	wasm := insert(`INSERT INTO wasm_functions (organization_id, project_id, name, image_ref) VALUES ($1::uuid, $2::uuid, 'f', 'https://example.com/f.wasm') RETURNING id::text`, f.org, project)

	node := insert(`INSERT INTO nodes (organization_id, name, token_hash, status, last_seen_at, disk_total_mb, disk_free_mb)
		VALUES ($1::uuid, 'one', decode(md5(random()::text), 'hex'), 'online', NOW(), 1000, 500) RETURNING id::text`, f.org)
	cleanup := insert(`INSERT INTO image_cleanups (organization_id, node_id, status) VALUES ($1::uuid, $2::uuid, 'done') RETURNING id::text`, f.org, node)

	sandbox := insert(`INSERT INTO sandboxes (organization_id, project_id, name, template, state, ttl_seconds, cpu, memory_mb, egress_mode, expires_at, node_id, tier)
		VALUES ($1::uuid, $2::uuid, 'lab', 'blank', 'running', 3600, 1, 64, 'restricted', NOW() + INTERVAL '1 hour', $3::uuid, 'gvisor') RETURNING id::text`, f.org, project, node)

	snapshot := insert(`INSERT INTO sandbox_snapshots (organization_id, project_id, name, sandbox_id, node_id, state, tier, template, cpu, memory_mb, disk_mb, expires_at)
		VALUES ($1::uuid, $2::uuid, 'copy', $3::uuid, $4::uuid, 'ready', 'gvisor', 'blank', 1, 64, 64, NOW() + INTERVAL '1 hour') RETURNING id::text`, f.org, project, sandbox, node)

	volume := insert(`INSERT INTO sandbox_volumes (organization_id, project_id, name, node_id, tier, size_mb, state)
		VALUES ($1::uuid, $2::uuid, 'data', $3::uuid, 'container', 64, 'ready') RETURNING id::text`, f.org, project, node)

	template := insert(`INSERT INTO sandbox_templates (organization_id, project_id, name, version, state, base) VALUES ($1::uuid, $2::uuid, 'tools', 1, 'ready', 'python') RETURNING id::text`, f.org, project)

	hold := insert(`INSERT INTO sandbox_holds (organization_id, project_id, sandbox_id, kind, what, mark, until) VALUES ($1::uuid, $2::uuid, $3::uuid, 'address', 'a.test', 'x', NOW() + INTERVAL '1 hour') RETURNING id::text`, f.org, project, sandbox)
	session := insert(`INSERT INTO sandbox_sessions (organization_id, project_id, name, max_sandboxes, expires_at) VALUES ($1::uuid, $2::uuid, 'team', 5, NOW() + INTERVAL '1 hour') RETURNING id::text`, f.org, project)
	batch := insert(`INSERT INTO sandbox_batches (organization_id, project_id, name, template, command, max_concurrency, attempts, timeout_seconds, artifacts, sandbox_ciphertext, sandbox_nonce)
		VALUES ($1::uuid, $2::uuid, 'evals', 'blank', '{true}', 1, 1, 60, '{}', 'x', 'x') RETURNING id::text`, f.org, project)
	trigger := insert(`INSERT INTO sandbox_triggers (organization_id, project_id, batch_id, name, kind, variables, events) VALUES ($1::uuid, $2::uuid, $3::uuid, 'daily', 'cron', '{}', '{}') RETURNING id::text`, f.org, project, batch)
	checkpoint := insert(`INSERT INTO sandbox_snapshots (organization_id, project_id, name, sandbox_id, node_id, state, tier, template, cpu, memory_mb, disk_mb, expires_at, checkpoint)
		VALUES ($1::uuid, $2::uuid, 'point', $3::uuid, $4::uuid, 'ready', 'gvisor', 'blank', 1, 64, 64, NOW() + INTERVAL '1 hour', TRUE) RETURNING id::text`, f.org, project, sandbox, node)
	recording := insert(`INSERT INTO sandbox_recordings (id, organization_id, project_id, sandbox_id, sandbox_name, node_id, terminal, command, started_at)
		VALUES (gen_random_uuid(), $1::uuid, $2::uuid, $3::uuid, 'lab', $4::uuid, FALSE, 'true', NOW()) RETURNING id::text`, f.org, project, sandbox, node)
	model := insert(`INSERT INTO sandbox_models (organization_id, name, provider, address, key_ciphertext, key_nonce) VALUES ($1::uuid, 'm', 'openai', 'https://api.openai.com/v1', 'x', 'x') RETURNING id::text`, f.org)

	for _, c := range []struct{ procedure, body, id string }{
		{"AgentService/CleanNodeImages", `{"nodeId":"ID","listOnly":true}`, node},
		{"AgentService/SetNodeImageCleanup", `{"nodeId":"ID","automatic":true}`, node},
		{"AgentService/GetNodeImageCleanup", `{"id":"ID"}`, cleanup},
		{"AgentService/ListNodeImageCleanups", `{"nodeId":"ID"}`, node},
		{"WorkloadService/DuplicateWorkload", `{"id":"ID","environmentId":"` + app.EnvironmentID + `","name":"copy"}`, app.ID},
		{"WorkloadService/ListWorkloadVolumeBackups", `{"workloadId":"ID"}`, app.ID},
		{"WorkloadService/SetWorkloadVolumeBackups", `{"workloadId":"ID","volumeName":"data","schedule":"0 3 * * *","keep":3}`, app.ID},
		{"WorkloadService/RestoreWorkloadVolume", `{"workloadId":"ID","volumeName":"data","backupId":"` + nothing + `","confirm":true}`, app.ID},
		{"WorkloadService/DeleteWorkloadVolumeBackup", `{"workloadId":"ID","backupId":"` + nothing + `"}`, app.ID},
		{"DatabaseService/SetManagedDatabaseBackups", `{"id":"ID","schedule":"0 3 * * *","keep":3}`, database},
		{"DatabaseService/SetManagedDatabaseMemory", `{"id":"ID","memoryLimitMb":"512"}`, database},
		{"DatabaseService/DeleteManagedDatabaseBackup", `{"id":"ID","backupId":"` + nothing + `"}`, database},
		{"ProjectService/TestNotificationChannel", `{"id":"ID"}`, channel},
		{"WasmService/DeleteWasmFunction", `{"id":"ID"}`, wasm},
		{"SandboxService/GetSandbox", `{"id":"ID"}`, sandbox},
		{"SandboxService/ExecSandbox", `{"id":"ID","command":["true"]}`, sandbox},
		{"SandboxService/StartSandbox", `{"id":"ID"}`, sandbox},
		{"SandboxService/StopSandbox", `{"id":"ID"}`, sandbox},
		{"SandboxService/ExtendSandbox", `{"id":"ID","ttlSeconds":60}`, sandbox},
		{"SandboxService/SetSandboxEgress", `{"id":"ID","egressMode":"open"}`, sandbox},
		{"SandboxService/SetSandboxCredentials", `{"id":"ID","credentials":[{"host":"a.example.com","value":"x"}]}`, sandbox},
		{"SandboxService/StatSandboxFile", `{"id":"ID","path":"/etc"}`, sandbox},
		{"SandboxService/MakeSandboxDir", `{"id":"ID","path":"/x"}`, sandbox},
		{"SandboxService/DeleteSandboxFile", `{"id":"ID","path":"/x"}`, sandbox},
		{"SandboxService/ExposeSandboxPort", `{"id":"ID","port":80}`, sandbox},
		{"SandboxService/CloseSandboxPort", `{"id":"ID","port":80}`, sandbox},
		{"SandboxService/CheckSandboxPort", `{"id":"ID","port":80}`, sandbox},
		{"SandboxService/ListSandboxEvents", `{"id":"ID"}`, sandbox},
		{"SandboxService/ListSandboxDestinations", `{"id":"ID"}`, sandbox},
		{"SandboxService/GetSandboxMetrics", `{"id":"ID"}`, sandbox},
		{"SandboxService/ListSandboxUsage", `{"projectId":"ID"}`, project},
		{"SandboxService/SnapshotSandbox", `{"id":"ID","name":"mine"}`, sandbox},
		{"SandboxService/PauseSandbox", `{"id":"ID"}`, sandbox},
		{"SandboxService/ForkSandbox", `{"id":"ID"}`, sandbox},
		{"SandboxService/DeleteSandboxSnapshot", `{"id":"ID"}`, snapshot},
		{"SandboxService/CreateSandbox", `{"projectId":"` + project + `","name":"x","snapshotId":"ID"}`, snapshot},
		{"SandboxService/DeleteSandboxVolume", `{"id":"ID"}`, volume},
		{"SandboxService/CreateSandboxVolume", `{"projectId":"ID","name":"mine"}`, project},
		{"SandboxService/GetSandboxTemplate", `{"id":"ID"}`, template},
		{"SandboxService/BuildSandboxTemplate", `{"projectId":"ID","name":"mine"}`, project},
		{"SandboxService/DeleteSandboxTemplate", `{"projectId":"ID","name":"tools"}`, project},
		{"SandboxService/SetSandboxPool", `{"pool":{"projectId":"ID","size":1}}`, project},
		{"SandboxService/StartSandboxProcess", `{"id":"ID","command":["true"]}`, sandbox},
		{"SandboxService/SignalSandboxProcess", `{"id":"ID","processId":"x"}`, sandbox},
		{"SandboxService/ListSandboxProcesses", `{"id":"ID"}`, sandbox},
		{"SandboxService/AnswerSandboxHold", `{"id":"ID","approve":true}`, hold},
		{"SandboxService/ListSandboxSessions", `{"projectId":"ID"}`, project},
		{"SandboxService/CreateSandboxSession", `{"projectId":"ID","name":"mine"}`, project},
		{"SandboxService/CreateSandbox", `{"projectId":"` + project + `","name":"x","sessionId":"ID"}`, session},
		{"SandboxService/ExtendSandboxSession", `{"id":"ID","ttlSeconds":600}`, session},
		{"SandboxService/DeleteSandboxSession", `{"id":"ID"}`, session},
		{"SandboxService/CreateSandboxBatch", `{"name":"x","sandbox":{"projectId":"ID"},"command":["true"],"items":[{}]}`, project},
		{"SandboxService/ListSandboxBatches", `{"projectId":"ID"}`, project},
		{"SandboxService/GetSandboxBatch", `{"id":"ID"}`, batch},
		{"SandboxService/ListSandboxRuns", `{"batchId":"ID"}`, batch},
		{"SandboxService/CancelSandboxBatch", `{"id":"ID"}`, batch},
		{"SandboxService/DeleteSandboxBatch", `{"id":"ID"}`, batch},
		{"SandboxService/CreateSandboxTrigger", `{"name":"x","sandbox":{"projectId":"ID"},"command":["true"],"webhook":{}}`, project},
		{"SandboxService/ListSandboxTriggers", `{"projectId":"ID"}`, project},
		{"SandboxService/ListSandboxRuns", `{"triggerId":"ID"}`, trigger},
		{"SandboxService/PauseSandboxTrigger", `{"id":"ID","paused":true}`, trigger},
		{"SandboxService/RenewSandboxTriggerSecrets", `{"id":"ID"}`, trigger},
		{"SandboxService/FireSandboxTrigger", `{"id":"ID"}`, trigger},
		{"SandboxService/DeleteSandboxTrigger", `{"id":"ID"}`, trigger},
		{"SandboxService/OpenSandboxKit", `{"id":"ID"}`, sandbox},
		{"SandboxService/CloseSandboxKit", `{"id":"ID"}`, sandbox},
		{"SandboxService/GetSandboxScreen", `{"id":"ID"}`, sandbox},
		{"SandboxService/SendSandboxInput", `{"id":"ID","actions":[{"kind":"wait","milliseconds":1}]}`, sandbox},
		{"SandboxService/GetSandboxDiff", `{"id":"ID"}`, sandbox},
		{"SandboxService/OpenSandboxPullRequest", `{"id":"ID","title":"x"}`, sandbox},
		{"SandboxService/RunSandboxCode", `{"id":"ID","code":"1"}`, sandbox},
		{"SandboxService/CreateSandboxCheckpoint", `{"id":"ID"}`, sandbox},
		{"SandboxService/ListSandboxCheckpoints", `{"id":"ID"}`, sandbox},
		{"SandboxService/RestoreSandboxCheckpoint", `{"id":"ID"}`, sandbox},
		{"SandboxService/DeleteSandboxCheckpoint", `{"id":"ID"}`, checkpoint},
		{"SandboxService/ListSandboxRecordings", `{"sandboxId":"ID"}`, sandbox},
		{"SandboxService/ListSandboxRecordings", `{"after":"ID"}`, recording},
		{"SandboxService/GetSandboxRecording", `{"id":"ID"}`, recording},
		{"SandboxService/DeleteSandboxRecording", `{"id":"ID"}`, recording},
		{"SandboxService/ListSandboxHolds", `{"sandboxId":"ID"}`, sandbox},
		{"SandboxService/ChangeSandboxModel", `{"id":"ID","name":"mine"}`, model},
		{"SandboxService/SetSandboxModelBudget", `{"modelId":"ID","budget":{"scope":"sandbox","unit":"tokens","period":"day","limit":5}}`, model},
		{"SandboxService/SetSandboxModelPrices", `{"modelId":"ID"}`, model},
		{"SandboxService/ListSandboxModelUsage", `{"modelId":"ID"}`, model},
		{"SandboxService/CreateSandbox", `{"projectId":"` + project + `","name":"x","modelId":"ID"}`, model},
		{"SandboxService/DisconnectSandboxModel", `{"id":"ID"}`, model},
		{"SandboxService/DestroySandbox", `{"id":"ID"}`, sandbox},
	} {
		status, real := f.call(stranger, c.procedure, strings.Replace(c.body, "ID", c.id, 1))
		missing, invented := f.call(stranger, c.procedure, strings.Replace(c.body, "ID", nothing, 1))
		if strings.Contains(c.procedure, "/List") && status == http.StatusOK {
			if real != invented {
				t.Errorf("%s: %s and %s", c.procedure, real, invented)
			}
			continue
		}
		if status == http.StatusOK || status >= 500 || status != missing || strings.ReplaceAll(real, c.id, nothing) != invented {
			t.Errorf("%s: %d %s, and of nothing: %d %s", c.procedure, status, real, missing, invented)
		}
		if status, body := f.call(member, c.procedure, strings.Replace(c.body, "ID", c.id, 1)); !strings.Contains(c.procedure, "/List") && !strings.Contains(c.procedure, "/Get") && status != http.StatusForbidden {
			t.Errorf("%s of a member: %d %s", c.procedure, status, body)
		}
	}
	// Files and terminals, over HTTP.
	sandboxes := http.NewServeMux()
	sandboxes.HandleFunc("GET /api/sandboxes/{sandboxID}/files", SandboxFileHandler(f.app, f.system))
	sandboxes.HandleFunc("GET /api/sandboxes/{sandboxID}/terminal", SandboxTerminalHandler(f.app, f.system))
	for _, c := range []struct {
		token, id string
		want      int
	}{{stranger, sandbox, 404}, {stranger, nothing, 404}, {member, sandbox, 403}, {"", sandbox, 401}, {owner, sandbox, 503}} { // The node is not connected.
		for _, what := range []string{"/files?path=/etc/passwd", "/terminal"} {
			request := httptest.NewRequest(http.MethodGet, "/api/sandboxes/"+c.id+what, nil)
			request.Header.Set("Authorization", "Bearer "+c.token)
			response := httptest.NewRecorder()
			sandboxes.ServeHTTP(response, request)
			if response.Code != c.want {
				t.Errorf("%s: %d %s, want %d", what, response.Code, response.Body, c.want)
			}
		}
	}
	if err := db.DeleteNode(f.ctx, f.app, f.org, node, db.AuditActor{}); err == nil || !strings.Contains(err.Error(), "sandbox lab") {
		t.Errorf("a node with a sandbox can be removed: %v", err)
	}
	// An environment of another organization, for an app of its own.
	theirs, err := db.CreateProject(f.ctx, f.app, other, "theirs", db.AuditActor{})
	f.must(err)
	environments, err := db.ListEnvironments(f.ctx, f.app, other, theirs.ID)
	f.must(err)
	if status, body := f.call(owner, "WorkloadService/DuplicateWorkload", `{"id":"`+app.ID+`","environmentId":"`+environments[0].ID+`","name":"copy"}`); status == http.StatusOK || status >= 500 {
		t.Errorf("a copy in another organization: %d %s", status, body)
	}

	// The people, over HTTP.
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /api/people/{userID}", ChangeRoleHandler(f.app, f.system))
	mux.HandleFunc("DELETE /api/people/{userID}", RemovePersonHandler(f.app, f.system))
	person := insert(`SELECT id::text FROM users WHERE organization_id = $1::uuid AND role = 'member'`, f.org)
	ask := func(method, id string) (int, string) {
		request := httptest.NewRequest(method, "/api/people/"+id, strings.NewReader(`{"role":"admin"}`))
		request.Header.Set("Authorization", "Bearer "+stranger)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		return response.Code, response.Body.String()
	}
	for _, method := range []string{"PUT", "DELETE"} {
		status, real := ask(method, person)
		missing, invented := ask(method, nothing)
		if status != http.StatusNotFound || status != missing || real != invented {
			t.Errorf("%s a person: %d %s, and nobody: %d %s", method, status, real, missing, invented)
		}
	}
}

// #678: a node cannot touch what another node of the same organization is doing.
func TestANodeOnlyReachesItsOwnWork(t *testing.T) {
	f := newAPIFixture(t)
	_, owner := f.login(f.org, "owner")
	enroll := func(name string) (id, token string) {
		var join, node struct{ Token, NodeID, NodeToken string }
		_, body := f.call(owner, "AgentService/CreateJoinToken", `{"nodeName":"`+name+`","ttlSeconds":600}`)
		f.must(json.Unmarshal([]byte(body), &join))
		status, body := f.call("", "AgentService/EnrollNode", `{"joinToken":"`+join.Token+`","nodeName":"`+name+`","capabilities":{"dockerSocket":true,"memoryTotalMb":8000}}`)
		if status != http.StatusOK {
			t.Fatalf("enroll: %d %s", status, body)
		}
		f.must(json.Unmarshal([]byte(body), &node))
		return node.NodeID, node.NodeToken
	}
	first, _ := enroll("one")
	second, intruder := enroll("two")
	project, _ := f.project("shop")
	var job, run, operation, cleanup string
	f.must(f.system.QueryRow(f.ctx, `INSERT INTO image_cleanups (organization_id, node_id) VALUES ($1::uuid, $2::uuid) RETURNING id::text`, f.org, first).Scan(&cleanup))
	f.must(f.system.QueryRow(f.ctx, `INSERT INTO scheduled_jobs (organization_id, project_id, environment_id, name, image, command, schedule, time_zone)
		SELECT $1::uuid, $2::uuid, id, 'night', 'alpine', 'date', '0 3 * * *', 'UTC' FROM environments WHERE project_id = $2::uuid LIMIT 1 RETURNING id::text`, f.org, project).Scan(&job))
	f.must(f.system.QueryRow(f.ctx, `INSERT INTO job_runs (organization_id, job_id, node_id, status) VALUES ($1::uuid, $2::uuid, $3::uuid, 'running') RETURNING id::text`, f.org, job, first).Scan(&run))
	app, err := db.CreateWorkload(f.ctx, f.app, f.org, db.Workload{ProjectID: project, Name: "web", ImageOrSource: "nginx:1", Runtime: "container",
		MemoryLimitMB: 64, ContainerPort: 80, ReplicaCount: 1}, db.AuditActor{})
	f.must(err)
	f.must(f.system.QueryRow(f.ctx, `INSERT INTO volume_operations (organization_id, workload_id, node_id, volume, kind, status)
		VALUES ($1::uuid, $2::uuid, $3::uuid, 'data', 'backup', 'running') RETURNING id::text`, f.org, app.ID, first).Scan(&operation))

	for _, c := range []struct{ procedure, body string }{
		{"AgentService/ReportJobRun", `{"runId":"` + run + `","attempt":1,"status":"succeeded"}`},
		{"AgentService/ReportVolumeOperation", `{"nodeId":"` + second + `","operationId":"` + operation + `","status":"done"}`},
		{"AgentService/VolumeUploadPart", `{"nodeId":"` + second + `","operationId":"` + operation + `","part":1}`},
		{"AgentService/ReportImageCleanup", `{"nodeId":"` + second + `","id":"` + cleanup + `"}`},
		{"AgentService/GitToken", `{"buildId":"` + nothing + `"}`},
	} {
		status, body := f.call(intruder, c.procedure, c.body)
		if status >= 500 || strings.Contains(body, "http") {
			t.Errorf("%s: %d %s", c.procedure, status, body)
		}
		// Its credential says which node it is, and not what it writes.
		if status, body := f.call(intruder, c.procedure, strings.Replace(c.body, second, first, 1)); status >= 500 || strings.Contains(body, "http") {
			t.Errorf("%s with the id of the other node: %d %s", c.procedure, status, body)
		}
	}
	var runStatus, operationStatus, cleanupStatus string
	f.must(f.system.QueryRow(f.ctx, `SELECT (SELECT status FROM job_runs WHERE id = $1::uuid), (SELECT status FROM volume_operations WHERE id = $2::uuid),
		(SELECT status FROM image_cleanups WHERE id = $3::uuid)`, run, operation, cleanup).Scan(&runStatus, &operationStatus, &cleanupStatus))
	// What a person can do, a node cannot, and the other way round.
	if status, body := f.call(owner, "AgentService/ImagesToKeep", `{}`); status != http.StatusUnauthorized {
		t.Errorf("a person asks what to keep: %d %s", status, body)
	}
	if status, body := f.call(intruder, "AgentService/CleanNodeImages", `{"nodeId":"`+first+`","listOnly":true}`); status != http.StatusUnauthorized {
		t.Errorf("a node orders a cleanup: %d %s", status, body)
	}
	if status, body := f.call(intruder, "AgentService/ImagesToKeep", `{}`); status != http.StatusOK || !strings.Contains(body, "nginx:1") || strings.Contains(body, `"automatic"`) {
		t.Errorf("what to keep: %d %s", status, body)
	}
	// Off until somebody turns it on, and only on that node.
	if status, body := f.call(owner, "AgentService/SetNodeImageCleanup", `{"nodeId":"`+second+`","automatic":true}`); status != http.StatusOK || !strings.Contains(body, `"automaticImageCleanup":true`) {
		t.Errorf("turn it on: %d %s", status, body)
	}
	if _, body := f.call(intruder, "AgentService/ImagesToKeep", `{}`); !strings.Contains(body, `"automatic":true`) {
		t.Errorf("it is on, and the node does not know: %s", body)
	}
	if runStatus != "running" || operationStatus != "running" || cleanupStatus != "pending" {
		t.Errorf("the work of the other node: job %s, backup %s", runStatus, operationStatus)
	}
}
