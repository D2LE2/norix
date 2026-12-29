//! The sandboxes of this node (#395): containers that run code nobody trusts.
//!
//! The panel sends the complete list of what must exist (`sandbox_channel.rs`). What has the label of this
//! node and is not in the list goes away. A sandbox gets the isolation that the panel says or none at all:
//! the agent never chooses a weaker one (ADR-010).

use std::collections::{BTreeMap, HashMap, HashSet};
use std::process::Stdio;
use std::sync::Arc;
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use anyhow::{bail, ensure, Context, Result};
use serde::{Deserialize, Serialize};
use tokio::process::Command;
use tokio::sync::{mpsc, Mutex, OnceCell};
use tracing::{info, warn};

use crate::sandbox_net::Network;

const COMMAND_TIME: Duration = Duration::from_secs(60);
/// The first one of an image also downloads it.
const START_TIME: Duration = Duration::from_secs(600);
const LOOK_EVERY: Duration = Duration::from_secs(15);
const LABEL: &str = "norix.sandbox_node";
/// Marks the programs of one operation, to end them with it.
pub(crate) const MARK: &str = "NORIX_OPERATION";

/// What the panel wants of one sandbox.
#[derive(Debug, Clone, Default, PartialEq, Deserialize)]
#[serde(default)]
pub(crate) struct Wanted {
    pub id: String,
    pub generation: i64,
    /// It never ran: only then its container can be made.
    pub fresh: bool,
    /// `run`, or stopped with its files.
    pub want: String,
    pub tier: String,
    pub image: String,
    pub cpu: i32,
    pub memory_mb: i64,
    pub disk_mb: i64,
    /// For its programs. Its container does not have them.
    pub env: BTreeMap<String, String>,
    pub secrets: BTreeMap<String, String>,
    /// `deny`, `restricted` or `open`.
    pub egress_mode: String,
    pub egress_allow: Vec<String>,
    /// Seconds since 1970. It ends then, also without the panel.
    pub expires_at: u64,
}

#[derive(Debug, Clone, PartialEq, Serialize)]
pub(crate) struct Report {
    pub id: String,
    pub generation: i64,
    pub state: &'static str,
    pub message: String,
}

pub(crate) struct Sandboxes {
    node_id: String,
    network: Option<Network>,
    list: Mutex<HashMap<String, Wanted>>,
    /// One change at a time for each sandbox.
    busy: Mutex<HashSet<String>>,
    reports: mpsc::Sender<Report>,
}

fn now() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map_or(0, |time| time.as_secs())
}

pub(crate) fn container_name(id: &str) -> String {
    format!("norix-sbx-{}", id.replace('-', ""))
}

async fn engine(args: &[&str], limit: Duration) -> Result<String> {
    let mut command = Command::new("docker");
    command.args(args).stdin(Stdio::null()).kill_on_drop(true);
    let output = tokio::time::timeout(limit, command.output())
        .await
        .with_context(|| format!("docker {} does not end", args[0]))??;
    if !output.status.success() {
        let text = String::from_utf8_lossy(&output.stderr);
        let line = text.trim().lines().last().unwrap_or("docker failed");
        bail!("{}", line.trim_start_matches("docker: "));
    }
    Ok(String::from_utf8_lossy(&output.stdout).trim().to_string())
}

async fn docker(args: &[&str]) -> Result<String> {
    engine(args, COMMAND_TIME).await
}

/// What this node can run (#387). A tier is here only after it ran a container of test.
#[derive(Debug, Clone, Default, PartialEq, Serialize)]
#[serde(rename_all = "camelCase")]
pub(crate) struct Tiers {
    pub sandbox_tiers: Vec<&'static str>,
    pub gvisor_version: String,
    /// Why gVisor is installed and cannot be used.
    pub gvisor_problem: String,
}

const TEST_IMAGE: &str = "alpine:3.20";

static TIERS: OnceCell<Tiers> = OnceCell::const_new();

/// Empty until the test ends.
fn tiers() -> Tiers {
    TIERS.get().cloned().unwrap_or_default()
}

pub(crate) async fn detect_tiers() -> Tiers {
    TIERS
        .get_or_init(|| async {
            let mut found = Tiers::default();
            if docker(&["info"]).await.is_err() {
                return found;
            }
            found.sandbox_tiers.push("container");
            let runtimes = docker(&["info", "--format", "{{json .Runtimes}}"]).await;
            if !runtimes.unwrap_or_default().contains("\"runsc\"") {
                return found;
            }
            match test_gvisor().await {
                Ok(version) => {
                    info!(%version, "the sandboxes can use gVisor");
                    found.sandbox_tiers.push("gvisor");
                    found.gvisor_version = version;
                }
                Err(error) => {
                    warn!(error = %format!("{error:#}"), "gVisor is installed, and the sandboxes cannot use it");
                    found.gvisor_problem = format!("{error:#}");
                }
            }
            found
        })
        .await
        .clone()
}

/// It has to be another kernel, and the files have to stay after a stop.
async fn test_gvisor() -> Result<String> {
    let name = format!("norix-sbx-test-{}", std::process::id());
    let test = async {
        let run = ["run", "-d", "--name", &name, "--runtime", "runsc"];
        let rest = ["--network", "none", TEST_IMAGE, "sleep", "60"];
        let all: Vec<&str> = run.into_iter().chain(rest).collect();
        engine(&all, START_TIME).await?;
        let version = docker(&["exec", &name, "cat", "/proc/version"]).await?;
        ensure!(
            version.contains("gVisor") || version.contains("gvisor"),
            "the runtime \"runsc\" of Docker is not gVisor"
        );
        docker(&["exec", &name, "touch", "/norix-test"]).await?;
        docker(&["stop", "-t", "0", &name]).await?;
        docker(&["start", &name]).await?;
        docker(&["exec", &name, "ls", "/norix-test"])
            .await
            .context("the files are lost when a sandbox stops: add --overlay2=none to the runtime \"runsc\" of Docker")?;
        let text = docker(&["exec", &name, "cat", "/proc/version"]).await?;
        Ok(text
            .split_whitespace()
            .nth(2)
            .unwrap_or("unknown")
            .to_string())
    };
    let result = test.await;
    let _ = docker(&["rm", "-f", &name]).await;
    result
}

impl Sandboxes {
    pub(crate) async fn new(
        node_id: String,
        workdir: &std::path::Path,
        reports: mpsc::Sender<Report>,
    ) -> Arc<Self> {
        let network = match Network::start(workdir).await {
            Ok(network) => Some(network),
            Err(error) => {
                warn!(error = %format!("{error:#}"), "the sandboxes of this node have no network");
                None
            }
        };
        let all = Arc::new(Self {
            node_id,
            network,
            list: Mutex::default(),
            busy: Mutex::default(),
            reports,
        });
        tokio::spawn(Arc::clone(&all).watch());
        all
    }

    pub(crate) fn has_network(&self) -> bool {
        self.network.is_some()
    }

    pub(crate) async fn wanted(&self, id: &str) -> Result<Wanted> {
        let list = self.list.lock().await;
        let wanted = list.get(id).context("this sandbox is not on this node")?;
        ensure!(wanted.want == "run", "the sandbox is not running");
        Ok(wanted.clone())
    }

    pub(crate) async fn address(&self, id: &str) -> Result<std::net::Ipv4Addr> {
        self.wanted(id).await?;
        let network = self.network.as_ref().context(
            "the sandboxes of this node have no network: install the agent as a service of the server, with nftables",
        )?;
        network.address(id).await
    }

    /// The list says it too. This one is for a person who has to know that it is done.
    pub(crate) async fn set_egress(&self, id: &str, mode: &str, allow: &[String]) -> Result<()> {
        self.wanted(id).await?;
        // A change that began before could have the old addresses.
        while self.busy.lock().await.contains(id) {
            tokio::time::sleep(Duration::from_millis(20)).await;
        }
        if let Some(network) = &self.network {
            network.allow(id, mode, allow).await?;
        }
        Ok(())
    }

    /// The complete list of the panel. Only here a sandbox is removed.
    pub(crate) async fn sync(self: &Arc<Self>, wanted: Vec<Wanted>) -> Result<()> {
        let ids: HashSet<String> = wanted.iter().map(|w| container_name(&w.id)).collect();
        *self.list.lock().await = wanted.iter().map(|w| (w.id.clone(), w.clone())).collect();
        let filter = format!("label={LABEL}={}", self.node_id);
        let format = "{{.Names}} {{.Label \"norix.sandbox_id\"}}";
        let there = docker(&["ps", "-a", "--filter", &filter, "--format", format]).await?;
        for line in there.lines() {
            let (name, id) = line.split_once(' ').unwrap_or((line, ""));
            if ids.contains(name) {
                continue;
            }
            if let Some(network) = &self.network {
                network.forget(id).await;
            }
            if let Err(error) = docker(&["rm", "-f", "-v", name]).await {
                warn!(%error, name, "could not remove a sandbox: it tries again with the next list");
            }
        }
        for item in wanted {
            self.start_change(item).await;
        }
        Ok(())
    }

    async fn start_change(self: &Arc<Self>, item: Wanted) {
        if !self.busy.lock().await.insert(item.id.clone()) {
            return; // It looks at the list again when it ends.
        }
        let all = Arc::clone(self);
        tokio::spawn(async move {
            let mut item = item;
            loop {
                let (state, message) = match all.apply(&item).await {
                    Ok(state) => (state, String::new()),
                    Err(error) => ("failed", format!("{error:#}")),
                };
                all.report(&item, state, message);
                let mut busy = all.busy.lock().await;
                let list = all.list.lock().await;
                match list.get(&item.id) {
                    Some(newer) if *newer != item => item = newer.clone(),
                    _ => {
                        busy.remove(&item.id);
                        return;
                    }
                }
            }
        });
    }

    fn report(&self, item: &Wanted, state: &'static str, message: String) {
        if state.is_empty() {
            return;
        }
        let report = Report {
            id: item.id.clone(),
            generation: item.generation,
            state,
            message,
        };
        // Without the panel they are not needed: its next list asks again for all of them.
        let _ = self.reports.try_send(report);
    }

    /// Does what one sandbox needs. Doing it twice changes nothing.
    async fn apply(&self, item: &Wanted) -> Result<&'static str> {
        let name = container_name(&item.id);
        let format = "{{.State.Running}} {{.HostConfig.Runtime}}";
        let found = docker(&["inspect", "--type", "container", "-f", format, &name]).await;
        if let Err(error) = &found {
            // When Docker does not answer, nobody knows how the sandbox is.
            if !format!("{error:#}").to_lowercase().contains("no such") {
                return Ok("");
            }
        }
        if item.want != "run" || item.expires_at <= now() {
            if found.is_ok_and(|text| text.starts_with("true")) {
                docker(&["stop", "-t", "3", &name]).await?;
            }
            if let Some(network) = &self.network {
                network.close(&item.id).await;
            }
            return Ok("stopped");
        }
        ensure!(
            tiers().sandbox_tiers.iter().any(|tier| *tier == item.tier),
            "this node cannot run the isolation \"{}\"",
            item.tier
        );
        let runtime = found
            .as_ref()
            .ok()
            .and_then(|text| text.split_whitespace().nth(1));
        // Never the same sandbox with less isolation than it had.
        ensure!(
            runtime.is_none_or(|name| (name == "runsc") == (item.tier == "gvisor")),
            "the container of this sandbox has another isolation"
        );
        let connected = match &self.network {
            Some(network) => {
                network
                    .allow(&item.id, &item.egress_mode, &item.egress_allow)
                    .await?
            }
            None => {
                ensure!(
                    item.egress_mode == "deny" || item.egress_mode == "restricted" && item.egress_allow.is_empty(),
                    "this node cannot limit the internet of a sandbox: install the agent as a service of the server, with nftables"
                );
                Vec::new()
            }
        };
        match found {
            Ok(text) if text.starts_with("true") => {}
            Ok(_) => drop(engine(&["start", &name], START_TIME).await?),
            Err(_) => {
                ensure!(
                    item.fresh,
                    "its container is not on the node: it could never start, or somebody removed it. Create another sandbox"
                );
                let args = self.run_args(item, &name, connected);
                let args: Vec<&str> = args.iter().map(String::as_str).collect();
                if let Err(error) = engine(&args, START_TIME).await {
                    let _ = docker(&["rm", "-f", "-v", &name]).await;
                    return Err(error);
                }
            }
        }
        Ok("running")
    }

    fn run_args(&self, item: &Wanted, name: &str, network: Vec<String>) -> Vec<String> {
        let memory = format!("{}m", item.memory_mb);
        let mut args: Vec<String> = [
            "run",
            "-d",
            "--init",
            "--name",
            name,
            "--memory",
            &memory,
            "--memory-swap",
            &memory,
            "--cpus",
            &item.cpu.to_string(),
            "--pids-limit",
            "512",
            "--security-opt",
            "no-new-privileges",
            "--cap-drop",
            "ALL",
            "--ulimit",
            "core=0",
            "--log-driver",
            "none",
            "--restart",
            "no",
            "--label",
            &format!("{LABEL}={}", self.node_id),
            "--label",
            &format!("norix.sandbox_id={}", item.id),
        ]
        .map(String::from)
        .into();
        // What installing packages needs.
        for capability in [
            "CHOWN",
            "DAC_OVERRIDE",
            "FOWNER",
            "KILL",
            "SETGID",
            "SETUID",
        ] {
            args.extend(["--cap-add".into(), capability.into()]);
        }
        if item.disk_mb > 0 {
            // One file. `watch` looks at all of them together.
            args.extend(["--ulimit".into(), format!("fsize={}", item.disk_mb << 20)]);
        }
        if item.tier == "gvisor" {
            args.extend(["--runtime".into(), "runsc".into()]);
        } else {
            // Also when somebody turned the profile off for the other containers of the server.
            let more = ["--security-opt", "seccomp=builtin", "--cgroupns", "private"];
            args.extend(more.map(String::from));
        }
        if network.is_empty() {
            args.extend(["--network".into(), "none".into()]);
        }
        args.extend(network);
        // Its programs come with `exec`. This one only keeps it open, whatever the image starts.
        args.extend(["--entrypoint", "sleep", item.image.as_str(), "2147483647"].map(String::from));
        args
    }

    /// The time, the disk, and a container that ended by itself. It works without the panel.
    async fn watch(self: Arc<Self>) {
        loop {
            tokio::time::sleep(LOOK_EVERY).await;
            if let Some(network) = &self.network {
                network.repair().await;
            }
            let list: Vec<Wanted> = self.list.lock().await.values().cloned().collect();
            let run: Vec<&Wanted> = list.iter().filter(|item| item.want == "run").collect();
            if run.is_empty() {
                continue;
            }
            let names: Vec<String> = run.iter().map(|item| container_name(&item.id)).collect();
            let format = "{{.Name}} {{.State.Running}} {{.State.OOMKilled}} {{.SizeRw}}";
            let mut args = vec!["inspect", "-s", "-f", format];
            args.extend(names.iter().map(String::as_str));
            // One that is not there fails the command, and the others are printed.
            let mut command = Command::new("docker");
            command.args(&args).kill_on_drop(true);
            let Ok(Ok(output)) = tokio::time::timeout(COMMAND_TIME, command.output()).await else {
                continue;
            };
            let text = String::from_utf8_lossy(&output.stdout).into_owned();
            for (item, name) in run.into_iter().zip(&names) {
                if self.busy.lock().await.contains(&item.id) {
                    continue;
                }
                let line = text
                    .lines()
                    .find_map(|line| line.strip_prefix(&format!("/{name} ")));
                let mut parts = line.unwrap_or_default().split_whitespace();
                let running = parts.next() == Some("true");
                let no_memory = parts.next() == Some("true");
                let written: i64 = parts.next().and_then(|n| n.parse().ok()).unwrap_or(0);
                let ended = item.expires_at <= now();
                if ended && !running {
                    continue; // The panel sees the same time, and takes it out of the list.
                }
                let problem = if ended {
                    ""
                } else if item.disk_mb > 0 && written > item.disk_mb << 20 {
                    "it wrote more than its disk"
                } else if running {
                    continue;
                } else if no_memory {
                    "it used all of its memory"
                } else {
                    // The server or Docker started again.
                    self.start_change(item.clone()).await;
                    continue;
                };
                if let Some(network) = &self.network {
                    network.close(&item.id).await;
                }
                let _ = docker(&["stop", "-t", "0", name]).await;
                if !ended {
                    self.report(item, "failed", problem.into());
                }
            }
        }
    }
}

/// Ends the programs of an operation. Docker does not do it when the one who asked goes away.
pub(crate) async fn end_programs(name: &str, operation: &str) {
    let script = format!(
        "for p in /proc/[0-9]*; do grep -qs {MARK}={operation} $p/environ && kill -KILL ${{p#/proc/}}; done"
    );
    let _ = docker(&["exec", name, "/bin/sh", "-c", &script]).await;
}
