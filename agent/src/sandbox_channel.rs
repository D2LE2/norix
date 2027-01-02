//! The channel of the sandboxes (#398, ADR-011): one WebSocket to the panel, with the list of what must
//! exist and many streams inside. control-plane/internal/sandboxhub is the other side.
//!
//! Every message is binary: one byte with its kind, four with the stream, and the rest.

use std::collections::{BTreeMap, HashMap};
use std::path::Path;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, OnceLock};
use std::time::Duration;

use anyhow::{ensure, Context, Result};
use futures_util::stream::SplitSink;
use futures_util::{SinkExt, StreamExt};
use norix_guest::Program;
use serde::{Deserialize, Serialize};
use serde_json::{json, Value};
use tokio::io::{AsyncRead, AsyncReadExt, AsyncWrite, AsyncWriteExt};
use tokio::net::TcpStream;
use tokio::sync::{mpsc, oneshot, watch, Mutex, Semaphore};
use tokio::time::timeout;
use tokio_tungstenite::tungstenite::Message;
use tracing::{debug, info, warn};

use crate::client::{AgentClient, NodeState};
use crate::sandbox::{container_name, end_programs, News, Sandboxes, Wanted, MARK, MICROVM};
use crate::sandbox_output::Lines;
use crate::sandbox_recording::Tape;
use crate::sandbox_spans;
use crate::sandbox_store;
use crate::sandbox_terminal::{Terminal, Terminals};
use crate::sandbox_watch::Limits;
use crate::shell::{connect, Socket, SILENCE};

const CONTROL: u8 = 0;
const OPEN: u8 = 1;
const DATA: u8 = 2;
const END: u8 = 3;
const RESULT: u8 = 4;
const WINDOW: u8 = 5;
const RESET: u8 = 6;

pub(crate) const STDOUT: u8 = 0;
pub(crate) const STDERR: u8 = 1;
/// JSON for the person: which terminal it is, and where what follows is in its output.
pub(crate) const NOTE: u8 = 2;

/// What one side sends before the other one reads. The same number is in the panel.
pub(crate) const CREDIT: usize = 256 << 10;
pub(crate) const PART: usize = 32 << 10;
/// What each message counts besides its bytes.
pub(crate) const COST: usize = 64;
/// Visits to ports, which can be of strangers: they leave room for the rest.
const MOST_VISITS: usize = 768;
const MOST_VISITS_OF_ONE: usize = 128;
const MOST_STREAMS: usize = 1024;

#[derive(Clone)]
struct Wire(Arc<Mutex<SplitSink<Socket, Message>>>);

impl Wire {
    async fn send(&self, kind: u8, stream: u32, body: &[u8]) -> Result<()> {
        let mut message = Vec::with_capacity(5 + body.len());
        message.push(kind);
        message.extend(stream.to_be_bytes());
        message.extend(body);
        let message = Message::Binary(message.into());
        self.0.lock().await.send(message).await.context("write")
    }

    async fn control(&self, message: &Value) -> Result<()> {
        self.send(CONTROL, 0, message.to_string().as_bytes()).await
    }
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub(crate) struct Operation {
    /// `exec`, `port`, `egress`, `programs`, `signal`, `copy`, or empty for the new size of a terminal.
    pub(crate) op: String,
    pub(crate) sandbox: String,
    pub(crate) command: Vec<String>,
    pub(crate) env: BTreeMap<String, String>,
    pub(crate) cwd: String,
    /// 0: until it ends.
    pub(crate) timeout_seconds: u64,
    pub(crate) terminal: bool,
    pub(crate) columns: u16,
    pub(crate) rows: u16,
    /// The name of a terminal that stays when the person goes away (#392).
    pub(crate) session: String,
    /// The session is a program without a terminal, and its result stays (#394).
    pub(crate) background: bool,
    /// A person runs it: what it writes can go outside of Norix (#481).
    pub(crate) logged: bool,
    /// What it writes stays in the panel (#489).
    pub(crate) record: bool,
    pub(crate) signal: i32,
    /// Inside the agent: the mark of a session, and that its program runs already.
    #[serde(skip)]
    pub(crate) id: String,
    #[serde(skip)]
    pub(crate) again: bool,
    /// The name of a new copy, and if it has the memory too.
    pub(crate) snapshot: String,
    pub(crate) memory: bool,
    /// `create` or `delete` this volume. A new one can have the files of another.
    pub(crate) volume: String,
    pub(crate) action: String,
    pub(crate) size_mb: u64,
    pub(crate) container: bool,
    pub(crate) from: String,
    /// The key and the address of a copy that is outside of the node.
    pub(crate) key: String,
    pub(crate) url: String,
    /// The person comes back, and has this much of its output.
    pub(crate) seen: Option<u64>,
    pub(crate) port: u16,
    pub(crate) egress_mode: String,
    pub(crate) egress_allow: Vec<String>,
    /// Without it, the ones that the sandbox has.
    pub(crate) credentials: Option<Vec<crate::sandbox_broker::Credential>>,
}

#[derive(Clone, Debug, Default, Serialize)]
#[serde(rename_all = "camelCase")]
pub(crate) struct Outcome {
    code: i64,
    timed_out: bool,
    /// The operation could not start.
    error: String,
}

impl Outcome {
    pub(crate) fn exit(&self) -> i64 {
        self.code
    }

    pub(crate) fn code(code: i64) -> Self {
        Self {
            code,
            ..Self::default()
        }
    }

    /// It passed its time, or nobody waits for it.
    pub(crate) fn cut(timed_out: bool) -> Self {
        Self {
            code: 124,
            timed_out,
            ..Self::default()
        }
    }

    pub(crate) fn failed(error: anyhow::Error) -> Self {
        Self {
            code: -1,
            error: format!("{error:#}"),
            ..Self::default()
        }
    }
}

pub(crate) enum Input {
    Data(Vec<u8>),
    End,
    Size(u16, u16),
}

/// What the channel keeps of a stream. Dropping it ends the operation.
struct Stream {
    // Never more than CREDIT bytes: the panel waits for WINDOW.
    input: mpsc::UnboundedSender<Input>,
    credit: Arc<Semaphore>,
    /// The sandbox, if it is a visit to one of its ports.
    visit: Option<String>,
    _open: oneshot::Sender<()>,
}

/// What an operation uses to send its output.
pub(crate) struct Output {
    wire: Wire,
    id: u32,
    credit: Arc<Semaphore>,
    /// What was read and the panel does not know yet.
    read: AtomicUsize,
}

impl Output {
    pub(crate) async fn data(&self, channel: u8, data: &[u8]) -> Result<()> {
        for part in data.chunks(PART) {
            self.credit
                .acquire_many((part.len() + COST) as u32)
                .await?
                .forget();
            let body = [&[channel], part].concat();
            self.wire.send(DATA, self.id, &body).await?;
        }
        Ok(())
    }

    /// The panel can send this much more.
    pub(crate) async fn took(&self, count: usize) {
        if self.read.fetch_add(count, Ordering::Relaxed) + count >= CREDIT / 4 {
            let read = self.read.swap(0, Ordering::Relaxed) as u32;
            let _ = self.wire.send(WINDOW, self.id, &read.to_be_bytes()).await;
        }
    }
}

/// Where the output of a program goes.
pub(crate) struct Sink<'a> {
    to: To<'a>,
    /// And outside of Norix.
    lines: Option<Lines>,
    /// And to see it again later.
    tape: OnceLock<Tape>,
}

enum To<'a> {
    Panel(&'a Output),
    Terminal(Arc<Terminal>),
}

impl<'a> Sink<'a> {
    fn panel(output: &'a Output, operation: &Operation) -> Self {
        Self {
            to: To::Panel(output),
            lines: Lines::of(
                operation,
                &format!("{:x}-{}", std::process::id(), next_mark()),
            ),
            tape: OnceLock::new(),
        }
    }

    pub(crate) fn terminal(terminal: Arc<Terminal>, operation: &Operation) -> Self {
        Self {
            to: To::Terminal(terminal),
            lines: Lines::of(operation, &operation.session),
            tape: OnceLock::new(),
        }
    }

    pub(crate) async fn data(&self, channel: u8, data: &[u8]) -> Result<()> {
        if let Some(lines) = &self.lines {
            lines.wrote(channel, data);
        }
        if let Some(tape) = self.tape.get() {
            tape.wrote(channel, data);
        }
        match &self.to {
            To::Panel(output) => output.data(channel, data).await,
            To::Terminal(terminal) => {
                terminal.wrote(data).await;
                Ok(())
            }
        }
    }

    pub(crate) fn resized(&self, rows: u16, columns: u16) {
        if let Some(tape) = self.tape.get() {
            tape.resized(rows, columns);
        }
    }

    pub(crate) async fn took(&self, count: usize) {
        match &self.to {
            To::Panel(output) => output.took(count).await,
            To::Terminal(terminal) => terminal.took(count),
        }
    }
}

type Lists = (Vec<Wanted>, Option<Vec<String>>);

/// Reconnects for as long as the agent runs. The sandboxes stay when the panel is not there.
pub(crate) async fn run(client: AgentClient, state: Arc<Mutex<NodeState>>, workdir: &Path) {
    let docker = match reqwest::Client::builder()
        .unix_socket("/var/run/docker.sock")
        .build()
    {
        Ok(docker) => docker,
        Err(error) => return warn!(%error, "the sandboxes cannot use Docker"),
    };
    let node_id = state.lock().await.node_id.clone();
    crate::sandbox_panel::start(client.clone(), Arc::clone(&state));
    let (reports, mut news) = mpsc::channel(256);
    let sandboxes = Sandboxes::new(node_id, workdir, client.api_base(), reports).await;
    let terminals = Arc::new(Terminals::default());
    let (lists, mut newest) = watch::channel(Lists::default());
    let all = Arc::clone(&sandboxes);
    tokio::spawn(async move {
        while newest.changed().await.is_ok() {
            let (list, copies) = newest.borrow_and_update().clone();
            if let Err(error) = all.sync(list).await {
                warn!(error = %format!("{error:#}"), "could not look at the sandboxes");
            }
            if let Some(copies) = copies {
                if let Err(error) = all.keep_copies(&copies).await {
                    warn!(error = %format!("{error:#}"), "could not look at the copies of the sandboxes");
                }
            }
        }
    });
    let mut last = String::new();
    loop {
        let token = state.lock().await.node_token.clone();
        match connect(&client, "sandbox-ws", &token).await {
            Ok(Some(socket)) => {
                info!("the sandboxes are connected to the panel");
                last.clear();
                let end = serve(socket, &sandboxes, &terminals, &docker, &lists, &mut news).await;
                if let Err(error) = end {
                    warn!(error = %format!("{error:#}"), "the sandboxes lost the panel");
                }
            }
            Ok(None) => debug!("this panel has no channel for sandboxes"),
            Err(error) => {
                let reason = format!("{error:#}");
                if reason != last {
                    warn!(error = %reason, "the sandboxes cannot connect to the panel");
                    last = reason;
                }
            }
        }
        // Short: until it is back, nobody can use the sandboxes of this node. Not all the nodes at the same moment:
        // a panel that starts has enough to do.
        let more = crate::compose_model::random_bytes(1).map_or(0, |bytes| bytes[0]);
        tokio::time::sleep(Duration::from_millis(3000 + u64::from(more) * 16)).await;
    }
}

async fn serve(
    socket: Socket,
    sandboxes: &Arc<Sandboxes>,
    terminals: &Arc<Terminals>,
    docker: &reqwest::Client,
    lists: &watch::Sender<Lists>,
    news: &mut mpsc::Receiver<News>,
) -> Result<()> {
    let (sink, mut incoming) = socket.split();
    let wire = Wire(Arc::new(Mutex::new(sink)));
    let mut said = sandboxes.hello().await;
    wire.control(&said).await?;
    let mut streams: HashMap<u32, Stream> = HashMap::new();
    loop {
        let message = tokio::select! {
            Some(news) = news.recv() => {
                let message = match news {
                    News::Report(report) => json!({"type": "report", "report": report}),
                    News::Use(used) => json!({"type": "use", "use": used}),
                };
                wire.control(&message).await?;
                continue;
            }
            message = timeout(SILENCE, incoming.next()) => message.context("the panel does not answer")?,
        };
        let Some(message) = message else {
            return Ok(());
        };
        let bytes = match message.context("read")? {
            Message::Binary(bytes) if bytes.len() >= 5 => bytes,
            Message::Close(_) => return Ok(()),
            Message::Ping(_) => {
                // The library has the answer ready, and sends it with the next write.
                wire.0.lock().await.flush().await.context("write")?;
                continue;
            }
            _ => continue,
        };
        let id = u32::from_be_bytes([bytes[1], bytes[2], bytes[3], bytes[4]]);
        let body = &bytes[5..];
        match bytes[0] {
            CONTROL => {
                #[derive(Deserialize)]
                struct List {
                    sandboxes: Vec<Wanted>,
                    /// The copies that stay. A panel that does not send them has none, and does not know.
                    snapshots: Option<Vec<String>>,
                    limits: Option<Limits>,
                }
                match serde_json::from_slice::<List>(body) {
                    Ok(list) => {
                        if let Some(limits) = list.limits {
                            sandboxes.set_limits(limits).await;
                        }
                        if let Err(error) = sandboxes.know(&list.sandboxes).await {
                            warn!(%error, "could not look at the sandboxes");
                            continue;
                        }
                        terminals.retain(|id| list.sandboxes.iter().any(|it| it.id == id));
                        drop(lists.send((list.sandboxes, list.snapshots)));
                        // What failed when the agent started can work now.
                        let now = sandboxes.hello().await;
                        if now != said {
                            wire.control(&now).await?;
                            said = now;
                        }
                    }
                    // Never an empty list in its place: that would remove all of them.
                    Err(error) => {
                        warn!(%error, "the panel sent a list that this agent does not understand")
                    }
                }
            }
            OPEN => {
                let operation: Operation = serde_json::from_slice(body).unwrap_or_default();
                if let Some(stream) = streams.get(&id) {
                    let _ = stream
                        .input
                        .send(Input::Size(operation.rows, operation.columns));
                    continue;
                }
                streams.retain(|_, stream| !stream.input.is_closed());
                let visit = (operation.op == "port").then(|| operation.sandbox.clone());
                let visits = |one: bool| {
                    let same = |stream: &&Stream| {
                        stream.visit.is_some() && (!one || stream.visit == visit)
                    };
                    streams.values().filter(same).count()
                };
                if streams.len() >= MOST_STREAMS
                    || visit.is_some()
                        && (visits(false) >= MOST_VISITS || visits(true) >= MOST_VISITS_OF_ONE)
                {
                    let full =
                        json!({"error": "this node has too many operations at the same time"});
                    wire.send(RESULT, id, full.to_string().as_bytes()).await?;
                    continue;
                }
                let (input, keys) = mpsc::unbounded_channel();
                let (_open, closed) = oneshot::channel();
                let credit = Arc::new(Semaphore::new(CREDIT));
                let output = Output {
                    wire: wire.clone(),
                    id,
                    credit: Arc::clone(&credit),
                    read: AtomicUsize::new(0),
                };
                streams.insert(
                    id,
                    Stream {
                        input,
                        credit,
                        visit,
                        _open,
                    },
                );
                let (sandboxes, terminals) = (Arc::clone(sandboxes), Arc::clone(terminals));
                let docker = docker.clone();
                tokio::spawn(async move {
                    let sandbox = operation.sandbox.clone();
                    let done = if operation.op == "programs" {
                        let list = terminals.list(&sandboxes, &docker, &operation.sandbox);
                        match list.await {
                            Ok(list) => {
                                let text = list.to_string();
                                let sent = output.data(STDOUT, text.as_bytes()).await;
                                sent.map(|()| Outcome::default())
                            }
                            Err(error) => Err(error),
                        }
                    } else if operation.op == "signal" {
                        let (sandbox, session) = (&operation.sandbox, &operation.session);
                        terminals
                            .signal(&sandboxes, &docker, sandbox, session, operation.signal)
                            .await
                            .map(|()| Outcome::default())
                    } else if operation.op == "exec" && !operation.session.is_empty() {
                        terminals
                            .open(&sandboxes, &docker, operation, keys, closed, &output)
                            .await
                    } else {
                        run_operation(&sandboxes, &docker, operation, keys, closed, &output).await
                    };
                    let outcome = done.unwrap_or_else(Outcome::failed);
                    let body = serde_json::to_vec(&outcome).unwrap_or_default();
                    let _ = output.wire.send(RESULT, id, &body).await;
                    if outcome.code == -1 || outcome.code == 137 {
                        sandboxes.look_again(&sandbox).await;
                    }
                });
            }
            DATA if body.len() > 1 => {
                if let Some(stream) = streams.get(&id) {
                    let _ = stream.input.send(Input::Data(body[1..].to_vec()));
                }
            }
            END => {
                if let Some(stream) = streams.get(&id) {
                    let _ = stream.input.send(Input::End);
                }
            }
            WINDOW => {
                if let (Some(stream), Ok(more)) = (streams.get(&id), <[u8; 4]>::try_from(body)) {
                    let more = u32::from_be_bytes(more) as usize;
                    // More than it can owe would be a mistake of the panel.
                    if stream.credit.available_permits() + more <= CREDIT {
                        stream.credit.add_permits(more);
                    }
                }
            }
            RESET => drop(streams.remove(&id)),
            _ => {}
        }
    }
}

fn check_copy(name: &str) -> Result<()> {
    ensure!(
        !name.is_empty() && name.chars().all(|c| c.is_ascii_hexdigit() || c == '-'),
        "a wrong name for a copy"
    );
    Ok(())
}

async fn run_operation(
    sandboxes: &Arc<Sandboxes>,
    docker: &reqwest::Client,
    operation: Operation,
    mut keys: mpsc::UnboundedReceiver<Input>,
    closed: oneshot::Receiver<()>,
    output: &Output,
) -> Result<Outcome> {
    match operation.op.as_str() {
        "store" | "fetch" => {
            let name = &operation.snapshot;
            check_copy(name)?;
            let work = async {
                if operation.op == "fetch" {
                    let (url, key) = (&operation.url, &operation.key);
                    sandboxes.fetch(name, operation.container, url, key).await?;
                } else {
                    let pack = sandboxes.pack(name, operation.container)?;
                    let sent = sandbox_store::send(pack, &operation.key, &mut keys, output).await?;
                    let sent = sent.to_string() + "\n";
                    output.data(STDOUT, sent.as_bytes()).await?;
                }
                Ok(Outcome::default())
            };
            tokio::select! {
                done = work => done,
                _ = closed => Ok(Outcome::cut(false)),
            }
        }
        "exec" => {
            let output = Sink::panel(output, &operation);
            exec(sandboxes, docker, operation, keys, closed, &output).await
        }
        "port" => {
            let address = sandboxes.address(&operation.sandbox).await?;
            let program = timeout(
                Duration::from_secs(5),
                TcpStream::connect((address, operation.port)),
            )
            .await
            .ok()
            .and_then(Result::ok)
            .with_context(|| {
                format!("nothing answers on port {} of the sandbox", operation.port)
            })?;
            let (mut read, write) = program.into_split();
            let sink = Sink::panel(output, &operation);
            let mut buffer = vec![0; PART];
            let copy = async {
                while let Ok(count @ 1..) = read.read(&mut buffer).await {
                    output.data(STDOUT, &buffer[..count]).await?;
                }
                Ok(Outcome::default())
            };
            tokio::select! {
                done = copy => done,
                () = write_input(write, keys, &sink, |_, _| async {}) => Ok(Outcome::default()),
                _ = closed => Ok(Outcome::default()),
            }
        }
        "volume" => {
            let volumes = sandboxes.volumes();
            let id = &operation.volume;
            match operation.action.as_str() {
                "create" => {
                    let (mb, from) = (operation.size_mb, &operation.from);
                    let alive = |other: &str| sandboxes.has_vm(other);
                    volumes
                        .create(id, mb, operation.container, from, alive)
                        .await?
                }
                "delete" => volumes.delete(id).await?,
                other => anyhow::bail!("this agent does not know how to \"{other}\" a volume"),
            }
            Ok(Outcome::default())
        }
        "copy" => {
            let (id, name) = (&operation.sandbox, &operation.snapshot);
            check_copy(name)?;
            let mut open = sandbox_spans::begin(id, "sandbox.checkpoint", None);
            if let Some(open) = &mut open {
                open.set("norix.snapshot.id", name.as_str());
                open.set("norix.snapshot.memory", operation.memory);
                open.fail("the copy was not made"); // Until it is.
            }
            let copied = sandboxes.copy(id, name, operation.memory).await?;
            if let Some(open) = &mut open {
                open.fail("");
            }
            output.data(STDOUT, &serde_json::to_vec(&copied)?).await?;
            Ok(Outcome::default())
        }
        "egress" => {
            sandboxes
                .set_egress(
                    &operation.sandbox,
                    &operation.egress_mode,
                    &operation.egress_allow,
                    operation.credentials,
                )
                .await?;
            Ok(Outcome::default())
        }
        _ => anyhow::bail!(
            "this agent does not know the operation \"{}\"",
            operation.op
        ),
    }
}

/// Returns when the stream is closed. The end of the input does not close it: the answer comes later.
async fn write_input<F: std::future::Future<Output = ()>>(
    mut program: impl AsyncWrite + Unpin,
    mut keys: mpsc::UnboundedReceiver<Input>,
    output: &Sink<'_>,
    resize: impl Fn(u16, u16) -> F,
) {
    while let Some(event) = keys.recv().await {
        match event {
            Input::Data(bytes) => {
                // A program that does not read any more still can write.
                let _ = program.write_all(&bytes).await;
                output.took(bytes.len() + COST).await;
            }
            Input::End => drop(program.shutdown().await),
            Input::Size(rows, columns) => {
                output.resized(rows, columns);
                resize(rows, columns).await;
            }
        }
    }
}

async fn call(request: reqwest::RequestBuilder) -> Result<reqwest::Response> {
    let response = request.send().await.context("Docker does not answer")?;
    if response.status().is_success() || response.status().as_u16() == 101 {
        return Ok(response);
    }
    let body: Value = response.json().await.unwrap_or_default();
    let message = body["message"].as_str().unwrap_or("Docker does not do it");
    anyhow::bail!("{message}")
}

/// A command that a person, a program or an assistant runs, with its place in the traces (#489).
pub(crate) async fn exec(
    sandboxes: &Sandboxes,
    docker: &reqwest::Client,
    mut operation: Operation,
    keys: mpsc::UnboundedReceiver<Input>,
    closed: oneshot::Receiver<()>,
    output: &Sink<'_>,
) -> Result<Outcome> {
    let given = operation.env.get("TRACEPARENT").cloned();
    let shown = (operation.logged || operation.terminal) && !operation.again;
    let open = shown
        .then(|| sandbox_spans::command(&operation.sandbox, given.as_deref()))
        .flatten();
    let Some(mut open) = open else {
        return exec_taped(sandboxes, docker, operation, keys, closed, output).await;
    };
    // Only its program: a password can be in the rest.
    open.set(
        "process.executable.name",
        operation.command.first().map_or("", String::as_str),
    );
    open.set("norix.terminal", operation.terminal);
    operation
        .env
        .insert("TRACEPARENT".into(), open.traceparent());
    let done = exec_taped(sandboxes, docker, operation, keys, closed, output).await;
    match &done {
        Ok(outcome) => {
            open.set("process.exit.code", outcome.code);
            if outcome.timed_out {
                open.fail("it passed its time");
            } else if outcome.code != 0 {
                open.fail(format!("it ended with the code {}", outcome.code));
            }
        }
        Err(_) => open.fail("it could not start"),
    }
    done
}

async fn exec_taped(
    sandboxes: &Sandboxes,
    docker: &reqwest::Client,
    operation: Operation,
    keys: mpsc::UnboundedReceiver<Input>,
    closed: oneshot::Receiver<()>,
    output: &Sink<'_>,
) -> Result<Outcome> {
    let done = exec_now(sandboxes, docker, operation, keys, closed, output).await;
    if let (Some(tape), Ok(outcome)) = (output.tape.get(), &done) {
        tape.ended(outcome.code);
    }
    done
}

/// Runs a program with the API of Docker and not with its command: the variables come from people, and one
/// such as DOCKER_HOST or LD_PRELOAD must not reach a program of the server.
async fn exec_now(
    sandboxes: &Sandboxes,
    docker: &reqwest::Client,
    operation: Operation,
    keys: mpsc::UnboundedReceiver<Input>,
    closed: oneshot::Receiver<()>,
    output: &Sink<'_>,
) -> Result<Outcome> {
    let wanted = sandboxes.wanted(&operation.sandbox).await?;
    ensure!(!operation.command.is_empty(), "the command is missing");
    if let Some(tape) = Tape::start(&operation, &wanted.secrets, &wanted.env) {
        let _ = output.tape.set(tape);
    }
    let name = container_name(&operation.sandbox);
    let mark = if operation.id.is_empty() {
        format!("{:x}-{};", std::process::id(), next_mark())
    } else {
        operation.id
    };
    let mut env = wanted.env;
    env.extend(wanted.secrets);
    if operation.terminal {
        env.entry("TERM".into()).or_insert("xterm-256color".into());
    }
    env.extend(operation.env);
    let limit = match operation.timeout_seconds {
        0 => Duration::from_secs(365 * 86400),
        seconds => Duration::from_secs(seconds),
    };
    if wanted.tier == MICROVM {
        let program = Program {
            id: mark,
            command: operation.command,
            env,
            cwd: operation.cwd,
            terminal: operation.terminal,
            rows: operation.rows,
            columns: operation.columns,
            keep: !operation.session.is_empty(),
            ..Program::default()
        };
        let stop = async {
            tokio::select! {
                () = tokio::time::sleep(limit) => true,
                _ = closed => false,
            }
        };
        let vms = sandboxes.vms();
        return vms
            .exec(
                &operation.sandbox,
                program,
                operation.again,
                keys,
                stop,
                output,
            )
            .await;
    }
    env.insert(MARK.into(), mark.clone());
    let env: Vec<String> = env
        .iter()
        .map(|(key, value)| format!("{key}={value}"))
        .collect();
    let mut create = json!({
        "AttachStdin": true, "AttachStdout": true, "AttachStderr": true,
        "Tty": operation.terminal, "Env": env, "Cmd": operation.command,
    });
    if !operation.cwd.is_empty() {
        create["WorkingDir"] = operation.cwd.into();
    }
    let created = docker
        .post(format!("http://docker/containers/{name}/exec"))
        .json(&create);
    let created: Value = call(created).await?.json().await?;
    let id = created["Id"]
        .as_str()
        .context("Docker did not start the program")?;
    let start = docker
        .post(format!("http://docker/exec/{id}/start"))
        .header("Connection", "Upgrade")
        .header("Upgrade", "tcp")
        .json(&json!({"Detach": false, "Tty": operation.terminal}));
    let program = call(start)
        .await?
        .upgrade()
        .await
        .context("talk with the program")?;
    let (read, write) = tokio::io::split(program);

    let resize = |rows: u16, columns: u16| async move {
        let size = [("h", rows.max(1)), ("w", columns.max(1))];
        let _ = docker
            .post(format!("http://docker/exec/{id}/resize"))
            .query(&size)
            .send()
            .await;
    };
    if operation.terminal {
        // gVisor ignores the size of the start.
        resize(operation.rows, operation.columns).await;
    }
    // They live until the programs ended: to drop them closes the input, and a program would think that it
    // has all of it.
    let output_ends = copy_output(read, operation.terminal, output);
    let stream_ends = write_input(write, keys, output, resize);
    tokio::pin!(output_ends, stream_ends);
    let timed_out = tokio::select! {
        done = &mut output_ends => {
            done?;
            let state: Value = call(docker.get(format!("http://docker/exec/{id}/json"))).await?.json().await?;
            // It has no code when the sandbox was stopped before the program ended.
            let code = state["ExitCode"].as_i64().unwrap_or(137);
            return Ok(Outcome::code(code));
        }
        () = tokio::time::sleep(limit) => true,
        () = &mut stream_ends => false,
        _ = closed => false,
    };
    end_programs(&name, &mark, 9).await;
    Ok(Outcome::cut(timed_out))
}

fn next_mark() -> u64 {
    use std::sync::atomic::AtomicU64;
    static NEXT: AtomicU64 = AtomicU64::new(0);
    NEXT.fetch_add(1, Ordering::Relaxed)
}

/// Without a terminal, Docker puts eight bytes before each part: which output it is, and its size.
async fn copy_output(
    mut program: impl AsyncRead + Unpin,
    terminal: bool,
    output: &Sink<'_>,
) -> Result<()> {
    let mut buffer = vec![0; PART];
    let (mut channel, mut left) = (STDOUT, 0usize);
    loop {
        if !terminal && left == 0 {
            let mut head = [0u8; 8];
            if program.read_exact(&mut head).await.is_err() {
                return Ok(());
            }
            channel = if head[0] == 2 { STDERR } else { STDOUT };
            left = u32::from_be_bytes([head[4], head[5], head[6], head[7]]) as usize;
            continue;
        }
        let most = if terminal { PART } else { left.min(PART) };
        let Ok(count @ 1..) = program.read(&mut buffer[..most]).await else {
            return Ok(());
        };
        left = left.saturating_sub(count);
        output.data(channel, &buffer[..count]).await?;
    }
}
