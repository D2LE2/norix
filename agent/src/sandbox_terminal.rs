//! Terminals with a name (#392). The program belongs to the agent and not to the connection: when the
//! person, the panel or the network go away it keeps running, and the same name finds it again, with the
//! last of what it wrote. The programs in the background (#394) are the same without a screen: nobody has to
//! look at them, and their result stays.

use std::collections::{HashMap, VecDeque};
use std::sync::{Arc, Mutex, PoisonError};
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use anyhow::{bail, ensure, Context, Result};
use serde::Serialize;
use serde_json::{json, Value};
use tokio::sync::{mpsc, oneshot, watch, Semaphore};

use crate::sandbox::{Sandboxes, MICROVM};
use crate::sandbox_channel::{
    exec, Input, Operation, Outcome, Output, Sink, COST, CREDIT, NOTE, PART, STDOUT,
};

/// What it remembers of the output.
const KEPT: usize = 128 << 10;
/// How long a terminal waits for somebody.
const WAITS: Duration = Duration::from_secs(3600);
const MOST_OF_ONE: usize = 8;
const MOST: usize = 128;
/// Programs in the background, of one sandbox. The oldest ones that ended make room for the new ones.
const MOST_PROGRAMS: usize = 32;
/// The id of a program in the guest says what it is, for an agent that starts again. It ends with ";", so that
/// the one of "work" is not the start of the one of "work2".
const TERMINAL: &str = "terminal/";
const BACKGROUND: &str = "background/";

type Name = (String, String);

#[derive(Default)]
pub(crate) struct Terminals(Mutex<HashMap<Name, Arc<Terminal>>>);

pub(crate) struct Terminal {
    input: mpsc::UnboundedSender<Input>,
    /// What the program can still get before it reads.
    room: Semaphore,
    state: watch::Sender<State>,
    background: bool,
    command: Vec<String>,
    /// Seconds since 1970.
    started: u64,
    /// The mark of its programs.
    id: String,
}

#[derive(Default)]
struct State {
    kept: VecDeque<u8>,
    /// Bytes that the program wrote since its start.
    end: u64,
    /// The ones that the person who looks has.
    sent: u64,
    /// Who looks. 0: nobody.
    person: u64,
    people: u64,
    outcome: Option<Outcome>,
    /// Dropping it ends the program.
    stop: Option<oneshot::Sender<()>>,
}

impl State {
    fn start(&self) -> u64 {
        self.end - self.kept.len() as u64
    }
}

impl Terminal {
    pub(crate) async fn wrote(&self, data: &[u8]) {
        let mut look = self.state.subscribe();
        // With somebody there, the program waits for them.
        let _ = look
            .wait_for(|s| s.person == 0 || s.end + data.len() as u64 - s.sent <= KEPT as u64)
            .await;
        self.state.send_modify(|s| {
            s.kept.extend(data);
            s.end += data.len() as u64;
            let old = s.kept.len().saturating_sub(KEPT);
            s.kept.drain(..old);
        });
    }

    pub(crate) fn took(&self, count: usize) {
        self.room.add_permits(count);
    }

    /// Sends what it wrote since `seen`, or all that is left of it, and what comes. Returns when it ends.
    async fn show(&self, me: u64, mut seen: u64, name: &str, output: &Output) -> Result<Outcome> {
        let mut look = self.state.subscribe();
        let mut said = false;
        loop {
            let (at, part, outcome) = {
                let ready = |s: &State| s.person != me || seen < s.end || s.outcome.is_some();
                let state = if said {
                    look.wait_for(ready).await?
                } else {
                    look.borrow_and_update()
                };
                if state.person != me {
                    bail!("this terminal was opened in another place");
                }
                let at = seen.max(state.start());
                let from = (at - state.start()) as usize;
                let to = state.kept.len().min(from + PART);
                let part: Vec<u8> = state.kept.range(from..to).copied().collect();
                (at, part, state.outcome.clone())
            };
            if !said || at != seen {
                let note = json!({"session": name, "at": at}).to_string();
                output.data(NOTE, note.as_bytes()).await?;
                said = true;
            }
            if let (true, Some(outcome)) = (part.is_empty(), outcome) {
                return Ok(outcome);
            }
            output.data(STDOUT, &part).await?;
            seen = at + part.len() as u64;
            self.state.send_modify(|s| {
                if s.person == me {
                    s.sent = seen;
                }
            });
        }
    }

    /// Returns when the person goes away.
    async fn listen(&self, mut keys: mpsc::UnboundedReceiver<Input>, output: &Output) {
        while let Some(event) = keys.recv().await {
            if let Input::Data(bytes) = &event {
                let cost = bytes.len() + COST;
                match self.room.acquire_many(cost as u32).await {
                    Ok(room) => room.forget(),
                    Err(_) => return,
                }
                output.took(cost).await;
            }
            let _ = self.input.send(event);
        }
    }
}

/// What `norix sandbox ps` shows.
#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct Shown {
    id: String,
    command: Vec<String>,
    started: u64,
    running: bool,
    code: i64,
    end: u64,
}

impl Terminals {
    fn all(&self) -> std::sync::MutexGuard<'_, HashMap<Name, Arc<Terminal>>> {
        self.0.lock().unwrap_or_else(PoisonError::into_inner)
    }

    fn forget(&self, name: &Name, terminal: &Arc<Terminal>) {
        let mut all = self.all();
        if all.get(name).is_some_and(|it| Arc::ptr_eq(it, terminal)) {
            all.remove(name);
        }
    }

    /// The terminal with this name, and its program if there is none yet.
    fn find(
        &self,
        sandboxes: &Arc<Sandboxes>,
        docker: &reqwest::Client,
        name: &Name,
        mut operation: Operation,
    ) -> Result<(Arc<Terminal>, bool)> {
        let mut all = self.all();
        if let Some(terminal) = all.get(name) {
            return Ok((Arc::clone(terminal), false));
        }
        let what = if operation.background {
            "program"
        } else {
            "terminal"
        };
        ensure!(
            operation.seen.is_none(),
            "this {what} is not there any more"
        );
        if operation.background {
            make_room(&mut all, &name.0)?;
        } else {
            let open = all.iter().filter(|(_, it)| !it.background);
            ensure!(
                open.clone().count() < MOST
                    && open.filter(|(it, _)| it.0 == name.0).count() < MOST_OF_ONE,
                "too many terminals are open: end one of them first"
            );
        }
        let kind = if operation.background {
            BACKGROUND
        } else {
            TERMINAL
        };
        operation.id = format!("{kind}{};", name.1);
        Ok((
            self.add(&mut all, sandboxes, docker, name, operation, now()),
            true,
        ))
    }

    /// Starts the program, or finds the one of a micro-VM that goes on since before this agent.
    fn add(
        &self,
        all: &mut HashMap<Name, Arc<Terminal>>,
        sandboxes: &Arc<Sandboxes>,
        docker: &reqwest::Client,
        name: &Name,
        operation: Operation,
        started: u64,
    ) -> Arc<Terminal> {
        let (input, keys) = mpsc::unbounded_channel();
        let (stop, stopped) = oneshot::channel();
        let terminal = Arc::new(Terminal {
            input,
            room: Semaphore::new(CREDIT),
            state: watch::Sender::new(State {
                stop: Some(stop),
                ..State::default()
            }),
            background: operation.background,
            command: operation.command.clone(),
            started,
            id: operation.id.clone(),
        });
        all.insert(name.clone(), Arc::clone(&terminal));
        let (sandboxes, docker, mine) =
            (Arc::clone(sandboxes), docker.clone(), Arc::clone(&terminal));
        tokio::spawn(async move {
            let output = Sink::terminal(Arc::clone(&mine), &operation);
            let done = exec(&sandboxes, &docker, operation, keys, stopped, &output).await;
            let outcome = done.unwrap_or_else(Outcome::failed);
            mine.state.send_modify(|s| s.outcome = Some(outcome));
        });
        terminal
    }

    /// In a micro-VM the programs do not need the agent, and a new agent finds them there.
    async fn find_again(
        self: &Arc<Self>,
        sandboxes: &Arc<Sandboxes>,
        docker: &reqwest::Client,
        sandbox: &str,
    ) -> Result<()> {
        if sandboxes.wanted(sandbox).await?.tier != MICROVM {
            return Ok(());
        }
        let programs = sandboxes.vms().programs(sandbox).await?;
        let mut all = self.all();
        // The guest says it, and nobody trusts it: the same limits as for the ones that a person opens.
        let most = MOST_OF_ONE + 2 * MOST_PROGRAMS;
        for program in programs.into_iter().filter(|it| it.keep).take(most) {
            let background = program.id.strip_prefix(BACKGROUND);
            let session = background.or(program.id.strip_prefix(TERMINAL));
            let Some(session) = session.and_then(|it| it.strip_suffix(';')) else {
                continue;
            };
            let name = (sandbox.to_string(), session.to_string());
            if all.contains_key(&name) || background.is_none() && program.code.is_some() {
                continue;
            }
            let same = |one: &Terminal| one.background == background.is_some();
            let here = all.iter().filter(|(it, one)| it.0 == sandbox && same(one));
            let most = if background.is_some() {
                2 * MOST_PROGRAMS
            } else {
                MOST_OF_ONE
            };
            if here.count() >= most || background.is_none() && all.len() >= MOST {
                continue;
            }
            let operation = Operation {
                sandbox: sandbox.into(),
                command: program.command,
                background: background.is_some(),
                terminal: background.is_none(),
                id: program.id,
                again: true,
                ..Operation::default()
            };
            let one = self.add(
                &mut all,
                sandboxes,
                docker,
                &name,
                operation,
                program.started,
            );
            if !one.background {
                one.state.send_modify(|s| (s.people, s.person) = (1, 1));
                self.wait_for_somebody(name, one, 1);
            }
        }
        Ok(())
    }

    pub(crate) async fn list(
        self: &Arc<Self>,
        sandboxes: &Arc<Sandboxes>,
        docker: &reqwest::Client,
        sandbox: &str,
    ) -> Result<Value> {
        self.find_again(sandboxes, docker, sandbox).await?;
        let all = self.all();
        let mut shown: Vec<Shown> = all
            .iter()
            .filter(|(name, it)| name.0 == sandbox && it.background)
            .map(|(name, it)| {
                let state = it.state.borrow();
                Shown {
                    id: name.1.clone(),
                    command: it.command.clone(),
                    started: it.started,
                    running: state.outcome.is_none(),
                    code: state.outcome.as_ref().map_or(0, Outcome::exit),
                    end: state.end,
                }
            })
            .collect();
        shown.sort_by(|a, b| (a.started, &a.id).cmp(&(b.started, &b.id)));
        Ok(json!({ "programs": shown }))
    }

    pub(crate) async fn signal(
        self: &Arc<Self>,
        sandboxes: &Arc<Sandboxes>,
        docker: &reqwest::Client,
        sandbox: &str,
        session: &str,
        signal: i32,
    ) -> Result<()> {
        self.find_again(sandboxes, docker, sandbox).await?;
        let name = (sandbox.to_string(), session.to_string());
        let found = self.all().get(&name).cloned();
        let one = found
            .filter(|it| it.background)
            .context("this program is not there any more")?;
        if one.state.borrow().outcome.is_some() {
            return Ok(()); // It ended already.
        }
        sandboxes.signal(sandbox, &one.id, signal).await
    }

    /// The sandboxes that are not here any more have no programs.
    pub(crate) fn retain(&self, there: impl Fn(&str) -> bool) {
        self.all().retain(|name, _| there(&name.0));
    }

    pub(crate) async fn open(
        self: &Arc<Self>,
        sandboxes: &Arc<Sandboxes>,
        docker: &reqwest::Client,
        operation: Operation,
        keys: mpsc::UnboundedReceiver<Input>,
        closed: oneshot::Receiver<()>,
        output: &Output,
    ) -> Result<Outcome> {
        let name = (operation.sandbox.clone(), operation.session.clone());
        let (seen, rows, columns) = (operation.seen, operation.rows, operation.columns);
        if !self.all().contains_key(&name) {
            self.find_again(sandboxes, docker, &name.0).await?;
        }
        let (terminal, new) = self.find(sandboxes, docker, &name, operation)?;
        let (mut me, mut from) = (0, 0);
        // The newest one stays: after a cut, the old connection can look alive.
        terminal.state.send_modify(|s| {
            s.people += 1;
            me = s.people;
            s.person = me;
            from = seen.unwrap_or_default().clamp(s.start(), s.end);
            s.sent = from;
        });
        if !new && !terminal.background {
            if seen.is_none() {
                // Another size and back: a program that uses the whole screen draws it again.
                let _ = terminal
                    .input
                    .send(Input::Size(rows.saturating_sub(1), columns));
            }
            let _ = terminal.input.send(Input::Size(rows, columns));
        }
        let ended = tokio::select! {
            done = terminal.show(me, from, &name.1, output) => Some(done),
            () = terminal.listen(keys, output) => None,
            _ = closed => None,
        };
        if let Some(Ok(outcome)) = ended {
            if terminal.background {
                self.leave(name, terminal, me);
            } else {
                self.forget(&name, &terminal);
            }
            return Ok(outcome);
        }
        self.leave(name, terminal, me);
        ended.context("nobody looks at the terminal")?
    }

    /// The program waits for somebody for a while, and then ends.
    fn leave(self: &Arc<Self>, name: Name, terminal: Arc<Terminal>, me: u64) {
        let alone = terminal.state.send_if_modified(|s| {
            let mine = s.person == me;
            if mine {
                s.person = 0;
            }
            mine
        });
        if alone && !terminal.background {
            self.wait_for_somebody(name, terminal, me);
        }
    }

    fn wait_for_somebody(self: &Arc<Self>, name: Name, terminal: Arc<Terminal>, me: u64) {
        let all = Arc::clone(self);
        tokio::spawn(async move {
            tokio::time::sleep(WAITS).await;
            terminal.state.send_modify(|s| {
                if s.people == me {
                    all.forget(&name, &terminal);
                    s.stop = None;
                }
            });
        });
    }
}

/// The programs that ended make room, the oldest one first.
fn make_room(all: &mut HashMap<Name, Arc<Terminal>>, sandbox: &str) -> Result<()> {
    let mine = |all: &HashMap<Name, Arc<Terminal>>| {
        let mine = all
            .iter()
            .filter(|(name, it)| name.0 == sandbox && it.background);
        mine.map(|(name, it)| {
            (
                it.state.borrow().outcome.is_none(),
                it.started,
                name.clone(),
            )
        })
        .collect::<Vec<_>>()
    };
    let mut there = mine(all);
    there.sort();
    if there.len() >= MOST_PROGRAMS {
        let (running, _, name) = there.swap_remove(0);
        ensure!(
            !running,
            "{MOST_PROGRAMS} programs are running in the background: end one of them first"
        );
        all.remove(&name);
    }
    Ok(())
}

fn now() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map_or(0, |time| time.as_secs())
}

#[cfg(test)]
mod tests {
    use super::*;

    fn terminal() -> (Arc<Terminal>, mpsc::UnboundedReceiver<Input>) {
        let (input, keys) = mpsc::unbounded_channel();
        let terminal = Terminal {
            input,
            room: Semaphore::new(CREDIT),
            state: watch::Sender::new(State::default()),
            background: false,
            command: Vec::new(),
            started: 0,
            id: String::new(),
        };
        (Arc::new(terminal), keys)
    }

    #[tokio::test]
    async fn without_anybody_it_keeps_the_last_of_the_output() {
        let (terminal, _keys) = terminal();
        for number in 0..40_000 {
            terminal.wrote(format!("{number}\n").as_bytes()).await;
        }
        let state = terminal.state.borrow();
        assert_eq!(state.kept.len(), KEPT);
        assert_eq!(state.start() + KEPT as u64, state.end);
        let text: Vec<u8> = state.kept.iter().copied().collect();
        assert!(text.ends_with(b"\n39998\n39999\n"));
    }

    #[tokio::test]
    async fn with_somebody_nothing_is_lost() {
        let (terminal, _keys) = terminal();
        terminal.state.send_modify(|s| s.person = 1);
        terminal.wrote(&vec![b'a'; KEPT]).await;
        let more = Arc::clone(&terminal);
        let writer = tokio::spawn(async move { more.wrote(b"b").await });
        tokio::time::sleep(Duration::from_millis(50)).await;
        assert!(!writer.is_finished(), "it must wait for the person");
        terminal.state.send_modify(|s| s.sent = 1);
        writer.await.unwrap();
        assert_eq!(terminal.state.borrow().end, KEPT as u64 + 1);
    }

    #[test]
    fn the_oldest_that_ended_makes_room() {
        let mut all = HashMap::new();
        let add = |all: &mut HashMap<Name, Arc<Terminal>>, number: u64, ended: bool| {
            let (mut one, _) = terminal();
            let it = Arc::get_mut(&mut one).unwrap();
            (it.background, it.started) = (true, number);
            if ended {
                it.state.send_modify(|s| s.outcome = Some(Outcome::code(0)));
            }
            all.insert(("a".into(), number.to_string()), one);
        };
        for number in 0..MOST_PROGRAMS as u64 {
            add(&mut all, number, number == 5 || number == 7);
        }
        for gone in [5, 7] {
            make_room(&mut all, "a").unwrap();
            assert!(!all.contains_key(&("a".to_string(), gone.to_string())));
            add(&mut all, 100 + gone, false);
        }
        assert!(make_room(&mut all, "a").is_err());
        assert!(make_room(&mut all, "b").is_ok());
    }

    #[tokio::test(start_paused = true)]
    async fn after_a_while_without_anybody_it_ends() {
        let (terminal, _keys) = terminal();
        let (stop, mut stopped) = oneshot::channel();
        let all = Arc::new(Terminals::default());
        let name: Name = ("sandbox".into(), "work".into());
        all.all().insert(name.clone(), Arc::clone(&terminal));
        terminal.state.send_modify(|s| {
            (s.person, s.people, s.stop) = (1, 1, Some(stop));
        });
        let open = |stopped: &mut oneshot::Receiver<()>| {
            stopped.try_recv() == Err(oneshot::error::TryRecvError::Empty)
        };

        // Somebody comes back in time: the first wait does not count any more.
        all.leave(name.clone(), Arc::clone(&terminal), 1);
        tokio::time::sleep(WAITS / 2).await;
        terminal
            .state
            .send_modify(|s| (s.person, s.people) = (2, 2));
        tokio::time::sleep(WAITS).await;
        assert!(open(&mut stopped));

        all.leave(name.clone(), Arc::clone(&terminal), 2);
        tokio::time::sleep(WAITS - Duration::from_secs(1)).await;
        assert!(open(&mut stopped));
        tokio::time::sleep(Duration::from_secs(2)).await;
        assert!(!open(&mut stopped));
        assert!(all.all().is_empty());
    }
}
