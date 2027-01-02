//! Runs the real `norix` program against a fake control plane.

use std::path::{Path, PathBuf};
use std::process::{Command, Output};
use std::sync::atomic::{AtomicU32, Ordering};

use httpmock::prelude::*;
use serde_json::{json, Value};

const TOKEN: &str = "norix_pat_secret";

/// A home of its own, so that a test never touches `~/.norix` of the person who runs it.
struct Home(PathBuf);

impl Home {
    fn new() -> Self {
        static NEXT: AtomicU32 = AtomicU32::new(0);
        let dir = std::env::temp_dir().join(format!(
            "norix-cli-test-{}-{}",
            std::process::id(),
            NEXT.fetch_add(1, Ordering::Relaxed)
        ));
        std::fs::create_dir_all(&dir).unwrap();
        Self(dir)
    }

    fn norix(&self, server: &MockServer, args: &[&str]) -> Output {
        Command::new(env!("CARGO_BIN_EXE_norix"))
            .args(args)
            .env_clear()
            .env("HOME", &self.0)
            .env("NORIX_API", server.base_url())
            .output()
            .unwrap()
    }

    fn signed_in(server: &MockServer) -> Self {
        let home = Self::new();
        assert!(home
            .norix(server, &["login", "--token", TOKEN])
            .status
            .success());
        home
    }
}

impl Drop for Home {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.0);
    }
}

fn answers(server: &MockServer, procedure: &str, request: Value, answer: Value) -> usize {
    server
        .mock(|when, then| {
            when.method(POST)
                .path(format!("/api/v1.{procedure}"))
                .header("Authorization", format!("Bearer {TOKEN}"))
                .json_body(request);
            then.status(200).json_body(answer);
        })
        .id()
}

fn hits(server: &MockServer, id: usize) -> usize {
    httpmock::Mock::new(id, server).calls()
}

fn stdout(out: &Output) -> String {
    String::from_utf8_lossy(&out.stdout).into_owned()
}

fn stderr(out: &Output) -> String {
    String::from_utf8_lossy(&out.stderr).into_owned()
}

fn two_nodes(server: &MockServer) {
    answers(
        server,
        "AgentService/ListNodes",
        json!({}),
        json!({"nodes": [
            {"id": "n1", "name": "alpha", "status": "online", "cordoned": true},
            {"id": "n2", "name": "beta", "status": "online"},
            {"id": "n3", "name": "twin", "status": "online"},
            {"id": "n4", "name": "twin", "status": "offline"},
        ]}),
    );
}

#[test]
fn login_keeps_the_token_private_and_the_next_command_uses_it() {
    let server = MockServer::start();
    answers(
        &server,
        "ProjectService/ListProjects",
        json!({}),
        json!({"projects": [{"id": "p1", "name": "shop"}]}),
    );
    let home = Home::new();

    let out = home.norix(&server, &["projects", "list"]);
    assert_eq!(out.status.code(), Some(1));
    assert!(stderr(&out).contains("norix login"), "{}", stderr(&out));

    let out = home.norix(&server, &["login", "--token", TOKEN]);
    assert!(out.status.success());
    assert!(!stdout(&out).contains(TOKEN));
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        let file = home.0.join(".norix/token");
        let mode = std::fs::metadata(file).unwrap().permissions().mode();
        assert_eq!(mode & 0o777, 0o600);
    }

    let out = home.norix(&server, &["projects", "list"]);
    assert_eq!(stdout(&out), "p1\tshop\n");
    let out = home.norix(&server, &["projects", "list", "--output", "json"]);
    let body: Value = serde_json::from_slice(&out.stdout).unwrap();
    assert_eq!(body["projects"][0]["id"], "p1");
}

#[test]
fn an_error_of_the_control_plane_is_a_sentence_and_exit_code_1() {
    let server = MockServer::start();
    server.mock(|when, then| {
        when.path("/api/v1.WorkloadService/StopWorkload");
        then.status(404)
            .json_body(json!({"code": "not_found", "message": "workload not found"}));
    });
    let home = Home::signed_in(&server);
    let out = home.norix(&server, &["stop", "--workload-id", "w1"]);
    assert_eq!(out.status.code(), Some(1));
    assert_eq!(stderr(&out), "error: workload not found (not_found)\n");
}

#[test]
fn deploy_creates_the_app_and_deploys_it() {
    let server = MockServer::start();
    let create = answers(
        &server,
        "WorkloadService/CreateWorkload",
        json!({"workload": {
            "projectId": "p1", "name": "web", "imageOrSource": "nginx:alpine", "containerPort": 80,
            "sourceKind": "image", "replicaCount": 1, "memoryLimitMb": "512", "cpuShares": 1024,
        }}),
        json!({"workload": {"id": "w1"}}),
    );
    let deploy = answers(
        &server,
        "WorkloadService/Deploy",
        json!({"workload": {"id": "w1"}, "containerPort": 0}),
        json!({"deploymentId": "d1", "status": "deploying"}),
    );
    let home = Home::signed_in(&server);
    let args = [
        "deploy",
        "--project",
        "p1",
        "--name",
        "web",
        "--image",
        "nginx:alpine",
    ];
    let out = home.norix(&server, &args);
    assert!(out.status.success(), "{}", stderr(&out));
    assert_eq!((hits(&server, create), hits(&server, deploy)), (1, 1));
}

#[test]
fn rollback_takes_the_previous_release() {
    let server = MockServer::start();
    answers(
        &server,
        "WorkloadService/ListWorkloadReleases",
        json!({"workloadId": "w1", "limit": 20}),
        json!({"releases": [{"id": "r3"}, {"id": "r2"}, {"id": "r1"}]}),
    );
    let rollback = answers(
        &server,
        "WorkloadService/RollbackWorkload",
        json!({"workloadId": "w1", "releaseId": "r2"}),
        json!({}),
    );
    let home = Home::signed_in(&server);
    let out = home.norix(&server, &["rollback", "--workload-id", "w1"]);
    assert!(out.status.success(), "{}", stderr(&out));
    assert_eq!(hits(&server, rollback), 1);
    let out = home.norix(
        &server,
        &["rollback", "--workload-id", "w1", "--previous", "9"],
    );
    assert_eq!(out.status.code(), Some(1));
}

#[test]
fn logs_and_nodes_print_one_line_each() {
    let server = MockServer::start();
    two_nodes(&server);
    answers(
        &server,
        "WorkloadService/GetWorkloadLogs",
        json!({"workloadId": "w1", "tailLines": 2}),
        json!({"lines": ["one", "two"]}),
    );
    let home = Home::signed_in(&server);
    let out = home.norix(&server, &["logs", "--workload-id", "w1", "--tail", "2"]);
    assert_eq!(stdout(&out), "one\ntwo\n");
    let out = home.norix(&server, &["nodes"]);
    assert_eq!(
        stdout(&out).lines().next(),
        Some("n1\talpha\tonline\tcordoned")
    );
}

#[test]
fn a_sandbox_ends_with_the_exit_code_of_its_command() {
    let id = "11111111-2222-3333-4444-555555555555";
    let server = MockServer::start();
    answers(
        &server,
        "SandboxService/ExecSandbox",
        json!({"id": id, "command": ["sh", "-c", "exit 7"], "timeoutSeconds": 60}),
        json!({"output": "bye\n", "exitCode": 7}),
    );
    let home = Home::signed_in(&server);
    let args = ["sandbox", "exec", "--id", id, "--", "sh", "-c", "exit 7"];
    let out = home.norix(&server, &args);
    assert_eq!(
        (out.status.code(), stdout(&out).as_str()),
        (Some(7), "bye\n")
    );
}

#[test]
fn nodes_can_be_cordoned_drained_and_removed() {
    let server = MockServer::start();
    two_nodes(&server);
    let home = Home::signed_in(&server);
    for (command, procedure, request) in [
        (
            "cordon",
            "CordonNode",
            json!({"nodeId": "n2", "cordoned": true}),
        ),
        (
            "uncordon",
            "CordonNode",
            json!({"nodeId": "n2", "cordoned": false}),
        ),
        (
            "undrain",
            "DrainNode",
            json!({"nodeId": "n2", "draining": false}),
        ),
    ] {
        let call = answers(
            &server,
            &format!("AgentService/{procedure}"),
            request,
            json!({"node": {"id": "n2", "name": "beta", "status": "online"}}),
        );
        // By name and by id.
        for node in ["beta", "n2"] {
            let out = home.norix(&server, &["nodes", command, node]);
            assert_eq!(stdout(&out), "n2\tbeta\tonline\n", "{}", stderr(&out));
        }
        assert_eq!(hits(&server, call), 2, "{command}");
    }

    answers(
        &server,
        "AgentService/DrainNode",
        json!({"nodeId": "n2", "draining": true}),
        json!({
            "node": {"id": "n2", "name": "beta", "status": "online", "draining": true, "cordoned": true},
            "warnings": ["still on this node: web"],
        }),
    );
    let out = home.norix(&server, &["nodes", "drain", "beta"]);
    assert_eq!(stdout(&out), "n2\tbeta\tonline\tdraining\n");
    assert_eq!(stderr(&out), "note: still on this node: web\n");

    let destroy = answers(
        &server,
        "AgentService/DrainNode",
        json!({"nodeId": "n2", "draining": true, "destroySandboxes": true}),
        json!({"node": {"id": "n2", "name": "beta", "status": "online", "draining": true}}),
    );
    home.norix(&server, &["nodes", "drain", "beta", "--destroy-sandboxes"]);
    assert_eq!(hits(&server, destroy), 1);

    let delete = answers(
        &server,
        "AgentService/DeleteNode",
        json!({"nodeId": "n2"}),
        json!({}),
    );
    let out = home.norix(&server, &["nodes", "delete", "beta"]);
    assert_eq!((out.status.code(), hits(&server, delete)), (Some(1), 0));
    assert!(stderr(&out).contains("--yes"));
    let out = home.norix(&server, &["nodes", "delete", "beta", "--yes"]);
    assert_eq!(
        (stdout(&out).as_str(), hits(&server, delete)),
        ("Removed beta\n", 1)
    );

    // Never the wrong node.
    for node in ["twin", "gamma"] {
        let out = home.norix(&server, &["nodes", "delete", node, "--yes"]);
        assert_eq!(out.status.code(), Some(1), "{node}");
    }
    assert_eq!(hits(&server, delete), 1);
}

#[test]
fn a_node_shows_its_images_before_it_removes_them() {
    let server = MockServer::start();
    two_nodes(&server);
    let home = Home::signed_in(&server);
    let image = |more: Value| {
        let mut image = json!({"name": "norix/web:0123abcd", "sizeBytes": "120000000"});
        image
            .as_object_mut()
            .unwrap()
            .extend(more.as_object().unwrap().clone());
        image
    };
    let list = answers(
        &server,
        "AgentService/CleanNodeImages",
        json!({"nodeId": "n2", "listOnly": true}),
        json!({"cleanup": {"id": "l1", "status": "pending", "listOnly": true}}),
    );
    answers(
        &server,
        "AgentService/GetNodeImageCleanup",
        json!({"id": "l1"}),
        json!({"cleanup": {"id": "l1", "status": "done", "listOnly": true, "images": [image(json!({}))]}}),
    );
    let clean = answers(
        &server,
        "AgentService/CleanNodeImages",
        json!({"nodeId": "n2", "listId": "l1"}),
        json!({"cleanup": {"id": "c1", "status": "done", "freedBytes": "90000000", "images": [
            image(json!({"removed": true})), image(json!({"error": "a container has it"})),
        ]}}),
    );
    let listed = "norix/web:0123abcd\t120.0 MB\tcan be removed\n1 images, at most 120.0 MB\n";
    let out = home.norix(&server, &["nodes", "clean", "beta", "--dry-run"]);
    assert_eq!((stdout(&out).as_str(), stderr(&out).as_str()), (listed, ""));
    let out = home.norix(&server, &["nodes", "clean", "beta"]);
    assert_eq!(stdout(&out), listed);
    assert!(stderr(&out).contains("--yes"));
    assert_eq!((hits(&server, list), hits(&server, clean)), (2, 0));

    let out = home.norix(&server, &["nodes", "clean", "beta", "--yes"]);
    assert_eq!(
        stdout(&out),
        "norix/web:0123abcd\t120.0 MB\tremoved\nnorix/web:0123abcd\t120.0 MB\tstays: a container has it\nFreed 90.0 MB\n"
    );
    assert_eq!(hits(&server, clean), 1);
    let automatic = answers(
        &server,
        "AgentService/SetNodeImageCleanup",
        json!({"nodeId": "n2", "automatic": true}),
        json!({"node": {"id": "n2", "name": "beta", "status": "online"}}),
    );
    let out = home.norix(&server, &["nodes", "clean", "beta", "--automatic", "on"]);
    assert!(out.status.success(), "{}", stderr(&out));
    assert_eq!((hits(&server, automatic), hits(&server, clean)), (1, 1));
    let out = home.norix(&server, &["nodes", "clean", "twin", "--yes"]);
    assert_eq!(out.status.code(), Some(1));
}

#[test]
fn volumes_are_backed_up_and_restored() {
    let server = MockServer::start();
    let home = Home::signed_in(&server);
    let volume = |args: &[&str]| {
        let mut all = vec!["volume", args[0], "--workload-id", "w1"];
        all.extend(&args[1..]);
        home.norix(&server, &all)
    };
    answers(
        &server,
        "WorkloadService/ListWorkloadVolumeBackups",
        json!({"workloadId": "w1"}),
        json!({
            "plans": [{"volumeName": "data", "schedule": "0 3 * * *", "keep": 7, "nextAt": "2027-01-01T03:00:00Z"}],
            "operations": [
                {"id": "r1", "kind": "restore", "volumeName": "copy", "status": "failed", "backupId": "b1", "createdAt": "T2", "error": "damaged"},
                {"id": "b1", "kind": "backup", "volumeName": "data", "status": "done", "remote": true, "createdAt": "T1", "sizeBytes": "120"},
            ],
        }),
    );
    let out = volume(&["ls"]);
    assert_eq!(
        stdout(&out),
        "data\tautomatic: 0 3 * * *\tkeeps 7\tnext: 2027-01-01T03:00:00Z\n\
         r1\trestore\tcopy\tfailed\tT2\tfrom b1\tdamaged\n\
         b1\tbackup\tdata\tdone\tT1\tS3\t120 bytes\n",
        "{}",
        stderr(&out)
    );
    answers(
        &server,
        "WorkloadService/BackupWorkloadVolume",
        json!({"workloadId": "w1", "volumeName": "data"}),
        json!({"opId": "b2", "status": "pending"}),
    );
    assert!(stdout(&volume(&["backup", "--volume", "data"])).starts_with("b2\tpending"));
    for (new, stop, confirm, flags) in [
        (false, false, true, &["--yes"][..]),
        (true, false, false, &["--new"]),
        (false, true, true, &["--stop-app", "--yes"]),
    ] {
        let call = answers(
            &server,
            "WorkloadService/RestoreWorkloadVolume",
            json!({"workloadId": "w1", "volumeName": "data", "backupId": "b1", "newVolume": new, "stopApp": stop, "confirm": confirm}),
            json!({"opId": "r2", "status": "pending"}),
        );
        let args = ["restore", "--volume", "data", "--backup", "b1"];
        let out = volume(&args);
        assert_eq!((out.status.code(), hits(&server, call)), (Some(1), 0));
        assert!(stderr(&out).contains("--yes"));
        volume(&[&args[..], flags].concat());
        assert_eq!(hits(&server, call), 1, "{flags:?}");
    }
    answers(
        &server,
        "WorkloadService/SetWorkloadVolumeBackups",
        json!({"workloadId": "w1", "volumeName": "data", "schedule": "", "keep": 0}),
        json!({"plan": {"volumeName": "data", "keep": 7}}),
    );
    let out = volume(&["schedule", "--volume", "data", "--off"]);
    assert_eq!(stdout(&out), "data\tno automatic backups\n");
    assert_eq!(
        volume(&["schedule", "--volume", "data"]).status.code(),
        Some(2)
    );
    let delete = answers(
        &server,
        "WorkloadService/DeleteWorkloadVolumeBackup",
        json!({"workloadId": "w1", "backupId": "b1"}),
        json!({}),
    );
    volume(&["delete-backup", "--backup", "b1"]);
    assert_eq!(hits(&server, delete), 0);
    assert_eq!(
        stdout(&volume(&["delete-backup", "--backup", "b1", "--yes"])),
        "deleting\n"
    );
}

#[test]
fn a_template_is_built_again_with_what_it_had() {
    let server = MockServer::start();
    let of = |version: i32| json!({"id": format!("id-{version}"), "name": "tools", "version": version, "state": "ready"});
    answers(
        &server,
        "SandboxService/ListSandboxTemplates",
        json!({"projectId": "p"}),
        json!({"templates": [of(2), of(3), {"id": "other", "name": "x", "version": 9}]}),
    );
    let last = json!({"template": {
        "id": "id-3", "name": "tools", "version": 3, "state": "ready", "base": "python", "steps": ["pip install x"],
        "tier": "gvisor", "cpu": 2, "memoryMb": 256, "diskMb": 512, "env": {"A": "b"}, "log": "done",
    }});
    answers(
        &server,
        "SandboxService/GetSandboxTemplate",
        json!({"id": "id-3"}),
        last.clone(),
    );
    let build = answers(
        &server,
        "SandboxService/BuildSandboxTemplate",
        json!({
            "projectId": "p", "name": "tools", "base": "python", "steps": ["pip install x"], "startCommand": null, "readyCommand": null,
            "isolation": "require-gvisor", "cpu": 2, "memoryMb": 256, "diskMb": 512, "env": {"A": "b"}, "outside": null, "egressAllow": ["@python"],
        }),
        last,
    );
    let home = Home::signed_in(&server);
    let args = |what: &'static str| {
        [
            "--output",
            "json",
            "sandbox",
            "template",
            what,
            "--project",
            "p",
            "tools",
        ]
    };
    let shown = home.norix(&server, &args("show"));
    let shown: Value = serde_json::from_str(&stdout(&shown)).unwrap();
    assert_eq!(shown["template"]["log"], "done");
    let again = [&args("rebuild")[..], &["--allow", "@python"]].concat();
    let out = home.norix(&server, &again);
    assert_eq!(
        (out.status.code(), hits(&server, build)),
        (Some(0), 1),
        "{}",
        stderr(&out)
    );
}

/// The other tests use a fake control plane, so a wrong name would pass in them.
#[test]
fn every_procedure_exists_in_the_api() {
    let root = Path::new(env!("CARGO_MANIFEST_DIR"));
    let protos: String = std::fs::read_dir(root.join("../proto/v1"))
        .unwrap()
        .map(|file| std::fs::read_to_string(file.unwrap().path()).unwrap())
        .collect();
    let source = include_str!("../src/main.rs");
    let mut calls: Vec<String> = source
        .split("\"/v1.")
        .skip(1)
        .filter_map(|rest| rest.split('"').next())
        .map(String::from)
        .collect();
    assert!(calls.len() > 15);
    let sandboxes = concat!(
        include_str!("../src/sandbox.rs"),
        include_str!("../src/sandbox_batches.rs"),
        include_str!("../src/sandbox_triggers.rs"),
        include_str!("../src/sandbox_kits.rs"),
        include_str!("../src/sandbox_models.rs")
    );
    for before in ["call(client, \"", "simple(\"", "simple(\n            \""] {
        let methods = sandboxes
            .split(before)
            .skip(1)
            .filter_map(|rest| rest.split('"').next());
        calls.extend(methods.map(|method| format!("SandboxService/{method}")));
    }
    assert!(calls.contains(&"SandboxService/SetSandboxEgress".into()));
    // And everything that the sandboxes can do has a command (#474).
    let sandbox = protos.split("service SandboxService {").nth(1).unwrap();
    let missing: Vec<&str> = sandbox
        .split("rpc ")
        .skip(1)
        .take_while(|rest| !rest.contains("service "))
        .filter_map(|rest| rest.split('(').next())
        .filter(|method| !sandboxes.contains(&format!("{method}\"")))
        .collect();
    assert_eq!(missing, [""; 0]);
    for call in calls {
        let (service, method) = call.split_once('/').unwrap();
        assert!(protos.contains(&format!("service {service} ")), "{call}");
        assert!(protos.contains(&format!("rpc {method}(")), "{call}");
    }
}

#[test]
fn scheduled_jobs_are_listed_and_run() {
    let server = MockServer::start();
    let home = Home::signed_in(&server);
    answers(
        &server,
        "JobService/ListJobs",
        json!({"projectId": ""}),
        json!({"jobs": [
            {"id": "j1", "name": "night", "schedule": "0 3 * * *", "timeZone": "Europe/Madrid", "nextAt": "T1", "lastRun": {"status": "failed"}},
            {"id": "j2", "name": "off", "schedule": "0 * * * *", "timeZone": "UTC", "paused": true},
        ]}),
    );
    assert_eq!(
        stdout(&home.norix(&server, &["cron", "ls"])),
        "j1\tnight\t0 3 * * * (Europe/Madrid)\tnext: T1\tlast: failed\nj2\toff\t0 * * * * (UTC)\tpaused\tno runs yet\n"
    );
    answers(
        &server,
        "JobService/RunJob",
        json!({"id": "j1"}),
        json!({"run": {"id": "r2", "status": "pending", "manual": true, "attempt": 1, "createdAt": "T2"}}),
    );
    assert_eq!(
        stdout(&home.norix(&server, &["cron", "run", "j1"])),
        "r2\tpending\tby hand\tT2\n"
    );
    answers(
        &server,
        "JobService/ListJobRuns",
        json!({"jobId": "j1"}),
        json!({"runs": [{"id": "r1", "status": "failed", "attempt": 2, "createdAt": "T0", "finishedAt": "T1", "error": "it ended with code 3"}]}),
    );
    assert_eq!(
        stdout(&home.norix(&server, &["cron", "history", "j1"])),
        "r1\tfailed\tschedule\tT0\tT1\tattempt 2\tit ended with code 3\n"
    );
    answers(
        &server,
        "JobService/GetJobRun",
        json!({"id": "r1"}),
        json!({"run": {"id": "r1"}, "log": "one\ntwo\n"}),
    );
    assert_eq!(
        stdout(&home.norix(&server, &["cron", "logs", "r1"])),
        "one\ntwo\n"
    );
}
