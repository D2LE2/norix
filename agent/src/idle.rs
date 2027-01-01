//! Apps that stop when nobody visits them, and wake up with the next visit (#725, ADR-008).
//!
//! A door listens on the port of the app and passes each connection to its container, which only listens
//! for this server. While the app sleeps the door stays open: the first visit starts the container and
//! waits. Everything here works without the panel.

use std::collections::HashMap;
use std::future::Future;
use std::io;
use std::net::{Ipv4Addr, Ipv6Addr, SocketAddr};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex, MutexGuard, OnceLock};
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use anyhow::{bail, Context, Result};
use serde::{Deserialize, Serialize};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::{TcpListener, TcpStream};
use tokio::sync::{watch, Notify, OwnedSemaphorePermit, Semaphore};
use tokio::task::JoinHandle;
use tokio::time::{sleep, timeout};
use tracing::{info, warn};

use crate::client::{DesiredWorkload, ObservedIdle};
use crate::fsutil::write_private;
use crate::runtime::Runtime;

/// Visits that can wait for one sleeping app. The next ones get the page at once.
const WAITING: usize = 1000;
/// Connections of all these apps together: each one has up to 16 KB in the memory of the agent.
const ROOM: usize = 8192;

#[derive(Clone)]
struct Times {
    /// How long a visit waits.
    wait: Duration,
    /// A slow app can still wake up after it, for the next visits.
    give_up: Duration,
    /// Many visits to a broken app cannot keep the server busy.
    retry: Duration,
    /// Who says nothing wakes nobody.
    silence: Duration,
    poll: Duration,
}

const TIMES: Times = Times {
    wait: Duration::from_secs(60),
    give_up: Duration::from_secs(600),
    retry: Duration::from_secs(30),
    silence: Duration::from_secs(10),
    poll: Duration::from_millis(100),
};

/// What the door needs from the container engine.
pub(crate) trait Engine: Send + Sync + 'static {
    fn start(&self, id: &str) -> impl Future<Output = Result<()>> + Send;
    fn stop(&self, id: &str) -> impl Future<Output = Result<()>> + Send;
    /// The port of this server where the running container listens, and how many times it fell.
    fn running(&self, id: &str) -> impl Future<Output = Result<(u16, i64)>> + Send;
    /// Its own health check.
    fn healthy(&self, app: &Saved, port: u16) -> impl Future<Output = bool> + Send;
}

/// What is on disk for each door: with it, a visit wakes the app also when the panel is off.
#[derive(Debug, Clone, Default, Serialize, Deserialize, PartialEq)]
#[serde(default)]
pub(crate) struct Saved {
    replica: String,
    pub container: String,
    port: i32,
    idle_seconds: i32,
    asleep: bool,
    last_visit: u64,
    /// The day of `wakes`, counted from 1970.
    day: u64,
    wakes: i32,
    last_wake_ms: i64,
    error: String,
    /// The last order of the panel to wake it.
    wake: i64,
    pub probe_spec_json: String,
    pub readiness_path: String,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Phase {
    Awake,
    Stopping,
    Asleep,
    Waking,
    Failed,
    /// Somebody stopped or replaced the app.
    Closed,
}

struct State {
    saved: Saved,
    phase: Phase,
    since: u64,
    open: usize,
    last: Instant,
    inner: Option<u16>,
    failed: Option<Instant>,
    /// A task is starting it, also after the visit that asked for it left.
    starting: bool,
}

struct Door {
    state: Mutex<State>,
    moved: watch::Sender<()>,
    waiting: AtomicUsize,
    /// Its connections, also the ones that wait or get the page: no app leaves the others without room.
    room: Arc<Semaphore>,
    /// Who starts or stops the container.
    turn: tokio::sync::Mutex<()>,
    listener: Mutex<Option<JoinHandle<()>>>,
}

enum Answer {
    Go(u16),
    Wait,
    Ask,
    Refuse,
}

fn now() -> u64 {
    let since = SystemTime::now().duration_since(UNIX_EPOCH);
    since.unwrap_or_default().as_secs()
}

fn lock<T>(mutex: &Mutex<T>) -> MutexGuard<'_, T> {
    mutex.lock().unwrap_or_else(|error| error.into_inner())
}

impl Door {
    fn new(saved: Saved, phase: Phase, room: usize) -> Arc<Self> {
        Arc::new(Self {
            state: Mutex::new(State {
                saved,
                phase,
                since: now(),
                open: 0,
                last: Instant::now(),
                inner: None,
                failed: None,
                starting: false,
            }),
            moved: watch::channel(()).0,
            waiting: AtomicUsize::new(0),
            room: Arc::new(Semaphore::new(room)),
            turn: tokio::sync::Mutex::new(()),
            listener: Mutex::new(None),
        })
    }

    fn state(&self) -> MutexGuard<'_, State> {
        lock(&self.state)
    }

    fn phase(&self) -> Phase {
        self.state().phase
    }

    /// Changes the phase, if it is still the one that the caller saw.
    fn go(&self, from: &[Phase], to: Phase, change: impl FnOnce(&mut State)) -> bool {
        {
            let mut state = self.state();
            if !from.contains(&state.phase) {
                return false;
            }
            state.phase = to;
            state.since = now();
            change(&mut state);
        }
        self.moved.send_replace(());
        true
    }

    /// A visit that gets `Go` is already counted: the app cannot stop until it leaves.
    fn enter(&self, retry: Duration) -> Answer {
        let mut state = self.state();
        match (state.phase, state.inner) {
            (Phase::Awake, Some(port)) => {
                state.open += 1;
                Answer::Go(port)
            }
            (Phase::Asleep, _) => Answer::Ask,
            (Phase::Failed, _) => {
                let again = !state.starting && state.failed.is_none_or(|at| at.elapsed() >= retry);
                if again {
                    Answer::Ask
                } else {
                    Answer::Refuse
                }
            }
            (Phase::Closed, _) => Answer::Refuse,
            _ => Answer::Wait,
        }
    }
}

/// One open connection.
struct Visit<'a>(&'a Door);

impl Drop for Visit<'_> {
    fn drop(&mut self) {
        let mut state = self.0.state();
        state.open -= 1;
        state.last = Instant::now();
        state.saved.last_visit = now();
    }
}

struct Waiting<'a>(&'a AtomicUsize);

impl Drop for Waiting<'_> {
    fn drop(&mut self) {
        self.0.fetch_sub(1, Ordering::Relaxed);
    }
}

pub(crate) struct Doors<E: Engine = Containers> {
    engine: E,
    file: PathBuf,
    times: Times,
    /// By the port of the app.
    doors: Mutex<HashMap<i32, Arc<Door>>>,
    /// What closed doors knew, by replica: what happened today is of the app, and not of one container.
    past: Mutex<HashMap<String, Saved>>,
    /// Each connection uses two files of the agent, which needs some for itself.
    room: Arc<Semaphore>,
    /// For one app.
    most: usize,
    /// Two tasks that write the file at once would spoil it.
    writing: Mutex<()>,
    /// Something that the panel should know now.
    pub changed: Notify,
}

static DOORS: OnceLock<Arc<Doors>> = OnceLock::new();

/// None in a node that cannot do this.
pub(crate) fn doors() -> Option<&'static Arc<Doors>> {
    DOORS.get()
}

/// Waits until there is news for the panel.
pub(crate) async fn news() {
    match doors() {
        Some(doors) => doors.changed.notified().await,
        None => std::future::pending().await,
    }
}

/// The port where a check of Norix has to look: behind the door, it is not a visit.
pub(crate) fn behind(port: i32) -> i32 {
    doors()
        .and_then(|doors| doors.inner(port))
        .map_or(port, i32::from)
}

/// Opens again the doors of the last run, before the panel answers.
pub(crate) async fn start(runtime: &Runtime, workdir: &Path) {
    let doors = Arc::new(Doors::new(Containers(runtime.clone()), workdir, TIMES));
    doors.restore().await;
    if DOORS.set(Arc::clone(&doors)).is_ok() {
        tokio::spawn(doors.watch());
    }
}

impl<E: Engine> Doors<E> {
    fn new(engine: E, workdir: &Path, times: Times) -> Self {
        let mut limit = libc::rlimit {
            rlim_cur: 1024,
            rlim_max: 1024,
        };
        // SAFETY: both calls only read or write `limit`. A program can raise its own limit up to the second one, and
        // in a container of Docker the first one can be 1024: 40 connections for each app.
        unsafe {
            libc::getrlimit(libc::RLIMIT_NOFILE, &mut limit);
            limit.rlim_cur = limit.rlim_cur.max(limit.rlim_max.min(65_536));
            if libc::setrlimit(libc::RLIMIT_NOFILE, &limit) != 0 {
                libc::getrlimit(libc::RLIMIT_NOFILE, &mut limit);
            }
        }
        #[allow(clippy::unnecessary_cast)]
        let files = (limit.rlim_cur as u64).clamp(1024, 1 << 20) as usize;
        let room = ((files - 512) / 3).min(ROOM);
        Self {
            engine,
            file: workdir.join("idle.json"),
            times,
            doors: Mutex::default(),
            past: Mutex::default(),
            room: Arc::new(Semaphore::new(room)),
            most: room / 4,
            writing: Mutex::default(),
            changed: Notify::new(),
        }
    }

    fn door(&self, port: i32) -> Option<Arc<Door>> {
        lock(&self.doors).get(&port).cloned()
    }

    fn all(&self) -> Vec<Arc<Door>> {
        lock(&self.doors).values().cloned().collect()
    }

    pub fn inner(&self, port: i32) -> Option<u16> {
        self.door(port)?.state().inner
    }

    pub fn has(&self, port: i32) -> bool {
        lock(&self.doors).contains_key(&port)
    }

    pub fn none(&self) -> bool {
        lock(&self.doors).is_empty()
    }

    pub fn phase(&self, port: i32) -> Option<Phase> {
        Some(self.door(port)?.phase())
    }

    /// The file is written again when something that matters after a restart changes.
    fn save(&self) {
        let writing = lock(&self.writing);
        let saved: Vec<Saved> = self
            .all()
            .iter()
            .map(|door| door.state().saved.clone())
            .collect();
        let result = serde_json::to_vec(&saved)
            .map_err(io::Error::from)
            .and_then(|bytes| {
                let partial = self.file.with_extension("partial");
                write_private(&partial, bytes)?;
                std::fs::rename(partial, &self.file)
            });
        if let Err(error) = result {
            warn!(%error, "could not save which apps are asleep");
        }
        drop(writing);
        self.changed.notify_one();
    }

    async fn restore(self: &Arc<Self>) {
        let raw = std::fs::read(&self.file).unwrap_or_else(|_| b"[]".into());
        let saved: Vec<Saved> = serde_json::from_slice(&raw).unwrap_or_else(|error| {
            warn!(%error, "could not read which apps are asleep");
            Vec::new()
        });
        for mut app in saved {
            let (port, id) = (app.port, app.container.clone());
            let inner = self.engine.running(&id).await.ok().map(|(inner, _)| inner);
            let phase = match (inner, app.asleep) {
                (Some(_), _) => Phase::Awake,
                (None, true) if app.error.is_empty() => Phase::Asleep,
                (None, true) => Phase::Failed,
                // It fell, or somebody stopped it. The panel says what to do.
                (None, false) => continue,
            };
            app.asleep = phase != Phase::Awake;
            if let Err(error) = self.open(app, phase, inner) {
                warn!(%error, port, "could not open the door of an app that sleeps without visits");
            }
        }
    }

    /// Listens on the port of the app.
    fn open(self: &Arc<Self>, saved: Saved, phase: Phase, inner: Option<u16>) -> Result<()> {
        let port = crate::runtime::checked_port(saved.port)?;
        let door = Door::new(saved, phase, self.most);
        door.state().inner = inner;
        let listener = listen(port).with_context(|| format!("port {port} is already in use"))?;
        let task = tokio::spawn(Arc::clone(self).receive(listener, Arc::clone(&door)));
        *lock(&door.listener) = Some(task);
        lock(&self.doors).insert(i32::from(port), door);
        Ok(())
    }

    /// For a container that is about to start: its door first, so that nobody takes the port.
    pub async fn prepare(self: &Arc<Self>, desired: &DesiredWorkload) -> Result<()> {
        self.close(desired.host_port).await;
        let mut app = Saved {
            replica: desired.id.clone(),
            port: desired.host_port,
            last_visit: now(),
            ..Saved::default()
        };
        let doors = self.all();
        let before = doors.iter().map(|door| door.state().saved.clone());
        let before = before.chain(lock(&self.past).get(&app.replica).cloned());
        let before = before.filter(|old| old.replica == desired.id);
        if let Some(old) = before.max_by_key(|old| (old.wake, old.day, old.wakes)) {
            (app.day, app.wakes, app.last_wake_ms) = (old.day, old.wakes, old.last_wake_ms);
            app.wake = old.wake;
        }
        follow(&mut app, desired);
        self.open(app, Phase::Waking, None)
    }

    /// The container behind the door is running.
    pub async fn attach(&self, port: i32, container: &str) -> Result<()> {
        let door = self.door(port).context("the app has no door")?;
        let (inner, _) = self.engine.running(container).await?;
        door.go(
            &[Phase::Waking, Phase::Awake, Phase::Asleep, Phase::Failed],
            Phase::Awake,
            |state| {
                state.saved.container = container.to_string();
                state.saved.asleep = false;
                state.saved.error.clear();
                state.inner = Some(inner);
                state.last = Instant::now();
            },
        );
        self.save();
        Ok(())
    }

    /// Nobody can wake the app after this. It waits for a start that is halfway.
    pub async fn close(&self, port: i32) {
        let Some(door) = lock(&self.doors).remove(&port) else {
            return;
        };
        door.go(
            &[
                Phase::Awake,
                Phase::Stopping,
                Phase::Asleep,
                Phase::Waking,
                Phase::Failed,
            ],
            Phase::Closed,
            |_| {},
        );
        let listener = lock(&door.listener).take();
        if let Some(listener) = listener {
            listener.abort();
            let _ = listener.await;
        }
        let _turn = door.turn.lock().await;
        let saved = door.state().saved.clone();
        lock(&self.past).insert(saved.replica.clone(), saved);
        self.save();
    }

    /// The doors are the ones of the containers that exist. `there` has the port and the id of each one that
    /// has to have a door and runs.
    pub async fn sync(
        self: &Arc<Self>,
        exists: &[String],
        there: &[(String, i32, String)],
        desired: &[DesiredWorkload],
    ) {
        for door in self.all() {
            let (port, container) = {
                let state = door.state();
                (state.saved.port, state.saved.container.clone())
            };
            if !exists.contains(&container) {
                self.close(port).await;
            }
        }
        let empty = DesiredWorkload::default();
        for (replica, port, container) in there {
            if self.has(*port) {
                continue;
            }
            let wanted = desired.iter().find(|item| item.id == *replica);
            let mut item = wanted.unwrap_or(&empty).clone();
            (item.id, item.host_port) = (replica.clone(), *port);
            let opened = match self.prepare(&item).await {
                Ok(()) => self.attach(*port, container).await,
                Err(error) => Err(error),
            };
            if let Err(error) = opened {
                warn!(%error, port, "could not open the door of an app");
                self.close(*port).await;
            }
        }
        let mut changed = false;
        for item in desired {
            for door in self.all() {
                let mut state = door.state();
                if state.saved.replica != item.id {
                    continue;
                }
                let (before, wake) = (state.saved.clone(), state.saved.wake);
                follow(&mut state.saved, item);
                changed |= before != state.saved;
                // A deploy is in the middle.
                if item.action == "run" {
                    state.last = Instant::now();
                }
                let again = (state.failed).is_none_or(|at| at.elapsed() >= self.times.retry);
                let ask = item.wake > wake || item.idle_seconds <= 0 && again;
                let sleeps = matches!(state.phase, Phase::Asleep | Phase::Failed);
                if ask {
                    state.last = Instant::now();
                }
                if ask && sleeps && !state.starting {
                    drop(state);
                    self.knock(&door);
                }
            }
        }
        if changed {
            self.save();
        }
    }

    /// A deploy of an app that sleeps starts from one that works, as the deploy of any other.
    pub async fn wake_for_deploy(self: &Arc<Self>, port: i32) -> bool {
        let Some(door) = self.door(port) else {
            return false;
        };
        self.knock(&door);
        self.settled(&door).await == Phase::Awake
    }

    /// Waits while the app starts or stops, as long as a visit would.
    async fn settled(&self, door: &Door) -> Phase {
        let mut moved = door.moved.subscribe();
        let _ = timeout(self.times.wait, async {
            loop {
                moved.borrow_and_update();
                if !matches!(door.phase(), Phase::Waking | Phase::Stopping) {
                    return;
                }
                if moved.changed().await.is_err() {
                    return;
                }
            }
        })
        .await;
        door.phase()
    }

    pub fn report(&self, port: i32) -> Option<ObservedIdle> {
        let door = self.door(port)?;
        let state = door.state();
        Some(ObservedIdle {
            state: match state.phase {
                Phase::Awake | Phase::Stopping => "awake",
                Phase::Asleep => "asleep",
                Phase::Waking => "waking",
                Phase::Failed | Phase::Closed => "failed",
            }
            .into(),
            since: state.since as i64,
            last_visit_at: if state.open > 0 {
                now() as i64
            } else {
                state.saved.last_visit as i64
            },
            wakes_today: if state.saved.day == now() / 86_400 {
                state.saved.wakes
            } else {
                0
            },
            last_wake_ms: state.saved.last_wake_ms,
            error: state.saved.error.clone(),
        })
    }

    /// Stops the apps whose time without visits has passed.
    async fn watch(self: Arc<Self>) {
        loop {
            sleep(self.times.poll * 10).await;
            for door in self.all() {
                if due(&door.state()) {
                    tokio::spawn(Arc::clone(&self).put_to_sleep(door));
                }
            }
        }
    }

    async fn put_to_sleep(self: Arc<Self>, door: Arc<Door>) {
        let _turn = door.turn.lock().await;
        // A visit that came meanwhile is already counted. The next one sees that it is stopping, and waits.
        let id = {
            let mut state = door.state();
            if !due(&state) {
                return;
            }
            state.phase = Phase::Stopping;
            // Before it stops: if the agent ends now, nobody has to think that the app fell.
            state.saved.asleep = true;
            state.saved.container.clone()
        };
        self.save();
        let stopped = self.engine.stop(&id).await;
        let to = match &stopped {
            Ok(()) => Phase::Asleep,
            Err(error) => {
                warn!(%error, container = %id, "could not stop an app without visits");
                Phase::Awake
            }
        };
        door.go(&[Phase::Stopping], to, |state| {
            state.saved.asleep = stopped.is_ok();
            state.last = Instant::now();
            if stopped.is_ok() {
                state.inner = None;
            }
        });
        self.save();
        if stopped.is_ok() {
            info!(container = %id, "no visits: the app sleeps");
        }
    }

    /// Starts the app, once for all the visits that wait.
    fn knock(self: &Arc<Self>, door: &Arc<Door>) {
        let starts = door.go(&[Phase::Asleep, Phase::Failed], Phase::Waking, |state| {
            state.starting = true;
            state.saved.error.clear();
        });
        if starts {
            self.changed.notify_one();
            tokio::spawn(Arc::clone(self).wake(Arc::clone(door)));
        }
    }

    async fn wake(self: Arc<Self>, door: Arc<Door>) {
        let began = Instant::now();
        let app = door.state().saved.clone();
        let result = self.start_it(&door, &app, began).await;
        // It is still starting when the visits already left, and then it was `Failed`.
        let phases = [Phase::Waking, Phase::Failed];
        match result {
            Ok(inner) => {
                let took = began.elapsed().as_millis() as i64;
                info!(container = %app.container, ms = took, "a visit woke the app");
                door.go(&phases, Phase::Awake, |state| {
                    state.starting = false;
                    state.inner = Some(inner);
                    state.last = Instant::now();
                    state.saved.asleep = false;
                    state.saved.error.clear();
                    state.saved.last_visit = now();
                    let today = now() / 86_400;
                    if state.saved.day != today {
                        (state.saved.day, state.saved.wakes) = (today, 0);
                    }
                    state.saved.wakes += 1;
                    state.saved.last_wake_ms = took;
                });
            }
            Err(error) => {
                warn!(container = %app.container, %error, "the app does not wake up");
                let _turn = door.turn.lock().await;
                if door.phase() != Phase::Closed {
                    let _ = self.engine.stop(&app.container).await;
                }
                fail(&door, &format!("{error:#}"));
                door.state().starting = false;
            }
        }
        self.save();
    }

    async fn start_it(&self, door: &Door, app: &Saved, began: Instant) -> Result<u16> {
        {
            let _turn = door.turn.lock().await;
            if door.phase() == Phase::Closed {
                bail!("the app was stopped");
            }
            self.engine.start(&app.container).await?;
        }
        let (mut told, mut falls) = (false, None);
        loop {
            if door.phase() == Phase::Closed {
                bail!("the app was stopped");
            }
            let (port, fell) = self.engine.running(&app.container).await?;
            if *falls.get_or_insert(fell) != fell {
                bail!("the app ends just after it starts");
            }
            if self.engine.healthy(app, port).await {
                return Ok(port);
            }
            if !told && began.elapsed() >= self.times.wait {
                told = true;
                let seconds = self.times.wait.as_secs();
                fail(
                    door,
                    &format!("it does not answer {seconds} seconds after it started"),
                );
                self.save();
            }
            if began.elapsed() >= self.times.give_up {
                bail!("it does not answer");
            }
            // A start that takes long is not worth ten checks in each second.
            let slow = began.elapsed() >= self.times.poll * 100;
            sleep(self.times.poll * if slow { 10 } else { 1 }).await;
        }
    }

    async fn receive(self: Arc<Self>, listener: TcpListener, door: Arc<Door>) {
        loop {
            match listener.accept().await {
                Ok((visitor, _)) => {
                    let room = [&door.room, &self.room]
                        .map(|room| Arc::clone(room).try_acquire_owned().ok());
                    if let [Some(own), Some(all)] = room {
                        let room = [own, all];
                        tokio::spawn(Arc::clone(&self).serve(visitor, Arc::clone(&door), room));
                    }
                }
                // Too many open files, for example.
                Err(_) => sleep(Duration::from_millis(100)).await,
            }
        }
    }

    async fn serve(
        self: Arc<Self>,
        mut visitor: TcpStream,
        door: Arc<Door>,
        _room: [OwnedSemaphorePermit; 2],
    ) {
        keep_alive(&visitor);
        let mut moved = door.moved.subscribe();
        let mut deadline = None;
        let mut waiting = None;
        let mut heard = false;
        loop {
            moved.borrow_and_update();
            match door.enter(self.times.retry) {
                Answer::Go(port) => {
                    let visit = Visit(&door);
                    let Ok(mut app) = TcpStream::connect((Ipv4Addr::LOCALHOST, port)).await else {
                        drop(visit);
                        return refuse(visitor).await;
                    };
                    drop(waiting.take());
                    let _ = (visitor.set_nodelay(true), app.set_nodelay(true));
                    let _ = tokio::io::copy_bidirectional(&mut visitor, &mut app).await;
                    return;
                }
                Answer::Refuse => return refuse(visitor).await,
                Answer::Ask | Answer::Wait if !heard => {
                    let first = timeout(self.times.silence, visitor.peek(&mut [0])).await;
                    if !matches!(first, Ok(Ok(1))) {
                        return;
                    }
                    heard = true;
                }
                Answer::Ask | Answer::Wait if waiting.is_none() => {
                    if door.waiting.fetch_add(1, Ordering::Relaxed) >= WAITING {
                        door.waiting.fetch_sub(1, Ordering::Relaxed);
                        return refuse(visitor).await;
                    }
                    waiting = Some(Waiting(&door.waiting));
                }
                Answer::Ask => self.knock(&door),
                Answer::Wait => {
                    let until =
                        *deadline.get_or_insert_with(|| Instant::now() + self.times.wait * 2);
                    if tokio::time::timeout_at(until.into(), moved.changed())
                        .await
                        .is_err()
                    {
                        return refuse(visitor).await;
                    }
                }
            }
        }
    }
}

fn due(state: &State) -> bool {
    let time = Duration::from_secs(state.saved.idle_seconds.max(0) as u64);
    state.phase == Phase::Awake
        && state.saved.idle_seconds > 0
        && state.open == 0
        && state.last.elapsed() >= time
}

fn fail(door: &Door, reason: &str) {
    door.go(&[Phase::Waking, Phase::Failed], Phase::Failed, |state| {
        state.failed = Some(Instant::now());
        state.saved.error = reason.to_string();
    });
}

fn follow(app: &mut Saved, desired: &DesiredWorkload) {
    app.idle_seconds = desired.idle_seconds;
    app.wake = app.wake.max(desired.wake);
    app.probe_spec_json = desired.probe_spec_json.clone();
    app.readiness_path = desired.readiness_path.clone();
}

/// As Docker does: all the addresses of the server, also the ones of IPv6 if it has them.
fn listen(port: u16) -> io::Result<TcpListener> {
    let open = |address: SocketAddr| {
        let listener = std::net::TcpListener::bind(address)?;
        listener.set_nonblocking(true)?;
        TcpListener::from_std(listener)
    };
    match open((Ipv6Addr::UNSPECIFIED, port).into()) {
        Err(error) if error.kind() != io::ErrorKind::AddrInUse => {
            open((Ipv4Addr::UNSPECIFIED, port).into())
        }
        result => result,
    }
}

/// Somebody who lost the network does not keep the app on forever.
fn keep_alive(stream: &TcpStream) {
    let every = socket2::TcpKeepalive::new()
        .with_time(Duration::from_secs(60))
        .with_interval(Duration::from_secs(20));
    let _ = socket2::SockRef::from(stream).set_tcp_keepalive(&every);
}

const PAGE: &str = "<!doctype html><html><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width\"><title>503</title></head>\
<body style=\"font-family:system-ui,sans-serif;margin:20vh auto;max-width:30rem;padding:0 1rem;text-align:center\">\
<p lang=\"en\">This page is not available now. Try again in a minute.</p>\
<p lang=\"es\">Esta página no está disponible ahora. Prueba otra vez dentro de un minuto.</p></body></html>";

/// What the visitor of an app that does not wake up sees. It has no details: they are for the owner.
async fn refuse(mut visitor: TcpStream) {
    let _ = timeout(Duration::from_secs(5), async {
        let mut first = vec![0; 16 * 1024];
        let read = visitor.read(&mut first).await?;
        // Only who speaks HTTP/1 understands it.
        if first[..read].first().is_some_and(u8::is_ascii_uppercase) {
            let answer = format!(
                "HTTP/1.1 503 Service Unavailable\r\nContent-Type: text/html; charset=utf-8\r\nContent-Length: {}\r\n\
                 Retry-After: 60\r\nCache-Control: no-store\r\nConnection: close\r\n\r\n",
                PAGE.len()
            );
            visitor.write_all(answer.as_bytes()).await?;
            if !first.starts_with(b"HEAD ") {
                visitor.write_all(PAGE.as_bytes()).await?;
            }
            visitor.shutdown().await?;
            // Closing with something unread would take the answer away.
            while visitor.read(&mut first).await? > 0 {}
        }
        io::Result::Ok(())
    })
    .await;
}

/// The containers of this server.
pub(crate) struct Containers(Runtime);

impl Containers {
    async fn run(&self, args: &[&str]) -> Result<String> {
        let args: Vec<String> = args.iter().map(|arg| arg.to_string()).collect();
        let output = self.0.run_args(&args).await?;
        if !output.success {
            bail!("{}", output.stderr.trim());
        }
        Ok(output.stdout)
    }
}

impl Engine for Containers {
    async fn start(&self, id: &str) -> Result<()> {
        self.run(&["start", id]).await.map(|_| ())
    }

    async fn stop(&self, id: &str) -> Result<()> {
        self.run(&["stop", id]).await.map(|_| ())
    }

    async fn running(&self, id: &str) -> Result<(u16, i64)> {
        let out = self.run(&["inspect", "--type", "container", id]).await?;
        let all: serde_json::Value = serde_json::from_str(&out)?;
        let info = &all[0];
        let state = &info["State"];
        if state["Running"] != true || state["Restarting"] == true {
            let code = state["ExitCode"].as_i64().unwrap_or_default();
            match state["OOMKilled"].as_bool() {
                Some(true) => bail!("it needs more memory than its limit"),
                _ => bail!("the app ended with the code {code}"),
            }
        }
        let port = info["NetworkSettings"]["Ports"]
            .as_object()
            .and_then(|ports| {
                ports
                    .values()
                    .find_map(|port| port[0]["HostPort"].as_str()?.parse().ok())
            });
        Ok((
            port.context("the app has no port")?,
            info["RestartCount"].as_i64().unwrap_or_default(),
        ))
    }

    async fn healthy(&self, app: &Saved, port: u16) -> bool {
        crate::runtime::answers(&self.0, app, port).await
    }
}

#[cfg(test)]
#[path = "idle_test.rs"]
mod tests;
