//! Restart and adoption scenarios (#315) against an in-memory engine that understands the
//! same CLI arguments the agent sends to Docker, and records every call.

use std::collections::HashMap;
use std::sync::{Arc, Mutex};
use std::time::Duration;

use anyhow::{bail, Result};
use serde_json::json;

use crate::boot_adopt::report_then_apply;
use crate::client::DesiredWorkload;
use crate::runtime::{CommandOutput, CommandRunner, Runtime};

const REPLICA: &str = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee";
const WORKLOAD: &str = "11111111-2222-3333-4444-555555555555";
const NAME: &str = "norix-aaaaaaaabbbb";

#[derive(Clone, Debug)]
struct Container {
    id: String,
    name: String,
    image: String,
    labels: HashMap<String, String>,
    host_port: String,
    running: bool,
    restarting: bool,
    created: u32,
}

#[derive(Default)]
struct Engine {
    containers: Vec<Container>,
    calls: Vec<Vec<String>>,
    created: u32,
    /// Verbs that fail as if the daemon refused them.
    broken: Vec<&'static str>,
}

#[derive(Clone, Default)]
struct FakeDocker(Arc<Mutex<Engine>>);

impl FakeDocker {
    fn runtime(&self) -> Runtime<FakeDocker> {
        Runtime::with_runner(self.clone())
    }
    fn with<T>(&self, f: impl FnOnce(&mut Engine) -> T) -> T {
        f(&mut self.0.lock().unwrap())
    }
    fn count(&self, verb: &str) -> usize {
        self.with(|e| e.calls.iter().filter(|c| c[0] == verb).count())
    }
    fn forget_calls(&self) {
        self.with(|e| e.calls.clear());
    }
    fn only(&self) -> Container {
        self.with(|e| {
            assert_eq!(e.containers.len(), 1, "{:?}", e.containers);
            e.containers[0].clone()
        })
    }
}

fn ok(stdout: impl Into<String>) -> CommandOutput {
    CommandOutput {
        success: true,
        stdout: stdout.into(),
        ..Default::default()
    }
}

fn fail(stderr: &str) -> CommandOutput {
    CommandOutput {
        stderr: stderr.into(),
        ..Default::default()
    }
}

impl CommandRunner for FakeDocker {
    fn binary(&self) -> &'static str {
        "docker"
    }

    async fn exec(&self, args: &[String]) -> Result<CommandOutput> {
        let mut e = self.0.lock().unwrap();
        e.calls.push(args.to_vec());
        let verb = args[0].as_str();
        if e.broken.contains(&verb) {
            return Ok(fail("daemon refused"));
        }
        let target = args.last().cloned().unwrap_or_default();
        let find = |e: &Engine, key: &str| {
            e.containers
                .iter()
                .position(|c| c.id == key || c.name == key)
        };
        Ok(match verb {
            "ps" => ok(e
                .containers
                .iter()
                .map(|c| c.id.as_str())
                .collect::<Vec<_>>()
                .join("\n")),
            "inspect" => {
                let found: Vec<_> = args[1..]
                    .iter()
                    .filter_map(|key| find(&e, key))
                    .map(|i| {
                        let c = &e.containers[i];
                        json!({
                            "Id": c.id, "Name": format!("/{}", c.name),
                            "Created": format!("2026-01-01T00:00:{:02}Z", c.created),
                            "RestartCount": 0,
                            "Config": {"Image": c.image, "Labels": c.labels},
                            "State": {"Running": c.running, "Restarting": c.restarting},
                            "HostConfig": {"PortBindings": {"80/tcp": [{"HostPort": c.host_port}]}},
                        })
                    })
                    .collect();
                CommandOutput {
                    success: found.len() == args.len() - 1,
                    stderr: "Error: No such object".into(),
                    stdout: serde_json::to_string(&found)?,
                }
            }
            "run" => {
                let after = |flag: &str| -> Vec<String> {
                    args.windows(2)
                        .filter(|w| w[0] == flag)
                        .map(|w| w[1].clone())
                        .collect()
                };
                let name = after("--name").remove(0);
                let host_port = after("-p")[0].split(':').next().unwrap().to_string();
                if find(&e, &name).is_some() {
                    return Ok(fail("container name already in use"));
                }
                if e.containers
                    .iter()
                    .any(|c| c.running && c.host_port == host_port)
                {
                    return Ok(fail("port is already allocated"));
                }
                e.created += 1;
                let container = Container {
                    id: format!("id-{}", e.created),
                    name,
                    image: target,
                    labels: after("--label")
                        .iter()
                        .filter_map(|l| l.split_once('='))
                        .map(|(k, v)| (k.to_string(), v.to_string()))
                        .collect(),
                    host_port,
                    running: true,
                    restarting: false,
                    created: e.created,
                };
                let id = container.id.clone();
                e.containers.push(container);
                ok(id)
            }
            "start" | "stop" | "rm" | "rename" => {
                let key = if verb == "rename" { &args[1] } else { &target };
                let Some(i) = find(&e, key) else {
                    return Ok(fail("No such container"));
                };
                match verb {
                    "start" => e.containers[i].running = true,
                    "stop" => e.containers[i].running = false,
                    "rm" => drop(e.containers.remove(i)),
                    _ => e.containers[i].name = target,
                }
                ok("")
            }
            "image" | "pull" | "logs" | "volume" | "network" => ok(""),
            other => bail!("fake engine does not know {other}"),
        })
    }
}

fn desired(action: &str, generation: i64) -> DesiredWorkload {
    serde_json::from_value(json!({
        "id": REPLICA, "workloadId": WORKLOAD, "projectId": "p", "image": "nginx:1",
        "hostPort": 20000, "containerPort": 80, "desiredGeneration": generation,
        "action": action, "updateStrategy": "recreate",
        "probeSpecJson": r#"{"readiness":{"type":"none"},"liveness":{"type":"none"}}"#,
    }))
    .unwrap()
}

/// A node with one replica deployed by a previous agent process.
async fn deployed() -> FakeDocker {
    let docker = FakeDocker::default();
    let observed = docker.runtime().reconcile(&[desired("run", 1)]).await;
    assert_eq!(observed[0].status, "running", "{}", observed[0].message);
    docker.forget_calls();
    docker
}

const MUTATIONS: [&str; 6] = ["run", "start", "stop", "rm", "rename", "pull"];

#[tokio::test]
async fn run_sets_identity_labels() {
    let labels = deployed().await.only().labels;
    assert_eq!(labels["norix.workload_id"], WORKLOAD);
    assert_eq!(labels["norix.replica_id"], REPLICA);
    assert_eq!(labels["norix.generation"], "1");
    assert_eq!(labels["norix.spec_hash"].len(), 32);
}

/// I1: the control plane is down while the agent boots.
#[tokio::test]
async fn boot_touches_nothing_until_the_report_is_accepted() {
    let docker = deployed().await;
    let before = docker.only().id;
    let runtime = docker.runtime();
    let attempts = std::cell::Cell::new(0);

    report_then_apply(
        || async {
            let inventory = runtime.inventory().await?;
            assert_eq!(inventory[0].replica_id, REPLICA);
            assert_eq!(inventory[0].container_id, before);
            attempts.set(attempts.get() + 1);
            for verb in MUTATIONS {
                assert_eq!(docker.count(verb), 0, "{verb} before the first report");
            }
            if attempts.get() < 4 {
                bail!("control plane down");
            }
            Ok(vec![desired("run", 1)])
        },
        |desired| async {
            let desired = desired;
            let observed = docker.runtime().reconcile(&desired).await;
            assert_eq!(observed[0].status, "running");
            assert_eq!(observed[0].container_id, before);
            assert_eq!(docker.count("run"), 0);
        },
        Duration::from_millis(1),
        Duration::from_millis(2),
    )
    .await;
    assert_eq!(attempts.get(), 4);
}

#[tokio::test]
async fn agent_restart_keeps_the_container() {
    let docker = deployed().await;
    let before = docker.only().id;
    for action in ["run", "none", "run"] {
        // A new Runtime has no memory of the previous one, like a restarted agent.
        let observed = docker.runtime().reconcile(&[desired(action, 1)]).await;
        assert_eq!(observed[0].container_id, before);
    }
    assert_eq!(docker.count("run"), 0);
    assert_eq!(docker.only().id, before);
}

#[tokio::test]
async fn stop_keeps_the_container_and_start_reuses_it() {
    let docker = deployed().await;
    let before = docker.only().id;
    let mut stop = desired("stop", 2);
    stop.keep_container = true;

    let observed = docker.runtime().reconcile(&[stop]).await;
    assert_eq!(observed[0].status, "stopped");
    assert_eq!(observed[0].container_id, before);
    assert!(!docker.only().running);

    let observed = docker.runtime().reconcile(&[desired("run", 3)]).await;
    assert_eq!(observed[0].status, "running");
    assert_eq!(observed[0].observed_generation, 3);
    assert_eq!(docker.only().id, before);
    assert_eq!((docker.count("start"), docker.count("run")), (1, 0));

    // The label still says generation 1; the next tick must not replace it.
    docker.runtime().reconcile(&[desired("none", 3)]).await;
    assert_eq!(docker.only().id, before);
}

#[tokio::test]
async fn failed_start_keeps_the_container() {
    let docker = deployed().await;
    docker.with(|e| {
        e.containers[0].running = false;
        e.broken.push("start");
    });
    let observed = docker.runtime().reconcile(&[desired("none", 1)]).await;
    assert_eq!(observed[0].status, "failed");
    assert!(observed[0].message.contains("daemon refused"));
    assert_eq!(docker.count("rm"), 0);
}

/// Old control planes do not send `keep_container`; there stop means remove.
#[tokio::test]
async fn delete_acks_only_when_the_container_is_gone() {
    let docker = deployed().await;
    docker.with(|e| e.broken.push("rm"));
    let observed = docker.runtime().reconcile(&[desired("stop", 2)]).await;
    assert_eq!(observed[0].status, "running", "no ack while it exists");

    docker.with(|e| e.broken.clear());
    let observed = docker.runtime().reconcile(&[desired("stop", 2)]).await;
    assert_eq!(observed[0].status, "stopped");
    assert_eq!(observed[0].container_id, "");
    assert!(docker.with(|e| e.containers.is_empty()));
}

#[tokio::test]
async fn failed_scan_means_unknown_not_absent() {
    let docker = deployed().await;
    for verb in ["ps", "inspect"] {
        docker.with(|e| e.broken = vec![verb]);
        assert!(docker.runtime().inventory().await.is_err());
        let observed = docker.runtime().reconcile(&[desired("run", 1)]).await;
        assert!(observed.is_empty());
    }
    assert_eq!(docker.count("run"), 0);
}

#[tokio::test]
async fn duplicates_are_reported_and_not_multiplied() {
    let docker = deployed().await;
    docker.with(|e| {
        let mut copy = e.containers[0].clone();
        copy.id = "id-newer".into();
        copy.name = "by-hand".into();
        copy.host_port = "20009".into();
        copy.created = 50;
        e.containers.push(copy);
    });
    let inventory = docker.runtime().inventory().await.unwrap();
    assert_eq!(inventory.len(), 1);
    assert_eq!(inventory[0].duplicates, 1);

    let observed = docker.runtime().reconcile(&[desired("none", 1)]).await;
    assert_eq!(observed[0].container_id, "id-newer");
    assert!(
        observed[0].message.contains(NAME),
        "{}",
        observed[0].message
    );
    assert_eq!(docker.count("run"), 0);
    assert_eq!(docker.with(|e| e.containers.len()), 2);
}

/// The agent died between removing the old container and renaming the surge one.
#[tokio::test]
async fn interrupted_roll_adopts_the_surge_container() {
    let docker = deployed().await;
    let before = docker.only().id;
    docker.with(|e| e.containers[0].name = format!("{NAME}-next"));
    let observed = docker.runtime().reconcile(&[desired("run", 1)]).await;
    assert_eq!(observed[0].container_id, before);
    assert_eq!(docker.only().name, NAME);
    assert_eq!(docker.count("run"), 0);
}

/// I5: the roll worked but its report was lost, so desired still has the old port.
#[tokio::test]
async fn lost_roll_report_is_repaired_on_the_next_cycle() {
    let docker = FakeDocker::default();
    let mut surged = desired("run", 2);
    surged.host_port = 20555;
    docker.runtime().reconcile(&[surged]).await;
    docker.forget_calls();

    let mut want = desired("run", 2);
    want.surge_host_port = 20555;
    let observed = docker.runtime().reconcile(&[want]).await;
    assert_eq!(observed[0].host_port, 20555);
    assert_eq!((docker.count("run"), docker.count("rm")), (0, 1)); // rm: leftover `-next`
}

/// Containers from an agent older than #315: no replica_id/spec_hash, workload_id = replica id.
#[tokio::test]
async fn legacy_container_is_adopted_after_an_agent_upgrade() {
    let docker = deployed().await;
    let before = docker.only().id;
    docker.with(|e| {
        let labels = &mut e.containers[0].labels;
        labels.remove("norix.replica_id");
        labels.remove("norix.spec_hash");
        labels.insert("norix.workload_id".into(), REPLICA.into());
    });
    for action in ["run", "none"] {
        let observed = docker.runtime().reconcile(&[desired(action, 1)]).await;
        assert_eq!(observed[0].container_id, before);
    }
    assert_eq!(docker.count("run"), 0);
}

#[tokio::test]
async fn crash_loop_is_reported_on_ensure() {
    let docker = deployed().await;
    docker.with(|e| e.containers[0].restarting = true);
    let observed = docker.runtime().reconcile(&[desired("none", 1)]).await;
    assert_eq!(observed[0].status, "failed");
    assert_eq!(docker.count("run"), 0);
}
