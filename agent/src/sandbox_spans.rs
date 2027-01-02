//! What a sandbox did, as traces of OpenTelemetry (#489): each command, each request to its model with its tokens, each
//! place where it went and each copy. They go with the output of the sandboxes, in `log_drains.rs`, to who asks for
//! them. Without anybody, nothing is kept here.
//!
//! A command has the trace of who runs it, if its variables have `TRACEPARENT`. Without it, the trace is the one of the
//! sandbox. Its programs get a `TRACEPARENT` too, so what they send themselves is in the same place.

use std::collections::{BTreeMap, HashMap, HashSet};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{LazyLock, Mutex, MutexGuard, PoisonError};
use std::time::Duration;

use serde::{Deserialize, Serialize};
use serde_json::{json, Value};
use sha2::{Digest, Sha256};

use crate::log_drains::now;
use crate::sandbox_output;

const LONGEST: usize = 200;
/// More than what the node waits between two looks.
const KEPT: Duration = Duration::from_secs(60);

static WANTED: AtomicBool = AtomicBool::new(false);
static RUNNING: LazyLock<Mutex<Running>> = LazyLock::new(Mutex::default);

#[derive(Default)]
struct Running {
    /// The commands that run now, by sandbox, and the ones that ended a moment ago.
    commands: HashMap<String, Vec<Command>>,
    /// The sandboxes whose first span is out.
    begun: HashSet<String>,
}

/// Each plan of the panel says it.
pub(crate) fn wanted(yes: bool) {
    WANTED.store(yes, Ordering::Relaxed);
    if !yes {
        *running() = Running::default();
    }
}

fn running() -> MutexGuard<'static, Running> {
    RUNNING.lock().unwrap_or_else(PoisonError::into_inner)
}

#[derive(Clone, Debug, PartialEq)]
struct Parent {
    trace: String,
    span: String,
}

struct Command {
    me: Parent,
    /// The span that it is in.
    of: String,
    ended: Option<u64>,
}

impl Running {
    /// What happened in the last `ago` is of the only command of that time. With several, of what they are all in.
    fn parent(&self, sandbox: &str, ago: Duration) -> Option<Parent> {
        let from = now().saturating_sub(ago.as_nanos() as u64);
        let all = self.commands.get(sandbox)?.iter();
        let mut all = all.filter(|it| {
            it.ended
                .is_none_or(|end| ago > Duration::ZERO && end >= from)
        });
        let first = all.next()?;
        let rest: Vec<_> = all.collect();
        if rest.is_empty() {
            return Some(first.me.clone());
        }
        let together = rest
            .iter()
            .all(|it| it.me.trace == first.me.trace && it.of == first.of);
        together.then(|| Parent {
            trace: first.me.trace.clone(),
            span: first.of.clone(),
        })
    }
}

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub(crate) struct Span {
    trace: String,
    span: String,
    parent: String,
    name: String,
    /// It asks another server.
    client: bool,
    start: u64,
    end: u64,
    attributes: BTreeMap<String, Value>,
    /// Empty: it went well.
    error: String,
}

impl Span {
    pub(crate) fn size(&self) -> usize {
        let text = |value: &Value| value.as_str().map_or(8, str::len);
        let attributes: usize = self
            .attributes
            .iter()
            .map(|(key, value)| key.len() + text(value))
            .sum();
        100 + self.name.len() + self.error.len() + attributes
    }

    /// https://opentelemetry.io/docs/specs/otlp/#json-protobuf-encoding
    pub(crate) fn otlp(&self) -> Value {
        let attributes: Vec<Value> = self
            .attributes
            .iter()
            .map(|(key, value)| {
                let value = match value {
                    Value::Bool(yes) => json!({ "boolValue": yes }),
                    Value::Number(n) if n.is_i64() => json!({ "intValue": n.to_string() }),
                    Value::String(text) => json!({ "stringValue": text }),
                    other => json!({ "stringValue": other.to_string() }),
                };
                json!({ "key": key, "value": value })
            })
            .collect();
        json!({
            "traceId": self.trace, "spanId": self.span, "parentSpanId": self.parent, "name": self.name,
            "kind": if self.client { 3 } else { 1 },
            "startTimeUnixNano": self.start.to_string(), "endTimeUnixNano": self.end.to_string(), "attributes": attributes,
            "status": if self.error.is_empty() { json!({}) } else { json!({ "code": 2, "message": self.error }) },
        })
    }
}

fn hex(bytes: &[u8]) -> String {
    bytes.iter().map(|byte| format!("{byte:02x}")).collect()
}

fn random_id() -> String {
    crate::compose_model::random_bytes(8).map_or_else(|_| "0000000000000001".into(), |b| hex(&b))
}

/// The same one always: another node, or this agent after it starts again, goes on with the trace.
fn of_sandbox(sandbox: &str) -> Parent {
    let sum = Sha256::digest(format!("norix sandbox {sandbox}"));
    Parent {
        trace: hex(&sum[..16]),
        span: hex(&sum[16..24]),
    }
}

/// https://www.w3.org/TR/trace-context/#traceparent-header
fn read(text: &str) -> Option<Parent> {
    let parts: Vec<&str> = text.trim().split('-').collect();
    let good = |part: &str, size: usize| {
        part.len() == size
            && part
                .bytes()
                .all(|b| b.is_ascii_digit() || (b'a'..=b'f').contains(&b))
            && part.bytes().any(|b| b != b'0')
    };
    match parts[..] {
        ["00", trace, span, _] if good(trace, 32) && good(span, 16) => Some(Parent {
            trace: trace.into(),
            span: span.into(),
        }),
        _ => None,
    }
}

/// Something that began. It is sent when `end` says how it went, or when it is dropped.
pub(crate) struct Open {
    sandbox: String,
    span: Span,
    command: bool,
}

/// `None` when nobody wants it. `parent` is a `traceparent`, if there is one.
pub(crate) fn begin(sandbox: &str, name: &str, parent: Option<&str>) -> Option<Open> {
    begin_within(sandbox, name, parent, Some(Duration::ZERO))
}

/// Something that the node saw in its last look, `ago` at most.
pub(crate) fn seen(sandbox: &str, name: &str, ago: Duration) -> Option<Open> {
    begin_within(sandbox, name, None, Some(ago))
}

/// A command. It is not of another one that runs already.
pub(crate) fn command(sandbox: &str, parent: Option<&str>) -> Option<Open> {
    begin_within(sandbox, "sandbox.exec", parent, None).map(Open::command)
}

fn begin_within(
    sandbox: &str,
    name: &str,
    parent: Option<&str>,
    ago: Option<Duration>,
) -> Option<Open> {
    if !WANTED.load(Ordering::Relaxed) {
        return None;
    }
    let root = of_sandbox(sandbox);
    let (parent, first) = {
        let mut running = running();
        let parent = parent
            .and_then(read)
            .or_else(|| running.parent(sandbox, ago?))
            .unwrap_or_else(|| root.clone());
        (parent, running.begun.insert(sandbox.into()))
    };
    let span = |ids: Parent, parent: String, name: &str| Span {
        trace: ids.trace,
        span: ids.span,
        parent,
        name: name.into(),
        client: false,
        start: now(),
        end: now(),
        attributes: BTreeMap::new(),
        error: String::new(),
    };
    if first {
        sandbox_output::add_span(sandbox, span(root, String::new(), "sandbox"));
    }
    let mine = Parent {
        trace: parent.trace,
        span: random_id(),
    };
    Some(Open {
        sandbox: sandbox.into(),
        span: span(mine, parent.span, name),
        command: false,
    })
}

impl Open {
    pub(crate) fn set(&mut self, key: &str, value: impl Into<Value>) {
        let value = match value.into() {
            // Programs choose some of them, such as the name of a model.
            Value::String(text) if text.len() > LONGEST => {
                Value::String(text.chars().take(LONGEST).collect())
            }
            value => value,
        };
        if value != json!("") {
            self.span.attributes.insert(key.into(), value);
        }
    }

    /// It asks another server.
    pub(crate) fn client(&mut self) {
        self.span.client = true;
    }

    pub(crate) fn rename(&mut self, name: String) {
        self.span.name = name.chars().take(LONGEST).collect();
    }

    /// What a program needs to go on with this trace.
    pub(crate) fn traceparent(&self) -> String {
        format!("00-{}-{}-01", self.span.trace, self.span.span)
    }

    /// Until it ends, what the sandbox does is of this command.
    fn command(mut self) -> Self {
        let me = Command {
            me: Parent {
                trace: self.span.trace.clone(),
                span: self.span.span.clone(),
            },
            of: self.span.parent.clone(),
            ended: None,
        };
        let mut running = running();
        let all = running.commands.entry(self.sandbox.clone()).or_default();
        all.push(me);
        self.command = true;
        self
    }

    pub(crate) fn fail(&mut self, error: impl Into<String>) {
        self.span.error = error.into();
    }
}

impl Drop for Open {
    fn drop(&mut self) {
        self.span.end = now();
        if self.command {
            let end = self.span.end;
            let old = end.saturating_sub(KEPT.as_nanos() as u64);
            if let Some(all) = running().commands.get_mut(&self.sandbox) {
                all.retain(|it| it.ended.is_none_or(|end| end >= old));
                for it in all.iter_mut().filter(|it| it.me.span == self.span.span) {
                    it.ended = Some(end);
                }
            }
        }
        if WANTED.load(Ordering::Relaxed) {
            sandbox_output::add_span(&self.sandbox, self.span.clone());
        }
    }
}

/// The ones that are not there any more.
pub(crate) fn forget(there: impl Fn(&str) -> bool) {
    let mut running = running();
    running.begun.retain(|id| there(id));
    running.commands.retain(|id, _| there(id));
}

#[cfg(test)]
mod tests {
    use super::*;

    const GIVEN: &str = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01";

    #[test]
    fn a_trace_goes_on_with_the_one_of_who_asks() {
        assert!(begin("spans", "x", None).is_none(), "nobody wants it");
        wanted(true);
        {
            let mut command = command("spans", Some(GIVEN)).unwrap();
            command.set("process.exit.code", 3);
            command.fail("3");
            let inside = begin("spans", "chat m", None).unwrap();
            assert_eq!(inside.span.parent, command.span.span);
            assert_eq!(inside.span.trace, "0af7651916cd43dd8448eb211c80319c");
            assert!(command
                .traceparent()
                .starts_with("00-0af7651916cd43dd8448eb211c80319c-"));
            // With two commands, nobody knows of which one it is.
            let other = super::command("spans", None).unwrap();
            assert_eq!(other.span.parent, of_sandbox("spans").span);
            let lost = begin("spans", "egress.request", None).unwrap();
            assert_eq!(lost.span.parent, of_sandbox("spans").span);
            // But it knows who ran both.
            let _third = super::command("spans", Some(GIVEN)).unwrap();
            drop(other);
            let both = begin("spans", "egress.request", None).unwrap();
            assert_eq!(both.span.parent, "b7ad6b7169203331");
        }
        assert!(running().parent("spans", Duration::ZERO).is_none());
        let late = seen("spans", "egress.request", Duration::from_secs(20)).unwrap();
        assert_eq!(late.span.parent, of_sandbox("spans").span);
        drop(late);
        let spans = sandbox_output::take().remove("spans").unwrap().spans;
        let names: Vec<&str> = spans.iter().map(|span| span.name.as_str()).collect();
        assert_eq!(names.len(), 8);
        assert_eq!(names[0], "sandbox");
        let exec = spans.iter().find(|span| span.error == "3").unwrap().otlp();
        assert_eq!(exec["parentSpanId"], "b7ad6b7169203331");
        assert_eq!(exec["status"]["code"], 2);
        assert_eq!(exec["attributes"][0]["value"]["intValue"], "3");
        wanted(false);
    }

    #[test]
    fn only_a_good_traceparent_counts() {
        assert!(read(GIVEN).is_some());
        for bad in [
            "",
            "x",
            "00-0AF7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01",
            "00-00000000000000000000000000000000-b7ad6b7169203331-01",
            "00-0af7651916cd43dd8448eb211c80319c-0000000000000000-01",
            "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331",
            "ff-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01",
        ] {
            assert!(read(bad).is_none(), "{bad}");
        }
    }
}
