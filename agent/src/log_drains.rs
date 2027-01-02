//! Sends the logs and the metrics of the apps, and what the commands of the sandboxes write, to places outside
//! of Norix (#481).
//!
//! The rules: an app never waits for it; what cannot be sent waits on the disk, up to a limit, and then the
//! oldest goes and is counted; a destination never is the network of this server, unless the panel allows it;
//! and while nobody uses it, nothing runs. Reading goes through the socket of Docker, because one process
//! `docker logs` for each app would cost more than the rest of the agent.

use std::collections::{BTreeMap, HashMap, HashSet, VecDeque};
use std::path::{Path, PathBuf};
use std::sync::{Arc, LazyLock, Mutex as StdMutex};
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use anyhow::{ensure, Result};
use reqwest::Client;
use serde::{Deserialize, Serialize};
use serde_json::Value;
use tokio::sync::{watch, Mutex};
use tokio::task::JoinHandle;
use tokio::time::sleep;
use tracing::{info, warn};

use crate::client::{
    AgentClient, DesiredLogDrain, LogDrainApp, LogDrainPlan, NodeState, ObservedLogDrain,
};
use crate::fsutil::{private_dir, write_private};
use crate::log_drain_send::{send, Failure, Target};
use crate::sandbox_output::{self, Written};
use crate::usage;

const EVERY: Duration = Duration::from_secs(5);
const PLAN_EVERY: Duration = Duration::from_secs(60);
const DOCKER_TIME: Duration = Duration::from_secs(10);
/// Of one app each time. What is left is read the next time: Docker keeps it.
const READ_BYTES: usize = 2 << 20;
const BATCH_LINES: usize = 500;
const BATCH_BYTES: usize = 256 << 10;
const FIRST_WAIT: Duration = Duration::from_secs(5);
const LONGEST_WAIT: Duration = Duration::from_secs(300);

/// `None`: the panel has not said it yet.
static WANTED: LazyLock<watch::Sender<Option<bool>>> = LazyLock::new(|| watch::channel(None).0);

/// Each heartbeat says if somebody wants the logs outside.
pub(crate) fn wanted(yes: bool) {
    WANTED.send_if_modified(|now| now.replace(yes) != Some(yes));
}

pub(crate) fn somebody_wants() -> bool {
    *WANTED.borrow() == Some(true)
}

/// A line of an app or of a sandbox, or a measure of an app.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub(crate) struct Record {
    /// Nanoseconds since 1970.
    pub time: u64,
    pub app: Arc<LogDrainApp>,
    /// Which copy of the app, which service of the Compose app, or which command of the sandbox.
    pub instance: String,
    pub content: Content,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub(crate) enum Content {
    Line {
        stderr: bool,
        text: String,
    },
    Usage {
        cpu_nanos: u64,
        memory_bytes: u64,
        received_bytes: u64,
        sent_bytes: u64,
    },
    Span(crate::sandbox_spans::Span),
}

/// What waits to be sent, in files: it survives a restart of the agent, and it does not fill the memory.
pub(crate) struct Spool {
    dir: PathBuf,
    inner: StdMutex<SpoolState>,
}

#[derive(Default)]
struct SpoolState {
    batches: VecDeque<Batch>,
    bytes: u64,
    limit: u64,
    next: u64,
    /// It is on its way: it does not go when there is no space.
    sending: Option<u64>,
    report: ObservedLogDrain,
}

#[derive(Debug, Clone, Copy, PartialEq)]
pub(crate) struct Batch {
    number: u64,
    records: i64,
    bytes: u64,
}

impl Spool {
    fn open(dir: PathBuf) -> Result<Self> {
        private_dir(&dir)?;
        let mut state = SpoolState::default();
        for entry in std::fs::read_dir(&dir)? {
            let entry = entry?;
            let name = entry.file_name().to_string_lossy().into_owned();
            let parts = name.strip_suffix(".json").and_then(|n| n.split_once('-'));
            let parsed = parts.and_then(|(n, r)| Some((n.parse().ok()?, r.parse().ok()?)));
            let Some((number, records)) = parsed else {
                let _ = std::fs::remove_file(entry.path()); // half-written
                continue;
            };
            let bytes = entry.metadata()?.len();
            state.bytes += bytes;
            state.next = state.next.max(number + 1);
            state.batches.push_back(Batch {
                number,
                records,
                bytes,
            });
        }
        state.batches.make_contiguous().sort_by_key(|b| b.number);
        Ok(Self {
            dir,
            inner: StdMutex::new(state),
        })
    }

    fn lock(&self) -> std::sync::MutexGuard<'_, SpoolState> {
        self.inner
            .lock()
            .unwrap_or_else(|broken| broken.into_inner())
    }

    fn path(&self, batch: Batch) -> PathBuf {
        self.dir
            .join(format!("{:020}-{}.json", batch.number, batch.records))
    }

    /// Saves the records. When they do not fit, the oldest ones go.
    fn push(&self, records: &[Record]) {
        if records.is_empty() {
            return;
        }
        let mut state = self.lock();
        let batch = Batch {
            number: state.next,
            records: records.len() as i64,
            bytes: 0,
        };
        state.next += 1;
        let saved = serde_json::to_vec(records)
            .map_err(std::io::Error::other)
            .and_then(|text| {
                let temporary = self.dir.join("new.tmp");
                write_private(&temporary, &text)?;
                std::fs::rename(&temporary, self.path(batch))?;
                Ok(text.len() as u64)
            });
        match saved {
            Ok(bytes) => {
                state.bytes += bytes;
                state.batches.push_back(Batch { bytes, ..batch });
            }
            Err(error) => {
                // The disk is full, for example. The app goes on.
                warn!(%error, "could not keep the logs that wait to be sent");
                state.report.dropped += batch.records;
                state.report.last_error = "the node could not keep them on its disk".into();
            }
        }
        while state.bytes > state.limit {
            let sending = state.sending;
            let Some(oldest) = (state.batches.iter()).position(|b| Some(b.number) != sending)
            else {
                break;
            };
            let Some(batch) = state.batches.remove(oldest) else {
                break;
            };
            let _ = std::fs::remove_file(self.path(batch));
            state.bytes -= batch.bytes;
            state.report.dropped += batch.records;
        }
    }

    fn next(&self) -> Option<(Batch, Vec<Record>)> {
        loop {
            let batch = {
                let mut state = self.lock();
                let batch = state.batches.front().copied()?;
                state.sending = Some(batch.number);
                batch
            };
            let read = std::fs::read(self.path(batch)).ok();
            match read.and_then(|text| serde_json::from_slice(&text).ok()) {
                Some(records) => return Some((batch, records)),
                None => self.finish(batch, 0, "a file with logs was damaged on the node"),
            }
        }
    }

    /// The batch does not have to be sent again. `arrived` of its records are at the destination.
    fn finish(&self, batch: Batch, arrived: i64, problem: &str) {
        let _ = std::fs::remove_file(self.path(batch));
        let mut state = self.lock();
        state.sending = None;
        state.batches.retain(|b| b.number != batch.number);
        state.bytes = state.bytes.saturating_sub(batch.bytes);
        state.report.sent += arrived;
        state.report.dropped += batch.records - arrived;
        state.report.last_error = problem.into();
        if arrived > 0 {
            state.report.last_sent_at = (now() / 1_000_000_000) as i64;
        }
    }

    fn lost(&self, lines: i64, problem: &str) {
        let mut state = self.lock();
        state.report.dropped += lines;
        state.report.last_error = problem.into();
    }

    fn failed(&self, problem: String) {
        let mut state = self.lock();
        state.sending = None;
        state.report.failed += 1;
        state.report.last_error = problem;
    }

    fn report(&self, id: &str) -> ObservedLogDrain {
        let state = self.lock();
        ObservedLogDrain {
            id: id.into(),
            waiting_bytes: state.bytes as i64,
            ..state.report.clone()
        }
    }

    /// The panel has these numbers: the next report starts after them.
    fn reported(&self, report: &ObservedLogDrain) {
        let mut state = self.lock();
        state.report.sent -= report.sent;
        state.report.dropped -= report.dropped;
        state.report.failed -= report.failed;
    }
}

struct Drain {
    plan: DesiredLogDrain,
    spool: Arc<Spool>,
    task: Option<JoinHandle<()>>,
}

impl Drop for Drain {
    fn drop(&mut self) {
        if let Some(task) = &self.task {
            task.abort();
        }
    }
}

/// Sends what waits, in order, until there is nothing left. It has its own task: a destination that does not
/// answer stops neither the others nor the reading.
async fn deliver(target: Target, spool: Arc<Spool>) {
    let mut wait = FIRST_WAIT;
    while let Some((batch, records)) = spool.next() {
        match send(&target, batch.number, &records).await {
            Ok(refused) => {
                let refused = refused.clamp(0, batch.records);
                let problem = match refused {
                    0 => "",
                    _ => "the destination did not want some of them",
                };
                spool.finish(batch, batch.records - refused, problem);
                wait = FIRST_WAIT;
            }
            // Again would be the same.
            Err(Failure::Refused(problem)) => spool.finish(batch, 0, &problem),
            Err(Failure::Again(problem)) => {
                spool.failed(problem);
                sleep(wait).await;
                wait = (wait * 2).min(LONGEST_WAIT);
            }
        }
    }
}

struct Exporter {
    dir: PathBuf,
    socket: Client,
    limit: u64,
    plan: LogDrainPlan,
    asked: Option<Instant>,
    measured: Option<Instant>,
    apps: HashMap<String, Arc<LogDrainApp>>,
    drains: HashMap<String, Drain>,
    cursors: HashMap<String, u64>,
    /// Stopped, and all that they wrote was read.
    finished: HashSet<String>,
}

/// A container of an app.
#[derive(Debug, PartialEq)]
struct Container {
    id: String,
    owner: String,
    instance: String,
    running: bool,
}

pub(crate) async fn run(client: AgentClient, state: Arc<Mutex<NodeState>>, workdir: &Path) {
    let dir = workdir.join("log-drains");
    let socket = match docker_socket() {
        Ok(socket) => socket,
        Err(error) => return warn!(%error, "the logs cannot go outside"),
    };
    let mut wanted = WANTED.subscribe();
    loop {
        let Ok(now) = wanted.wait_for(Option::is_some).await.map(|now| *now) else {
            return;
        };
        if now == Some(true) {
            info!("the logs of the apps also go outside");
            let mut exporter = Exporter::new(dir.clone(), socket.clone());
            while somebody_wants() {
                exporter.turn(&client, &state).await;
                sleep(EVERY).await;
            }
        }
        if dir.exists() {
            let _ = std::fs::remove_dir_all(&dir); // nobody waits for them any more
        }
        crate::sandbox_spans::wanted(false);
        sandbox_output::take();
        if wanted.wait_for(|now| *now == Some(true)).await.is_err() {
            return;
        }
    }
}

impl Exporter {
    fn new(dir: PathBuf, socket: Client) -> Self {
        let cursors = std::fs::read(dir.join("cursors.json"))
            .ok()
            .and_then(|text| serde_json::from_slice(&text).ok())
            .unwrap_or_default();
        let megabytes = std::env::var("NORIX_LOG_DRAIN_BUFFER_MB")
            .ok()
            .and_then(|text| text.trim().parse().ok())
            .unwrap_or(100u64)
            .clamp(1, 10_000);
        Self {
            dir,
            socket,
            limit: megabytes << 20,
            plan: LogDrainPlan::default(),
            asked: None,
            measured: None,
            apps: HashMap::new(),
            drains: HashMap::new(),
            cursors,
            finished: HashSet::new(),
        }
    }

    async fn turn(&mut self, client: &AgentClient, state: &Mutex<NodeState>) {
        // A sandbox can live less than the time between two plans.
        let new = sandbox_output::has_new(|id| self.apps.contains_key(id));
        if new {
            self.asked = None;
        }
        if self.asked.is_none_or(|at| at.elapsed() >= PLAN_EVERY) {
            let node = state.lock().await.clone();
            self.report(client, &node).await;
            match client.log_drain_plan(&node).await {
                Ok(plan) => {
                    if let Err(error) = self.follow(plan) {
                        warn!(error = %format!("{error:#}"), "could not prepare the log drains");
                    }
                    self.asked = Some(Instant::now());
                }
                Err(error) => {
                    warn!(error = %format!("{error:#}"), "could not ask for the log drains")
                }
            }
        }
        // Without a plan they wait: nobody knows whose they are.
        if self.asked.is_some() {
            self.collect_sandboxes(sandbox_output::take());
        }
        if self.drains.is_empty() {
            return;
        }
        if let Err(error) = self.collect().await {
            warn!(error = %format!("{error:#}"), "could not read the logs of the apps");
        }
        self.start_sending();
    }

    async fn report(&self, client: &AgentClient, node: &NodeState) {
        let reports: Vec<_> = (self.drains.iter())
            .map(|(id, drain)| drain.spool.report(id))
            .collect();
        if reports.is_empty() {
            return;
        }
        match client.report_log_drains(node, &reports).await {
            Ok(()) => {
                for report in &reports {
                    self.drains[&report.id].spool.reported(report);
                }
            }
            Err(error) => warn!(error = %format!("{error:#}"), "could not report the log drains"),
        }
    }

    fn follow(&mut self, plan: LogDrainPlan) -> Result<()> {
        private_dir(&self.dir)?;
        let ids: HashSet<_> = plan.drains.iter().map(|d| d.id.clone()).collect();
        // The id becomes the name of a directory.
        ensure!(
            ids.iter()
                .all(|id| id.chars().all(|c| c.is_ascii_hexdigit() || c == '-') && !id.is_empty()),
            "the panel sent a drain with an id that is not valid"
        );
        for entry in std::fs::read_dir(&self.dir)?.flatten() {
            let name = entry.file_name().to_string_lossy().into_owned();
            if entry.path().is_dir() && !ids.contains(&name) {
                self.drains.remove(&name);
                let _ = std::fs::remove_dir_all(entry.path());
            }
        }
        self.apps = (plan.apps.iter())
            .map(|app| (app.id.clone(), Arc::new(app.clone())))
            .collect();
        crate::sandbox_spans::wanted(plan.drains.iter().any(|d| d.sandbox_traces));
        let moved = plan.allow != self.plan.allow;
        let share = self.limit / plan.drains.len().max(1) as u64;
        for wanted in &plan.drains {
            match self.drains.get_mut(&wanted.id) {
                Some(drain) if drain.plan == *wanted && !moved => {}
                Some(drain) => {
                    // It starts again with the new address.
                    if let Some(task) = drain.task.take() {
                        task.abort();
                    }
                    drain.spool.lock().sending = None;
                    drain.plan = wanted.clone();
                }
                None => {
                    let drain = Drain {
                        plan: wanted.clone(),
                        spool: Arc::new(Spool::open(self.dir.join(&wanted.id))?),
                        task: None,
                    };
                    self.drains.insert(wanted.id.clone(), drain);
                }
            }
            self.drains[&wanted.id].spool.lock().limit = share;
        }
        self.plan = plan;
        Ok(())
    }

    fn start_sending(&mut self) {
        for drain in self.drains.values_mut() {
            let idle = drain.task.as_ref().is_none_or(JoinHandle::is_finished);
            if idle && !drain.spool.lock().batches.is_empty() {
                let target = Target {
                    plan: drain.plan.clone(),
                    allow: self.plan.allow.clone(),
                    organization: self.plan.organization_id.clone(),
                    node: self.plan.node_name.clone(),
                };
                drain.task = Some(tokio::spawn(deliver(target, Arc::clone(&drain.spool))));
            }
        }
    }

    /// The drains that take something from an app.
    fn takers(&self, app: &LogDrainApp, what: fn(&DesiredLogDrain) -> bool) -> Vec<Arc<Spool>> {
        let takes = |plan: &DesiredLogDrain| {
            what(plan)
                && (plan.project_id.is_empty() || plan.project_id == app.project_id)
                && (plan.workload_id.is_empty() || plan.workload_id == app.id)
        };
        (self.drains.values())
            .filter(|drain| takes(&drain.plan))
            .map(|drain| Arc::clone(&drain.spool))
            .collect()
    }

    fn collect_sandboxes(&self, written: BTreeMap<String, Written>) {
        for (id, written) in written {
            let Some(app) = self.apps.get(&id).filter(|app| app.sandbox) else {
                continue;
            };
            let wants = self.takers(app, |plan| plan.sandbox_traces);
            if !wants.is_empty() {
                let records = written.spans.into_iter().map(|span| Record {
                    time: 0, // It has its own.
                    app: Arc::clone(app),
                    instance: String::new(),
                    content: Content::Span(span),
                });
                let records: Vec<_> = records.collect();
                for spool in &wants {
                    for batch in records.chunks(BATCH_LINES) {
                        spool.push(batch);
                    }
                }
            }
            let takers = self.takers(app, |plan| plan.sandboxes);
            if takers.is_empty() {
                continue;
            }
            let records = written.lines.into_iter().map(|line| Record {
                time: line.time,
                app: Arc::clone(app),
                instance: line.command,
                content: Content::Line {
                    stderr: line.stderr,
                    text: line.text,
                },
            });
            for batch in batches(records) {
                takers.iter().for_each(|spool| spool.push(&batch));
            }
            if written.lost > 0 {
                let problem = "the sandboxes wrote more than the node can send";
                (takers.iter()).for_each(|spool| spool.lost(written.lost, problem));
            }
        }
    }

    async fn collect(&mut self) -> Result<()> {
        let containers = containers(&self.socket).await?;
        // The first time there is no file. What the apps wrote before does not go, but the last minute does:
        // it is what a node takes to know about a new drain.
        let lately = now().saturating_sub(PLAN_EVERY.as_nanos() as u64);
        let first = !self.dir.join("cursors.json").exists();
        let measure = self.measured.is_none_or(|at| at.elapsed() >= PLAN_EVERY);
        for container in &containers {
            let Some(app) = self.apps.get(&container.owner).cloned() else {
                continue;
            };
            let start = if first { lately } else { 0 };
            let cursor = *self.cursors.entry(container.id.clone()).or_insert(start);
            let takers = self.takers(&app, |plan| plan.logs);
            if container.running {
                self.finished.remove(&container.id);
            }
            if takers.is_empty() {
                // When somebody wants them later, they start at that moment.
                self.cursors.insert(container.id.clone(), lately);
            } else if !self.finished.contains(&container.id) {
                match read_logs(&self.socket, &container.id, cursor).await {
                    Ok((lines, _)) if lines.is_empty() && !container.running => {
                        self.finished.insert(container.id.clone());
                    }
                    Ok((lines, reached)) => {
                        if lines.is_empty() && reached > cursor {
                            let problem =
                                "an app wrote a line of more than 2 MB, and its end did not go";
                            takers.iter().for_each(|spool| spool.lost(1, problem));
                        }
                        let records = lines.into_iter().map(|(time, stderr, text)| Record {
                            time,
                            app: Arc::clone(&app),
                            instance: container.instance.clone(),
                            content: Content::Line { stderr, text },
                        });
                        for batch in batches(records) {
                            takers.iter().for_each(|spool| spool.push(&batch));
                        }
                        self.cursors.insert(container.id.clone(), reached);
                    }
                    Err(error) => {
                        warn!(error = %format!("{error:#}"), app = %app.name, "could not read its logs")
                    }
                }
            }
            if measure && container.running {
                let takers = self.takers(&app, |plan| plan.metrics);
                if takers.is_empty() {
                    continue;
                }
                match usage::read(&self.socket, &container.id).await {
                    Ok(reading) => {
                        let record = Record {
                            time: now(),
                            app,
                            instance: container.instance.clone(),
                            content: Content::Usage {
                                cpu_nanos: reading.cpu_nanos,
                                memory_bytes: reading.memory_bytes,
                                received_bytes: reading.received_bytes,
                                sent_bytes: reading.sent_bytes,
                            },
                        };
                        let records = [record];
                        takers.iter().for_each(|spool| spool.push(&records));
                    }
                    Err(error) => warn!(error = %format!("{error:#}"), "could not measure an app"),
                }
            }
        }
        if measure {
            self.measured = Some(Instant::now());
        }
        let ids: HashSet<_> = containers.iter().map(|c| c.id.as_str()).collect();
        self.cursors.retain(|id, _| ids.contains(id.as_str()));
        self.finished.retain(|id| ids.contains(id.as_str()));
        let temporary = self.dir.join("cursors.tmp");
        write_private(&temporary, serde_json::to_vec(&self.cursors)?)?;
        std::fs::rename(&temporary, self.dir.join("cursors.json"))?;
        Ok(())
    }
}

fn batches(records: impl Iterator<Item = Record>) -> Vec<Vec<Record>> {
    let mut out: Vec<Vec<Record>> = Vec::new();
    let mut bytes = 0;
    for record in records {
        let size = match &record.content {
            Content::Line { text, .. } => text.len(),
            Content::Usage { .. } => 0,
            Content::Span(span) => span.size(),
        };
        if out.last().is_none_or(|last| last.len() >= BATCH_LINES) || bytes + size > BATCH_BYTES {
            out.push(Vec::new());
            bytes = 0;
        }
        bytes += size;
        if let Some(last) = out.last_mut() {
            last.push(record);
        }
    }
    out
}

pub(crate) fn now() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map_or(0, |time| time.as_nanos() as u64)
}

pub(crate) fn docker_socket() -> Result<Client> {
    Ok(Client::builder()
        .unix_socket("/var/run/docker.sock")
        .timeout(DOCKER_TIME)
        .build()?)
}

/// Asks Docker something, and reads `limit` bytes of its answer at most.
pub(crate) async fn docker(socket: &Client, path: &str, limit: usize) -> Result<Vec<u8>> {
    let mut answer = socket.get(format!("http://docker{path}")).send().await?;
    ensure!(
        answer.status().is_success(),
        "Docker answered {}",
        answer.status()
    );
    let mut body = Vec::new();
    while let Some(piece) = answer.chunk().await? {
        body.extend_from_slice(&piece);
        if body.len() >= limit {
            break;
        }
    }
    Ok(body)
}

async fn containers(socket: &Client) -> Result<Vec<Container>> {
    let mut out = Vec::new();
    for label in ["norix.workload_id", "norix.stack_id"] {
        let path =
            format!("/containers/json?all=1&filters=%7B%22label%22%3A%5B%22{label}%22%5D%7D");
        let list: Vec<Value> = serde_json::from_slice(&docker(socket, &path, 32 << 20).await?)?;
        out.extend(list.iter().filter_map(|item| container(item, label)));
    }
    Ok(out)
}

fn container(item: &Value, label: &str) -> Option<Container> {
    let labels = &item["Labels"];
    let instance = match label {
        "norix.stack_id" => &labels["com.docker.compose.service"],
        _ => &labels["norix.replica_id"],
    };
    let id = item["Id"]
        .as_str()
        .filter(|id| id.chars().all(|c| c.is_ascii_hexdigit()))?;
    Some(Container {
        id: id.into(),
        owner: labels[label].as_str()?.into(),
        instance: instance.as_str().unwrap_or_default().into(),
        running: item["State"] == "running",
    })
}

type Line = (u64, bool, String);

/// The lines after `cursor`, in order, and the cursor for the next time.
async fn read_logs(socket: &Client, id: &str, cursor: u64) -> Result<(Vec<Line>, u64)> {
    let since = format!("{}.{:09}", cursor / 1_000_000_000, cursor % 1_000_000_000);
    let path = format!("/containers/{id}/logs?stdout=1&stderr=1&timestamps=1&since={since}");
    let body = docker(socket, &path, READ_BYTES).await?;
    let (lines, reached) = parse_logs(&body, cursor);
    Ok((lines, past_a_wall(reached, cursor, body.len())))
}

/// All the pieces of a line have the same time, and Docker starts again at that time. After a line larger
/// than one read, the next read has only pieces that already went: go past them, or nothing else would go.
fn past_a_wall(reached: u64, cursor: u64, read: usize) -> u64 {
    if reached == cursor && read >= READ_BYTES {
        cursor + 1
    } else {
        reached
    }
}

/// Docker puts 8 bytes before each piece: which output it is, and its size. A container with a terminal has
/// none. A piece that was cut at the end is read the next time. Docker cuts a line each
/// 16 KiB, and each part goes as a line.
fn parse_logs(mut body: &[u8], cursor: u64) -> (Vec<Line>, u64) {
    let mut lines: Vec<Line> = Vec::new();
    let mut reached = cursor;
    let mut add = |stderr: bool, piece: &[u8]| {
        for line in piece
            .split(|byte| *byte == b'\n')
            .filter(|line| !line.is_empty())
        {
            let text = String::from_utf8_lossy(line);
            let Some((stamp, text)) = text.split_once(' ') else {
                continue;
            };
            let Some(time) = parse_time(stamp) else {
                continue;
            };
            reached = reached.max(time);
            let text = text.trim_end_matches('\r');
            if time > cursor && !text.is_empty() {
                lines.push((time, stderr, text.into()));
            }
        }
    };
    let framed = matches!(body, [0..=2, 0, 0, 0, ..]);
    if !framed {
        let end = body
            .iter()
            .rposition(|byte| *byte == b'\n')
            .map_or(0, |i| i + 1);
        add(false, &body[..end]);
        body = &[];
    }
    while let [kind, _, _, _, a, b, c, d, rest @ ..] = body {
        let size = u32::from_be_bytes([*a, *b, *c, *d]) as usize;
        let Some((piece, next)) = rest.split_at_checked(size) else {
            break;
        };
        add(*kind == 2, piece);
        body = next;
    }
    (lines, reached)
}

/// `2026-11-18T10:00:00.123456789Z`, as Docker writes it.
fn parse_time(text: &str) -> Option<u64> {
    let (date, clock) = text.strip_suffix('Z')?.split_once('T')?;
    let mut date = date.splitn(3, '-').map(|part| part.parse::<i64>().ok());
    let (year, month, day) = (date.next()??, date.next()??, date.next()??);
    let (clock, fraction) = clock.split_once('.').unwrap_or((clock, ""));
    let mut clock = clock.splitn(3, ':').map(|part| part.parse::<u64>().ok());
    let (hour, minute, second) = (clock.next()??, clock.next()??, clock.next()??);
    let nanos: u64 = format!("{fraction:0<9}").get(..9)?.parse().ok()?;
    // Days since 1970: https://howardhinnant.github.io/date_algorithms.html#days_from_civil
    let year = if month <= 2 { year - 1 } else { year };
    let era = year.div_euclid(400);
    let of_era = year.rem_euclid(400);
    let of_year = (153 * (month + if month > 2 { -3 } else { 9 }) + 2) / 5 + day - 1;
    let days = era * 146_097 + of_era * 365 + of_era / 4 - of_era / 100 + of_year - 719_468;
    let seconds = u64::try_from(days).ok()? * 86_400 + hour * 3600 + minute * 60 + second;
    seconds.checked_mul(1_000_000_000)?.checked_add(nanos)
}

#[cfg(test)]
#[path = "log_drains_test.rs"]
mod tests;
