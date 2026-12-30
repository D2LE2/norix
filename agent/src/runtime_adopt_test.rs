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
            "image" | "pull" | "logs" | "volume" | "network" | "exec" => ok(""),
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

/// The files outside of the volumes are in the container (#484).
#[tokio::test]
async fn the_start_that_arrives_twice_does_not_replace_the_container() {
    let docker = deployed().await;
    let before = docker.only().id;
    docker.with(|e| e.containers[0].running = false);
    let runtime = docker.runtime();
    for _ in 0..2 {
        let observed = runtime.reconcile(&[desired("run", 3)]).await;
        assert_eq!(observed[0].container_id, before);
    }
    assert_eq!((docker.count("start"), docker.count("run")), (1, 0));

    // A restart is another order, and it does.
    runtime.reconcile(&[desired("run", 4)]).await;
    assert_ne!(docker.only().id, before);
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

/// The image of a stack can have the labels of an app (#678).
#[tokio::test]
async fn a_container_of_a_stack_is_never_the_one_of_an_app() {
    let docker = deployed().await;
    assert_eq!(docker.only().labels["norix.stack_id"], "");
    docker.with(|e| {
        e.containers[0]
            .labels
            .insert("norix.stack_id".into(), "s".into());
    });
    assert!(docker.runtime().inventory().await.unwrap().is_empty());
}

#[tokio::test]
async fn crash_loop_is_reported_on_ensure() {
    let docker = deployed().await;
    docker.with(|e| e.containers[0].restarting = true);
    let observed = docker.runtime().reconcile(&[desired("none", 1)]).await;
    assert_eq!(observed[0].status, "failed");
    assert_eq!(docker.count("run"), 0);
}

const PROJECT: &str = "99999999-8888-7777-6666-555555555555";

fn update(strategy: &str, generation: i64, image: &str, surge: i32) -> DesiredWorkload {
    let mut want = desired("run", generation);
    want.project_id = PROJECT.into();
    want.update_strategy = strategy.into();
    want.image = image.into();
    want.surge_host_port = surge;
    want
}

/// #527: the project network was part of the stored hash, but not of the compared one.
#[tokio::test]
async fn the_same_order_twice_does_not_touch_the_container() {
    for strategy in ["rolling", "recreate"] {
        let docker = FakeDocker::default();
        let want = update(strategy, 1, "nginx:1", 20001);
        docker
            .runtime()
            .reconcile(std::slice::from_ref(&want))
            .await;
        let before = docker.only().id;
        docker.runtime().reconcile(&[want]).await;
        assert_eq!(docker.only().id, before, "{strategy}");
        assert_eq!(docker.count("run"), 1, "{strategy}");
    }
}

/// The order was read before the control plane knew about the previous update: its new port is the
/// one that the application already uses. Wait for the next order instead of failing.
#[tokio::test]
async fn an_order_with_the_port_in_use_waits() {
    let docker = FakeDocker::default();
    let runtime = docker.runtime();
    runtime
        .reconcile(&[update("rolling", 1, "nginx:1", 20001)])
        .await;
    runtime
        .reconcile(&[update("rolling", 2, "nginx:2", 20001)])
        .await;
    let runs = docker.count("run");
    let observed = runtime
        .reconcile(&[update("rolling", 3, "nginx:3", 20001)])
        .await;
    assert_eq!(
        (
            observed[0].status.as_str(),
            observed[0].observed_generation,
            observed[0].host_port
        ),
        ("deploying", 2, 20001),
        "{}",
        observed[0].message
    );
    assert_eq!(docker.count("run"), runs);
}

#[tokio::test]
async fn the_replaced_container_lives_until_the_proxy_changes() {
    let docker = FakeDocker::default();
    let runtime = docker.runtime();
    runtime
        .reconcile(&[update("rolling", 1, "nginx:1", 20001)])
        .await;
    let old = docker.only().id;
    let mut want = update("rolling", 2, "nginx:2", 20001);
    let observed = runtime.reconcile(std::slice::from_ref(&want)).await;
    assert_eq!(
        (observed[0].status.as_str(), observed[0].host_port),
        ("running", 20001),
        "{}",
        observed[0].message
    );
    let alive = || {
        docker.with(|e| {
            e.containers
                .iter()
                .filter(|c| c.running)
                .map(|c| c.name.clone())
                .collect::<Vec<_>>()
        })
    };
    let both = [format!("{NAME}-old"), NAME.to_string()];

    // The control plane still has the old port, or the proxy refused the plan.
    runtime
        .remove_replaced(std::slice::from_ref(&want), true)
        .await;
    assert_eq!(alive(), both);
    want.host_port = 20001;
    want.action = "none".into();
    runtime.reconcile(std::slice::from_ref(&want)).await;
    runtime
        .remove_replaced(std::slice::from_ref(&want), false)
        .await;
    assert_eq!(alive(), both);

    docker.forget_calls();
    runtime.remove_replaced(&[want], true).await;
    assert_eq!(docker.only().image, "nginx:2");
    assert_ne!(docker.only().id, old);
    assert_eq!(docker.count("stop"), 1, "it can finish its requests");
}

/// The proxy never confirms, and the agent restarted meanwhile.
#[tokio::test]
async fn the_replaced_container_does_not_live_forever() {
    let docker = FakeDocker::default();
    docker
        .runtime()
        .reconcile(&[update("rolling", 1, "nginx:1", 20001)])
        .await;
    let want = update("rolling", 2, "nginx:2", 20001);
    docker
        .runtime()
        .reconcile(std::slice::from_ref(&want))
        .await;
    let restarted = docker.runtime();
    restarted.reconcile(std::slice::from_ref(&want)).await;
    tokio::time::sleep(Duration::from_millis(60)).await;
    restarted.remove_replaced(&[want], false).await;
    assert_eq!(docker.only().image, "nginx:2");
}

/// #372: a refused rename used to cost the only working container.
#[tokio::test]
async fn a_failed_update_keeps_the_old_container() {
    for (strategy, broken) in [
        ("rolling", "rename"),
        ("rolling", "run"),
        ("recreate", "run"),
    ] {
        let docker = FakeDocker::default();
        docker
            .runtime()
            .reconcile(&[update(strategy, 1, "nginx:1", 20001)])
            .await;
        let old = docker.only().id;
        docker.with(|e| e.broken.push(broken));
        let observed = docker
            .runtime()
            .reconcile(&[update(strategy, 2, "nginx:2", 20001)])
            .await;
        let left = docker.only();
        assert_eq!((left.id, left.running), (old.clone(), true), "{broken}");
        assert_eq!(left.name, NAME);
        let seen = &observed[0];
        assert_eq!(
            (seen.status.as_str(), seen.ready, seen.host_port),
            ("failed", true, 20000)
        );
        assert_eq!(seen.container_id, old);
        assert!(seen.message.contains("daemon refused"), "{}", seen.message);
    }
}

#[tokio::test]
async fn three_updates_in_a_row() {
    let docker = FakeDocker::default();
    let runtime = docker.runtime();
    let mut port = 20000;
    for generation in 1..=4 {
        // As the control plane does: the surge port is free, and it learns the new one.
        let surge = if port == 20000 { 20001 } else { 20000 };
        let mut want = update("rolling", generation, &format!("nginx:{generation}"), surge);
        want.host_port = port;
        let observed = runtime.reconcile(std::slice::from_ref(&want)).await;
        assert_eq!(observed[0].status, "running", "{}", observed[0].message);
        port = observed[0].host_port;
        want.host_port = port;
        runtime.remove_replaced(&[want], true).await;
        assert_eq!(docker.only().image, format!("nginx:{generation}"));
    }
}

/// The agent died between both renames, or while it waited for the proxy.
#[tokio::test]
async fn an_interrupted_update_continues() {
    let docker = FakeDocker::default();
    let want = update("recreate", 1, "nginx:1", 0);
    docker
        .runtime()
        .reconcile(std::slice::from_ref(&want))
        .await;
    let id = docker.only().id;
    docker.with(|e| {
        e.containers[0].name = format!("{NAME}-old");
        e.containers[0].running = false;
    });
    docker.runtime().reconcile(&[want]).await;
    let left = docker.only();
    assert_eq!(
        (left.id, left.name.as_str(), left.running),
        (id, NAME, true)
    );

    let docker = FakeDocker::default();
    for generation in [1, 2] {
        docker
            .runtime()
            .reconcile(&[update("rolling", generation, "nginx:1", 20001)])
            .await;
    }
    assert_eq!(docker.with(|e| e.containers.len()), 2);
    let observed = docker.runtime().reconcile(&[desired("stop", 3)]).await;
    assert_eq!(observed[0].status, "stopped");
    assert!(
        docker.with(|e| e.containers.is_empty()),
        "delete removes both"
    );
}

fn with_image(image: &str, generation: i64) -> DesiredWorkload {
    DesiredWorkload {
        image: image.into(),
        ..desired("run", generation)
    }
}

/// `latest` can be another image today, so a deploy asks the registry (#373).
#[tokio::test]
async fn a_deploy_downloads_the_image_again() {
    let docker = deployed().await;
    let runtime = docker.runtime();
    runtime.reconcile(&[with_image("nginx:latest", 2)]).await;
    assert_eq!(docker.count("pull"), 1);
    runtime.reconcile(&[with_image("nginx:latest", 2)]).await;
    assert_eq!(docker.count("pull"), 1, "nothing changed, so no download");
}

#[tokio::test]
async fn an_image_that_never_changes_is_not_downloaded_again() {
    let digest = format!("nginx@sha256:{}", "a".repeat(64));
    for image in [
        "norix/web:0a1b2c3d",
        "registry.test:5000/norix/web:0a1b2c3d",
        &digest,
    ] {
        let docker = deployed().await;
        docker.runtime().reconcile(&[with_image(image, 2)]).await;
        assert_eq!(docker.count("pull"), 0, "{image}");
        assert_eq!(docker.only().image, image);
    }
}

#[tokio::test]
async fn without_the_registry_a_deploy_uses_the_image_of_the_node_and_says_so() {
    let docker = deployed().await;
    docker.with(|e| e.broken = vec!["pull"]);
    let observed = docker
        .runtime()
        .reconcile(&[with_image("nginx:latest", 2)])
        .await;
    assert_eq!(observed[0].status, "running", "{}", observed[0].message);
    assert!(observed[0].log_lines[0].contains("could not download nginx:latest"));

    docker.with(|e| e.broken = vec!["pull", "image"]);
    let observed = docker
        .runtime()
        .reconcile(&[with_image("other:1", 3)])
        .await;
    assert_eq!(observed[0].status, "failed");
    assert_eq!(
        docker.only().image,
        "nginx:latest",
        "the previous one stays"
    );
}

fn with_liveness(liveness: serde_json::Value) -> DesiredWorkload {
    DesiredWorkload {
        probe_spec_json: json!({"readiness": {"type": "none"}, "liveness": liveness}).to_string(),
        ..desired("run", 1)
    }
}

#[tokio::test]
async fn liveness_restarts_after_the_failures_in_a_row_of_its_threshold() {
    let docker = deployed().await;
    let runtime = docker.runtime();
    let app = [with_liveness(
        json!({"type": "exec", "command": ["check"], "failure_threshold": 3}),
    )];
    let first = docker.only().id;

    docker.with(|e| e.broken = vec!["exec"]);
    for _ in 0..2 {
        let observed = runtime.reconcile(&app).await;
        assert_eq!(observed[0].status, "running");
        assert!(
            observed[0].ready,
            "liveness does not decide who gets traffic"
        );
    }
    docker.with(|e| e.broken.clear());
    runtime.reconcile(&app).await;
    docker.with(|e| e.broken = vec!["exec"]);
    for _ in 0..2 {
        runtime.reconcile(&app).await;
    }
    assert_eq!(docker.only().id, first, "a success starts the count again");

    let observed = runtime.reconcile(&app).await;
    assert_ne!(docker.only().id, first);
    assert!(
        observed[0].message.contains("(3 of 3)"),
        "{}",
        observed[0].message
    );
    assert_eq!(docker.count("pull"), 0, "a restart is not an update");
    let second = docker.only().id;
    runtime.reconcile(&app).await;
    assert_eq!(
        docker.only().id,
        second,
        "the new container starts from zero"
    );
}

#[tokio::test]
async fn liveness_waits_for_its_initial_delay_and_its_period() {
    let docker = deployed().await;
    docker.with(|e| e.broken = vec!["exec"]);
    for (field, checks) in [("initial_delay_seconds", 0), ("period_seconds", 1)] {
        let runtime = docker.runtime();
        docker.forget_calls();
        let app = [with_liveness(
            json!({"type": "exec", "command": ["check"], "failure_threshold": 9, field: 600}),
        )];
        for _ in 0..3 {
            runtime.reconcile(&app).await;
        }
        assert_eq!(docker.count("exec"), checks, "{field}");
    }
}

#[tokio::test]
async fn an_invalid_health_check_is_an_error_and_restarts_nothing() {
    let docker = deployed().await;
    let before = docker.only().id;
    for spec in ["{not json", r#"{"liveness":{"type":"ping"}}"#] {
        let app = DesiredWorkload {
            probe_spec_json: spec.into(),
            ..desired("run", 1)
        };
        let observed = docker.runtime().reconcile(&[app]).await;
        assert!(!observed[0].ready, "{spec}");
        assert!(
            observed[0].message.contains("health check"),
            "{}",
            observed[0].message
        );
    }
    assert_eq!(docker.count("run"), 0);
    assert_eq!(docker.only().id, before);
}
