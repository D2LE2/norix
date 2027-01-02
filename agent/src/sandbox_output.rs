//! What the commands of the sandboxes write, for the places outside of Norix (#481). Norix keeps it nowhere:
//! it waits here, in memory, until `log_drains.rs` takes it a few seconds later.

use std::collections::BTreeMap;
use std::sync::{Mutex, MutexGuard, PoisonError};

use crate::log_drains::{now, somebody_wants};
use crate::sandbox_channel::{Operation, STDERR};
use crate::sandbox_spans::Span;

/// Of all the sandboxes, each time. What does not fit is counted: a sandbox must not fill the node.
const MOST: usize = 2 << 20;
/// What a line costs besides its text: who wrote it, and when.
const COST: usize = 256;
/// A longer line goes in parts, as the ones of the apps.
const LINE: usize = 16 << 10;

static WAITING: Mutex<Waiting> = Mutex::new(Waiting {
    sandboxes: BTreeMap::new(),
    bytes: 0,
});

#[derive(Default)]
struct Waiting {
    sandboxes: BTreeMap<String, Written>,
    bytes: usize,
}

#[derive(Debug, Default, PartialEq)]
pub(crate) struct Written {
    pub lines: Vec<Line>,
    pub spans: Vec<Span>,
    pub lost: i64,
}

#[derive(Debug, PartialEq)]
pub(crate) struct Line {
    pub time: u64,
    /// Which command wrote it.
    pub command: String,
    pub stderr: bool,
    pub text: String,
}

fn waiting() -> MutexGuard<'static, Waiting> {
    WAITING.lock().unwrap_or_else(PoisonError::into_inner)
}

impl Waiting {
    fn add(&mut self, sandbox: &str, line: Line) {
        let cost = line.text.len() + COST;
        let written = self.sandboxes.entry(sandbox.into()).or_default();
        if self.bytes + cost > MOST {
            written.lost += 1;
        } else {
            self.bytes += cost;
            written.lines.push(line);
        }
    }
}

/// Something that a sandbox did (#489).
pub(crate) fn add_span(sandbox: &str, span: Span) {
    let mut waiting = waiting();
    let bytes = COST + span.size();
    let full = waiting.bytes + bytes > MOST;
    let written = waiting.sandboxes.entry(sandbox.into()).or_default();
    if full {
        written.lost += 1;
    } else {
        written.spans.push(span);
        waiting.bytes += bytes;
    }
}

/// Whether a sandbox wrote something and `known` does not know it.
pub(crate) fn has_new(known: impl Fn(&str) -> bool) -> bool {
    waiting().sandboxes.keys().any(|id| !known(id))
}

pub(crate) fn take() -> BTreeMap<String, Written> {
    std::mem::take(&mut *waiting()).sandboxes
}

/// The output of one command. Its last line goes when it ends, also without an end of line.
pub(crate) struct Lines {
    sandbox: String,
    command: String,
    parts: Mutex<[Vec<u8>; 2]>,
}

impl Lines {
    /// Only for what a person runs: Norix also runs programs inside, to copy files for example.
    pub(crate) fn of(operation: &Operation, command: &str) -> Option<Self> {
        (operation.logged && !operation.terminal).then(|| Self {
            sandbox: operation.sandbox.clone(),
            command: command.trim_end_matches(';').into(),
            parts: Mutex::default(),
        })
    }

    pub(crate) fn wrote(&self, channel: u8, data: &[u8]) {
        if !somebody_wants() {
            return;
        }
        let stderr = channel == STDERR;
        let mut parts = self.parts.lock().unwrap_or_else(PoisonError::into_inner);
        let part = &mut parts[usize::from(stderr)];
        for line in data.split_inclusive(|byte| *byte == b'\n') {
            for piece in line.chunks(LINE) {
                part.extend(piece);
                if part.ends_with(b"\n") || part.len() >= LINE {
                    self.add(stderr, &std::mem::take(part));
                }
            }
        }
    }

    fn add(&self, stderr: bool, line: &[u8]) {
        let text = String::from_utf8_lossy(line);
        let text = text.trim_end_matches(['\n', '\r']);
        if !text.is_empty() && somebody_wants() {
            let line = Line {
                time: now(),
                command: self.command.clone(),
                stderr,
                text: text.into(),
            };
            waiting().add(&self.sandbox, line);
        }
    }
}

impl Drop for Lines {
    fn drop(&mut self) {
        let parts = self.parts.get_mut().unwrap_or_else(PoisonError::into_inner);
        let [out, err] = std::mem::take(parts);
        self.add(false, &out);
        self.add(true, &err);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn lines(logged: bool, terminal: bool) -> Option<Lines> {
        let operation = Operation {
            sandbox: "s1".into(),
            logged,
            terminal,
            ..Operation::default()
        };
        Lines::of(&operation, "7-1;")
    }

    // One test: what waits is of the whole agent.
    #[test]
    fn what_a_command_writes_waits_in_lines() {
        assert!(lines(false, false).is_none() && lines(true, true).is_none());
        let command = lines(true, false).unwrap();
        crate::log_drains::wanted(false);
        command.wrote(0, b"nobody wants this\n");
        crate::log_drains::wanted(true);
        command.wrote(0, b"one\ntw");
        command.wrote(1, b"bad\r\n\n");
        command.wrote(0, b"o\nthe end");
        drop(command);
        let long = lines(true, false).unwrap();
        long.wrote(0, &[b'x'; 2 * LINE + 1]);
        drop(long);

        assert!(has_new(|_| false) && !has_new(|id| id == "s1"));
        let written = take().remove("s1").unwrap();
        let short: Vec<_> = (written.lines.iter().take(4))
            .map(|line| (line.command.as_str(), line.stderr, line.text.as_str()))
            .collect();
        assert_eq!(
            short,
            [
                ("7-1", false, "one"),
                ("7-1", true, "bad"),
                ("7-1", false, "two"),
                ("7-1", false, "the end"),
            ]
        );
        let sizes: Vec<_> = (written.lines[4..].iter()).map(|l| l.text.len()).collect();
        assert_eq!(sizes, [LINE, LINE, 1]);

        // A sandbox that writes without end.
        let flood = lines(true, false).unwrap();
        for _ in 0..20 {
            flood.wrote(0, &b"y\n".repeat(1000));
        }
        let written = take().remove("s1").unwrap();
        assert!(written.lines.len() <= MOST / COST && written.lost > 0);
        assert_eq!(written.lines.len() as i64 + written.lost, 20_000);
        assert!(take().is_empty());
        crate::log_drains::wanted(false);
    }
}
