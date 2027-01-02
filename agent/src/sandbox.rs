//! The sandboxes of this node (#395): containers that run code nobody trusts.
//!
//! The panel sends the complete list of what must exist (`sandbox_channel.rs`). What has the label of this
//! node and is not in the list goes away. A sandbox gets the isolation that the panel says or none at all:
//! the agent never chooses a weaker one (ADR-010).

use std::collections::{BTreeMap, HashMap, HashSet};
use std::process::Stdio;
use std::sync::Arc;
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use anyhow::{bail, ensure, Context, Result};
use serde::{Deserialize, Serialize};
use tokio::process::Command;
use tokio::sync::{mpsc, Mutex};
use tracing::{debug, info, warn};

use crate::sandbox_broker::Credential;
use crate::sandbox_net::{Looked, Network, NETWORK};
use crate::sandbox_spans;
use crate::sandbox_volumes::{Attached, Volumes};
use crate::sandbox_watch::{group, group_of, shorten, Limits, Sample};
use crate::vm::{Shared, Vms};
use crate::vm_copies::Copied;

const COMMAND_TIME: Duration = Duration::from_secs(60);
/// The first one of an image also downloads it.
const START_TIME: Duration = Duration::from_secs(600);
const LOOK_EVERY: Duration = Duration::from_secs(15);
const DETECT_EVERY: Duration = Duration::from_secs(300);
const MEASURE_TIME: Duration = Duration::from_secs(20);
const LABEL: &str = "norix.sandbox_node";
/// The generation in which a container was made again.
const RESTORED_LABEL: &str = "norix.sandbox_restored";
const COPY_LABEL: &str = "norix.snapshot_node";
pub(crate) const MICROVM: &str = "microvm";
/// Marks the programs of one operation, to end them with it.
pub(crate) const MARK: &str = "NORIX_OPERATION";

/// What the panel wants of one sandbox.
#[derive(Debug, Clone, Default, PartialEq, Deserialize)]
#[serde(default)]
pub(crate) struct Wanted {
    pub id: String,
    pub generation: i64,
    /// From its registry, also when Docker has one with that name: it could be of an app.
    pub pull: bool,
    /// It never ran: only then its container can be made.
    pub fresh: bool,
    /// It goes back to `snapshot` or to its image, and what it has now goes away (#487). It is for this generation: the
    /// next list does not do it again.
    pub restore: bool,
    /// `run`, `pause` with its programs, or stopped with its files.
    pub want: String,
    /// The copy that it starts from, and not its image.
    #[serde(default)]
    pub snapshot: String,
    #[serde(default)]
    pub volumes: Vec<Attached>,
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
    #[serde(default)]
    pub credentials: Vec<Credential>,
    pub model: bool,
    /// Names that wait for a person the first time.
    pub hold_addresses: Vec<String>,
    /// Seconds since 1970. It ends then, also without the panel.
    pub expires_at: u64,
    /// It has a token of its own (#491).
    #[serde(default)]
    pub identity: bool,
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
    workdir: std::path::PathBuf,
    panel: String,
    vms: Shared,
    volumes: Volumes,
    /// Empty while its rules cannot be written: `keep_network` tries again.
    network: Mutex<Option<Arc<Network>>>,
    list: Mutex<HashMap<String, Wanted>>,
    /// One change at a time for each sandbox.
    busy: Mutex<HashSet<String>>,
    /// Copies that came a moment ago. A list that was made before can arrive after them, and it does not have them.
    fresh_copies: Mutex<HashMap<String, Instant>>,
    /// Copies that come from outside now.
    fetching: std::sync::Mutex<HashSet<String>>,
    recovered: tokio::sync::OnceCell<()>,
    reports: mpsc::Sender<News>,
    limits: Mutex<Limits>,
    /// Bytes that each container wrote, from the last time that somebody measured them.
    disks: Mutex<HashMap<String, u64>>,
}

/// What the panel gets when it happens. Without the panel it is lost.
pub(crate) enum News {
    Report(Report),
    /// What the sandboxes used and reached since the last one.
    Use(serde_json::Value),
}

fn now() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map_or(0, |time| time.as_secs())
}

pub(crate) fn container_name(id: &str) -> String {
    format!("norix-sbx-{}", id.replace('-', ""))
}

/// The name that the panel also gives, as the image of a sandbox that starts from it.
fn copy_image(name: &str) -> String {
    format!("norix-snapshot:{name}")
}

pub(crate) async fn engine(args: &[&str], limit: Duration) -> Result<String> {
    let mut command = Command::new("docker");
    command.args(args).stdin(Stdio::null()).kill_on_drop(true);
    let output = tokio::time::timeout(limit, command.output())
        .await
        .with_context(|| format!("docker {} does not end", args[0]))??;
    if !output.status.success() {
        let text = String::from_utf8_lossy(&output.stderr);
        // `docker run` ends with a line about its help.
        let mut lines = text.trim().lines().rev();
        let line = lines.find(|line| !line.is_empty() && !line.contains("--help'"));
        let line = line.unwrap_or("docker failed");
        bail!("{}", line.trim_start_matches("docker: "));
    }
    Ok(String::from_utf8_lossy(&output.stdout).trim().to_string())
}

async fn docker(args: &[&str]) -> Result<String> {
    engine(args, COMMAND_TIME).await
}

/// The disk of the server where Docker has its files. Only a whole one can have a limit, and not its parts.
async fn docker_disk() -> Option<String> {
    use std::os::unix::fs::MetadataExt;
    if crate::vm::disk_speed() == 0 {
        return None;
    }
    let root = docker(&["info", "-f", "{{.DockerRootDir}}"]).await.ok()?;
    let number = std::fs::metadata(root).ok()?.dev();
    let (major, minor) = (
        (number >> 8) & 0xfff,
        (number & 0xff) | ((number >> 12) & 0xfff00),
    );
    let found = std::fs::canonicalize(format!("/sys/dev/block/{major}:{minor}")).ok();
    let disk = found.map(|path| match path.join("partition").exists() {
        true => path.parent().map(Into::into).unwrap_or(path),
        false => path,
    });
    let name = disk.and_then(|path| Some(path.file_name()?.to_string_lossy().into_owned()));
    if name.is_none() {
        warn!("NORIX_SANDBOX_DISK_MBPS does nothing in the containers of this node: Docker is not on a disk of its own");
    }
    name.map(|name| format!("/dev/{}", name.replace('!', "/")))
}

/// What this node can run (#387). A tier is here only after it ran a container of test.
#[derive(Debug, Clone, Default, PartialEq, Serialize)]
#[serde(rename_all = "camelCase")]
pub(crate) struct Tiers {
    pub sandbox_tiers: Vec<&'static str>,
    pub gvisor_version: String,
    /// Why gVisor is installed and cannot be used.
    pub gvisor_problem: String,
    pub microvm_version: String,
    pub microvm_problem: String,
    /// For a person: the isolation, or the layer of one, that this node could have and does not.
    pub missing: String,
}

const FRESH_COPY: Duration = Duration::from_secs(120);
/// The folders that the image says with `VOLUME`. Docker keeps them apart from the files of the container. The ones
/// of Norix are of another type.
const IMAGE_VOLUMES: &str = "{{range .Mounts}}{{if eq .Type \"volume\"}}{{.Source}} {{end}}{{end}}";
const TEST_IMAGE: &str = "alpine:3.20";

static TIERS: std::sync::Mutex<Option<Tiers>> = std::sync::Mutex::new(None);

/// Empty until the test ends.
fn tiers() -> Tiers {
    TIERS
        .lock()
        .ok()
        .and_then(|found| found.clone())
        .unwrap_or_default()
}

async fn detect_tiers(vms: &Vms) {
    let mut found = look_for_tiers().await;
    // It needs Docker for the images.
    if !found.sandbox_tiers.is_empty() && Vms::wanted() {
        match vms.test(TEST_IMAGE).await {
            Ok(version) => {
                info!(%version, "the sandboxes can use micro-VMs");
                found.sandbox_tiers.push(MICROVM);
                found.microvm_version = version;
                if let Some(missing) = crate::vm::missing_layer() {
                    warn!("{missing}");
                    found.missing = missing;
                }
            }
            Err(error) => {
                let error = format!("{error:#}");
                warn!(%error, "this server has a hypervisor, and the sandboxes cannot use it");
                found.microvm_problem = error;
            }
        }
    }
    let problems = [
        &found.gvisor_problem,
        &found.microvm_problem,
        &found.missing,
    ];
    let problems = problems.into_iter().filter(|text| !text.is_empty());
    found.missing = problems.cloned().collect::<Vec<_>>().join("; ");
    if let Ok(mut tiers) = TIERS.lock() {
        *tiers = Some(found);
    }
}

async fn look_for_tiers() -> Tiers {
    let mut found = Tiers::default();
    let Ok(runtimes) = docker(&["info", "--format", "{{json .Runtimes}}"]).await else {
        return found;
    };
    found.sandbox_tiers.push("container");
    if !runtimes.contains("\"runsc\"") {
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

/// One copy that comes. It ends also when nobody waits for it any more.
struct Fetching<'a>(&'a std::sync::Mutex<HashSet<String>>, String);

impl<'a> Fetching<'a> {
    fn start(all: &'a std::sync::Mutex<HashSet<String>>, name: &str) -> Option<Self> {
        let mut names = all.lock().unwrap_or_else(|broken| broken.into_inner());
        names.insert(name.into()).then(|| Self(all, name.into()))
    }
}

impl Drop for Fetching<'_> {
    fn drop(&mut self) {
        let mut names = self.0.lock().unwrap_or_else(|broken| broken.into_inner());
        names.remove(&self.1);
    }
}

impl Sandboxes {
    pub(crate) async fn new(
        node_id: String,
        workdir: &std::path::Path,
        panel: &str,
        reports: mpsc::Sender<News>,
    ) -> Arc<Self> {
        let all = Arc::new(Self {
            node_id,
            workdir: workdir.into(),
            panel: panel.into(),
            vms: Arc::new(Vms::new(workdir)),
            volumes: Volumes::new(workdir),
            network: Mutex::default(),
            list: Mutex::default(),
            busy: Mutex::default(),
            fresh_copies: Mutex::default(),
            fetching: std::sync::Mutex::default(),
            recovered: tokio::sync::OnceCell::new(),
            reports,
            limits: Mutex::default(),
            disks: Mutex::default(),
        });
        detect_tiers(&all.vms).await;
        if let Err(error) = all.start_network().await {
            warn!(error = %format!("{error:#}"), "the sandboxes of this node have no network");
        }
        tokio::spawn(Arc::clone(&all).watch());
        tokio::spawn(Arc::clone(&all).watch_disks());
        tokio::spawn(Arc::clone(&all).keep_network());
        let vms = Arc::clone(&all.vms);
        tokio::spawn(async move {
            loop {
                tokio::time::sleep(DETECT_EVERY).await;
                let now = tiers();
                if now.sandbox_tiers.is_empty()
                    || !now.gvisor_problem.is_empty()
                    || !now.microvm_problem.is_empty()
                {
                    detect_tiers(&vms).await;
                }
                vms.clean().await;
            }
        });
        all
    }

    async fn start_network(&self) -> Result<()> {
        let vms = Arc::clone(&self.vms);
        let network = Network::start(&self.workdir, &self.panel, vms).await?;
        if let Err(error) = network.guard_again().await {
            warn!(error = %format!("{error:#}"), "could not write the rules of the micro-VMs");
        }
        // Before the first sandbox: its first connections count too.
        let limits = self.limits.lock().await.clone();
        if let Err(error) = network.look(&limits).await {
            warn!(error = %format!("{error:#}"), "could not look at what the sandboxes reach");
        }
        *self.network.lock().await = Some(Arc::new(network));
        Ok(())
    }

    pub(crate) fn has_vm(&self, id: &str) -> bool {
        self.vms.exists(id)
    }

    pub(crate) fn volumes(&self) -> &Volumes {
        &self.volumes
    }

    pub(crate) fn vms(&self) -> &Vms {
        &self.vms
    }

    /// To all the programs of one that runs in the background.
    pub(crate) async fn signal(&self, id: &str, mark: &str, signal: i32) -> Result<()> {
        if self.wanted(id).await?.tier == MICROVM {
            return self.vms.signal(id, mark, signal).await;
        }
        end_programs(&container_name(id), mark, signal).await;
        Ok(())
    }

    async fn network(&self) -> Option<Arc<Network>> {
        self.network.lock().await.clone()
    }

    /// What the panel has to know to choose this node.
    pub(crate) async fn hello(&self) -> serde_json::Value {
        serde_json::json!({"type": "hello", "tiers": tiers(), "network": self.network().await.is_some(), "models": true, "holds": true, "recordings": true, "restores": true})
    }

    /// The rules can be impossible for a moment, such as while the server starts.
    async fn keep_network(self: Arc<Self>) {
        let (mut failed, mut last) = (0, String::new());
        loop {
            tokio::time::sleep(LOOK_EVERY).await;
            if let Some(network) = self.network().await {
                network.repair().await;
                failed = 0;
                continue;
            }
            let Err(error) = self.start_network().await else {
                info!("the sandboxes of this node have their network again");
                continue;
            };
            let reason = format!("{error:#}");
            if reason != last {
                warn!(error = %reason, "the sandboxes of this node have no network");
                last = reason;
            }
            failed += 1;
            if failed < 4 {
                continue;
            }
            // Nobody knows if their rules are there: better stopped than open. Their files stay.
            let mine = format!("label={LABEL}={}", self.node_id);
            let attached = format!("network={NETWORK}");
            let ids = docker(&["ps", "-q", "--filter", &mine, "--filter", &attached]).await;
            for id in ids.unwrap_or_default().split_whitespace() {
                warn!(id, "stopping a sandbox whose network nobody limits");
                let _ = docker(&["stop", "-t", "3", id]).await;
            }
            for (id, _) in self.vms.addresses() {
                // Not one that is paused: it would lose its memory.
                if self.vms.running(&id).await.unwrap_or(false) {
                    let _ = self.vms.stop(&id).await;
                }
            }
        }
    }

    /// A copy of a sandbox (#403). The one of a container is an image of Docker.
    pub(crate) async fn copy(
        self: &Arc<Self>,
        id: &str,
        name: &str,
        memory: bool,
    ) -> Result<Copied> {
        self.new_copy(name).await;
        let item = self.list.lock().await.get(id).cloned();
        let item = item.context("this sandbox is not on this node")?;
        // A start, a stop and a copy, one after the other.
        while !self.busy.lock().await.insert(item.id.clone()) {
            tokio::time::sleep(Duration::from_millis(50)).await;
        }
        let done = if item.tier == MICROVM {
            self.vms
                .copy(id, name, memory.then_some(item.memory_mb))
                .await
        } else {
            self.copy_container(id, name, memory).await
        };
        self.busy.lock().await.remove(id);
        // Somebody could ask for a change in the meantime.
        let now = self.list.lock().await.get(id).cloned();
        if let Some(item) = now {
            self.start_change(item).await;
        }
        done
    }

    async fn copy_container(&self, id: &str, name: &str, memory: bool) -> Result<Copied> {
        ensure!(!memory, "only a sandbox in a micro-VM can keep its memory");
        let (image, container) = (copy_image(name), container_name(id));
        // Docker does not put them in the image, and nobody would know it.
        let volumes = docker(&["inspect", "-f", IMAGE_VOLUMES, &container]).await?;
        for path in volumes.split_whitespace() {
            let empty = std::fs::read_dir(path).is_ok_and(|mut files| files.next().is_none());
            ensure!(
                empty,
                "its image keeps files in a volume of its own, and a copy would lose them: use a volume of Norix, or a micro-VM"
            );
        }
        let label = format!("LABEL {COPY_LABEL}={}", self.node_id);
        let args = ["commit", "-c", &label, &container, &image];
        engine(&args, START_TIME).await?;
        // What this sandbox wrote. The image below is not of the copy.
        let format = "{{.SizeRw}}";
        let size = engine(&["inspect", "-s", "-f", format, &container], START_TIME).await;
        Ok(Copied {
            bytes: size?.parse().unwrap_or(0),
        })
    }

    /// The program that writes a copy, to keep it outside.
    pub(crate) fn pack(&self, name: &str, container: bool) -> Result<tokio::process::Child> {
        if !container {
            return self.vms.pack(name);
        }
        let image = copy_image(name);
        crate::sandbox_store::pack("docker save \"$1\" | gzip -1", &[image.as_ref()], false)
    }

    /// Brings a copy that another node made. Two that ask for the same one wait for the same work.
    pub(crate) async fn fetch(
        &self,
        name: &str,
        container: bool,
        url: &str,
        key: &str,
    ) -> Result<()> {
        let _one = loop {
            if let Some(one) = Fetching::start(&self.fetching, name) {
                break one;
            }
            tokio::time::sleep(Duration::from_millis(200)).await;
        };
        self.fetch_one(name, container, url, key).await
    }

    async fn fetch_one(&self, name: &str, container: bool, url: &str, key: &str) -> Result<()> {
        self.new_copy(name).await;
        if !container {
            return self.vms.fetch(name, url, key).await;
        }
        let image = copy_image(name);
        if docker(&["image", "inspect", "-f", "x", &image])
            .await
            .is_ok()
        {
            return Ok(());
        }
        let into = crate::sandbox_store::pack("gunzip | docker load -q", &[], true)?;
        crate::sandbox_store::receive(url, key, into).await?;
        // It has the mark of the node that made it, and only the node with the mark removes it.
        let work = format!("norix-copy-{name}");
        let label = format!("LABEL {COPY_LABEL}={}", self.node_id);
        let done = async {
            docker(&["create", "--name", &work, &image, "true"]).await?;
            engine(&["commit", "-c", &label, &work, &image], START_TIME).await
        };
        let done = done.await;
        let _ = docker(&["rm", "-f", &work]).await;
        done.map(drop)
    }

    pub(crate) async fn new_copy(&self, name: &str) {
        let mut fresh = self.fresh_copies.lock().await;
        fresh.insert(name.into(), Instant::now());
    }

    pub(crate) async fn keep_copies(&self, wanted: &[String]) -> Result<()> {
        let mut wanted = wanted.to_vec();
        {
            let mut fresh = self.fresh_copies.lock().await;
            // A list that has it is newer: from then on, the lists say everything.
            fresh.retain(|name, since| !wanted.contains(name) && since.elapsed() < FRESH_COPY);
            wanted.extend(fresh.keys().cloned());
        }
        let wanted = &wanted;
        self.vms.keep_copies(wanted);
        let mine = format!("label={COPY_LABEL}={}", self.node_id);
        // One whose name is gone, because another copy was made from it, only has its id.
        let format = "{{if eq .Tag \"<none>\"}}{{.ID}}{{else}}{{.Repository}}:{{.Tag}}{{end}}";
        let there = docker(&["images", "--filter", &mine, "--format", format]).await?;
        let wanted: HashSet<String> = wanted.iter().map(|name| copy_image(name)).collect();
        for image in there.lines().filter(|image| !wanted.contains(*image)) {
            // One that a sandbox still uses goes away after it.
            if let Err(error) = docker(&["rmi", image]).await {
                debug!(%error, image, "a copy of a sandbox stays for now");
            }
        }
        Ok(())
    }

    pub(crate) async fn wanted(&self, id: &str) -> Result<Wanted> {
        ensure!(self.recovered.initialized(), "the node is starting");
        let list = self.list.lock().await;
        let wanted = list.get(id).context("this sandbox is not on this node")?;
        ensure!(
            wanted.want != "pause",
            "the sandbox is paused: resume it first"
        );
        ensure!(wanted.want == "run", "the sandbox is not running");
        Ok(wanted.clone())
    }

    pub(crate) async fn address(&self, id: &str) -> Result<std::net::Ipv4Addr> {
        self.wanted(id).await?;
        let network = self.network().await.context(
            "the sandboxes of this node have no network: install the agent as a service of the server, with nftables",
        )?;
        network.address(id).await
    }

    /// The list says it too. This one is for a person who has to know that it is done.
    pub(crate) async fn set_egress(
        &self,
        id: &str,
        mode: &str,
        allow: &[String],
        credentials: Option<Vec<Credential>>,
    ) -> Result<()> {
        let item = self.wanted(id).await?;
        let credentials = credentials.unwrap_or(item.credentials);
        // A change that began before could have the old addresses.
        while self.busy.lock().await.contains(id) {
            tokio::time::sleep(Duration::from_millis(20)).await;
        }
        match self.network().await {
            Some(network) => drop(
                network
                    .allow(
                        id,
                        mode,
                        allow,
                        &credentials,
                        item.model,
                        &item.hold_addresses,
                    )
                    .await?,
            ),
            None if self.vms.exists(id) => {
                bail!("saved, but the node cannot write its network rules now: it tries again")
            }
            None => {
                let mode = [
                    "inspect",
                    "-f",
                    "{{.HostConfig.NetworkMode}}",
                    &container_name(id),
                ];
                ensure!(
                    docker(&mode).await? == "none",
                    "saved, but the node cannot write its network rules now: it tries again"
                );
            }
        }
        Ok(())
    }

    /// What the panel says now. A command that comes after a list uses it at once: one that was ready has the
    /// variables of who took it (#815).
    pub(crate) async fn know(&self, wanted: &[Wanted]) -> Result<()> {
        // They are names of files and options of programs.
        let good = |id: &str| id.chars().all(|c| c.is_ascii_hexdigit() || c == '-');
        for item in wanted {
            ensure!(
                item.id.len() == 36
                    && good(&item.id)
                    && good(&item.snapshot)
                    && !item.image.starts_with('-'),
                "the panel sent a sandbox with a wrong name"
            );
        }
        sandbox_spans::forget(|id| wanted.iter().any(|it| it.id == id));
        *self.list.lock().await = wanted.iter().map(|w| (w.id.clone(), w.clone())).collect();
        Ok(())
    }

    /// Makes the node as the list, which it already knows. Only here a sandbox is removed.
    pub(crate) async fn sync(self: &Arc<Self>, wanted: Vec<Wanted>) -> Result<()> {
        self.recovered.get_or_init(|| self.vms.recover()).await;
        let ids: HashSet<String> = wanted.iter().map(|w| container_name(&w.id)).collect();
        let filter = format!("label={LABEL}={}", self.node_id);
        let format = "{{.Names}} {{.Label \"norix.sandbox_id\"}}";
        let there = docker(&["ps", "-a", "--filter", &filter, "--format", format]).await?;
        for line in there.lines() {
            let (name, id) = line.split_once(' ').unwrap_or((line, ""));
            if ids.contains(name) {
                continue;
            }
            if let Some(network) = self.network().await {
                network.forget(id).await;
            }
            if let Err(error) = docker(&["rm", "-f", "-v", name]).await {
                warn!(%error, name, "could not remove a sandbox: it tries again with the next list");
            }
        }
        for id in self.vms.all() {
            // The test of the start is not a sandbox.
            if ids.contains(&container_name(&id)) || id.starts_with("test-") {
                continue;
            }
            if let Some(network) = self.network().await {
                network.close(&id).await;
            }
            if !self.busy.lock().await.insert(id.clone()) {
                continue; // The next list tries again.
            }
            let all = Arc::clone(self);
            tokio::spawn(async move {
                match all.vms.remove(&id).await {
                    // Not before: until it ends, its card can use only its own address.
                    Ok(()) => {
                        if let Some(network) = all.network().await {
                            network.forget(&id).await;
                        }
                    }
                    Err(error) => {
                        warn!(%error, id, "could not remove a micro-VM: it tries again with the next list")
                    }
                }
                all.busy.lock().await.remove(&id);
            });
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
                    // It goes on as it was.
                    Err(error) if item.want == "pause" => ("running", format!("{error:#}")),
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
        let _ = self.reports.try_send(News::Report(report));
    }

    /// Does what one sandbox needs. Doing it twice changes nothing.
    async fn apply(&self, item: &Wanted) -> Result<&'static str> {
        if item.tier == MICROVM {
            return self.apply_vm(item).await;
        }
        let name = container_name(&item.id);
        let format = "{{.State.Running}} {{.HostConfig.Runtime}} {{.HostConfig.NetworkMode}}";
        let found = docker(&["inspect", "--type", "container", "-f", format, &name]).await;
        if let Err(error) = &found {
            // When Docker does not answer, nobody knows how the sandbox is.
            // Not only "no such": without its socket, Docker says "no such file".
            let text = format!("{error:#}").to_lowercase();
            if !text.contains("no such container") && !text.contains("no such object") {
                return Ok("");
            }
        }
        ensure!(
            item.want != "pause",
            "only a sandbox in a micro-VM can be paused with its programs: stop it"
        );
        if item.want != "run" || item.expires_at <= now() {
            if found.is_ok_and(|text| text.starts_with("true")) {
                if let Err(error) = docker(&["stop", "-t", "3", &name]).await {
                    warn!(%error, name, "could not stop a sandbox: it tries again");
                    return Ok("");
                }
            }
            if let Some(network) = self.network().await {
                network.close(&item.id).await;
            }
            return Ok("stopped");
        }
        let found = match found {
            Ok(text) if item.restore => self.leave_container(item, &name, text).await?,
            found => found,
        };
        let text = found.as_deref().unwrap_or_default();
        let mut parts = text.split_whitespace();
        let (running, runtime, attached) =
            (parts.next() == Some("true"), parts.next(), parts.next());
        // Never the same sandbox with less isolation than it had.
        ensure!(
            runtime.is_none_or(|name| (name == "runsc") == (item.tier == "gvisor")),
            "the container of this sandbox has another isolation"
        );
        if !running {
            let now = tiers();
            if !now.sandbox_tiers.iter().any(|tier| *tier == item.tier) {
                // gVisor can work with the next test.
                if found.is_ok() && !now.gvisor_problem.is_empty() {
                    return Ok("");
                }
                bail!("this node cannot run the isolation \"{}\"", item.tier);
            }
        }
        let mut connected = match self.network().await {
            Some(network) => {
                let allowed = network
                    .allow(
                        &item.id,
                        &item.egress_mode,
                        &item.egress_allow,
                        &item.credentials,
                        item.model,
                        &item.hold_addresses,
                    )
                    .await;
                match allowed {
                    // It is not a reason to end what is running. The next list tries again.
                    Err(error) if found.is_ok() => {
                        warn!(error = %format!("{error:#}"), name, "could not write the network of a sandbox");
                        return Ok("");
                    }
                    other => other?,
                }
            }
            // Without its rules it would be open.
            None if attached == Some(NETWORK) => return Ok(""),
            None => {
                ensure!(
                    item.credentials.is_empty() && !item.model && (item.egress_mode == "deny" || item.egress_mode == "restricted" && item.egress_allow.is_empty()),
                    "this node cannot limit the internet of a sandbox: install the agent as a service of the server, with nftables"
                );
                Vec::new()
            }
        };
        let mut folders = Vec::new();
        if !running {
            // Also before one that was stopped: the server can be another start.
            for volume in &item.volumes {
                let files = self.volumes.mount(&volume.id).await?;
                folders.extend(["-v".into(), format!("{}:{}", files.display(), volume.path)]);
            }
        }
        match found {
            Ok(text) if text.starts_with("true") => {}
            Ok(_) => drop(engine(&["start", &name], START_TIME).await?),
            Err(_) => {
                ensure!(
                    item.fresh || item.restore,
                    "its container is not on the node: it could never start, or somebody removed it. Create another sandbox"
                );
                if item.identity {
                    (crate::identity::prepare(&item.id).await).context("its identity")?;
                }
                connected.extend(folders);
                let disk = docker_disk().await;
                let args = self.run_args(item, &name, connected, disk);
                let args: Vec<&str> = args.iter().map(String::as_str).collect();
                if let Err(error) = engine(&args, START_TIME).await {
                    let _ = docker(&["rm", "-f", "-v", &name]).await;
                    return Err(error);
                }
            }
        }
        Ok("running")
    }

    /// The container of before, or none when its place is for a new one.
    async fn leave_container(
        &self,
        item: &Wanted,
        name: &str,
        text: String,
    ) -> Result<Result<String>> {
        let label = format!("{{{{index .Config.Labels \"{RESTORED_LABEL}\"}}}}");
        let done = docker(&["inspect", "--type", "container", "-f", &label, name]).await?;
        if done == item.generation.to_string() {
            return Ok(Ok(text));
        }
        // Before anything goes away.
        let there = docker(&["image", "inspect", "-f", "{{.Id}}", &item.image]).await;
        there.context("the copy is not on this node")?;
        docker(&["rm", "-f", "-v", name]).await?;
        Ok(Err(anyhow::anyhow!("it goes back to a copy")))
    }

    /// The same for one in a micro-VM.
    async fn apply_vm(&self, item: &Wanted) -> Result<&'static str> {
        let Ok(mut running) = self.vms.running(&item.id).await else {
            return Ok(""); // systemd does not answer: nobody knows how it is.
        };
        if item.want == "pause" && item.expires_at > now() {
            self.vms.pause(&item.id, item.memory_mb).await?;
            return Ok("paused");
        }
        if item.want != "run" || item.expires_at <= now() {
            if let (true, Some(network)) = (item.expires_at <= now(), self.network().await) {
                network.close(&item.id).await; // It can take its time to stop.
            }
            if let Err(error) = self.vms.stop(&item.id).await {
                warn!(%error, id = item.id, "could not stop a micro-VM: it tries again");
                return Ok("");
            }
            if let Some(network) = self.network().await {
                network.close(&item.id).await;
            }
            return Ok("stopped");
        }
        if !running && !tiers().sandbox_tiers.contains(&MICROVM) {
            // It can work with the next test.
            if self.vms.exists(&item.id) && !tiers().microvm_problem.is_empty() {
                return Ok("");
            }
            bail!("this node cannot run the isolation \"{MICROVM}\"");
        }
        if item.restore && self.vms.leave_for_copy(item).await? {
            running = false;
        }
        let network = self.network().await;
        if let Some(network) = &network {
            let allowed = network
                .allow(
                    &item.id,
                    &item.egress_mode,
                    &item.egress_allow,
                    &item.credentials,
                    item.model,
                    &item.hold_addresses,
                )
                .await;
            match allowed {
                // It is not a reason to end what is running. The next list tries again.
                Err(error) if running => {
                    warn!(error = %format!("{error:#}"), id = item.id, "could not write the network of a sandbox");
                    return Ok("");
                }
                other => drop(other?),
            }
        } else if running || self.vms.paused(&item.id) && self.vms.has_card(&item.id) {
            // One that was paused keeps its memory, and tries again.
            return Ok("");
        } else {
            ensure!(
                item.credentials.is_empty() && !item.model && (item.egress_mode == "deny" || item.egress_mode == "restricted" && item.egress_allow.is_empty()),
                "this node cannot limit the internet of a sandbox: install the agent as a service of the server, with nftables"
            );
        }
        if !running {
            if item.identity {
                (crate::identity::prepare(&item.id).await).context("its identity")?;
            }
            if let Some(why) = self.vms.ended(&item.id).await {
                self.report(item, "restarting", why);
            }
            let place = match &network {
                Some(network) => Some((network.as_ref(), network.address(&item.id).await?)),
                None => None,
            };
            let mut disks = Vec::new();
            for volume in &item.volumes {
                let alive = |other: &str| self.vms.exists(other);
                disks.push(self.volumes.disk(&volume.id, &item.id, alive).await?);
            }
            self.vms.start(item, place, &disks).await?;
        }
        if item.identity {
            self.vms
                .give_token(&item.id, &crate::identity::file(&item.id))
                .await
                .context("its identity")?;
        }
        Ok("running")
    }

    fn run_args(
        &self,
        item: &Wanted,
        name: &str,
        network: Vec<String>,
        disk: Option<String>,
    ) -> Vec<String> {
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
            "--label",
            &format!("{RESTORED_LABEL}={}", item.generation),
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
        if let (speed @ 1.., Some(disk)) = (crate::vm::disk_speed(), disk) {
            for way in ["--device-read-bps", "--device-write-bps"] {
                args.extend([way.into(), format!("{disk}:{speed}")]);
            }
        }
        if item.tier == "gvisor" {
            args.extend(["--runtime".into(), "runsc".into()]);
        } else {
            // Also when somebody turned the profile off for the other containers of the server.
            let more = ["--security-opt", "seccomp=builtin", "--cgroupns", "private"];
            args.extend(more.map(String::from));
        }
        if !network.iter().any(|arg| arg == "--network") {
            args.extend(["--network".into(), "none".into()]);
        }
        args.extend(network);
        if item.identity {
            args.extend(crate::identity::mount(&item.id));
        }
        if item.pull {
            args.extend(["--pull".into(), "always".into()]);
        }
        // Its programs come with `exec`. This one only keeps it open, whatever the image starts.
        args.extend(["--entrypoint", "sleep", item.image.as_str(), "2147483647"].map(String::from));
        args
    }

    pub(crate) async fn set_limits(&self, limits: Limits) {
        *self.limits.lock().await = limits;
    }

    /// Tells the panel what the running ones use and reach. `groups` has the control group of each one.
    async fn tell_use(&self, running: Vec<(&Wanted, String)>) {
        if running.is_empty() {
            return;
        }
        let limits = self.limits.lock().await.clone();
        let network = self.network().await;
        let mut looked = Looked::default();
        if let Some(network) = &network {
            match network.look(&limits).await {
                Ok(now) => looked = now,
                Err(error) => {
                    warn!(error = %format!("{error:#}"), "could not look at what the sandboxes reach")
                }
            }
        }
        let disks = self.disks.lock().await.clone();
        let mut samples = Vec::new();
        for (item, path) in running {
            let Some((cpu_us, memory)) = group(&path) else {
                continue;
            };
            let disk = match item.tier == MICROVM {
                true => self.vms.disk(&item.id),
                false => disks.get(&item.id).copied().unwrap_or(0),
            };
            let [sent, received] = looked.traffic.get(&item.id).copied().unwrap_or_default();
            let sample = Sample {
                id: item.id.clone(),
                cpu_us,
                memory,
                disk,
                sent,
                received,
            };
            samples.push((sample, item.cpu));
        }
        if let Some(network) = &network {
            for (sample, cpus) in &samples {
                network.mining(&mut looked, sample, *cpus).await;
            }
        }
        let samples: Vec<Sample> = samples.into_iter().map(|(sample, _)| sample).collect();
        for one in looked.reached.iter().filter(|one| !one.call) {
            // The node sees it when it looks, and not when it happens.
            if let Some(mut open) = sandbox_spans::seen(&one.id, "egress.request", 2 * LOOK_EVERY) {
                open.client();
                open.set("server.address", one.to.as_str());
                open.set("server.port", one.port);
                open.set("norix.egress.allowed", one.allowed);
                open.set("norix.egress.connections", one.count);
                open.set("norix.egress.sent_bytes", one.bytes);
            }
        }
        let reached = shorten(looked.reached);
        let news =
            serde_json::json!({"samples": samples, "reached": reached, "signals": looked.signals});
        let _ = self.reports.try_send(News::Use(news));
    }

    /// The time, the disk, and a container that ended by itself. It works without the panel.
    async fn watch(self: Arc<Self>) {
        loop {
            tokio::time::sleep(LOOK_EVERY).await;
            let list: Vec<Wanted> = self.list.lock().await.values().cloned().collect();
            let run = list.iter().filter(|item| item.want == "run");
            let (vms, run): (Vec<&Wanted>, Vec<&Wanted>) =
                run.partition(|item| item.tier == MICROVM);
            let mut using = Vec::new();
            for item in vms {
                self.watch_vm(item).await;
                let slice = format!("/system.slice/{}", crate::vm::unit(&item.id));
                using.push((item, slice));
            }
            if run.is_empty() {
                self.tell_use(using).await;
                continue;
            }
            let names: Vec<String> = run.iter().map(|item| container_name(&item.id)).collect();
            let format = "{{.Name}} {{.State.Running}} {{.State.OOMKilled}} {{.State.Pid}}";
            let mut args = vec!["inspect", "-f", format];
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
                if let (true, Some(path)) = (running, parts.next().and_then(group_of)) {
                    using.push((item, path));
                }
                let ended = item.expires_at <= now();
                if ended && !running {
                    continue; // The panel sees the same time, and takes it out of the list.
                }
                let problem = if ended {
                    ""
                } else if running {
                    continue;
                } else if no_memory {
                    "it used all of its memory"
                } else {
                    // The server or Docker started again.
                    self.start_change(item.clone()).await;
                    continue;
                };
                self.end(item, name, problem).await;
            }
            self.tell_use(using).await;
        }
    }

    /// Something failed in this sandbox. If its micro-VM ended, it starts again now, and not with the next look.
    pub(crate) async fn look_again(self: &Arc<Self>, id: &str) {
        let item = self.list.lock().await.get(id).cloned();
        if let Some(item) = item.filter(|item| item.want == "run" && item.tier == MICROVM) {
            self.watch_vm(&item).await;
        }
    }

    async fn watch_vm(self: &Arc<Self>, item: &Wanted) {
        if self.busy.lock().await.contains(&item.id) {
            return;
        }
        let Ok(running) = self.vms.running(&item.id).await else {
            return;
        };
        // Somebody can have given it more time while this looked at the others.
        let Some(item) = self.list.lock().await.get(&item.id).cloned() else {
            return;
        };
        if running == (item.expires_at <= now()) {
            // Its time ended, or the server started again, or its kernel stopped.
            self.start_change(item).await;
        } else if running && self.vms.left(&item.id) > ((item.memory_mb + 256) << 20) as u64 {
            // Only the copy of its memory is there, and only for a moment.
            self.vms.halt(&item.id).await;
            self.report(&item, "failed", "its hypervisor filled the disk".into());
        } else if running && item.identity {
            let all = Arc::clone(self);
            // One that does not answer does not stop the others.
            tokio::spawn(async move {
                let file = crate::identity::file(&item.id);
                if let Err(error) = all.vms.give_token(&item.id, &file).await {
                    warn!(error = %format!("{error:#}"), id = item.id, "could not renew the identity of a micro-VM");
                }
            });
        }
    }

    /// Without a problem, it is its time, and the panel knows it.
    async fn end(&self, item: &Wanted, name: &str, problem: &str) {
        if let Some(network) = self.network().await {
            network.close(&item.id).await;
        }
        let _ = docker(&["stop", "-t", "0", name]).await;
        if !problem.is_empty() {
            self.report(item, "failed", problem.into());
        }
    }

    /// Apart from `watch`, and one by one: a sandbox with millions of files takes very long to measure, and it
    /// must not hide the others.
    async fn watch_disks(self: Arc<Self>) {
        let mut slow: HashMap<String, u32> = HashMap::new();
        loop {
            tokio::time::sleep(LOOK_EVERY).await;
            let list: Vec<Wanted> = self.list.lock().await.values().cloned().collect();
            slow.retain(|id, _| list.iter().any(|item| item.id == *id));
            for item in list
                .iter()
                // The disk of a micro-VM has its size.
                .filter(|item| item.want == "run" && item.disk_mb > 0 && item.tier != MICROVM)
            {
                let name = container_name(&item.id);
                let format = "{{.State.Running}} {{.State.Pid}} {{.SizeRw}} {{.HostsPath}} {{.HostnamePath}}";
                let measure = async {
                    let text =
                        engine(&["inspect", "-s", "-f", format, &name], MEASURE_TIME).await?;
                    let volumes = docker(&["inspect", "-f", IMAGE_VOLUMES, &name]).await?;
                    Ok::<_, anyhow::Error>((text, size_of_folders(&volumes).await?))
                };
                let (text, apart) = match measure.await {
                    Ok(found) => found,
                    Err(_) => {
                        // Slow, and not only without an answer: then Docker answers the short question.
                        let short = ["inspect", "-f", "{{.State.Running}}", &name];
                        if engine(&short, Duration::from_secs(5))
                            .await
                            .is_ok_and(|text| text == "true")
                        {
                            let times = slow.entry(item.id.clone()).or_default();
                            *times += 1;
                            if *times >= 3 {
                                self.end(item, &name, "it has too many files to measure its disk")
                                    .await;
                            }
                        }
                        continue;
                    }
                };
                slow.remove(&item.id);
                let bytes = tokio::task::spawn_blocking(move || written(&text)).await;
                let bytes = bytes.ok().flatten().map_or(0, |bytes| bytes + apart);
                let mut disks = self.disks.lock().await;
                disks.retain(|id, _| list.iter().any(|item| item.id == *id));
                disks.insert(item.id.clone(), bytes as u64);
                drop(disks);
                if bytes > item.disk_mb << 20 {
                    self.end(item, &name, "it wrote more than its disk").await;
                }
            }
        }
    }
}

/// Bytes on the disk. A name can go away while it looks, and then `du` ends with an error: the total is there.
async fn size_of_folders(folders: &str) -> Result<i64> {
    let folders: Vec<&str> = folders.split_whitespace().collect();
    if folders.is_empty() {
        return Ok(0);
    }
    let mut command = Command::new("du");
    let command = command.args(["-s", "-c", "-x", "-B1", "--"]).args(folders);
    let output = command.stdin(Stdio::null()).kill_on_drop(true).output();
    let output = tokio::time::timeout(MEASURE_TIME, output).await??;
    let text = String::from_utf8_lossy(&output.stdout);
    let total = text.lines().last().and_then(|line| line.split('\t').next());
    total
        .and_then(|size| size.parse().ok())
        .context("could not measure the volumes of an image")
}

/// Bytes of a running sandbox. Docker keeps its /etc/hosts and /etc/hostname apart from its other files, and
/// does not count them. It does not see the deleted files that a program still has open either.
fn written(text: &str) -> Option<i64> {
    let mut parts = text.strip_prefix("true ")?.split_whitespace();
    let pid = parts.next()?;
    let files = parts.next()?.parse::<i64>().ok()?;
    let apart: u64 = parts
        .filter_map(|path| std::fs::metadata(path).ok())
        .map(|file| file.len())
        .sum();
    let deleted = programs_of(pid)
        .map(|pids| deleted_bytes(&pids))
        .unwrap_or_default();
    Some(files + (apart + deleted) as i64)
}

/// The processes of a container, as the node sees them. With gVisor, the ones that have its files.
fn programs_of(pid: &str) -> Option<Vec<String>> {
    let groups = std::fs::read_to_string(format!("/proc/{pid}/cgroup")).ok()?;
    let one = |line: &str| {
        let (_, rest) = line.split_once(':')?;
        match rest.split_once(':')? {
            ("", path) => Some(format!("/sys/fs/cgroup{path}/cgroup.procs")),
            (kinds, path) if kinds.split(',').any(|kind| kind == "memory") => {
                Some(format!("/sys/fs/cgroup/memory{path}/cgroup.procs"))
            }
            _ => None,
        }
    };
    let list = groups
        .lines()
        .filter_map(one)
        .find_map(|path| std::fs::read_to_string(path).ok())?;
    Some(list.lines().map(String::from).collect())
}

/// What the deleted files that these processes have open, or in their memory, take on the disk.
fn deleted_bytes(pids: &[String]) -> u64 {
    use std::os::unix::fs::MetadataExt;
    let mut seen = HashMap::new();
    let folders = pids
        .iter()
        .flat_map(|pid| ["fd", "map_files"].map(|kind| format!("/proc/{pid}/{kind}")));
    for entry in folders
        .filter_map(|path| std::fs::read_dir(path).ok())
        .flatten()
        .flatten()
    {
        let path = entry.path();
        let Ok(target) = std::fs::read_link(&path) else {
            continue;
        };
        let target = target.to_string_lossy();
        // The files in memory have their own limit.
        let in_memory = ["/memfd:", "/dev/", "/SYSV"];
        if !target.ends_with(" (deleted)")
            || in_memory.iter().any(|start| target.starts_with(start))
        {
            continue;
        }
        if let Ok(file) = std::fs::metadata(&path) {
            if file.is_file() && file.nlink() == 0 {
                seen.insert((file.dev(), file.ino()), file.blocks() * 512);
            }
        }
    }
    seen.values().sum()
}

/// Ends the programs of an operation. Docker does not do it when the one who asked goes away.
pub(crate) async fn end_programs(name: &str, operation: &str, signal: i32) {
    let script = format!(
        "for p in /proc/[0-9]*; do grep -qsF '{MARK}={operation}' $p/environ && kill -{signal} ${{p#/proc/}}; done"
    );
    // One without memory can be frozen, and somebody waits for the end.
    // The shell can be another program of the sandbox: nobody reads what it writes.
    let mut command = Command::new("docker");
    let command = command.args(["exec", name, "/bin/sh", "-c", &script]);
    let nothing = command.stdin(Stdio::null()).stdout(Stdio::null());
    let work = nothing.stderr(Stdio::null()).kill_on_drop(true).status();
    let _ = tokio::time::timeout(Duration::from_secs(10), work).await;
}

#[cfg(test)]
mod tests {
    use super::*;

    fn a_node() -> Sandboxes {
        let (reports, _) = mpsc::channel(1);
        Sandboxes {
            node_id: "n".into(),
            workdir: std::env::temp_dir(),
            panel: String::new(),
            vms: Arc::new(Vms::new(&std::env::temp_dir())),
            volumes: Volumes::new(&std::env::temp_dir()),
            network: Mutex::default(),
            list: Mutex::default(),
            busy: Mutex::default(),
            fresh_copies: Mutex::default(),
            fetching: std::sync::Mutex::default(),
            recovered: tokio::sync::OnceCell::new(),
            reports,
            limits: Mutex::default(),
            disks: Mutex::default(),
        }
    }

    /// A command that comes just after the list, and before anything was done with it (#815).
    #[tokio::test]
    async fn a_command_uses_the_last_list() {
        let all = a_node();
        let item = |color: &str| Wanted {
            id: "0e984725-c51c-4bf4-9960-e1c80e27aba0".into(),
            want: "run".into(),
            env: BTreeMap::from([("COLOR".into(), color.into())]),
            ..Wanted::default()
        };
        all.know(&[item("")]).await.unwrap();
        assert!(all.wanted(&item("").id).await.is_err());
        all.recovered.set(()).unwrap();
        all.know(&[item("green")]).await.unwrap();
        assert_eq!(all.wanted(&item("").id).await.unwrap(), item("green"));
        let bad = Wanted {
            snapshot: "../x".into(),
            ..item("red")
        };
        assert!(all.know(&[bad]).await.is_err());
        assert_eq!(all.wanted(&item("").id).await.unwrap(), item("green"));
    }

    #[tokio::test]
    async fn only_the_image_of_a_template_asks_its_registry() {
        let all = a_node();
        for pull in [true, false] {
            let item = Wanted {
                pull,
                image: "debian:12".into(),
                ..Wanted::default()
            };
            let args = all.run_args(&item, "x", Vec::new(), None).join(" ");
            assert_eq!(args.contains("--pull always"), pull, "{args}");
        }
    }

    #[test]
    fn a_copy_that_nobody_waits_for_can_come_again() {
        let all = std::sync::Mutex::default();
        let first = Fetching::start(&all, "one").unwrap();
        assert!(Fetching::start(&all, "one").is_none());
        assert!(Fetching::start(&all, "two").is_some());
        drop(first);
        assert!(Fetching::start(&all, "one").is_some());
    }

    #[tokio::test]
    async fn the_volumes_of_an_image_are_measured() {
        let path = std::env::temp_dir().join(format!("norix-du-{}", std::process::id()));
        std::fs::create_dir_all(path.join("in")).unwrap();
        std::fs::write(path.join("in/file"), vec![1; 1 << 20]).unwrap();
        let size = size_of_folders(&format!("{} ", path.display()))
            .await
            .unwrap();
        assert!((1 << 20..2 << 20).contains(&size), "{size}");
        assert_eq!(size_of_folders(" ").await.unwrap(), 0);
        std::fs::remove_dir_all(path).unwrap();
    }

    #[test]
    fn a_deleted_file_that_is_open_counts() {
        let me = [std::process::id().to_string()];
        let path = std::env::temp_dir().join(format!("norix-deleted-{}", me[0]));
        let file = std::fs::File::create(&path).unwrap();
        std::io::Write::write_all(&mut &file, &vec![1; 8 << 20]).unwrap();
        file.sync_all().unwrap();
        let before = deleted_bytes(&me);
        std::fs::remove_file(&path).unwrap();
        assert!(deleted_bytes(&me) >= before + (7 << 20));
    }
}
