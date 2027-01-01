use std::collections::HashMap;
use std::future::Future;
use std::process::Stdio;
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use anyhow::{bail, Context, Result};
use sha2::{Digest, Sha256};
use tokio::net::TcpStream;
use tokio::process::Command;
use tracing::{info, warn};

use crate::client::{DesiredWorkload, ObservedReplica, ObservedWorkload};
use crate::compose_model::project_network_name;
use crate::private_args;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Engine {
    Docker,
    Nerdctl,
}

/// Pure preference: Docker wins over nerdctl when both report healthy.
pub(crate) fn prefer_engine(docker_ok: bool, nerdctl_ok: bool) -> Option<Engine> {
    if docker_ok {
        Some(Engine::Docker)
    } else if nerdctl_ok {
        Some(Engine::Nerdctl)
    } else {
        None
    }
}

/// Lifecycle state of a container as the reconciler cares about it.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum ContainerState {
    /// Up and not crash-looping.
    Running,
    /// Created, stopped or exited: it can be brought back with `start`.
    Stopped,
    /// Restart loop or OOM-killed: `start` would not help.
    Unhealthy,
}

impl ContainerState {
    /// Name sent to the control plane in the inventory.
    pub(crate) fn as_str(self) -> &'static str {
        match self {
            ContainerState::Running => "running",
            ContainerState::Stopped => "stopped",
            ContainerState::Unhealthy => "unhealthy",
        }
    }
}

/// Snapshot of a container used by pure reconcile decisions (no Docker I/O).
#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct ObservedContainer {
    pub state: ContainerState,
    pub generation: i64,
    pub image: String,
    /// `norix.spec_hash` label. Empty on containers created before #315.
    pub spec_hash: String,
}

/// What reconcile should do for one desired replica given local observation.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum ReconcileDecision {
    /// `action=stop` + `keep_container` → stop, keep the container for a later `Start`.
    Stop,
    /// `action=stop` without `keep_container` (delete, drain) → stop and remove.
    Remove,
    /// Already satisfies desired → leave running.
    Noop,
    /// Stopped container that satisfies desired → `start` it, same container id.
    Start,
    /// No container at all → pull + run. Never returned when one exists.
    Run,
    /// Container does not satisfy desired → remove then run.
    Recreate,
    /// Same as `Recreate` with rolling strategy → surge then cut over.
    Rolling,
    /// Present but crash-looping on ensure-only tick → report failed, remove.
    ReportUnhealthy,
}

/// Decision tree I2 (#315), without talking to the container engine.
///
/// Golden rule: `Run` only when `observed` is `None`.
pub(crate) fn decide_reconcile(
    desired: &DesiredWorkload,
    observed: Option<&ObservedContainer>,
) -> ReconcileDecision {
    if desired.action == "stop" {
        return if desired.keep_container {
            ReconcileDecision::Stop
        } else {
            ReconcileDecision::Remove
        };
    }
    let Some(obs) = observed else {
        return ReconcileDecision::Run;
    };
    let ensure_only = is_ensure_only(desired);
    let satisfied = satisfies_spec(desired, obs);
    match obs.state {
        ContainerState::Stopped if satisfied => ReconcileDecision::Start,
        ContainerState::Stopped => ReconcileDecision::Recreate,
        ContainerState::Unhealthy if ensure_only => ReconcileDecision::ReportUnhealthy,
        ContainerState::Unhealthy => ReconcileDecision::Recreate,
        ContainerState::Running => {
            // A new generation with action=run is an explicit Deploy/Restart from the
            // operator, documented to replace the container even if the spec is equal.
            let rollout_requested = !ensure_only && obs.generation != desired.desired_generation;
            if satisfied && !rollout_requested {
                ReconcileDecision::Noop
            } else if is_rolling(desired) {
                ReconcileDecision::Rolling
            } else {
                ReconcileDecision::Recreate
            }
        }
    }
}

/// `action=none`: nobody asked for a change, only keep the replica up.
fn is_ensure_only(desired: &DesiredWorkload) -> bool {
    desired.action == "none" || desired.action.is_empty()
}

/// Does the existing container already satisfy the desired spec?
fn satisfies_spec(desired: &DesiredWorkload, obs: &ObservedContainer) -> bool {
    if is_ensure_only(desired) {
        // Config drift (an edited shared variable, a control plane that restarted with
        // the wrong secrets key and sends an empty env) waits for an explicit deploy.
        return image_matches(&obs.image, &desired.image);
    }
    if obs.spec_hash.is_empty() {
        // Created before #315: fall back to the old rule so an upgrade adopts it.
        return obs.generation == desired.desired_generation
            && image_matches(&obs.image, &desired.image);
    }
    if obs.spec_hash == spec_hash(desired) {
        return true;
    }
    // A finished roll publishes on the surge port until the control plane learns about it.
    let mut surged = desired.clone();
    surged.host_port = surge_port(desired);
    obs.spec_hash == spec_hash(&surged)
}

fn surge_port(desired: &DesiredWorkload) -> i32 {
    if desired.surge_host_port > 0 {
        desired.surge_host_port
    } else {
        // Only control planes older than #44 do not send the port.
        let next = desired.host_port.saturating_add(1000).max(19000);
        if next > i32::from(u16::MAX) {
            desired.host_port - 1000
        } else {
            next
        }
    }
}

/// Hash of the effective spec: every `run` argument except identity labels.
/// Derived from the argv itself, so it cannot drift from what is really executed.
pub(crate) fn spec_hash(desired: &DesiredWorkload) -> String {
    let mut hasher = Sha256::new();
    for arg in build_spec_argv(desired) {
        // Length prefix: ["ab","c"] and ["a","bc"] must not collide.
        hasher.update((arg.len() as u64).to_le_bytes());
        hasher.update(arg.as_bytes());
    }
    let digest = hasher.finalize();
    digest[..16].iter().map(|b| format!("{b:02x}")).collect()
}

/// Apps share a network with the databases and the Compose stacks of their project (#512). It is
/// part of the spec, so it has to be there before anything compares hashes (#527).
fn with_project_network(desired: &DesiredWorkload) -> DesiredWorkload {
    let mut desired = desired.clone();
    if desired.network_name.trim().is_empty() {
        desired.network_name = project_network_name(&desired.project_id).unwrap_or_default();
    }
    desired
}

fn parent_workload_id(desired: &DesiredWorkload) -> &str {
    let parent = desired.workload_id.trim();
    if parent.is_empty() {
        desired.id.as_str()
    } else {
        parent
    }
}

/// Builds `docker`/`nerdctl run …` argv (without the binary). Side-effect free.
pub(crate) fn build_run_argv(desired: &DesiredWorkload, name: &str) -> Vec<String> {
    let mut args: Vec<String> = vec!["run".into(), "-d".into(), "--name".into(), name.into()];
    for label in [
        format!("norix.workload_id={}", parent_workload_id(desired)),
        format!("norix.replica_id={}", desired.id),
        format!("norix.spec_hash={}", spec_hash(desired)),
        format!("norix.generation={}", desired.desired_generation),
        format!("norix.project_id={}", desired.project_id),
        // Its image could have it, and then Norix would not see this container.
        "norix.stack_id=".into(),
    ] {
        args.push("--label".into());
        args.push(label);
    }
    // With it, a limited app could send packets as if it were its neighbour.
    args.extend(["--cap-drop".into(), "NET_RAW".into()]);
    args.extend(build_spec_argv(desired));
    args
}

/// The label with the port of an app that stops without visits: see [`crate::idle`].
const DOOR: &str = "norix.port";

/// Behind its door, the container of 20000 listens in 29000, and so on. If Docker chose the port, two apps could
/// exchange theirs when Docker starts again, and a visit would get the other app.
const BEHIND: i32 = 9000;

/// The part of the `run` argv that defines the workload; input of [`spec_hash`].
fn build_spec_argv(desired: &DesiredWorkload) -> Vec<String> {
    let mut args: Vec<String> = vec![
        "--restart".into(),
        "unless-stopped".into(),
        "-p".into(),
        if desired.idle_seconds > 0 {
            // Its door has the port of the app.
            let behind = desired.host_port + BEHIND;
            format!("127.0.0.1:{behind}:{}", desired.container_port.max(1))
        } else {
            format!("{}:{}", desired.host_port, desired.container_port.max(1))
        },
        "--memory".into(),
        format!("{}m", desired.memory_limit_mb.max(64)),
    ];
    if desired.idle_seconds > 0 {
        args.extend(["--label".into(), format!("{DOOR}={}", desired.host_port)]);
    }
    if desired.cpu_shares > 0 {
        args.push("--cpu-shares".into());
        args.push(desired.cpu_shares.to_string());
    }
    if !desired.network_name.trim().is_empty() {
        args.push("--network".into());
        args.push(desired.network_name.trim().into());
        if !desired.network_alias.trim().is_empty() {
            args.push("--network-alias".into());
            args.push(desired.network_alias.trim().into());
        }
    }
    // HashMap order is random; sort so equal specs always hash the same.
    let mut env: Vec<_> = desired.env_vars.iter().collect();
    env.sort();
    for (key, value) in env {
        args.push("-e".into());
        args.push(format!("{key}={value}"));
    }
    let workload_id = parent_workload_id(desired);
    for mount in parse_volume_mounts(&desired.volume_mounts_json) {
        let docker_name = docker_volume_name(workload_id, &mount.name);
        let spec = if mount.read_only {
            format!("{docker_name}:{}:ro", mount.mount_path)
        } else {
            format!("{docker_name}:{}", mount.mount_path)
        };
        args.push("-v".into());
        args.push(spec);
    }
    if desired.identity {
        args.extend(crate::identity::mount(workload_id));
    }
    args.push(desired.image.clone());
    args
}

pub(crate) fn build_remove_argv(name: &str) -> Vec<String> {
    vec!["rm".into(), "-f".into(), name.into()]
}

pub(crate) fn build_pull_argv(image: &str) -> Vec<String> {
    vec!["pull".into(), image.into()]
}

/// Constructs container-engine argv without executing (production + FakeRuntime).
#[allow(dead_code)] // default methods exercised via FakeRuntime tests; Runtime uses binary().
pub(crate) trait ContainerCommandBuilder {
    fn binary(&self) -> &'static str;
    fn run_command(&self, desired: &DesiredWorkload, name: &str) -> Vec<String> {
        build_run_argv(desired, name)
    }
    fn remove_command(&self, name: &str) -> Vec<String> {
        build_remove_argv(name)
    }
    fn pull_command(&self, image: &str) -> Vec<String> {
        build_pull_argv(image)
    }
}

/// Result of one engine CLI call.
#[derive(Debug, Clone, Default)]
pub(crate) struct CommandOutput {
    pub success: bool,
    pub stdout: String,
    pub stderr: String,
}

/// Seam between the reconciler and the engine CLI, so tests can use an in-memory engine.
pub(crate) trait CommandRunner {
    fn binary(&self) -> &'static str;
    fn exec(&self, args: &[String]) -> impl Future<Output = Result<CommandOutput>> + Send;
}

/// Runs the real `docker` / `nerdctl` binary.
#[derive(Clone)]
pub(crate) struct CliRunner {
    engine: Engine,
}

impl CommandRunner for CliRunner {
    fn binary(&self) -> &'static str {
        match self.engine {
            Engine::Docker => "docker",
            Engine::Nerdctl => "nerdctl",
        }
    }

    async fn exec(&self, args: &[String]) -> Result<CommandOutput> {
        let (command, stdin) = private_args::command(self.binary(), args);
        let output = private_args::output(command, stdin)
            .await
            .with_context(|| {
                let verb = args.first().map(String::as_str).unwrap_or_default();
                format!("{} {verb}", self.binary())
            })?;
        Ok(CommandOutput {
            success: output.status.success(),
            stdout: String::from_utf8_lossy(&output.stdout).to_string(),
            stderr: String::from_utf8_lossy(&output.stderr).to_string(),
        })
    }
}

#[derive(Clone)]
pub struct Runtime<R = CliRunner> {
    runner: R,
    /// Replaced containers that still run, by id, and when they were first seen (#517).
    replaced: Arc<Mutex<HashMap<String, Instant>>>,
    /// Liveness of the running containers, by id (#373).
    liveness: Arc<Mutex<HashMap<String, crate::probes::Liveness>>>,
    /// For each replica, the stopped container that was started again and for which generation: its label
    /// has an older one, and the same order can arrive twice before the panel knows (#484).
    started: Arc<Mutex<HashMap<String, (String, i64)>>>,
}

impl<R: CommandRunner> ContainerCommandBuilder for Runtime<R> {
    fn binary(&self) -> &'static str {
        self.runner.binary()
    }
}

/// Longest life of a replaced container when the proxy does not confirm the change.
const REPLACED_MAX: Duration = if cfg!(test) {
    Duration::from_millis(50)
} else {
    Duration::from_secs(120)
};

/// Time a fresh container gets before we check it did not exit right away.
const SETTLE: Duration = if cfg!(test) {
    Duration::ZERO
} else {
    Duration::from_secs(2)
};

/// Test double that constructs argv without calling Docker/nerdctl.
#[cfg(test)]
#[derive(Debug, Default)]
pub(crate) struct FakeRuntime {
    pub binary: &'static str,
}

#[cfg(test)]
impl ContainerCommandBuilder for FakeRuntime {
    fn binary(&self) -> &'static str {
        self.binary
    }
}

impl Runtime {
    pub async fn detect() -> Result<Self> {
        let docker_ok = command_ok("docker", &["info"]).await;
        let nerdctl_ok = command_ok("nerdctl", &["info"]).await;
        match prefer_engine(docker_ok, nerdctl_ok) {
            Some(Engine::Docker) => {
                info!("using docker runtime");
                Ok(Self {
                    runner: CliRunner {
                        engine: Engine::Docker,
                    },
                    replaced: Arc::default(),
                    liveness: Arc::default(),
                    started: Arc::default(),
                })
            }
            Some(Engine::Nerdctl) => {
                info!("using nerdctl/containerd runtime");
                Ok(Self {
                    runner: CliRunner {
                        engine: Engine::Nerdctl,
                    },
                    replaced: Arc::default(),
                    liveness: Arc::default(),
                    started: Arc::default(),
                })
            }
            None => {
                bail!("neither docker nor nerdctl is available; install a container runtime")
            }
        }
    }
}

impl<R: CommandRunner> Runtime<R> {
    #[cfg(test)]
    pub(crate) fn with_runner(runner: R) -> Self {
        Self {
            runner,
            replaced: Arc::default(),
            liveness: Arc::default(),
            started: Arc::default(),
        }
    }

    /// Reconciles the desired replicas against a fresh scan of the node (I5): what exists is
    /// read from the engine every cycle, never remembered from a previous one.
    pub async fn reconcile(&self, desired: &[DesiredWorkload]) -> Vec<ObservedWorkload> {
        let inventory = match self.scan_containers().await {
            Ok(value) => value,
            Err(error) => {
                // Unknown is not absent: acting now could `run` a duplicate.
                warn!(%error, "container scan failed; skipping workload reconcile this cycle");
                return Vec::new();
            }
        };
        self.track_replaced(&inventory);
        self.liveness
            .lock()
            .unwrap()
            .retain(|id, _| inventory.iter().any(|c| &c.id == id));
        let mut observed = Vec::with_capacity(desired.len());
        for item in desired {
            let item = &with_project_network(item);
            if is_wasm_runtime(&item.runtime) {
                observed.push(ObservedWorkload {
                    id: item.id.clone(),
                    status: "failed".into(),
                    container_id: String::new(),
                    observed_generation: item.desired_generation,
                    message: "runtime=wasm is reconciled via DesiredWasmPlan, not container engine"
                        .into(),
                    host_port: item.host_port,
                    log_lines: vec!["skipped wasm workload in container reconcile".into()],
                    ready: true,
                    probe_status_json: "{}".into(),
                    idle: None,
                });
                continue;
            }
            let containers = ReplicaContainers::select(&inventory, &item.id);
            match self.reconcile_one(item, containers).await {
                Ok(mut value) => {
                    if let Some(op_msg) = self.apply_volume_op(item).await {
                        if value.message.is_empty() {
                            value.message = op_msg;
                        } else {
                            value.message = format!("{}; {}", value.message, op_msg);
                        }
                    }
                    observed.push(value);
                }
                Err(error) => {
                    warn!(workload = %item.id, %error, "reconcile failed");
                    let mut message = error.to_string();
                    if let Some(op_msg) = self.apply_volume_op(item).await {
                        message = format!("{message}; {op_msg}");
                    }
                    observed.push(ObservedWorkload {
                        id: item.id.clone(),
                        status: "failed".into(),
                        container_id: String::new(),
                        observed_generation: item.desired_generation,
                        message,
                        host_port: item.host_port,
                        log_lines: vec![format!("reconcile error: {error}")],
                        ready: false,
                        probe_status_json: "{}".into(),
                        idle: None,
                    });
                }
            }
        }
        self.sync_doors(desired).await;
        observed
    }

    async fn sync_doors(&self, desired: &[DesiredWorkload]) {
        let Some(doors) = crate::idle::doors() else {
            return;
        };
        if doors.none() && desired.iter().all(|item| item.idle_seconds <= 0) {
            return;
        }
        // What this cycle left.
        let Ok(inventory) = self.scan_containers().await else {
            return;
        };
        let exists: Vec<String> = inventory.iter().map(|one| one.id.clone()).collect();
        let there: Vec<(String, i32, String)> = inventory
            .into_iter()
            .filter(|one| one.door && one.observed.state == ContainerState::Running)
            .map(|one| (one.replica_id, one.host_port, one.id))
            .collect();
        doors.sync(&exists, &there, desired).await;
    }

    /// Lists every Norix workload container on the node, stopped ones included.
    ///
    /// An error means "unknown", which callers must not treat as "nothing is running".
    pub(crate) async fn scan_containers(&self) -> Result<Vec<ScannedContainer>> {
        let listed = self
            .exec_args(&[
                "ps",
                "-a",
                "--no-trunc",
                "--filter",
                "label=norix.workload_id",
                "--format",
                "{{.ID}}",
            ])
            .await?;
        if !listed.success {
            bail!("list containers failed: {}", listed.stderr.trim());
        }
        let ids: Vec<&str> = listed.stdout.split_whitespace().collect();
        if ids.is_empty() {
            return Ok(Vec::new());
        }
        let mut args = vec!["inspect"];
        args.extend(&ids);
        let inspected = self.exec_args(&args).await?;
        // A container removed between both calls fails the command, but the rest is printed.
        if !inspected.success && !is_not_found(&inspected.stderr) {
            bail!("inspect containers failed: {}", inspected.stderr.trim());
        }
        let parsed: Vec<serde_json::Value> =
            serde_json::from_str(&inspected.stdout).context("parse inspect json")?;
        // A container of a stack can have these labels from its image.
        Ok(parsed
            .iter()
            .filter(|info| label(info, "norix.stack_id").is_empty())
            .map(ScannedContainer::from_inspect)
            .collect())
    }

    /// Inventory for the heartbeat: one entry per replica present on the node.
    pub async fn inventory(&self) -> Result<Vec<ObservedReplica>> {
        let scanned = self.scan_containers().await?;
        let mut replica_ids: Vec<&str> = scanned.iter().map(|c| c.replica_id.as_str()).collect();
        replica_ids.sort_unstable();
        replica_ids.dedup();
        Ok(replica_ids
            .into_iter()
            .filter_map(|replica_id| {
                let containers = ReplicaContainers::select(&scanned, replica_id);
                let primary = containers.primary()?;
                Some(ObservedReplica {
                    workload_id: primary.workload_id.clone(),
                    replica_id: replica_id.to_string(),
                    state: primary.observed.state.as_str().into(),
                    container_id: primary.id.clone(),
                    image: primary.observed.image.clone(),
                    spec_hash: primary.observed.spec_hash.clone(),
                    generation: primary.observed.generation,
                    host_port: primary.host_port,
                    restart_count: primary.restart_count,
                    duplicates: containers.duplicates().len() as i32,
                })
            })
            .collect())
    }

    async fn reconcile_one(
        &self,
        desired: &DesiredWorkload,
        mut containers: ReplicaContainers,
    ) -> Result<ObservedWorkload> {
        if !is_container_runtime(&desired.runtime) && !is_microvm_runtime(&desired.runtime) {
            bail!(
                "unsupported runtime {:?} for container engine",
                desired.runtime
            );
        }
        let name = container_name(&desired.id);
        if desired.action != "stop" || desired.keep_container {
            self.finish_interrupted_cutover(&mut containers, &name)
                .await?;
        }
        if let Some(asleep) = self.asleep(desired, &mut containers).await {
            return Ok(asleep);
        }
        let duplicates = containers.duplicate_message();
        let mut observed = self.apply_decision(desired, &name, &containers).await?;
        observed.idle = crate::idle::doors().and_then(|doors| doors.report(observed.host_port));
        if let Some(message) = duplicates {
            warn!(replica = %desired.id, %message, "duplicate containers for one replica");
            observed.message = if observed.message.is_empty() {
                message
            } else {
                format!("{}; {message}", observed.message)
            };
        }
        Ok(observed)
    }

    /// An app that sleeps without visits is as it has to be, and so is one that is waking up. None for the
    /// others, and for the orders that the app has to be awake for.
    async fn asleep(
        &self,
        desired: &DesiredWorkload,
        containers: &mut ReplicaContainers,
    ) -> Option<ObservedWorkload> {
        use crate::idle::Phase;
        let doors = crate::idle::doors()?;
        let current = containers.main.first_mut().filter(|one| one.door)?;
        let phase = doors.phase(current.host_port)?;
        // It woke up after the scan, or it fell.
        let late = phase == Phase::Awake
            && current.observed.state == ContainerState::Stopped
            && (self
                .exec_args(&["inspect", "-f", "{{.State.Running}}", &current.id])
                .await)
                .is_ok_and(|now| now.stdout.trim() == "true");
        if desired.action == "stop" || phase == Phase::Awake && !late {
            return None;
        }
        if desired.action == "run" && current.observed.generation != desired.desired_generation {
            if doors.wake_for_deploy(current.host_port).await {
                current.observed.state = ContainerState::Running;
            }
            return None;
        }
        let mut observed = observed_as(
            &current.with_published_port(desired),
            "running",
            &current.id,
        );
        observed.idle = doors.report(current.host_port);
        Some(observed)
    }

    /// The agent may die in the middle of an update, when no container has the canonical name.
    /// Give it to the new one, or to the old one if there is no other, instead of running another.
    async fn finish_interrupted_cutover(
        &self,
        containers: &mut ReplicaContainers,
        name: &str,
    ) -> Result<()> {
        if !containers.main.is_empty() {
            return Ok(());
        }
        let Some(mut left) = containers.surge.take().or(containers.replaced.take()) else {
            return Ok(());
        };
        info!(container = %left.id, %name, "adopting the container of an interrupted update");
        self.rename(&left.name, name).await?;
        left.name = name.to_string();
        containers.main.push(left);
        Ok(())
    }

    async fn apply_decision(
        &self,
        desired: &DesiredWorkload,
        name: &str,
        containers: &ReplicaContainers,
    ) -> Result<ObservedWorkload> {
        let primary = containers.primary();
        let mut observed = primary.map(|c| c.observed.clone());
        if let (Some(observed), Some(current)) = (&mut observed, primary) {
            if let Some((id, generation)) = self.started.lock().unwrap().get(&desired.id) {
                if *id == current.id {
                    observed.generation = *generation;
                }
            }
        }
        let decision = decide_reconcile(desired, observed.as_ref());
        match (decision, primary) {
            (ReconcileDecision::Stop, _) => self.stop_replica(desired, name, containers).await,
            (ReconcileDecision::Remove, _) => self.remove_replica(desired, name, containers).await,
            (ReconcileDecision::Noop, Some(existing)) => {
                self.keep_running(desired, name, existing).await
            }
            (ReconcileDecision::Start, Some(existing)) => {
                info!(replica = %desired.id, container = %existing.id, "starting existing container");
                self.remove_extra(containers).await?;
                let output = self.exec_args(&["start", &existing.id]).await?;
                if !output.success {
                    // Keep the container: its writable layer may be the only copy of the data.
                    let mut failed = observed_as(desired, "failed", &existing.id);
                    failed.ready = false;
                    failed.message = format!("start failed: {}", output.stderr.trim());
                    failed.log_lines = self.logs(&existing.id, 40).await.unwrap_or_default();
                    return Ok(failed);
                }
                self.started.lock().unwrap().insert(
                    desired.id.clone(),
                    (existing.id.clone(), desired.desired_generation),
                );
                let effective = existing.with_published_port(desired);
                self.settle(&effective, &existing.id, &existing.id).await
            }
            (ReconcileDecision::Rolling, _) => {
                if let Some(current) = containers.main.first() {
                    info!(
                        replica = %desired.id,
                        generation = desired.desired_generation,
                        current_generation = current.observed.generation,
                        port = desired.host_port,
                        current_port = current.host_port,
                        new_port = surge_port(desired),
                        "rolling replica to the desired spec"
                    );
                }
                self.reconcile_rolling(desired, name, containers).await
            }
            (ReconcileDecision::ReportUnhealthy, Some(existing)) => {
                let mut failed = observed_as(desired, "failed", &existing.id);
                failed.ready = false;
                failed.log_lines = self.logs(&existing.id, 40).await.unwrap_or_default();
                failed.message = match self.inspect_any(&existing.id).await? {
                    Some(info) => unhealthy_message(&info),
                    None => "container unhealthy".into(),
                };
                self.remove_container(&existing.id).await?;
                Ok(failed)
            }
            (ReconcileDecision::Recreate, _) => {
                info!(replica = %desired.id, "recreating replica with the desired spec");
                self.recreate(desired, name, containers).await
            }
            // `decide_reconcile` returns Noop/Start/ReportUnhealthy only for an existing container.
            (_, _) => {
                info!(replica = %desired.id, "running new container");
                let note = self.pull(&desired.image).await?;
                Ok(with_note(self.run_replica(desired, name).await?, note))
            }
        }
    }

    /// Stop before start, for apps that cannot have two containers at once. The old container
    /// comes back if the new one does not start.
    async fn recreate(
        &self,
        desired: &DesiredWorkload,
        name: &str,
        containers: &ReplicaContainers,
    ) -> Result<ObservedWorkload> {
        // Pull first: a bad image must not cost us the container we have.
        let note = self.pull(&desired.image).await?;
        self.remove_extra(containers).await?;
        let Some(old) = containers.main.first() else {
            return Ok(with_note(self.run_replica(desired, name).await?, note));
        };
        for duplicate in containers.duplicates() {
            self.remove_gracefully(&duplicate.id).await?;
        }
        if old.observed.state != ContainerState::Running {
            self.remove_gracefully(&old.id).await?;
            return Ok(with_note(self.run_replica(desired, name).await?, note));
        }
        let parked = format!("{name}-old");
        self.rename(&old.id, &parked).await?;
        let _ = self.exec_args(&["stop", &old.id]).await;
        let mut result = match self.run_replica(desired, name).await {
            Ok(observed) if observed.status == "running" => {
                self.remove_container(&old.id).await?;
                return Ok(with_note(observed, note));
            }
            Ok(observed) => observed,
            Err(error) => failed_as(desired, error.to_string()),
        };
        warn!(replica = %desired.id, message = %result.message, "update failed; starting the previous container");
        self.remove_container(name).await?;
        self.rename(&old.id, name).await?;
        let restored = self.exec_args(&["start", &old.id]).await?;
        result.container_id = old.id.clone();
        result.host_port = old.host_port;
        result.ready = restored.success;
        Ok(result)
    }

    async fn run_replica(&self, desired: &DesiredWorkload, name: &str) -> Result<ObservedWorkload> {
        let container_id = self.run(desired, name).await?;
        self.settle(desired, name, &container_id).await
    }

    /// Waits a moment after run/start and reports whether the container stayed up.
    async fn settle(
        &self,
        desired: &DesiredWorkload,
        target: &str,
        container_id: &str,
    ) -> Result<ObservedWorkload> {
        tokio::time::sleep(SETTLE).await;
        let info = self.inspect_any(target).await?;
        let running = info
            .as_ref()
            .is_some_and(|info| container_state(info) == ContainerState::Running);
        let mut observed = observed_as(
            desired,
            if running { "running" } else { "failed" },
            container_id,
        );
        observed.ready = running;
        observed.log_lines = self.logs(target, 40).await.unwrap_or_default();
        if !running {
            observed.message = match info {
                Some(info) => unhealthy_message(&info),
                None => "container exited or is restarting after start".into(),
            };
        }
        Ok(observed)
    }

    async fn keep_running(
        &self,
        desired: &DesiredWorkload,
        name: &str,
        existing: &ScannedContainer,
    ) -> Result<ObservedWorkload> {
        // Clean leftover surge container after a completed roll.
        let _ = self.remove_container(&format!("{name}-next")).await;
        // Report the port really published: after a roll whose report was lost, the control
        // plane still believes in the old one.
        let effective = existing.with_published_port(desired);
        let mut status = crate::probes::ProbeStatus {
            readiness: "pass".into(),
            liveness: "none".into(),
            message: String::new(),
        };
        let mut restart = false;
        let paused = existing.paused;
        if paused && !crate::volume_ops::is_frozen(&existing.name) {
            warn!(container = %existing.name, "an agent stopped in the middle of a backup: the app goes on");
            let _ = self.exec_args(&["unpause", &existing.id]).await;
        }
        match crate::probes::probe_spec(&effective) {
            // It cannot answer now, and it is not its fault.
            Ok(_) if paused => {}
            Err(error) => {
                status.readiness = "fail".into();
                status.message = format!("{error:#}");
            }
            Ok(spec) => {
                let check =
                    |probe| crate::probes::run_probe(self, probe, &effective, &existing.name);
                if let Err(error) = check(&spec.readiness).await {
                    status.readiness = "fail".into();
                    status.message = format!("readiness: {error}");
                }
                if !spec.liveness.is_off() {
                    let mut liveness = self
                        .liveness
                        .lock()
                        .unwrap()
                        .remove(&existing.id)
                        .unwrap_or_default();
                    if liveness.is_due(&spec.liveness, Instant::now()) {
                        liveness.record(check(&spec.liveness).await, Instant::now());
                    }
                    liveness.describe(&spec.liveness, &mut status);
                    restart = liveness.needs_restart(&spec.liveness);
                    self.liveness
                        .lock()
                        .unwrap()
                        .insert(existing.id.clone(), liveness);
                }
            }
        }
        let mut observed = observed_as(&effective, "running", &existing.id);
        observed.log_lines = self.logs(&existing.id, 40).await.unwrap_or_default();
        observed.message = status.message.clone();
        observed.ready = status.readiness == "pass";
        observed.probe_status_json = crate::probes::probe_status_json(&status);
        if restart {
            // The same image again: a restart is not an update.
            self.ensure_image(&desired.image).await?;
            self.remove_container(&existing.id).await?;
            observed.container_id = self.run(&effective, &existing.name).await?;
            observed.status = "deploying".into();
            observed.ready = false;
            observed.message = format!("liveness failed; restarted: {}", status.message);
        }
        Ok(observed)
    }

    /// Ack `stopped` (I4): sent only when no container of the replica is running.
    async fn stop_replica(
        &self,
        desired: &DesiredWorkload,
        name: &str,
        containers: &ReplicaContainers,
    ) -> Result<ObservedWorkload> {
        close_doors(containers).await;
        self.remove_extra(containers).await?;
        for container in &containers.main {
            if container.observed.state != ContainerState::Stopped {
                let _ = self.exec_args(&["stop", &container.id]).await?;
            }
            let still_up = self
                .inspect_any(&container.id)
                .await?
                .is_some_and(|info| container_state(&info) != ContainerState::Stopped);
            if still_up {
                return Ok(not_stopped(desired, container, "stop"));
            }
        }
        let container_id = containers.primary().map(|c| c.id.as_str());
        let mut observed = observed_as(desired, "stopped", container_id.unwrap_or_default());
        observed.log_lines = vec![format!("stopped {name}")];
        Ok(observed)
    }

    /// Ack for delete/drain (I4): sent only after inspect confirms every container is gone.
    async fn remove_replica(
        &self,
        desired: &DesiredWorkload,
        name: &str,
        containers: &ReplicaContainers,
    ) -> Result<ObservedWorkload> {
        close_doors(containers).await;
        for container in containers.all() {
            self.remove_container(&container.id).await?;
            if self.inspect_any(&container.id).await?.is_some() {
                return Ok(not_stopped(desired, container, "remove"));
            }
        }
        let mut observed = observed_as(desired, "stopped", "");
        observed.log_lines = vec![format!("removed {name}")];
        Ok(observed)
    }

    /// Removes what an update left: the surge container and the replaced one.
    async fn remove_extra(&self, containers: &ReplicaContainers) -> Result<()> {
        for container in containers.surge.iter().chain(&containers.replaced) {
            self.remove_container(&container.id).await?;
        }
        Ok(())
    }

    /// The app gets its stop signal and time to finish its requests.
    async fn remove_gracefully(&self, id: &str) -> Result<()> {
        let _ = self.exec_args(&["stop", id]).await;
        self.remove_container(id).await
    }

    /// Removes the containers replaced by a rolling update once nobody sends them traffic: the
    /// control plane knows the new port and the proxy uses it. Call it after applying the proxy
    /// plan of the same cycle. `REPLACED_MAX` is the limit when the proxy never confirms (#517).
    pub async fn remove_replaced(&self, desired: &[DesiredWorkload], proxy_ready: bool) {
        if self.replaced.lock().unwrap().is_empty() {
            return;
        }
        let Ok(inventory) = self.scan_containers().await else {
            return;
        };
        for old in inventory.iter().filter(|c| c.name.ends_with("-old")) {
            let containers = ReplicaContainers::select(&inventory, &old.replica_id);
            let Some(current) = containers.main.first() else {
                continue; // The next cycle gives it its name back.
            };
            let switched = proxy_ready
                && desired
                    .iter()
                    .any(|d| d.id == old.replica_id && d.host_port == current.host_port);
            let since = self.replaced.lock().unwrap().get(&old.id).copied();
            if switched || since.is_some_and(|seen| seen.elapsed() > REPLACED_MAX) {
                info!(replica = %old.replica_id, container = %old.id, "removing the replaced container");
                if let Err(error) = self.remove_gracefully(&old.id).await {
                    warn!(%error, container = %old.id, "could not remove the replaced container");
                }
            }
        }
    }

    /// Remembers the replaced containers of this scan, also after an agent restart.
    fn track_replaced(&self, inventory: &[ScannedContainer]) {
        let mut replaced = self.replaced.lock().unwrap();
        let found = |id: &str| {
            inventory
                .iter()
                .any(|c| c.id == id && c.name.ends_with("-old"))
        };
        replaced.retain(|id, _| found(id));
        for old in inventory.iter().filter(|c| c.name.ends_with("-old")) {
            replaced.entry(old.id.clone()).or_insert_with(Instant::now);
        }
    }

    /// Start-before-stop: bring up `{name}-next` on the surge port, check it, then swap names.
    /// The old container keeps running as `{name}-old` until the proxy sends its traffic to the
    /// new one: see [`Runtime::remove_replaced`].
    async fn reconcile_rolling(
        &self,
        desired: &DesiredWorkload,
        name: &str,
        containers: &ReplicaContainers,
    ) -> Result<ObservedWorkload> {
        let Some(old) = containers.main.first() else {
            return self.run_replica(desired, name).await;
        };
        // While the new container is not in charge, the old one is what the user has.
        let not_yet = |status: &str, message: String, logs: Vec<String>| {
            let mut observed = observed_as(desired, status, &old.id);
            observed.host_port = old.host_port;
            observed.message = message;
            observed.log_lines = logs;
            observed
        };
        let next = format!("{name}-next");
        let surge = surge_port(desired);
        let mut surge_desired = desired.clone();
        surge_desired.host_port = surge;

        // This order is older than the last update: the next one brings a free port (#548).
        if [Some(old), containers.replaced.as_ref()]
            .into_iter()
            .flatten()
            .any(|container| container.host_port == surge)
        {
            let mut waiting = not_yet("deploying", "waiting for a free port".into(), Vec::new());
            waiting.observed_generation = desired.desired_generation.saturating_sub(1);
            return Ok(waiting);
        }

        if let Some(existing_next) = self.inspect_running(&next).await? {
            let generation = label_generation(&existing_next);
            if generation != desired.desired_generation {
                let _ = self.remove_container(&next).await;
            }
        }

        let mut note = None;
        if self.inspect_running(&next).await?.is_none() {
            let started = async {
                let note = self.pull(&desired.image).await?;
                self.remove_container(&next).await?;
                self.run(&surge_desired, &next).await?;
                anyhow::Ok(note)
            }
            .await;
            note = match started {
                Ok(note) => note,
                Err(error) => {
                    let _ = self.remove_container(&next).await;
                    return Ok(not_yet("failed", error.to_string(), Vec::new()));
                }
            };
            tokio::time::sleep(SETTLE).await;
        }

        if self.inspect_running(&next).await?.is_none() {
            let logs = self.logs(&next, 40).await.unwrap_or_default();
            let message = if let Some(info) = self.inspect_any(&next).await? {
                unhealthy_message(&info)
            } else {
                "rolling surge container exited".into()
            };
            let _ = self.remove_container(&next).await;
            return Ok(not_yet("failed", message, logs));
        }

        if let Err(error) = surge_ready(self, &surge_desired, &next).await {
            let logs = self.logs(&next, 40).await.unwrap_or_default();
            let mut waiting = not_yet(
                "deploying",
                format!("rolling readiness pending: {error}"),
                logs,
            );
            waiting.observed_generation = desired.desired_generation.saturating_sub(1);
            return Ok(with_note(waiting, note));
        }

        // A second update can start before the previous one ended.
        if let Some(replaced) = &containers.replaced {
            self.remove_gracefully(&replaced.id).await?;
        }
        for duplicate in containers.duplicates() {
            self.remove_gracefully(&duplicate.id).await?;
        }
        // Nothing is removed until both names are right, so a refused rename costs nothing (#372).
        if let Err(error) = self.rename(&old.id, &format!("{name}-old")).await {
            let _ = self.remove_container(&next).await;
            return Ok(not_yet("failed", error.to_string(), Vec::new()));
        }
        if let Err(error) = self.rename(&next, name).await {
            self.rename(&old.id, name).await?;
            let _ = self.remove_container(&next).await;
            return Ok(not_yet("failed", error.to_string(), Vec::new()));
        }
        self.replaced
            .lock()
            .unwrap()
            .insert(old.id.clone(), Instant::now());

        let container_id = self
            .inspect_running(name)
            .await?
            .and_then(|info| {
                info.get("Id")
                    .and_then(|value| value.as_str())
                    .map(str::to_string)
            })
            .unwrap_or_default();
        let mut observed = observed_as(desired, "running", &container_id);
        observed.log_lines = self.logs(name, 40).await.unwrap_or_default();
        observed.message = format!("rolled via surge port {surge}");
        observed.host_port = surge;
        Ok(with_note(observed, note))
    }

    pub(crate) fn bin(&self) -> &'static str {
        ContainerCommandBuilder::binary(self)
    }

    pub(crate) async fn engine_capture(
        &self,
        args: &[String],
        dir: Option<&std::path::Path>,
    ) -> Result<(bool, String)> {
        let (mut command, stdin) = private_args::command(self.bin(), args);
        crate::compose_guard::hide_own_settings(&mut command);
        command
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            // A build that hits its timeout drops this future; the child must not outlive it.
            .kill_on_drop(true);
        if let Some(path) = dir {
            command.current_dir(path);
        }
        let output = private_args::output(command, stdin)
            .await
            .context("engine command")?;
        let mut text = String::from_utf8_lossy(&output.stdout).to_string();
        text.push_str(&String::from_utf8_lossy(&output.stderr));
        Ok((output.status.success(), text))
    }

    async fn image_exists(&self, image: &str) -> bool {
        self.exec_args(&["image", "inspect", image])
            .await
            .map(|output| output.success)
            .unwrap_or(false)
    }

    /// Asks the registry for the image, because a tag such as `latest` changes (#373). When that is
    /// not possible and the node has the image, uses it and returns a note for the logs.
    pub(crate) async fn pull(&self, image: &str) -> Result<Option<String>> {
        crate::images::uses(image).await;
        let here = self.image_exists(image).await;
        if here && never_changes(image) {
            return Ok(None);
        }
        let before = crate::images::id_if_own(image).await;
        let output = self.runner.exec(&build_pull_argv(image)).await?;
        if output.success {
            if !here {
                crate::images::own(image, false).await;
            }
            crate::images::lost_its_name(before, image).await;
            return Ok(None);
        }
        // The last line is the reason. The panel shows it, so it has to be short.
        let reason = output.stderr.trim().lines().last().unwrap_or_default();
        let reason: String = reason.chars().take(300).collect();
        if !here {
            bail!("pull {image} failed: {reason}");
        }
        warn!(%image, %reason, "could not pull the image; using the one on this server");
        Ok(Some(format!(
            "could not download {image}, using the copy on this server: {reason}"
        )))
    }

    /// Any copy of the image is enough.
    pub(crate) async fn ensure_image(&self, image: &str) -> Result<()> {
        crate::images::uses(image).await;
        if !self.image_exists(image).await {
            self.pull(image).await?;
        }
        Ok(())
    }

    async fn run(&self, desired: &DesiredWorkload, name: &str) -> Result<String> {
        let mut desired = desired.clone();
        if !desired.network_name.trim().is_empty() {
            let created = self.ensure_network(desired.network_name.trim()).await;
            let of_project = project_network_name(&desired.project_id)
                .is_ok_and(|network| network == desired.network_name);
            if let (Err(error), true) = (created, of_project) {
                warn!(%error, workload_id = %desired.id, "app starts without the project network");
                desired.network_name.clear();
            }
        }
        let desired = &desired;
        let workload_id = parent_workload_id(desired);
        for mount in parse_volume_mounts(&desired.volume_mounts_json) {
            let docker_name = docker_volume_name(workload_id, &mount.name);
            let _ = self.exec_args(&["volume", "create", &docker_name]).await;
        }
        if desired.identity {
            (crate::identity::prepare(workload_id).await).context("the identity of the app")?;
        }
        let args = build_run_argv(desired, name);
        let doors = crate::idle::doors();
        if let Some(doors) = doors {
            if desired.idle_seconds > 0 {
                doors.prepare(desired).await?;
            } else {
                doors.close(desired.host_port).await;
            }
        }

        let output = self.runner.exec(&args).await?;
        let id = output.stdout.trim().to_string();
        if let Some(doors) = doors.filter(|_| desired.idle_seconds > 0) {
            if !output.success || doors.attach(desired.host_port, &id).await.is_err() {
                doors.close(desired.host_port).await;
            }
        }
        if !output.success {
            bail!("run failed: {}", output.stderr.trim());
        }
        Ok(id)
    }

    async fn remove_container(&self, name: &str) -> Result<()> {
        // Callers verify removal with inspect when it matters (delete ack).
        let _ = self.runner.exec(&build_remove_argv(name)).await?;
        Ok(())
    }

    async fn rename(&self, from: &str, to: &str) -> Result<()> {
        let output = self.exec_args(&["rename", from, to]).await?;
        if !output.success {
            bail!("rename {from} to {to} failed: {}", output.stderr.trim());
        }
        Ok(())
    }

    pub(crate) async fn run_args(&self, args: &[String]) -> Result<CommandOutput> {
        self.runner.exec(args).await
    }

    pub(crate) async fn exec_args(&self, args: &[&str]) -> Result<CommandOutput> {
        let args: Vec<String> = args.iter().map(|arg| arg.to_string()).collect();
        self.runner.exec(&args).await
    }

    /// Deletes a volume; returns norix-volume-op:… message for the control plane.
    async fn apply_volume_op(&self, desired: &DesiredWorkload) -> Option<String> {
        let raw = desired.volume_pending_op_json.trim();
        if raw.is_empty() || raw == "null" {
            return None;
        }
        let op: serde_json::Value = serde_json::from_str(raw).ok()?;
        let id = op.get("id")?.as_str()?.trim();
        let kind = op.get("op")?.as_str()?.trim().to_ascii_lowercase();
        let name = op.get("name")?.as_str()?.trim();
        if id.is_empty() || name.is_empty() {
            return None;
        }
        let workload_id = parent_workload_id(desired);
        let docker_name = docker_volume_name(workload_id, name);
        match kind.as_str() {
            "delete" => {
                // Best-effort remove containers using the volume, then rm volume.
                let inventory = self.scan_containers().await.unwrap_or_default();
                for container in ReplicaContainers::select(&inventory, &desired.id).all() {
                    let _ = self.remove_container(&container.id).await;
                }
                let output = Command::new(self.bin())
                    .args(["volume", "rm", "-f", &docker_name])
                    .output()
                    .await;
                match output {
                    Ok(out) if out.status.success() => Some(format!("norix-volume-op:{id}:done:")),
                    Ok(out) => Some(format!(
                        "norix-volume-op:{id}:failed:{}",
                        String::from_utf8_lossy(&out.stderr).trim()
                    )),
                    Err(err) => Some(format!("norix-volume-op:{id}:failed:{err}")),
                }
            }
            _ => Some(format!("norix-volume-op:{id}:failed:unknown operation")),
        }
    }

    pub(crate) async fn ensure_network(&self, name: &str) -> Result<()> {
        let inspect = Command::new(self.bin())
            .args(["network", "inspect", name])
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .status()
            .await;
        if inspect.map(|s| s.success()).unwrap_or(false) {
            return Ok(());
        }
        let status = Command::new(self.bin())
            .args(["network", "create", name])
            .stdout(Stdio::null())
            .stderr(Stdio::piped())
            .status()
            .await
            .context("docker network create")?;
        if !status.success() {
            // Race: another reconciler created it.
            let again = Command::new(self.bin())
                .args(["network", "inspect", name])
                .stdout(Stdio::null())
                .stderr(Stdio::null())
                .status()
                .await;
            if again.map(|s| s.success()).unwrap_or(false) {
                return Ok(());
            }
            bail!("could not create network {name}");
        }
        Ok(())
    }

    pub(crate) async fn inspect_any(&self, name: &str) -> Result<Option<serde_json::Value>> {
        let output = self.exec_args(&["inspect", name]).await?;
        if !output.success {
            if is_not_found(&output.stderr) {
                return Ok(None);
            }
            bail!("inspect {name} failed: {}", output.stderr.trim());
        }
        let parsed: serde_json::Value =
            serde_json::from_str(&output.stdout).context("parse inspect json")?;
        let Some(first) = parsed.as_array().and_then(|items| items.first()) else {
            return Ok(None);
        };
        Ok(Some(first.clone()))
    }

    async fn inspect_running(&self, name: &str) -> Result<Option<serde_json::Value>> {
        let Some(first) = self.inspect_any(name).await? else {
            return Ok(None);
        };
        if container_state(&first) == ContainerState::Running {
            Ok(Some(first))
        } else {
            Ok(None)
        }
    }

    async fn logs(&self, name: &str, tail: usize) -> Result<Vec<String>> {
        let output = self
            .exec_args(&["logs", "--tail", &tail.to_string(), name])
            .await?;
        let combined = format!("{}\n{}", output.stdout, output.stderr);
        Ok(combined
            .lines()
            .map(str::trim)
            .filter(|line| !line.is_empty())
            .map(str::to_string)
            .collect())
    }
}

/// A Norix workload container found on the node.
#[derive(Debug, Clone)]
pub(crate) struct ScannedContainer {
    pub id: String,
    pub name: String,
    pub workload_id: String,
    pub replica_id: String,
    pub observed: ObservedContainer,
    pub host_port: i32,
    /// It has a door: its port is not one of Docker.
    door: bool,
    pub restart_count: i32,
    /// For a backup of its volume (#798).
    paused: bool,
    created: String,
}

impl ScannedContainer {
    fn from_inspect(info: &serde_json::Value) -> Self {
        let text = |key: &str| {
            info.get(key)
                .and_then(|value| value.as_str())
                .unwrap_or_default()
                .to_string()
        };
        let workload_id = label(info, "norix.workload_id").to_string();
        // Before #315 `norix.workload_id` held the replica id.
        let replica_id = match label(info, "norix.replica_id") {
            "" => workload_id.clone(),
            value => value.to_string(),
        };
        let door: i32 = label(info, DOOR).parse().unwrap_or(0);
        Self {
            id: text("Id"),
            name: text("Name").trim_start_matches('/').to_string(),
            workload_id,
            replica_id,
            observed: ObservedContainer {
                state: container_state(info),
                generation: label_generation(info),
                image: config_image(info).to_string(),
                spec_hash: label(info, "norix.spec_hash").to_string(),
            },
            host_port: if door > 0 { door } else { published_port(info) },
            door: door > 0,
            restart_count: info
                .get("RestartCount")
                .and_then(|value| value.as_i64())
                .unwrap_or(0) as i32,
            paused: info
                .pointer("/State/Paused")
                .and_then(|value| value.as_bool())
                .unwrap_or(false),
            created: text("Created"),
        }
    }

    fn with_published_port(&self, desired: &DesiredWorkload) -> DesiredWorkload {
        let mut effective = desired.clone();
        if self.host_port > 0 {
            effective.host_port = self.host_port;
        }
        effective
    }
}

/// Containers of one replica, identified by label and not by name.
#[derive(Debug, Default)]
pub(crate) struct ReplicaContainers {
    /// Best candidate first: running before the rest, then most recent.
    main: Vec<ScannedContainer>,
    /// `<name>-next`, alive only while a roll is in progress.
    surge: Option<ScannedContainer>,
    /// `<name>-old`, already replaced, alive until the proxy stops using it.
    replaced: Option<ScannedContainer>,
}

impl ReplicaContainers {
    fn select(inventory: &[ScannedContainer], replica_id: &str) -> Self {
        let (mut surge, mut main): (Vec<_>, Vec<_>) = inventory
            .iter()
            .filter(|c| c.replica_id == replica_id)
            .cloned()
            .partition(|c| c.name.ends_with("-next"));
        let (mut replaced, rest): (Vec<_>, Vec<_>) =
            main.into_iter().partition(|c| c.name.ends_with("-old"));
        main = rest;
        main.sort_by(|a, b| {
            let running = |c: &ScannedContainer| c.observed.state == ContainerState::Running;
            (running(b), &b.created).cmp(&(running(a), &a.created))
        });
        Self {
            main,
            surge: surge.pop(),
            replaced: replaced.pop(),
        }
    }

    fn primary(&self) -> Option<&ScannedContainer> {
        self.main
            .first()
            .or(self.surge.as_ref())
            .or(self.replaced.as_ref())
    }

    fn duplicates(&self) -> &[ScannedContainer] {
        self.main.get(1..).unwrap_or_default()
    }

    fn all(&self) -> impl Iterator<Item = &ScannedContainer> {
        self.main.iter().chain(&self.surge).chain(&self.replaced)
    }

    fn duplicate_message(&self) -> Option<String> {
        let names: Vec<&str> = self.duplicates().iter().map(|c| c.name.as_str()).collect();
        if names.is_empty() {
            return None;
        }
        Some(format!(
            "duplicate containers for this replica: {} (using {})",
            names.join(", "),
            self.main[0].name
        ))
    }
}

fn observed_as(desired: &DesiredWorkload, status: &str, container_id: &str) -> ObservedWorkload {
    ObservedWorkload {
        id: desired.id.clone(),
        status: status.into(),
        container_id: container_id.into(),
        observed_generation: desired.desired_generation,
        message: String::new(),
        host_port: desired.host_port,
        log_lines: Vec::new(),
        ready: true,
        probe_status_json: "{}".into(),
        idle: None,
    }
}

fn with_note(mut observed: ObservedWorkload, note: Option<String>) -> ObservedWorkload {
    observed.log_lines.splice(0..0, note);
    observed
}

/// An image pinned by digest, or one that Norix built: its tag is the id of the build, and it may
/// exist only on this node. See `ImageTagFor` in the control plane.
fn never_changes(image: &str) -> bool {
    if image.contains("@sha256:") {
        return true;
    }
    let Some((name, tag)) = image.rsplit_once(':') else {
        return false;
    };
    let mut parts = name.rsplit('/').skip(1);
    parts.next() == Some("norix") && tag.len() == 8 && tag.bytes().all(|b| b.is_ascii_hexdigit())
}

fn failed_as(desired: &DesiredWorkload, message: String) -> ObservedWorkload {
    let mut failed = observed_as(desired, "failed", "");
    failed.message = message;
    failed.ready = false;
    failed
}

/// The engine refused: report what is true (still there) so the control plane keeps asking.
/// `failed` would be wrong here, because it can trigger an automatic rollback.
fn not_stopped(
    desired: &DesiredWorkload,
    container: &ScannedContainer,
    verb: &str,
) -> ObservedWorkload {
    let mut observed = observed_as(desired, "running", &container.id);
    observed.message = format!("could not {verb} container {}", container.name);
    observed
}

#[derive(Debug, Clone)]
struct VolumeMountSpec {
    name: String,
    mount_path: String,
    read_only: bool,
}

fn parse_volume_mounts(raw: &str) -> Vec<VolumeMountSpec> {
    let raw = raw.trim();
    if raw.is_empty() || raw == "null" || raw == "[]" {
        return Vec::new();
    }
    let Ok(value) = serde_json::from_str::<serde_json::Value>(raw) else {
        return Vec::new();
    };
    let Some(arr) = value.as_array() else {
        return Vec::new();
    };
    let mut out = Vec::new();
    for item in arr {
        let name = item
            .get("name")
            .and_then(|v| v.as_str())
            .unwrap_or("")
            .trim()
            .to_string();
        let mount_path = item
            .get("mount_path")
            .and_then(|v| v.as_str())
            .unwrap_or("")
            .trim()
            .to_string();
        if name.is_empty() || !mount_path.starts_with('/') || mount_path == "/" {
            continue;
        }
        if mount_path.contains("..") {
            continue;
        }
        let read_only = item
            .get("read_only")
            .and_then(|v| v.as_bool())
            .unwrap_or(false);
        out.push(VolumeMountSpec {
            name,
            mount_path,
            read_only,
        });
    }
    out
}

fn docker_volume_name(workload_id: &str, logical: &str) -> String {
    let id = workload_id.replace('-', "");
    let id = if id.len() > 12 { &id[..12] } else { &id };
    let mut name = logical.to_ascii_lowercase();
    name = name
        .chars()
        .map(|c| match c {
            'a'..='z' | '0'..='9' | '-' | '_' | '.' => c,
            _ => '-',
        })
        .collect();
    if name.is_empty() {
        name = "data".into();
    }
    if name.len() > 40 {
        name.truncate(40);
    }
    format!("norix-wv-{id}-{name}")
}

fn container_name(workload_id: &str) -> String {
    let compact: String = workload_id
        .chars()
        .filter(|ch| ch.is_ascii_hexdigit())
        .collect();
    format!("norix-{}", &compact[..compact.len().min(12)])
}

fn label<'a>(info: &'a serde_json::Value, key: &str) -> &'a str {
    info.get("Config")
        .and_then(|cfg| cfg.get("Labels"))
        .and_then(|labels| labels.get(key))
        .and_then(|value| value.as_str())
        .unwrap_or_default()
}

fn label_generation(info: &serde_json::Value) -> i64 {
    label(info, "norix.generation").parse().unwrap_or(0)
}

fn container_state(info: &serde_json::Value) -> ContainerState {
    let flag = |path: &str| {
        info.pointer(path)
            .and_then(|value| value.as_bool())
            .unwrap_or(false)
    };
    // Docker reports Running=true while Restarting=true during crash loops.
    if flag("/State/Restarting") || (flag("/State/Running") && flag("/State/OOMKilled")) {
        ContainerState::Unhealthy
    } else if flag("/State/Running") {
        ContainerState::Running
    } else {
        ContainerState::Stopped
    }
}

/// First published host port; 0 when the engine does not expose it.
fn published_port(info: &serde_json::Value) -> i32 {
    // HostConfig survives a stop; NetworkSettings is only filled while running.
    ["/HostConfig/PortBindings", "/NetworkSettings/Ports"]
        .iter()
        .filter_map(|path| info.pointer(path)?.as_object())
        .flat_map(|ports| ports.values())
        .filter_map(|bindings| bindings.as_array()?.first()?.get("HostPort")?.as_str())
        .find_map(|port| port.parse().ok())
        .unwrap_or(0)
}

fn is_not_found(stderr: &str) -> bool {
    let text = stderr.to_ascii_lowercase();
    text.contains("no such") || text.contains("not found")
}

fn config_image(info: &serde_json::Value) -> &str {
    info.get("Config")
        .and_then(|cfg| cfg.get("Image"))
        .and_then(|value| value.as_str())
        .unwrap_or_default()
}

fn is_rolling(desired: &DesiredWorkload) -> bool {
    let strategy = desired.update_strategy.trim().to_ascii_lowercase();
    strategy.is_empty() || strategy == "rolling"
}

/// Same check as after the update: an app that would be `unready` does not replace one that works.
async fn surge_ready<R: CommandRunner>(
    runtime: &Runtime<R>,
    desired: &DesiredWorkload,
    name: &str,
) -> Result<()> {
    let spec = crate::probes::parse_probe_spec(&desired.probe_spec_json)?;
    match spec.readiness.r#type.trim().to_ascii_lowercase().as_str() {
        "none" | "off" => Ok(()),
        "exec" => crate::probes::run_probe(runtime, &spec.readiness, desired, name)
            .await
            .context("readiness"),
        _ => {
            readiness_check(
                crate::idle::behind(desired.host_port),
                desired.container_port,
                &desired.readiness_path,
            )
            .await
        }
    }
}

async fn close_doors(containers: &ReplicaContainers) {
    for container in containers.all().filter(|one| one.door) {
        if let Some(doors) = crate::idle::doors() {
            doors.close(container.host_port).await;
        }
    }
}

/// Whether an app that wakes up can take its first visit. The port alone says nothing: Docker accepts a
/// connection before the app listens, and then closes it.
pub(crate) async fn answers(runtime: &Runtime, app: &crate::idle::Saved, port: u16) -> bool {
    let Ok(spec) = crate::probes::parse_probe_spec(&app.probe_spec_json) else {
        return false;
    };
    let desired = DesiredWorkload {
        host_port: port.into(),
        ..Default::default()
    };
    let path = app.readiness_path.trim();
    match spec.readiness.r#type.trim().to_ascii_lowercase().as_str() {
        "exec" => crate::probes::run_probe(runtime, &spec.readiness, &desired, &app.container)
            .await
            .is_ok(),
        "http" if path.is_empty() || path.starts_with('/') => {
            let url = format!("http://127.0.0.1:{port}/{}", path.trim_start_matches('/'));
            let client = reqwest::Client::builder().timeout(Duration::from_secs(3));
            let Ok(client) = client.build() else {
                return false;
            };
            match client.get(&url).send().await {
                Ok(response) => response.status().as_u16() < 500,
                // It may not speak HTTP, or be slow with this page.
                Err(_) => stays_open(port).await,
            }
        }
        _ => stays_open(port).await,
    }
}

async fn stays_open(port: u16) -> bool {
    let Ok(mut stream) = TcpStream::connect(("127.0.0.1", port)).await else {
        return false;
    };
    let mut first = [0];
    let read = tokio::io::AsyncReadExt::read(&mut stream, &mut first);
    match tokio::time::timeout(Duration::from_millis(150), read).await {
        Ok(read) => matches!(read, Ok(1)),
        Err(_) => true,
    }
}

async fn readiness_check(host_port: i32, _container_port: i32, path: &str) -> Result<()> {
    let path = if path.trim().is_empty() {
        "/"
    } else if path.starts_with('/') {
        path.trim()
    } else {
        return tcp_ready(host_port).await;
    };
    let url = format!("http://127.0.0.1:{host_port}{path}");
    let client = reqwest::Client::builder()
        .timeout(std::time::Duration::from_secs(3))
        .build()
        .context("readiness http client")?;
    match client.get(&url).send().await {
        Ok(resp) if resp.status().as_u16() < 500 => Ok(()),
        Ok(resp) => bail!("readiness HTTP {}", resp.status()),
        Err(_) => tcp_ready(host_port).await,
    }
}

/// `as u16` would silently check another port.
pub(crate) fn checked_port(port: i32) -> Result<u16> {
    u16::try_from(port)
        .ok()
        .filter(|port| *port > 0)
        .with_context(|| format!("port {port} is out of range"))
}

async fn tcp_ready(host_port: i32) -> Result<()> {
    match TcpStream::connect(("127.0.0.1", checked_port(host_port)?)).await {
        Ok(_) => Ok(()),
        Err(err) => bail!("readiness TCP {host_port}: {err}"),
    }
}

pub fn is_container_runtime(runtime: &str) -> bool {
    matches!(
        runtime.trim().to_ascii_lowercase().as_str(),
        "" | "container"
            | "docker-compose"
            | "static-site"
            | "runtime_type_container"
            | "1"
            | "2"
            | "5"
    )
}

pub fn is_microvm_runtime(runtime: &str) -> bool {
    matches!(
        runtime.trim().to_ascii_lowercase().as_str(),
        "microvm" | "runtime_type_microvm" | "3"
    )
}

pub fn is_wasm_runtime(runtime: &str) -> bool {
    matches!(
        runtime.trim().to_ascii_lowercase().as_str(),
        "wasm" | "runtime_type_wasm" | "4"
    )
}

fn normalize_image(value: &str) -> &str {
    value
        .trim()
        .trim_matches('"')
        .trim_start_matches("docker.io/")
        .trim_start_matches("index.docker.io/")
        .trim_start_matches("library/")
}

fn unhealthy_message(info: &serde_json::Value) -> String {
    let status = info
        .pointer("/State/Status")
        .and_then(|value| value.as_str())
        .unwrap_or_default();
    let error = info
        .pointer("/State/Error")
        .and_then(|value| value.as_str())
        .unwrap_or_default();
    let exit = info
        .pointer("/State/ExitCode")
        .and_then(|value| value.as_i64())
        .unwrap_or(0);
    let restarting = info
        .pointer("/State/Restarting")
        .and_then(|value| value.as_bool())
        .unwrap_or(false);
    let mut parts = Vec::new();
    if !status.is_empty() {
        parts.push(format!("status={status}"));
    }
    if restarting {
        parts.push("restarting".into());
    }
    if exit != 0 {
        parts.push(format!("exit={exit}"));
    }
    if !error.is_empty() {
        parts.push(error.to_string());
    }
    if parts.is_empty() {
        "container unhealthy".into()
    } else {
        format!("container unhealthy: {}", parts.join(" "))
    }
}

fn image_matches(running: &str, desired: &str) -> bool {
    let running = normalize_image(running);
    let desired = normalize_image(desired);

    if running == desired {
        return true;
    }

    let running_last = running.rsplit('/').next().unwrap_or(running);
    let desired_last = desired.rsplit('/').next().unwrap_or(desired);
    if running_last == desired_last {
        return true;
    }

    running.ends_with(&format!("/{desired}"))
}

async fn command_ok(bin: &str, args: &[&str]) -> bool {
    Command::new(bin)
        .args(args)
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .status()
        .await
        .map(|status| status.success())
        .unwrap_or(false)
}

#[cfg(test)]
mod tests {
    use super::{
        build_run_argv, container_name, decide_reconcile, image_matches, prefer_engine, spec_hash,
        ContainerCommandBuilder, ContainerState, Engine, FakeRuntime, ObservedContainer,
        ReconcileDecision,
    };
    use crate::client::DesiredWorkload;
    use std::collections::HashMap;

    fn desired(action: &str, generation: i64, image: &str) -> DesiredWorkload {
        DesiredWorkload {
            id: "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee".into(),
            project_id: "proj1".into(),
            name: "api".into(),
            image: image.into(),
            env_vars: HashMap::new(),
            cpu_shares: 0,
            memory_limit_mb: 256,
            host_port: 8080,
            container_port: 80,
            desired_generation: generation,
            action: action.into(),
            runtime: "container".into(),
            network_name: String::new(),
            network_alias: String::new(),
            update_strategy: "rolling".into(),
            surge_host_port: 0,
            readiness_path: String::new(),
            probe_spec_json: String::new(),
            volume_mounts_json: String::new(),
            volume_pending_op_json: String::new(),
            workload_id: String::new(),
            keep_container: false,
            identity: false,
            idle_seconds: 0,
            wake: 0,
        }
    }

    #[test]
    fn matches_same_image_and_registry_prefix() {
        assert!(image_matches(
            "docker.io/library/nginx:latest",
            "nginx:latest"
        ));
        assert!(image_matches("ghcr.io/acme/api:1.2.3", "api:1.2.3"));
        assert!(image_matches("ghcr.io/acme/nginx", "nginx"));
    }

    #[test]
    fn does_not_match_other_images_by_substring() {
        assert!(!image_matches(
            "ghcr.io/acme/nginx-prod:latest",
            "nginx:latest"
        ));
        assert!(!image_matches(
            "ghcr.io/acme/not-nginx:latest",
            "nginx:latest"
        ));
        assert!(!image_matches("ghcr.io/acme/myapi:1.2.3", "api:1.2.3"));
        assert!(!image_matches(
            "ghcr.io/acme/my-nginx:latest",
            "nginx:latest"
        ));
    }

    #[test]
    fn prefer_engine_prefers_docker_then_nerdctl() {
        assert_eq!(prefer_engine(true, true), Some(Engine::Docker));
        assert_eq!(prefer_engine(true, false), Some(Engine::Docker));
        assert_eq!(prefer_engine(false, true), Some(Engine::Nerdctl));
        assert_eq!(prefer_engine(false, false), None);
    }

    #[test]
    fn runtime_detection_helpers_classify_kinds() {
        assert!(super::is_container_runtime(""));
        assert!(super::is_container_runtime("container"));
        assert!(super::is_container_runtime("docker-compose"));
        assert!(super::is_microvm_runtime("microvm"));
        assert!(super::is_wasm_runtime("wasm"));
        assert!(!super::is_container_runtime("wasm"));
        assert!(!super::is_microvm_runtime("container"));
    }

    /// A container created by this agent from `desired`.
    fn container_of(desired: &DesiredWorkload, state: ContainerState) -> ObservedContainer {
        ObservedContainer {
            state,
            generation: desired.desired_generation,
            image: desired.image.clone(),
            spec_hash: spec_hash(desired),
        }
    }

    #[test]
    fn decide_reconcile_follows_i2_tree() {
        use ContainerState::{Running, Stopped, Unhealthy};
        use ReconcileDecision as D;

        let run = desired("run", 2, "nginx:2");
        let none = desired("none", 2, "nginx:2");
        let remove = desired("stop", 2, "nginx:2");
        let stop = DesiredWorkload {
            keep_container: true,
            ..remove.clone()
        };
        let recreate = DesiredWorkload {
            update_strategy: "recreate".into(),
            ..run.clone()
        };
        let mut other_env = run.clone();
        other_env.env_vars.insert("A".into(), "1".into());
        let other_env = |state| container_of(&other_env, state);
        let other_image = |state| container_of(&desired("run", 2, "nginx:1"), state);
        let same = |state| container_of(&run, state);
        let older = |state| container_of(&desired("run", 1, "nginx:2"), state);
        let legacy = |generation, state| ObservedContainer {
            generation,
            spec_hash: String::new(),
            ..same(state)
        };

        let cases = [
            ("absent + run", &run, None, D::Run),
            ("absent + ensure", &none, None, D::Run),
            ("running, same spec", &run, Some(same(Running)), D::Noop),
            (
                "running, other env",
                &run,
                Some(other_env(Running)),
                D::Rolling,
            ),
            (
                "running, other env, recreate strategy",
                &recreate,
                Some(other_env(Running)),
                D::Recreate,
            ),
            (
                "running, explicit restart",
                &run,
                Some(older(Running)),
                D::Rolling,
            ),
            ("stopped, same spec", &run, Some(same(Stopped)), D::Start),
            (
                "stopped, same spec, stop+start bumped generation",
                &run,
                Some(older(Stopped)),
                D::Start,
            ),
            (
                "stopped, other env",
                &run,
                Some(other_env(Stopped)),
                D::Recreate,
            ),
            ("unhealthy + run", &run, Some(same(Unhealthy)), D::Recreate),
            ("ensure: running", &none, Some(same(Running)), D::Noop),
            (
                "ensure: generation bumped by a volume backup",
                &none,
                Some(older(Running)),
                D::Noop,
            ),
            (
                "ensure: env drift waits for a deploy",
                &none,
                Some(other_env(Running)),
                D::Noop,
            ),
            (
                "ensure: other image",
                &none,
                Some(other_image(Running)),
                D::Rolling,
            ),
            (
                "ensure: stopped by hand",
                &none,
                Some(same(Stopped)),
                D::Start,
            ),
            (
                "ensure: crash loop",
                &none,
                Some(same(Unhealthy)),
                D::ReportUnhealthy,
            ),
            (
                "legacy container, same generation",
                &run,
                Some(legacy(2, Running)),
                D::Noop,
            ),
            (
                "legacy container, new generation",
                &run,
                Some(legacy(1, Running)),
                D::Rolling,
            ),
            (
                "legacy container, stopped",
                &run,
                Some(legacy(2, Stopped)),
                D::Start,
            ),
            ("stop, absent", &stop, None, D::Stop),
            ("stop, running", &stop, Some(same(Running)), D::Stop),
            ("delete, absent", &remove, None, D::Remove),
            ("delete, running", &remove, Some(same(Running)), D::Remove),
        ];
        for (name, desired, observed, expected) in cases {
            assert_eq!(
                decide_reconcile(desired, observed.as_ref()),
                expected,
                "{name}"
            );
        }
    }

    /// Property: whatever the desired and observed state, an existing container never yields
    /// `Run`. The input space is small, so check all of it instead of sampling.
    #[test]
    fn existing_container_never_yields_run() {
        let mut checked = 0;
        for action in ["run", "none", "", "stop", "deploy", "unknown"] {
            for strategy in ["rolling", "recreate", ""] {
                for keep_container in [true, false] {
                    for surge_host_port in [0, 20001] {
                        let want = DesiredWorkload {
                            update_strategy: strategy.into(),
                            keep_container,
                            surge_host_port,
                            ..desired(action, 5, "nginx:2")
                        };
                        for state in [
                            ContainerState::Running,
                            ContainerState::Stopped,
                            ContainerState::Unhealthy,
                        ] {
                            for generation in [0, 4, 5, 6] {
                                for image in ["nginx:2", "nginx:1", ""] {
                                    for hash in [spec_hash(&want), "other".into(), String::new()] {
                                        let observed = ObservedContainer {
                                            state,
                                            generation,
                                            image: image.into(),
                                            spec_hash: hash,
                                        };
                                        assert_ne!(
                                            decide_reconcile(&want, Some(&observed)),
                                            ReconcileDecision::Run,
                                            "{want:?} {observed:?}"
                                        );
                                        checked += 1;
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
        assert_eq!(checked, 6 * 3 * 2 * 2 * 3 * 4 * 3 * 3);
    }

    #[test]
    fn spec_hash_depends_on_the_spec_only() {
        let mut base = desired("run", 1, "nginx:1");
        for i in 0..20 {
            base.env_vars.insert(format!("K{i}"), i.to_string());
        }
        // Same content inserted in another order, other generation and action.
        let mut same = desired("none", 9, "nginx:1");
        for i in (0..20).rev() {
            same.env_vars.insert(format!("K{i}"), i.to_string());
        }
        assert_eq!(spec_hash(&base), spec_hash(&same));

        let changes: [fn(&mut DesiredWorkload); 6] = [
            |d| d.image = "nginx:2".into(),
            |d| d.host_port += 1,
            |d| d.container_port += 1,
            |d| d.memory_limit_mb += 1,
            |d| d.volume_mounts_json = r#"[{"name":"d","mount_path":"/d"}]"#.into(),
            |d| {
                d.env_vars.insert("K1".into(), "changed".into());
            },
        ];
        for (index, change) in changes.iter().enumerate() {
            let mut other = base.clone();
            change(&mut other);
            assert_ne!(spec_hash(&base), spec_hash(&other), "change {index}");
        }
    }

    #[test]
    fn fake_runtime_constructs_run_remove_pull_commands() {
        let fake = FakeRuntime { binary: "docker" };
        let mut d = desired("deploy", 3, "ghcr.io/acme/api:1");
        d.cpu_shares = 512;
        d.network_name = "norix-net".into();
        d.network_alias = "api".into();
        d.env_vars.insert("FOO".into(), "bar".into());
        d.volume_mounts_json = r#"[{"name":"data","mount_path":"/data","read_only":true}]"#.into();

        let name = container_name(&d.id);
        let args = fake.run_command(&d, &name);

        assert_eq!(fake.binary(), "docker");
        assert_eq!(args[0], "run");
        assert!(args.windows(2).any(|w| w == ["--name", name.as_str()]));
        assert!(args.windows(2).any(|w| w == ["-p", "8080:80"]));
        assert!(args.windows(2).any(|w| w == ["--memory", "256m"]));
        assert!(args.windows(2).any(|w| w == ["--cpu-shares", "512"]));
        assert!(args.windows(2).any(|w| w == ["--network", "norix-net"]));
        assert!(args.windows(2).any(|w| w == ["--network-alias", "api"]));
        assert!(args.iter().any(|a| a == "FOO=bar"));
        assert!(args.iter().any(|a| a.contains(":ro")));
        assert_eq!(args.last().map(String::as_str), Some("ghcr.io/acme/api:1"));
        assert!(args
            .iter()
            .any(|a| a == "norix.generation=3" || a.ends_with("norix.generation=3")));

        assert_eq!(
            fake.remove_command(&name),
            vec!["rm".to_string(), "-f".into(), name.clone()]
        );
        assert_eq!(
            fake.pull_command("nginx:latest"),
            vec!["pull".to_string(), "nginx:latest".into()]
        );

        // Same pure argv as the helper used by Runtime::run.
        assert_eq!(args, build_run_argv(&d, &name));
    }

    #[test]
    fn container_name_uses_hex_prefix() {
        assert_eq!(
            container_name("aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"),
            "norix-aaaaaaaabbbb"
        );
    }
}
