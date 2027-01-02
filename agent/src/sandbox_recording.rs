//! What the commands and the terminals of a sandbox wrote, to see it again later (#489). Only when the sandbox says so.
//! The panel keeps it, in the format of asciinema: https://docs.asciinema.org/manual/asciicast/v2/
//!
//! The secrets go away here, before anything leaves the node. One can come in two parts, so the last bytes wait for
//! what comes after them. What a person types is not recorded: only what the screen shows.

use std::collections::BTreeMap;
use std::ops::Range;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, LazyLock, Mutex, MutexGuard, PoisonError};
use std::time::{Duration, Instant};

use anyhow::Result;
use base64::prelude::{Engine, BASE64_STANDARD, BASE64_STANDARD_NO_PAD};
use regex::bytes::{Regex, RegexBuilder};
use serde_json::{json, Value};
use tokio::sync::mpsc;
use tracing::debug;

use crate::sandbox_channel::{Operation, STDERR};
use crate::sandbox_panel;

/// Of one recording. The panel has the same limit.
const MOST: usize = 10 << 20;
/// What can wait for the panel, of all the sandboxes.
const MOST_WAITING: usize = 16 << 20;
const PIECE: usize = 64 << 10;
const FLUSH_EVERY: Duration = Duration::from_secs(5);
/// The panel takes one that says nothing for longer as interrupted.
const STILL_EVERY: u32 = 12;
/// How many of the last bytes can be the start of a secret.
const HELD: usize = 4096;
const HIDDEN: &[u8] = b"[hidden]";
/// A shorter value is in many words that are not a secret.
const SHORTEST: usize = 6;

/// Keys that are easy to know, also when nobody said that they are secret.
const KNOWN: &[&str] = &[
    r"-----BEGIN [A-Z ]{0,30}PRIVATE KEY-----[A-Za-z0-9+/=\s\\]{1,4000}(?:-----END [A-Z ]{0,30}PRIVATE KEY-----)?",
    r"\b(?:sk|rk|pk)[-_](?:live|test|ant|proj|or)?[-_]?[A-Za-z0-9_-]{20,400}",
    r"\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,255}",
    r"\bgithub_pat_[A-Za-z0-9_]{20,255}",
    r"\bglpat-[A-Za-z0-9_.-]{20,300}",
    r"\bnorix_[a-z]{2,8}_[A-Za-z0-9_-]{16,255}",
    r"\bxox[a-z]-[A-Za-z0-9-]{10,255}",
    r"\b(?:AKIA|ASIA)[A-Z0-9]{16}\b",
    r"\bAIza[A-Za-z0-9_-]{35}",
    r"\bhf_[A-Za-z0-9]{20,100}",
    r"\beyJ[A-Za-z0-9_-]{8,2000}\.[A-Za-z0-9_-]{8,4000}\.[A-Za-z0-9_-]{8,1000}",
];

/// `Authorization: Bearer x`, and `https://person:x@example.com`: only x.
const AFTER: &str = r"(?i)(?:\bauthorization['\x22]?[ \t]*[:=][ \t]*['\x22]?(?:[a-z]+[ \t]+)?|\bbearer[ \t]+|://[^/\s:@]{0,100}:)([^\s@'\x22]{6,2000})";

struct Hide {
    known: Regex,
    after: Regex,
    held: usize,
}

impl Hide {
    fn new<'a>(secrets: impl Iterator<Item = &'a str>) -> Result<Self> {
        let mut all: Vec<String> = Vec::new();
        for secret in secrets {
            if secret.trim().len() >= SHORTEST {
                all.push(BASE64_STANDARD.encode(secret));
                all.push(BASE64_STANDARD_NO_PAD.encode(secret));
            }
            // A terminal changes the ends of line.
            let lines = secret.lines().map(str::trim);
            all.extend(lines.filter(|it| it.len() >= SHORTEST).map(String::from));
        }
        // The longest first: one can be the start of another.
        all.sort_by_key(|it| std::cmp::Reverse(it.len()));
        all.dedup();
        let longest = all.first().map_or(0, String::len);
        let text: Vec<String> = all.iter().map(|it| regex::escape(it)).collect();
        let mut text = text.join("|");
        if !text.is_empty() {
            text.push('|');
        }
        text += &KNOWN.join("|");
        Ok(Self {
            known: RegexBuilder::new(&text)
                .unicode(false)
                .size_limit(64 << 20)
                .build()?,
            after: RegexBuilder::new(AFTER).unicode(false).build()?,
            held: HELD.max(longest),
        })
    }

    fn find(&self, text: &[u8]) -> Vec<Range<usize>> {
        let known = self.known.find_iter(text).map(|it| it.range());
        let after = self.after.captures_iter(text);
        let after = after.filter_map(|it| it.get(1).map(|it| it.range()));
        let mut all: Vec<Range<usize>> = known.chain(after).collect();
        all.sort_by_key(|it| it.start);
        let mut out: Vec<Range<usize>> = Vec::new();
        for one in all {
            match out.last_mut() {
                Some(last) if one.start < last.end => last.end = last.end.max(one.end),
                _ => out.push(one),
            }
        }
        out
    }

    fn text(&self, text: &str) -> String {
        let mut event = vec![Event {
            at: 0.0,
            channel: 0,
            data: text.into(),
        }];
        self.clean(&mut event);
        String::from_utf8_lossy(&event[0].data).into()
    }

    /// Where the secrets are, in the events of each output.
    fn clean(&self, events: &mut [Event]) {
        for channel in [0, 1] {
            let (all, starts) = together(events, channel);
            for found in self.find(&all).into_iter().rev() {
                let mut word = Some(HIDDEN);
                for &(i, start) in &starts {
                    let data = &mut events[i].data;
                    // `data` can be longer already, but only after this place: they go from the last one.
                    let size = starts
                        .iter()
                        .find(|it| it.1 > start)
                        .map_or(all.len(), |it| it.1)
                        - start;
                    let from = found.start.clamp(start, start + size) - start;
                    let to = found.end.clamp(start, start + size) - start;
                    if from < to {
                        data.splice(from..to, word.take().unwrap_or_default().iter().copied());
                    }
                }
            }
        }
    }

    /// How many of these events have all their secrets whole.
    fn ready(&self, events: &[Event], now: f64, terminal: bool) -> usize {
        let mut most = events.len();
        for channel in [0, 1] {
            let (all, starts) = together(events, channel);
            let mut end = all.len().saturating_sub(self.held);
            // The output that says little does not stop the other one.
            if !terminal && starts.last().is_some_and(|it| now - events[it.0].at > 10.0) {
                end = all.len();
            }
            for found in self.find(&all) {
                if found.start < end && found.end > end {
                    end = found.start;
                }
            }
            for &(i, start) in &starts {
                if start + events[i].data.len() > end {
                    most = most.min(i);
                    break;
                }
            }
        }
        // The cut of one output can be in the middle of a secret of the other one.
        loop {
            let before = most;
            for channel in [0, 1] {
                let (all, starts) = together(events, channel);
                let Some(&(_, cut)) = starts.iter().find(|it| it.0 >= most) else {
                    continue;
                };
                for found in self.find(&all) {
                    if found.start < cut && found.end > cut {
                        let first = starts.iter().rfind(|it| it.1 <= found.start);
                        most = most.min(first.map_or(0, |it| it.0));
                    }
                }
            }
            if most == before {
                return most;
            }
        }
    }
}

struct Event {
    at: f64,
    /// 0: what it writes. 1: its errors. `SIZE`: the new size of the terminal.
    channel: u8,
    data: Vec<u8>,
}

const SIZE: u8 = 2;

fn together(events: &[Event], channel: u8) -> (Vec<u8>, Vec<(usize, usize)>) {
    let (mut all, mut starts) = (Vec::new(), Vec::new());
    for (i, event) in events.iter().enumerate() {
        if event.channel == channel {
            starts.push((i, all.len()));
            all.extend(&event.data);
        }
    }
    (all, starts)
}

#[derive(Default)]
struct State {
    events: Vec<Event>,
    waiting: usize,
    /// Bytes that are in the recording already.
    written: usize,
    part: u32,
    /// The start of a letter, of each output.
    letter: [Vec<u8>; 2],
    /// Why there is no more.
    cut: &'static str,
    /// How it ended.
    code: Option<i64>,
}

struct Inside {
    id: String,
    sandbox: String,
    terminal: bool,
    command: String,
    started: Instant,
    time: u64,
    hide: Hide,
    state: Mutex<State>,
}

/// The recording of one command. It ends when this is dropped.
pub(crate) struct Tape(Arc<Inside>);

struct Piece {
    tape: Arc<Inside>,
    size: usize,
    body: Value,
}

static WAITING: AtomicUsize = AtomicUsize::new(0);

/// Only one sends, so the parts go in order.
static QUEUE: LazyLock<mpsc::UnboundedSender<Piece>> = LazyLock::new(|| {
    let (sender, mut pieces) = mpsc::unbounded_channel::<Piece>();
    tokio::spawn(async move {
        while let Some(piece) = pieces.recv().await {
            send(&piece).await;
            WAITING.fetch_sub(piece.size, Ordering::Relaxed);
        }
    });
    sender
});

async fn send(piece: &Piece) {
    // With the panel away for longer, the next ones do not fit and their recordings say so.
    for wait in [1, 3, 10, 30, 60] {
        match sandbox_panel::call("SaveSandboxRecording", &piece.body).await {
            Ok(answer) => {
                if answer["full"] == true {
                    piece.tape.state().cut = "space";
                }
                return;
            }
            Err(error) => {
                debug!(error = %format!("{error:#}"), sandbox = piece.tape.sandbox, "a recording");
            }
        }
        tokio::time::sleep(Duration::from_secs(wait)).await;
    }
    piece.tape.state().cut = "panel";
}

fn secret_name(name: &str) -> bool {
    let name = name.to_ascii_uppercase();
    [
        "KEY",
        "TOKEN",
        "SECRET",
        "PASS",
        "CREDENTIAL",
        "AUTH",
        "DSN",
    ]
    .iter()
    .any(|part| name.contains(part))
}

impl Tape {
    /// `None` when nobody asked for it.
    pub(crate) fn start(
        operation: &Operation,
        secrets: &BTreeMap<String, String>,
        env: &BTreeMap<String, String>,
    ) -> Option<Self> {
        if !operation.record || operation.again {
            return None;
        }
        let named = env.iter().chain(&operation.env);
        let named = named.filter(|(name, _)| secret_name(name));
        let all = secrets.iter().chain(named);
        let (hide, cut) = match Hide::new(all.map(|(_, value)| value.as_str())) {
            Ok(hide) => (hide, ""),
            // Better without a recording than with a secret in it.
            Err(_) => (Hide::new(std::iter::empty()).ok()?, "secrets"),
        };
        let id = crate::compose_model::random_bytes(16).ok()?;
        let id: String = id.iter().map(|byte| format!("{byte:02x}")).collect();
        let command = match cut {
            "" => hide.text(&operation.command.join(" ")),
            _ => String::new(),
        };
        let tape = Self(Arc::new(Inside {
            id,
            sandbox: operation.sandbox.clone(),
            terminal: operation.terminal,
            command: command.chars().take(1000).collect(),
            started: Instant::now(),
            time: crate::log_drains::now() / 1_000_000_000,
            hide,
            state: Mutex::new(State {
                cut,
                ..State::default()
            }),
        }));
        let head = json!({
            "version": 2, "timestamp": tape.0.time, "command": tape.0.command,
            "width": if operation.columns > 0 { operation.columns } else { 80 },
            "height": if operation.rows > 0 { operation.rows } else { 24 },
            "env": {"TERM": "xterm-256color"},
        });
        tape.0.push(&mut tape.0.state(), format!("{head}\n"), false);
        let weak = Arc::downgrade(&tape.0);
        tokio::spawn(async move {
            for turn in 1u32.. {
                tokio::time::sleep(FLUSH_EVERY).await;
                let Some(tape) = weak.upgrade() else { return };
                let mut state = tape.state();
                if state.code.is_some() {
                    return;
                }
                tape.flush(&mut state, false);
                if turn % STILL_EVERY == 0 {
                    tape.push(&mut state, String::new(), false);
                }
            }
        });
        Some(tape)
    }

    pub(crate) fn wrote(&self, channel: u8, data: &[u8]) {
        self.add(u8::from(channel == STDERR), data);
    }

    pub(crate) fn resized(&self, rows: u16, columns: u16) {
        if self.0.terminal {
            self.add(SIZE, format!("{columns}x{rows}").as_bytes());
        }
    }

    fn add(&self, channel: u8, data: &[u8]) {
        let mut state = self.0.state();
        if !state.cut.is_empty() || data.is_empty() {
            return;
        }
        if state.written + state.waiting + data.len() > MOST {
            state.cut = "size";
            return;
        }
        let at = self.0.started.elapsed().as_secs_f64();
        state.waiting += data.len();
        // Many small writes at once are one event.
        match state.events.last_mut() {
            Some(last)
                if channel != SIZE
                    && last.channel == channel
                    && at - last.at < 0.01
                    && last.data.len() < PIECE =>
            {
                last.data.extend(data);
            }
            _ => state.events.push(Event {
                at,
                channel,
                data: data.into(),
            }),
        }
        if state.waiting >= PIECE + self.0.hide.held {
            self.0.flush(&mut state, false);
        }
    }

    pub(crate) fn ended(&self, code: i64) {
        self.0.state().code = Some(code);
    }
}

impl Drop for Tape {
    fn drop(&mut self) {
        let mut state = self.0.state();
        state.code.get_or_insert(137);
        self.0.flush(&mut state, true);
    }
}

impl Inside {
    fn state(&self) -> MutexGuard<'_, State> {
        self.state.lock().unwrap_or_else(PoisonError::into_inner)
    }

    fn flush(self: &Arc<Self>, state: &mut State, last: bool) {
        let now = self.started.elapsed().as_secs_f64();
        let count = match last {
            true => state.events.len(),
            false => self.hide.ready(&state.events, now, self.terminal),
        };
        if count == 0 && !last {
            return;
        }
        let rest = state.events.split_off(count);
        let mut events = std::mem::replace(&mut state.events, rest);
        state.waiting = state.events.iter().map(|it| it.data.len()).sum();
        self.hide.clean(&mut events);
        let mut text = String::new();
        for event in events {
            let line = match event.channel {
                SIZE => json!([event.at, "r", String::from_utf8_lossy(&event.data)]),
                channel => {
                    let words = whole(&mut state.letter[usize::from(channel)], event.data);
                    // A command without a terminal only goes down, and a screen also has to go to the left.
                    let words = match self.terminal {
                        true => words,
                        false => words.replace("\r\n", "\n").replace('\n', "\r\n"),
                    };
                    if words.is_empty() {
                        continue;
                    }
                    json!([event.at, "o", words])
                }
            };
            text += &format!("{line}\n");
        }
        self.push(state, text, last);
    }

    fn push(self: &Arc<Self>, state: &mut State, text: String, last: bool) {
        let size = text.len();
        // The letters of JSON can need more room than the ones of the command.
        if state.cut.is_empty() && state.written + size > MOST {
            state.cut = "size";
        }
        if state.cut.is_empty() && WAITING.load(Ordering::Relaxed) + size > MOST_WAITING {
            state.cut = "panel";
        }
        let text = if state.cut.is_empty() {
            text
        } else {
            String::new()
        };
        state.written += text.len();
        let mut body = json!({
            "sandboxId": self.sandbox, "recordingId": self.id, "part": state.part, "data": BASE64_STANDARD.encode(&text),
            "terminal": self.terminal, "command": self.command, "startedAt": self.time.to_string(),
            "cut": state.cut,
        });
        if last {
            body["ended"] = true.into();
            body["exitCode"] = state.code.unwrap_or(137).into();
            body["durationMs"] = (self.started.elapsed().as_millis() as u64)
                .to_string()
                .into();
        }
        state.part += 1;
        WAITING.fetch_add(text.len(), Ordering::Relaxed);
        let _ = QUEUE.send(Piece {
            tape: Arc::clone(self),
            size: text.len(),
            body,
        });
    }
}

/// The letters that are whole. The start of the last one waits for the rest of it.
fn whole(letter: &mut Vec<u8>, data: Vec<u8>) -> String {
    let mut all = std::mem::take(letter);
    all.extend(data);
    if let Err(error) = std::str::from_utf8(&all) {
        let good = error.valid_up_to();
        if error.error_len().is_none() {
            *letter = all.split_off(good);
        }
    }
    String::from_utf8_lossy(&all).into()
}

#[cfg(test)]
mod tests {
    use super::*;

    fn hide(secrets: &[&str]) -> Hide {
        Hide::new(secrets.iter().copied()).unwrap()
    }

    fn inside(secrets: &[&str], terminal: bool) -> Arc<Inside> {
        Arc::new(Inside {
            id: "r".into(),
            sandbox: "s".into(),
            terminal,
            command: String::new(),
            started: Instant::now(),
            time: 1,
            hide: hide(secrets),
            state: Mutex::default(),
        })
    }

    fn event(at: f64, channel: u8, data: &str) -> Event {
        Event {
            at,
            channel,
            data: data.into(),
        }
    }

    #[test]
    fn secrets_do_not_stay() {
        let hide = hide(&[
            "correct horse",
            "short",
            "contrase\u{f1}a",
            "first line of it\nsecond line",
        ]);
        for (text, want) in [
            ("a correct horse b", "a [hidden] b"),
            ("short", "short"),
            ("Y29ycmVjdCBob3JzZQ==", "[hidden]"),
            (
                "first line of it\r\nsecond line\r\n",
                "[hidden]\r\n[hidden]\r\n",
            ),
            (&format!("key sk-ant-{}.", "x1".repeat(20)), "key [hidden]."),
            (&format!("ghp_{}", "x1".repeat(18)), "[hidden]"),
            (
                "Authorization: Bearer abcdef123",
                "Authorization: Bearer [hidden]",
            ),
            (
                "git clone https://ana:pa55word@example.com/a",
                "git clone https://ana:[hidden]@example.com/a",
            ),
            (
                "-----BEGIN PRIVATE KEY-----\nMIIabc\n-----END PRIVATE KEY-----\nafter",
                "[hidden]\nafter",
            ),
            (
                "https://example.com/a basic test, risk-free",
                "https://example.com/a basic test, risk-free",
            ),
            ("la contrase\u{f1}a", "la [hidden]"),
            ("nothing to hide", "nothing to hide"),
        ] {
            assert_eq!(hide.text(text), want, "{text}");
        }
    }

    #[test]
    fn a_secret_in_parts_does_not_stay() {
        let hide = hide(&["correct horse"]);
        let mut events = vec![
            event(0.1, 0, "a corr"),
            event(0.2, 1, "an error"),
            event(0.3, 0, "ect"),
            event(0.4, 0, " horse, and correct horse b"),
        ];
        hide.clean(&mut events);
        let texts: Vec<String> = (events.iter())
            .map(|it| String::from_utf8(it.data.clone()).unwrap())
            .collect();
        assert_eq!(texts, ["a [hidden]", "an error", "", ", and [hidden] b"]);
    }

    #[test]
    fn the_last_bytes_wait() {
        let hide = hide(&["correct horse"]);
        let much = "x ".repeat(HELD);
        let events = [
            event(0.0, 0, "a corr"),
            event(0.0, 0, "ect horse"),
            event(0.0, 0, &much),
        ];
        assert_eq!(hide.ready(&events, 0.0, true), 2);
        // The cut cannot be in the middle of a secret.
        let events = [
            event(0.0, 0, "a corr"),
            event(0.0, 0, &format!("ect horse{}", &much[..HELD])),
        ];
        assert_eq!(hide.ready(&events, 0.0, true), 0);
        // The errors are of a long time ago, and the output goes on.
        let events = [
            event(0.0, 1, "error"),
            event(0.0, 0, &much),
            event(20.0, 0, &much),
        ];
        assert_eq!(hide.ready(&events, 20.0, false), 2);
        assert_eq!(hide.ready(&events, 5.0, false), 0);
    }

    #[test]
    fn letters_in_two_parts_are_whole() {
        let mut letter = Vec::new();
        let text = "a\u{f1}o".as_bytes();
        assert_eq!(whole(&mut letter, text[..2].to_vec()), "a");
        assert_eq!(whole(&mut letter, text[2..].to_vec()), "\u{f1}o");
        assert_eq!(whole(&mut letter, vec![b'a', 0xff, b'b']), "a\u{fffd}b");
    }

    #[tokio::test]
    async fn a_recording_has_a_limit() {
        let tape = Tape(inside(&[], false));
        tape.wrote(0, &vec![b'x'; MOST / 2]);
        assert_eq!(tape.0.state().cut, "");
        for _ in 0..3 {
            tape.wrote(0, &vec![b'x'; MOST / 4]);
        }
        let state = tape.0.state();
        assert_eq!(state.cut, "size");
        assert!(state.written <= MOST);
    }
}
