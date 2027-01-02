mod boot_adopt;
mod build;
mod capabilities;
mod client;
mod compose;
mod compose_guard;
mod compose_model;
mod config;
mod edge;
mod egress;
mod fsutil;
mod gitssrf;
mod identity;
mod idle;
mod images;
mod jobs;
mod log_drain_send;
mod log_drains;
mod managed_db;
mod managed_db_ops;
mod managed_replica;
mod microvm;
mod network;
mod private_args;
mod probes;
mod process;
mod proto_num;
mod runtime;
#[cfg(test)]
mod runtime_adopt_test;
mod sandbox;
mod sandbox_broker;
mod sandbox_channel;
mod sandbox_models;
mod sandbox_net;
mod sandbox_output;
mod sandbox_panel;
mod sandbox_recording;
mod sandbox_spans;
mod sandbox_store;
mod sandbox_terminal;
mod sandbox_volumes;
mod sandbox_watch;
mod shell;
mod ssh_key;
mod update;
mod usage;
mod vm;
mod vm_copies;
mod volume_ops;
mod wasm;

use std::collections::BTreeMap;
use std::path::Path;
use std::sync::Arc;
use std::time::Duration;

use anyhow::{bail, Context, Result};
use std::future::Future;
use tokio::signal;
use tokio::sync::{mpsc, oneshot, Mutex};
use tokio::time::{sleep, Instant};
use tracing::{debug, info, warn};

use crate::boot_adopt::InventoryVersion;
use crate::capabilities::detect;
use crate::client::{
    AgentClient, DesiredBuild, HeartbeatResult, NodeState, ObservedBuild, WatchDesiredResult,
};
use crate::config::Config;
use crate::runtime::{is_container_runtime, is_microvm_runtime, Runtime};

/// The newer answer, with the builds of both: the panel sends each build only once.
fn after(older: WatchDesiredResult, mut newer: WatchDesiredResult) -> WatchDesiredResult {
    let mut builds = older.desired.desired_builds;
    builds.append(&mut newer.desired.desired_builds);
    newer.desired.desired_builds = builds;
    newer
}

/// Runs one build. While it waits for a slot it reports `queued`, so the control plane
/// can show the queue. When it finishes it reports the result (#24).
async fn run_build_task(
    runtime: &Runtime,
    client: &AgentClient,
    state: &NodeState,
    build: &DesiredBuild,
) {
    let slots = build::slots();
    let permit = match slots.try_acquire() {
        Some(permit) => permit,
        None => {
            let waiting = ObservedBuild {
                id: build.id.clone(),
                status: "queued".into(),
                image: String::new(),
                message: "waiting for a build slot".into(),
                log_lines: vec![format!(
                    "queued: {} of {} build slots busy",
                    slots.busy(),
                    slots.limit()
                )],
            };
            report_build_result(client, state, &waiting).await;
            slots.acquire().await
        }
    };
    // Only now: it works for one hour, and the wait can be long.
    let observed = match build_access(client, state, build).await {
        Ok(build) => runtime.run_build_with_timeout(&build).await,
        Err(error) => ObservedBuild {
            id: build.id.clone(),
            status: "failed".into(),
            image: String::new(),
            message: format!("{error:#}"),
            log_lines: vec![format!("{error:#}")],
        },
    };
    drop(permit);
    report_build_result(client, state, &observed).await;
}

async fn build_access(
    client: &AgentClient,
    state: &NodeState,
    build: &DesiredBuild,
) -> Result<DesiredBuild> {
    let mut build = build.clone();
    if build.asks_git_token {
        build.git_token = client.git_token(state, &build.id).await?;
    }
    Ok(build)
}

async fn report_build_result(client: &AgentClient, state: &NodeState, observed: &ObservedBuild) {
    if let Err(error) = retry_operation(
        "report_build",
        || client.report_build(state, observed),
        3,
        Duration::from_millis(250),
    )
    .await
    {
        warn!(%error, build_id = %observed.id, "report build failed after retries");
    }
}

#[tokio::main]
async fn main() -> Result<()> {
    let args: Vec<String> = std::env::args().skip(1).collect();
    if args.first().map(String::as_str) == Some("update") {
        let version = args
            .iter()
            .position(|a| a == "--version")
            .and_then(|i| args.get(i + 1))
            .cloned()
            .or_else(|| args.get(1).filter(|a| !a.starts_with('-')).cloned());
        return update::run_cli_update(version).await;
    }
    if args.first().map(String::as_str) == Some("uninstall") {
        let purge = args.iter().any(|a| a == "--purge");
        return update::run_cli_uninstall(purge);
    }
    let check_only = args.iter().any(|arg| arg == "--check" || arg == "check");

    let filter = std::env::var("NORIX_AGENT_LOG_LEVEL")
        .ok()
        .and_then(|value| tracing_subscriber::EnvFilter::try_new(value).ok())
        .unwrap_or_else(|| tracing_subscriber::EnvFilter::new("info"));
    tracing_subscriber::fmt().with_env_filter(filter).init();

    let config = Config::from_env()?;

    if check_only {
        // check does not require join token / node-state — only config + optional probes.
        if config.control_plane_url.trim().is_empty() {
            bail!("NORIX_CONTROL_PLANE_URL cannot be empty");
        }
        let _ = config.ensure_workdir();
        let enrolled = config.state_path().exists() || config.join_token.is_some();
        let health_url = format!("{}/healthz", config.control_plane_url);
        let cp_reachable = match reqwest::Client::builder()
            .timeout(Duration::from_secs(3))
            .build()
        {
            Ok(client) => match client.get(&health_url).send().await {
                Ok(response) if response.status().is_success() => true,
                Ok(response) => {
                    warn!(status = %response.status(), url = %health_url, "control plane healthz not ok");
                    false
                }
                Err(error) => {
                    warn!(%error, url = %health_url, "control plane unreachable");
                    false
                }
            },
            Err(error) => {
                warn!(%error, "could not build http client for healthz probe");
                false
            }
        };
        match Runtime::detect().await {
            Ok(_) => info!("container runtime detected"),
            Err(error) => {
                warn!(
                    %error,
                    "container runtime unavailable (heartbeats-only until docker/nerdctl); see docs/user/nodes-agents.md"
                )
            }
        }
        info!(
            version = %config.agent_version,
            control_plane = %config.control_plane_url,
            workdir = %config.workdir.display(),
            enrolled,
            cp_reachable,
            "agent check passed"
        );
        return Ok(());
    }

    config.ensure_workdir()?;
    config.validate_for_startup()?;
    let _ = ssh_key::MORE_HOSTS.set(config.workdir.join("known_hosts"));

    let client = AgentClient::new(config.api_base())?;
    let mut caps = detect(&config.agent_version);
    info!(
        cpu = caps.cpu_cores,
        memory_mb = caps.memory_total_mb,
        docker = caps.docker_socket,
        containerd = caps.containerd_socket,
        kvm_level = caps.kvm_level,
        "detected capabilities"
    );

    let runtime = match Runtime::detect().await {
        Ok(value) => Some(value),
        Err(error) => {
            warn!(
                %error,
                "container runtime unavailable; heartbeats only until docker/nerdctl is installed (docs/user/nodes-agents.md)"
            );
            None
        }
    };
    // Before talking to the panel: a visit wakes an app also when the panel is off.
    if let Some(runtime) = runtime.as_ref().filter(|rt| rt.bin() == "docker") {
        idle::start(runtime, &config.workdir).await;
        caps.idle_apps = true;
        usage::start(caps.memory_total_mb);
        caps.app_usage = true;
    }
    let compose_stacks = runtime
        .as_ref()
        .map(|rt| compose::ComposeStacks::new(rt.bin(), &config.workdir));
    // Before talking to the panel: the limits of the last run must be on again soon after a reboot.
    let egress = runtime
        .clone()
        .map(|runtime| egress::EgressGuard::start(runtime, &config.workdir));
    // Before enrolling: the first admin is created through the panel, and this agent can only enroll
    // after that (#518).
    tokio::spawn(edge::keep_panel(config.workdir.clone()));
    let state = loop {
        match load_or_enroll(&client, &config, &caps).await {
            Ok(state) => break Arc::new(Mutex::new(state)),
            Err(error) if edge::next_to_panel() => {
                info!(reason = %format!("{error:#}"), "waiting for the first admin to join");
                tokio::time::sleep(Duration::from_secs(10)).await;
            }
            Err(error) => return Err(error),
        }
    };
    {
        let guard = state.lock().await;
        info!(node_id = %guard.node_id, "agent enrolled");
    }

    // Web shell bridge (#196) — reconnects when NORIX_WEB_SHELL is enabled on CP.
    {
        let client = client.clone();
        let state_shell = Arc::clone(&state);
        let engine = runtime.as_ref().map_or("docker", Runtime::bin);
        tokio::spawn(async move {
            shell::run_bridge(client, state_shell, engine).await;
        });
    }

    // Only with Docker: nerdctl does not say as clearly which images a container has.
    if runtime.as_ref().is_some_and(|rt| rt.bin() == "docker") {
        images::start(&config.workdir, client.clone(), Arc::clone(&state));
        identity::start(&config.workdir, client.clone(), Arc::clone(&state)).await;
        let (client, state, workdir) = (client.clone(), Arc::clone(&state), config.workdir.clone());
        let (client_l, state_l, workdir_l) = (client.clone(), Arc::clone(&state), workdir.clone());
        tokio::spawn(async move { log_drains::run(client_l, state_l, &workdir_l).await });
        tokio::spawn(async move { sandbox_channel::run(client, state, &workdir).await });
    }

    let mut backoff = Duration::from_secs(1);
    let max_backoff = Duration::from_secs(30);
    let heartbeat = Duration::from_secs(config.heartbeat_secs);
    let mut last_observed_dbs: Vec<client::ObservedManagedDatabase> = Vec::new();
    let last_watch_fp = Arc::new(Mutex::new(String::new()));

    // I1 (#315): scan → report → only then apply. The watch and the heartbeat loop start
    // after this, so nothing can touch a container before the first accepted report.
    let inventory_version = InventoryVersion::new();
    {
        let snapshot = state.lock().await.clone();
        let boot = boot_adopt::report_then_apply(
            || {
                send_heartbeat(
                    &client,
                    &snapshot,
                    &caps,
                    runtime.as_ref(),
                    &inventory_version,
                    &[],
                    ScanFailure::Abort,
                )
            },
            |desired| async {
                let desired = desired;
                apply_with_heartbeats(
                    &config,
                    &client,
                    &state,
                    &caps,
                    runtime.as_ref(),
                    compose_stacks.as_ref(),
                    egress.as_ref(),
                    &desired,
                    &mut last_observed_dbs,
                    "boot",
                )
                .await;
            },
            backoff,
            max_backoff,
        );
        tokio::select! {
            _ = signal::ctrl_c() => {
                info!("shutdown signal received");
                return Ok(());
            }
            _ = boot => {}
        }
    }

    // WatchDesired long-poll (#44): parallel with heartbeats; wakes on desired change.
    let (watch_tx, mut watch_rx) = mpsc::channel::<WatchDesiredResult>(4);
    if config.watch_desired {
        let client_w = client.clone();
        let state_w = Arc::clone(&state);
        let timeout = config.watch_timeout_secs;
        let fp_w = Arc::clone(&last_watch_fp);
        tokio::spawn(async move {
            let mut backoff = Duration::from_secs(1);
            let max_backoff = Duration::from_secs(30);
            loop {
                let (node_snapshot, known) = {
                    let s = state_w.lock().await;
                    let fp = fp_w.lock().await.clone();
                    (s.clone(), fp)
                };
                match client_w
                    .watch_desired(&node_snapshot, &known, timeout)
                    .await
                {
                    Ok(watch) => {
                        if backoff > Duration::from_secs(1) {
                            info!("watch desired restored");
                        }
                        backoff = Duration::from_secs(1);
                        {
                            let mut fp = fp_w.lock().await;
                            if !watch.fingerprint.is_empty() {
                                *fp = watch.fingerprint.clone();
                            }
                        }
                        if watch.changed {
                            info!(
                                fingerprint = %watch.fingerprint,
                                timed_out = watch.timed_out,
                                "watch desired changed; reconciling"
                            );
                            if watch_tx.send(watch).await.is_err() {
                                return;
                            }
                        }
                    }
                    Err(error) => {
                        warn!(%error, retry_in = ?backoff, "watch desired failed; reconnecting with backoff");
                        sleep(backoff).await;
                        backoff = next_backoff(backoff, max_backoff);
                    }
                }
            }
        });
        info!(
            timeout_secs = config.watch_timeout_secs,
            "WatchDesired long-poll enabled"
        );
    } else {
        info!("WatchDesired disabled (NORIX_WATCH_DESIRED=0); heartbeat-only reconcile");
    }

    loop {
        tokio::select! {
            _ = signal::ctrl_c() => {
                info!("shutdown signal received");
                break;
            }
            Some(mut watch) = watch_rx.recv() => {
                // Each answer has the whole desired state: after a long apply only the last one counts.
                while let Ok(newer) = watch_rx.try_recv() {
                    watch = after(watch, newer);
                }
                apply_with_heartbeats(
                    &config,
                    &client,
                    &state,
                    &caps,
                    runtime.as_ref(),
                    compose_stacks.as_ref(),
                    egress.as_ref(),
                    &watch.desired,
                    &mut last_observed_dbs,
                    "watch",
                )
                .await;
            }
            // The panel learns now that an app sleeps or wakes, and not in the next heartbeat.
            _ = async { tokio::select! { _ = sleep(heartbeat) => {}, _ = idle::news() => {} } } => {
                let state_snapshot = state.lock().await.clone();
                match send_heartbeat(
                    &client,
                    &state_snapshot,
                    &caps,
                    runtime.as_ref(),
                    &inventory_version,
                    &last_observed_dbs,
                    ScanFailure::ReportWithoutInventory,
                )
                .await
                {
                    Ok(desired) => {
                        if backoff > Duration::from_secs(1) {
                            info!("heartbeat restored");
                        }
                        backoff = Duration::from_secs(1);
                        apply_with_heartbeats(
                            &config,
                            &client,
                            &state,
                            &caps,
                            runtime.as_ref(),
                            compose_stacks.as_ref(),
                            egress.as_ref(),
                            &desired,
                            &mut last_observed_dbs,
                            "heartbeat",
                        )
                        .await;
                    }
                    Err(error) => {
                        warn!(%error, retry_in = ?backoff, "heartbeat failed; reconnecting with backoff");
                        let _started = Instant::now();
                        sleep(backoff).await;
                        backoff = next_backoff(backoff, max_backoff);
                    }
                }
            }
        }
    }
    Ok(())
}

/// What to do with a heartbeat when the container scan fails.
#[derive(Clone, Copy, PartialEq, Eq)]
enum ScanFailure {
    /// Boot: no inventory, no report, so nothing gets applied.
    Abort,
    /// Steady state: the node is alive, say so without claiming it is empty.
    ReportWithoutInventory,
}

/// Scans the node and reports it (I5: a fresh scan every cycle). Returns the desired state.
async fn send_heartbeat(
    client: &AgentClient,
    state: &NodeState,
    caps: &capabilities::Capabilities,
    runtime: Option<&Runtime>,
    version: &InventoryVersion,
    observed_dbs: &[client::ObservedManagedDatabase],
    on_scan_failure: ScanFailure,
) -> Result<HeartbeatResult> {
    let inventory = match runtime {
        None => None,
        Some(runtime) => match runtime.inventory().await {
            Ok(replicas) => Some(version.stamp(replicas)),
            Err(error) if on_scan_failure == ScanFailure::Abort => {
                return Err(error.context("scan containers"));
            }
            Err(error) => {
                warn!(%error, "container scan failed; heartbeat goes without inventory");
                None
            }
        },
    };
    client
        .heartbeat(
            state,
            caps,
            memory_free_mb(),
            cpu_usage_percent(),
            inventory.as_ref(),
            observed_dbs,
        )
        .await
        .inspect(|desired| log_drains::wanted(desired.log_drains))
}

/// Runs `work` and calls `beat` every `every` until it ends. It has its own task, so work that blocks
/// its thread does not stop it. A beat that started always finishes: its answer can have the new token
/// of the node, which is sent only once.
async fn with_heartbeats<B, F, W>(every: Duration, beat: B, work: W) -> W::Output
where
    B: Fn() -> F + Send + 'static,
    F: Future<Output = ()> + Send + 'static,
    W: Future,
{
    let (done, mut stop) = oneshot::channel::<()>();
    let beats = tokio::spawn(async move {
        loop {
            tokio::select! {
                _ = &mut stop => return,
                _ = sleep(every) => {}
            }
            beat().await;
        }
    });
    let output = work.await;
    drop(done);
    let _ = beats.await;
    output
}

/// Saves the new token of the node, if the answer has one.
async fn keep_rotated_token(config: &Config, state: &Mutex<NodeState>, desired: &HeartbeatResult) {
    let Some(new_token) = desired.rotated_node_token.as_deref() else {
        return;
    };
    let mut state = state.lock().await;
    state.node_token = new_token.to_string();
    if let Err(error) = write_state(&config.state_path(), &state) {
        warn!(%error, "failed to persist rotated node token");
    } else {
        info!("persisted rotated node token from control plane");
    }
}

/// The panel repeats the whole plan with every heartbeat. Only a new one is news (#594).
fn log_plan(what: &'static str, plan: &str, source: &str) {
    static LAST: std::sync::Mutex<BTreeMap<&'static str, String>> =
        std::sync::Mutex::new(BTreeMap::new());
    let mut last = LAST.lock().unwrap_or_else(|poisoned| poisoned.into_inner());
    if plan_changed(&mut last, what, plan) {
        info!(plan, source, "{what}");
    } else {
        debug!(source, "{what}");
    }
}

fn plan_changed(last: &mut BTreeMap<&'static str, String>, what: &'static str, plan: &str) -> bool {
    last.insert(what, plan.to_string()).as_deref() != Some(plan)
}

/// Applies the desired state and says meanwhile that the node is alive. An image can take many minutes
/// to download, and a node that says nothing is marked offline and loses its applications (#569).
#[allow(clippy::too_many_arguments)]
async fn apply_with_heartbeats(
    config: &Config,
    client: &AgentClient,
    state: &Arc<Mutex<NodeState>>,
    caps: &capabilities::Capabilities,
    runtime: Option<&Runtime>,
    compose_stacks: Option<&compose::ComposeStacks>,
    egress: Option<&egress::EgressGuard>,
    desired: &HeartbeatResult,
    last_observed_dbs: &mut Vec<client::ObservedManagedDatabase>,
    source: &str,
) {
    keep_rotated_token(config, state, desired).await;
    let snapshot = state.lock().await.clone();
    let beat = {
        let (config, client) = (config.clone(), client.clone());
        let (state, caps) = (Arc::clone(state), caps.clone());
        move || {
            let (config, client) = (config.clone(), client.clone());
            let (state, caps) = (Arc::clone(&state), caps.clone());
            async move {
                let snapshot = state.lock().await.clone();
                // Without inventory: a container that is being replaced would look lost. What the answer
                // asks for is applied by the next cycle.
                match client
                    .heartbeat(
                        &snapshot,
                        &caps,
                        memory_free_mb(),
                        cpu_usage_percent(),
                        None,
                        &[],
                    )
                    .await
                {
                    Ok(answer) => keep_rotated_token(&config, &state, &answer).await,
                    Err(error) => {
                        warn!(%error, "heartbeat failed while applying the desired state")
                    }
                }
            }
        }
    };
    with_heartbeats(
        Duration::from_secs(config.heartbeat_secs),
        beat,
        apply_desired(
            config,
            client,
            &snapshot,
            runtime,
            compose_stacks,
            egress,
            desired,
            last_observed_dbs,
            source,
        ),
    )
    .await;
}

/// Applies desired state from Heartbeat or WatchDesired. Serialized by the caller (#44).
#[allow(clippy::too_many_arguments)]
async fn apply_desired(
    config: &Config,
    client: &AgentClient,
    state: &NodeState,
    runtime: Option<&Runtime>,
    compose_stacks: Option<&compose::ComposeStacks>,
    egress: Option<&egress::EgressGuard>,
    desired: &HeartbeatResult,
    last_observed_dbs: &mut Vec<client::ObservedManagedDatabase>,
    source: &str,
) {
    if let Some(target) = desired
        .desired_agent_version
        .as_deref()
        .map(str::trim)
        .filter(|v| !v.is_empty())
    {
        let current = config.agent_version.trim().trim_start_matches('v');
        let want = target.trim_start_matches('v');
        if !want.is_empty() && want != current {
            if let Err(error) = update::request_version(config, target) {
                warn!(%error, "agent self-update failed");
            }
        }
    }
    if let (Some(egress), Some(plan)) = (egress, desired.desired_network.as_ref()) {
        egress.set(&plan.egress_limits).await;
    }
    if let Some(stacks) = compose_stacks {
        if !desired.desired_compose_stacks.is_empty() {
            stacks.reconcile(client, state, &desired.desired_compose_stacks);
        }
    }
    if let Some(request) = &desired.desired_image_cleanup {
        images::asked(client, state, request);
    }
    if let Some(runtime) = runtime {
        // Each one has its own task: a large volume must not stop the rest.
        volume_ops::reconcile(
            runtime.bin(),
            &config.workdir,
            client,
            state,
            &desired.desired_volume_operations,
        );
        // The network plan of the same answer has the limits of the apps.
        let limited: Vec<String> = desired
            .desired_network
            .iter()
            .flat_map(|plan| &plan.egress_limits)
            .map(|limit| limit.workload_id.clone())
            .collect();
        jobs::reconcile(
            runtime,
            client,
            state,
            desired.desired_job_runs.as_ref(),
            &limited,
        );
        if !desired.desired_builds.is_empty() {
            // A git build can take many minutes. Running it inside the
            // heartbeat loop marked the node offline and froze every
            // other action (deletes, image deploys) until it finished.
            // Each build gets its own task. build::slots() limits how many run at once (#24).
            info!(
                count = desired.desired_builds.len(),
                limit = build::slots().limit(),
                source,
                "scheduling desired builds"
            );
            for build in desired.desired_builds.clone() {
                let runtime = runtime.clone();
                let client = client.clone();
                let state = state.clone();
                tokio::spawn(async move {
                    run_build_task(&runtime, &client, &state, &build).await;
                });
            }
        }
        if !desired.desired_workloads.is_empty() {
            let plan = desired
                .desired_workloads
                .iter()
                .map(|w| format!("{}:{}:{}", w.id, w.desired_generation, w.action))
                .collect::<Vec<_>>()
                .join(",");
            log_plan("reconciling desired workloads", &plan, source);
            let mut observed = Vec::new();
            let mut containers = Vec::new();
            for item in &desired.desired_workloads {
                if is_microvm_runtime(&item.runtime) {
                    observed.push(microvm::reconcile_one(&config.workdir, item).await);
                } else if is_container_runtime(&item.runtime) {
                    containers.push(item.clone());
                } else if runtime::is_wasm_runtime(&item.runtime) {
                    observed.push(client::ObservedWorkload {
                        id: item.id.clone(),
                        status: "failed".into(),
                        container_id: String::new(),
                        observed_generation: item.desired_generation,
                        message: "use Runtimes / DesiredWasmPlan for wasm functions".into(),
                        host_port: item.host_port,
                        log_lines: vec!["skipped wasm workload".into()],
                        ready: true,
                        probe_status_json: "{}".into(),
                        idle: None,
                    });
                } else {
                    observed.push(client::ObservedWorkload {
                        id: item.id.clone(),
                        status: "failed".into(),
                        container_id: String::new(),
                        observed_generation: item.desired_generation,
                        message: format!("unsupported runtime {}", item.runtime),
                        host_port: item.host_port,
                        log_lines: vec![],
                        ready: true,
                        probe_status_json: "{}".into(),
                        idle: None,
                    });
                }
            }
            if !containers.is_empty() {
                observed.extend(runtime.reconcile(&containers).await);
            }
            if let Err(error) = retry_operation(
                "report_observed",
                || client.report_observed(state, &observed),
                3,
                Duration::from_millis(250),
            )
            .await
            {
                warn!(%error, "report observed failed after retries");
            }
        }
        if !desired.desired_managed_databases.is_empty() {
            let plan = desired
                .desired_managed_databases
                .iter()
                .map(|d| format!("{}:{}", d.id, d.action))
                .collect::<Vec<_>>()
                .join(",");
            log_plan("reconciling managed databases", &plan, source);
            *last_observed_dbs = runtime
                .reconcile_managed_databases(&desired.desired_managed_databases, &config.workdir)
                .await;
        }
    } else if !desired.desired_workloads.is_empty()
        || !desired.desired_builds.is_empty()
        || !desired.desired_managed_databases.is_empty()
    {
        warn!(
            source,
            "desired builds/workloads/DBs pending but no container runtime; degraded mode active"
        );
    }
    let mut proxy_ready = true;
    if let Some(plan) = desired.desired_edge.as_ref() {
        log_plan("applying edge plan", &plan.generation.to_string(), source);
        let observed = edge::apply_edge(plan, &config.workdir).await;
        proxy_ready = observed.status == "active";
        if !proxy_ready {
            // The panel has it in the domain. Here it is for who looks at the node.
            warn!(status = %observed.status, message = %observed.message, "the proxy did not take the domains");
        }
        if let Err(error) = retry_operation(
            "report_edge",
            || client.report_edge(state, &observed),
            3,
            Duration::from_millis(300),
        )
        .await
        {
            warn!(%error, "report edge failed after retries");
        }
    }
    if let Some(runtime) = runtime {
        runtime
            .remove_replaced(&desired.desired_workloads, proxy_ready)
            .await;
    }
    if let Some(plan) = desired.desired_network.as_ref() {
        log_plan(
            "applying network plan",
            &plan.generation.to_string(),
            source,
        );
        let mut observed = network::apply_network(plan, &config.workdir).await;
        if let Some(egress) = egress {
            observed.egress_status = "active".into();
            if let Err(error) = egress.refresh().await {
                observed.egress_status = "failed".into();
                observed.egress_message = format!("{error:#}");
            }
        }
        if let Err(error) = retry_operation(
            "report_network",
            || client.report_network(state, &observed),
            3,
            Duration::from_millis(300),
        )
        .await
        {
            warn!(%error, "report network failed after retries");
        }
    }
    if let Some(plan) = desired.desired_wasm.as_ref() {
        log_plan(
            "applying wasm plan",
            &format!("{}:{}", plan.generation, plan.functions.len()),
            source,
        );
        let observed = wasm::apply_wasm_plan(&config.workdir, plan).await;
        if let Err(error) = retry_operation(
            "report_wasm",
            || client.report_wasm(state, &observed),
            3,
            Duration::from_millis(300),
        )
        .await
        {
            warn!(%error, "report wasm failed after retries");
        }
    } else {
        wasm::remove_missing(&config.workdir, &[]);
    }
}

/// Exponential backoff capped at `max` (heartbeat reconnect and operation retries).
fn next_backoff(current: Duration, max: Duration) -> Duration {
    current.saturating_mul(2).min(max)
}

async fn retry_operation<F, Fut, T>(
    label: &str,
    mut op: F,
    max_attempts: usize,
    initial_backoff: Duration,
) -> Result<T>
where
    F: FnMut() -> Fut,
    Fut: Future<Output = Result<T>>,
{
    let mut backoff = initial_backoff;
    for attempt in 1..=max_attempts {
        match op().await {
            Ok(value) => return Ok(value),
            Err(error) if attempt < max_attempts => {
                warn!(%error, operation = label, attempt, backoff = ?backoff, "operation failed; retrying");
                sleep(backoff).await;
                backoff = next_backoff(backoff, Duration::from_secs(10));
            }
            Err(error) => return Err(error),
        }
    }
    bail!("operation {label} exhausted retries")
}

async fn load_or_enroll(
    client: &AgentClient,
    config: &Config,
    caps: &capabilities::Capabilities,
) -> Result<NodeState> {
    if let Some(state) = read_state(&config.state_path())? {
        info!(node_id = %state.node_id, "loaded saved node credentials");
        return Ok(state);
    }
    let Some(join_token) = config.join_token.as_deref() else {
        bail!(
            "missing NORIX_JOIN_TOKEN and no saved state at {}",
            config.state_path().display()
        );
    };
    let state = client
        .enroll(join_token, &config.node_name, caps)
        .await
        .context("enroll node")?;
    write_state(&config.state_path(), &state)?;
    Ok(state)
}

fn read_state(path: &Path) -> Result<Option<NodeState>> {
    if !path.exists() {
        return Ok(None);
    }
    let raw =
        std::fs::read_to_string(path).with_context(|| format!("read state {}", path.display()))?;
    let state =
        serde_json::from_str(&raw).with_context(|| format!("parse state {}", path.display()))?;
    Ok(Some(state))
}

/// Persists node state. The file holds the node bearer token, so it is created
/// (and re-tightened if it already exists) with mode 0600. It is written to a
/// sibling temp file and renamed into place so a crash mid-write cannot leave a
/// truncated state file (and lose the node token).
fn write_state(path: &Path, state: &NodeState) -> Result<()> {
    use std::io::Write;
    use std::os::unix::fs::{OpenOptionsExt, PermissionsExt};
    let raw = serde_json::to_string_pretty(state).context("encode state")?;
    let mut tmp_name = path.as_os_str().to_owned();
    tmp_name.push(".tmp");
    let tmp_path = std::path::PathBuf::from(tmp_name);
    let mut file = std::fs::OpenOptions::new()
        .write(true)
        .create(true)
        .truncate(true)
        .mode(0o600)
        .open(&tmp_path)
        .with_context(|| format!("open state {}", tmp_path.display()))?;
    file.set_permissions(std::fs::Permissions::from_mode(0o600))
        .with_context(|| format!("chmod state {}", tmp_path.display()))?;
    file.write_all(raw.as_bytes())
        .with_context(|| format!("write state {}", tmp_path.display()))?;
    file.sync_all()
        .with_context(|| format!("sync state {}", tmp_path.display()))?;
    drop(file);
    std::fs::rename(&tmp_path, path).with_context(|| format!("rename state {}", path.display()))?;
    Ok(())
}

fn memory_free_mb() -> i64 {
    let Ok(contents) = std::fs::read_to_string("/proc/meminfo") else {
        return 0;
    };
    for line in contents.lines() {
        if let Some(rest) = line.strip_prefix("MemAvailable:") {
            let kb: i64 = rest
                .split_whitespace()
                .next()
                .and_then(|value| value.parse().ok())
                .unwrap_or(0);
            return kb / 1024;
        }
    }
    0
}

fn cpu_usage_percent() -> f64 {
    let sample = |path: &str| -> Option<(u64, u64)> {
        let contents = std::fs::read_to_string(path).ok()?;
        let line = contents.lines().next()?;
        let mut parts = line.split_whitespace();
        if parts.next()? != "cpu" {
            return None;
        }
        let mut values = [0u64; 8];
        for slot in values.iter_mut() {
            *slot = parts.next()?.parse().ok()?;
        }
        let idle = values[3] + values[4];
        let total: u64 = values.iter().sum();
        Some((idle, total))
    };
    let Some((idle1, total1)) = sample("/proc/stat") else {
        return 0.0;
    };
    std::thread::sleep(Duration::from_millis(120));
    let Some((idle2, total2)) = sample("/proc/stat") else {
        return 0.0;
    };
    let idle_delta = idle2.saturating_sub(idle1) as f64;
    let total_delta = total2.saturating_sub(total1) as f64;
    if total_delta <= 0.0 {
        return 0.0;
    }
    ((1.0 - idle_delta / total_delta) * 100.0).clamp(0.0, 100.0)
}

#[cfg(test)]
mod tests {
    use super::{next_backoff, retry_operation, with_heartbeats};
    use std::sync::atomic::{AtomicUsize, Ordering};
    use std::time::Duration;

    #[test]
    fn two_answers_in_a_row_keep_the_build_of_the_first() {
        let answer = |fingerprint: &str, builds: &[&str]| {
            crate::client::WatchDesiredResult {
            fingerprint: fingerprint.into(),
            desired: crate::client::HeartbeatResult {
                desired_builds: builds
                    .iter()
                    .map(|id| serde_json::from_value(serde_json::json!({"id": id, "workloadId": "w", "gitUrl": "", "gitRef": "", "dockerfilePath": "", "imageTag": ""})).unwrap())
                    .collect(),
                ..Default::default()
            },
            ..Default::default()
        }
        };
        let last = super::after(
            super::after(answer("1", &["a"]), answer("2", &[])),
            answer("3", &["b"]),
        );
        let ids: Vec<_> = last
            .desired
            .desired_builds
            .iter()
            .map(|b| b.id.as_str())
            .collect();
        assert_eq!((last.fingerprint.as_str(), ids), ("3", vec!["a", "b"]));
    }

    #[test]
    fn a_repeated_plan_is_not_news() {
        let mut last = Default::default();
        assert!(super::plan_changed(&mut last, "network", "1"));
        assert!(!super::plan_changed(&mut last, "network", "1"));
        assert!(super::plan_changed(&mut last, "edge", "1"));
        assert!(super::plan_changed(&mut last, "network", "2"));
    }

    #[test]
    fn next_backoff_doubles_until_cap() {
        let max = Duration::from_secs(30);
        assert_eq!(
            next_backoff(Duration::from_secs(1), max),
            Duration::from_secs(2)
        );
        assert_eq!(
            next_backoff(Duration::from_secs(16), max),
            Duration::from_secs(30)
        );
        assert_eq!(
            next_backoff(Duration::from_secs(30), max),
            Duration::from_secs(30)
        );
    }

    #[tokio::test(flavor = "multi_thread", worker_threads = 2)]
    async fn the_node_says_it_is_alive_while_it_works() {
        let (started, finished) = (
            std::sync::Arc::new(AtomicUsize::new(0)),
            std::sync::Arc::new(AtomicUsize::new(0)),
        );
        let (s, f) = (started.clone(), finished.clone());
        let beat = move || {
            let (s, f) = (s.clone(), f.clone());
            async move {
                s.fetch_add(1, Ordering::SeqCst);
                tokio::time::sleep(Duration::from_millis(30)).await;
                f.fetch_add(1, Ordering::SeqCst);
            }
        };
        // Work that blocks its thread, as some commands do.
        let output = with_heartbeats(Duration::from_millis(20), beat, async {
            std::thread::sleep(Duration::from_millis(400));
            7
        })
        .await;
        assert_eq!(output, 7);
        let beats = started.load(Ordering::SeqCst);
        assert!(beats >= 2, "only {beats} heartbeats");
        assert_eq!(
            beats,
            finished.load(Ordering::SeqCst),
            "a heartbeat was cut"
        );
        tokio::time::sleep(Duration::from_millis(80)).await;
        assert_eq!(
            beats,
            started.load(Ordering::SeqCst),
            "it goes on after the work"
        );
    }

    #[tokio::test]
    async fn retry_operation_retries_until_success() {
        let attempts = std::sync::Arc::new(AtomicUsize::new(0));
        let attempts_clone = attempts.clone();

        let value = retry_operation(
            "test_op",
            move || {
                let count = attempts_clone.fetch_add(1, Ordering::SeqCst);
                let future = async move {
                    if count < 2 {
                        Err(anyhow::anyhow!("transient fail"))
                    } else {
                        Ok("ok")
                    }
                };
                future
            },
            3,
            Duration::from_millis(1),
        )
        .await;

        assert!(value.is_ok());
        assert_eq!(attempts.load(Ordering::SeqCst), 3);
    }

    #[tokio::test]
    async fn retry_operation_exhausts_and_reports_error() {
        let value: Result<&str, anyhow::Error> = retry_operation(
            "test_op",
            || async { Err(anyhow::anyhow!("persistent fail")) },
            2,
            Duration::from_millis(1),
        )
        .await;

        assert!(value.is_err());
    }
}
