//! The requests of a sandbox to its model (#486). Its programs ask `http://model.norix:4180` without a key. Before each
//! request the panel looks at the budgets and gives the key, which stays in the memory of the agent only until the
//! answer comes. After it, the agent tells the panel the tokens that the provider counted.
//!
//! Without the panel there is no request: nobody could say if the budget has something left.

use std::collections::BTreeMap;
use std::convert::Infallible;
use std::net::Ipv4Addr;
use std::time::Duration;

use anyhow::{Context, Result};
use bytes::{Bytes, BytesMut};
use http_body_util::{BodyExt, Full, StreamBody};
use hyper::body::{Frame, Incoming};
use hyper::header::{HeaderMap, HeaderName, HeaderValue, ACCEPT_ENCODING, CONTENT_LENGTH, HOST};
use hyper::{Method, Request, Response, StatusCode};
use serde::de::IgnoredAny;
use serde::Deserialize;
use serde_json::value::RawValue;
use serde_json::{json, Value};
use tokio::sync::{mpsc, oneshot, Semaphore, SemaphorePermit};
use tracing::{debug, warn};

use crate::sandbox_broker::{clean, client, Failure, Reply};
use crate::sandbox_net::{is_private_place, Watching};
use crate::sandbox_panel;
use crate::sandbox_spans;

const NAME: &str = "model.norix";
/// Of one request, and of all of them at the same time.
const MOST_REQUEST: usize = 32 << 20;
const MOST_REQUESTS: usize = 96 << 20;
/// One event of an answer that comes in parts. A larger one passes, and nobody looks at it.
const MOST_EVENT: usize = 2 << 20;
/// Keys that a program has, and that would go in the place of the real one.
const KEYS: [&str; 5] = [
    "authorization",
    "x-api-key",
    "api-key",
    "x-goog-api-key",
    "cookie",
];
/// As in the panel: a request with pictures has many bytes and few tokens.
const MOST_INPUT: i64 = 200_000;

static ROOM: Semaphore = Semaphore::const_new(MOST_REQUESTS);

/// If this is the name of the model, for the DNS and for the calls.
pub(crate) fn is(name: &str) -> bool {
    name.eq_ignore_ascii_case(NAME)
}

/// In the form of the errors of Anthropic, which is also the one of OpenAI for the libraries.
fn refuse(status: StatusCode, code: &str, text: &str, retry: i32) -> Reply {
    let kind = match status {
        StatusCode::TOO_MANY_REQUESTS => "rate_limit_error",
        StatusCode::BAD_REQUEST => "invalid_request_error",
        StatusCode::FORBIDDEN => "permission_error",
        StatusCode::NOT_FOUND => "not_found_error",
        _ => "api_error",
    };
    let text = format!("norix: {text}");
    let body = json!({"type": "error", "error": {"type": kind, "code": code, "message": text}});
    let body = Full::new(Bytes::from(body.to_string() + "\n"));
    let mut answer = Response::new(body.map_err(|never: Infallible| match never {}).boxed());
    *answer.status_mut() = status;
    let headers = answer.headers_mut();
    headers.insert("content-type", HeaderValue::from_static("application/json"));
    // The libraries of both try again on their own, unless this says that it makes no sense.
    if retry > 0 {
        headers.insert("retry-after", HeaderValue::from(retry));
    } else {
        headers.insert("x-should-retry", HeaderValue::from_static("false"));
    }
    answer
}

/// What Norix needs to know of a request.
struct Ask {
    model: String,
    most: i64,
    /// It asked for an answer in parts without its use, and Norix added it.
    added: bool,
    body: Bytes,
}

/// Each field once, as Norix read it: with two of the same, the provider could read the other one.
fn read_ask(path: &str, body: &[u8]) -> Result<Ask, &'static str> {
    let mut fields: BTreeMap<String, Box<RawValue>> =
        serde_json::from_slice(body).map_err(|_| "the request is not a JSON object")?;
    let number = |name: &str| -> i64 {
        let value = fields.get(name);
        value
            .and_then(|value| serde_json::from_str::<f64>(value.get()).ok())
            .map_or(0, |value| value.clamp(0.0, 1e9) as i64)
    };
    let yes = |name: &str| fields.get(name).is_some_and(|value| value.get() == "true");
    if yes("background") {
        return Err("a request in the background cannot be counted: ask without `background`");
    }
    let most = number("max_tokens")
        .max(number("max_completion_tokens"))
        .max(number("max_output_tokens"))
        * number("n").max(1);
    let model = fields.get("model");
    let model = model
        .and_then(|value| serde_json::from_str(value.get()).ok())
        .unwrap_or_default();
    let mut added = false;
    if yes("stream") && path.ends_with("/completions") {
        let mut options: BTreeMap<String, Value> = fields
            .get("stream_options")
            .and_then(|value| serde_json::from_str(value.get()).ok())
            .unwrap_or_default();
        added = options.insert("include_usage".into(), true.into()) != Some(true.into());
        let options = serde_json::value::to_raw_value(&options).map_err(|_| "stream_options")?;
        fields.insert("stream_options".into(), options);
    }
    Ok(Ask {
        model,
        most,
        added,
        body: serde_json::to_vec(&fields)
            .map_err(|_| "the request")?
            .into(),
    })
}

/// How many tokens, in the words of each provider.
#[derive(Clone, Default, Deserialize)]
struct Use {
    input_tokens: Option<i64>,
    prompt_tokens: Option<i64>,
    output_tokens: Option<i64>,
    completion_tokens: Option<i64>,
    /// Anthropic: they are not in `input_tokens`.
    cache_read_input_tokens: Option<i64>,
    cache_creation_input_tokens: Option<i64>,
    /// OpenAI: they are in `prompt_tokens`.
    prompt_tokens_details: Option<Details>,
    input_tokens_details: Option<Details>,
}

#[derive(Clone, Default, Deserialize)]
struct Details {
    cached_tokens: Option<i64>,
}

#[derive(Debug, Default, PartialEq)]
struct Count {
    input: i64,
    cached: i64,
    output: i64,
}

impl Use {
    /// What comes later in an answer is more complete.
    fn add(&mut self, new: Self) {
        macro_rules! newest {
            ($($field:ident)*) => { $(self.$field = new.$field.or(self.$field.take());)* };
        }
        newest!(input_tokens prompt_tokens output_tokens completion_tokens cache_read_input_tokens
            cache_creation_input_tokens prompt_tokens_details input_tokens_details);
    }

    fn count(&self) -> Count {
        let inside = self
            .prompt_tokens_details
            .as_ref()
            .or(self.input_tokens_details.as_ref())
            .and_then(|details| details.cached_tokens)
            .unwrap_or(0)
            .max(0);
        let asked = self.input_tokens.or(self.prompt_tokens).unwrap_or(0);
        Count {
            input: (asked - inside).max(0) + self.cache_creation_input_tokens.unwrap_or(0).max(0),
            cached: inside + self.cache_read_input_tokens.unwrap_or(0).max(0),
            output: self
                .output_tokens
                .or(self.completion_tokens)
                .unwrap_or(0)
                .max(0),
        }
    }
}

/// Finds `usage` in an answer that comes whole, without keeping the answer: it can be of any size. Only the one of the
/// first level: below it, the model can write whatever somebody asks it to.
#[derive(Default)]
struct Finder {
    depth: u32,
    text: bool,
    escaped: bool,
    /// The next text is the name of a field.
    name_next: bool,
    in_name: bool,
    name: Vec<u8>,
    taking: bool,
    taken: Vec<u8>,
    found: Option<Use>,
}

impl Finder {
    fn read(&mut self, bytes: &[u8]) {
        for &byte in bytes {
            if self.taking && !self.text && self.depth == 1 && matches!(byte, b',' | b'}') {
                self.taking = false;
                self.found = serde_json::from_slice(&self.taken).ok();
            }
            if self.taking && self.taken.len() < 64 << 10 {
                self.taken.push(byte);
            }
            if self.text {
                match byte {
                    _ if self.escaped => self.escaped = false,
                    b'\\' => self.escaped = true,
                    b'"' => self.text = false,
                    _ if self.in_name && self.name.len() < 16 => self.name.push(byte),
                    _ => {}
                }
                continue;
            }
            match byte {
                b'"' => {
                    self.text = true;
                    self.in_name = self.depth == 1 && self.name_next;
                    if self.in_name {
                        self.name.clear();
                    }
                }
                b'{' | b'[' => {
                    self.depth += 1;
                    if self.depth == 1 {
                        self.name_next = byte == b'{';
                    }
                }
                b'}' | b']' => self.depth = self.depth.saturating_sub(1),
                b':' if self.depth == 1 => {
                    self.name_next = false;
                    self.taking = self.name == b"usage";
                    self.taken.clear();
                }
                b',' if self.depth == 1 => self.name_next = true,
                _ => {}
            }
        }
    }
}

/// An answer that comes in parts (SSE).
#[derive(Default)]
struct Events {
    waiting: BytesMut,
    seen: Use,
    /// How many came, to estimate an answer that was cut.
    parts: i64,
    /// The one with the final numbers came.
    complete: bool,
    /// Take out the event that only has the use: the program did not ask for it.
    hide: bool,
}

#[derive(Deserialize)]
struct Event {
    #[serde(rename = "type", default)]
    kind: String,
    usage: Option<Use>,
    message: Option<Inner>,
    response: Option<Inner>,
    choices: Option<Vec<IgnoredAny>>,
}

#[derive(Deserialize)]
struct Inner {
    usage: Option<Use>,
}

impl Events {
    /// Returns what can go on to the program.
    fn read(&mut self, bytes: &[u8]) -> Bytes {
        self.waiting.extend_from_slice(bytes);
        let mut out = BytesMut::new();
        while let Some(end) = end_of_event(&self.waiting) {
            let event = self.waiting.split_to(end);
            if !self.look(&event) {
                out.extend_from_slice(&event);
            }
        }
        if self.waiting.len() > MOST_EVENT {
            out.extend_from_slice(&self.waiting.split());
        }
        out.freeze()
    }

    /// True: this event is only for Norix.
    fn look(&mut self, event: &[u8]) -> bool {
        let mut data = Vec::new();
        for line in event.split(|byte| *byte == b'\n') {
            if let Some(rest) = line.strip_prefix(b"data:") {
                data.extend_from_slice(rest);
            }
        }
        if data.is_empty() {
            return false;
        }
        self.parts += 1;
        let Ok(event) = serde_json::from_slice::<Event>(&data) else {
            return false;
        };
        let end = match event.kind.as_str() {
            "message_start" => false,
            "" | "message_delta" => true,
            kind => kind.starts_with("response."),
        };
        let found = event
            .usage
            .or(event.message.and_then(|inner| inner.usage))
            .or(event.response.and_then(|inner| inner.usage));
        let Some(found) = found else {
            return false;
        };
        self.seen.add(found);
        self.complete |= end;
        self.hide && event.choices.is_some_and(|choices| choices.is_empty())
    }
}

fn end_of_event(bytes: &[u8]) -> Option<usize> {
    let mut start = 0;
    while let Some(at) = bytes[start..].iter().position(|byte| *byte == b'\n') {
        let next = start + at + 1;
        match bytes[next..] {
            [b'\n', ..] => return Some(next + 1),
            [b'\r', b'\n', ..] => return Some(next + 2),
            _ => start = next,
        }
    }
    None
}

enum Reader {
    Whole(Box<Finder>),
    Parts(Box<Events>),
    /// It is compressed, or nothing has to be counted.
    Blind,
}

impl Reader {
    fn of(headers: &HeaderMap, added: bool) -> Self {
        let has = |name: &str, text: &str| {
            let value = headers.get(name).and_then(|value| value.to_str().ok());
            value.is_some_and(|value| value.to_ascii_lowercase().contains(text))
        };
        if headers.contains_key("content-encoding") && !has("content-encoding", "identity") {
            return Self::Blind;
        }
        if has("content-type", "text/event-stream") {
            return Self::Parts(Box::new(Events {
                hide: added,
                ..Events::default()
            }));
        }
        Self::Whole(Box::default())
    }

    fn read(&mut self, bytes: Bytes) -> Bytes {
        match self {
            Self::Whole(finder) => finder.read(&bytes),
            Self::Parts(events) => return events.read(&bytes),
            Self::Blind => {}
        }
        bytes
    }

    fn rest(&mut self) -> Bytes {
        match self {
            Self::Parts(events) => events.waiting.split().freeze(),
            _ => Bytes::new(),
        }
    }

    /// The use, and if it is what the provider says. `asked`: the bytes of the request.
    fn end(&self, asked: usize) -> (Count, bool) {
        match self {
            Self::Whole(finder) => {
                let count = finder.found.as_ref().map(Use::count).unwrap_or_default();
                let known = count != Count::default();
                (count, known)
            }
            Self::Parts(events) => {
                let mut count = events.seen.count();
                if events.complete && count != Count::default() {
                    return (count, true);
                }
                if events.parts > 0 {
                    // It was cut. Each part has a few tokens.
                    count.output = count.output.max(events.parts * 4);
                    if count.input + count.cached == 0 {
                        count.input = (asked as i64 / 4).min(MOST_INPUT);
                    }
                }
                (count, false)
            }
            Self::Blind => (Count::default(), false),
        }
    }
}

/// The body of a request, and its place in the memory of the agent.
async fn read_body(
    mut body: Incoming,
    size: usize,
) -> Result<(Vec<u8>, SemaphorePermit<'static>), (StatusCode, &'static str)> {
    const LARGE: (StatusCode, &str) = (
        StatusCode::PAYLOAD_TOO_LARGE,
        "the request has more than 32 MiB",
    );
    const FULL: (StatusCode, &str) = (
        StatusCode::SERVICE_UNAVAILABLE,
        "the node has too many requests at the same time",
    );
    if size > MOST_REQUEST {
        return Err(LARGE);
    }
    let mut room = ROOM.try_acquire_many(size as u32).map_err(|_| FULL)?;
    let mut out = Vec::with_capacity(size);
    while let Some(frame) = body.frame().await {
        let frame = frame.map_err(|_| (StatusCode::BAD_REQUEST, "the request was cut"))?;
        let Ok(data) = frame.into_data() else {
            continue;
        };
        if out.len() + data.len() > MOST_REQUEST {
            return Err(LARGE);
        }
        out.extend_from_slice(&data);
        if out.len() > room.num_permits() {
            let more = (out.len() - room.num_permits()) as u32;
            room.merge(ROOM.try_acquire_many(more).map_err(|_| FULL)?);
        }
    }
    Ok((out, room))
}

pub(crate) async fn pass(request: Request<Incoming>, id: String, watch: Watching) -> Reply {
    const NO_PANEL: &str = "the panel does not answer, so nobody can say if the budget has something left. Try again soon";
    let (parts, body) = request.into_parts();
    let size = parts.headers.get(CONTENT_LENGTH);
    let size = size
        .and_then(|size| size.to_str().ok()?.parse().ok())
        .unwrap_or(0);
    let read = tokio::time::timeout(Duration::from_secs(60), read_body(body, size)).await;
    let (body, room) = match read {
        Ok(Ok(read)) => read,
        Ok(Err((status, text))) => return refuse(status, "invalid_request", text, 0),
        Err(_) => {
            return refuse(
                StatusCode::REQUEST_TIMEOUT,
                "timeout",
                "the request did not come whole in a minute",
                0,
            )
        }
    };
    let asked = body.len();
    let path = parts.uri.path().to_string();
    let ask = if parts.method == Method::POST {
        match read_ask(&path, &body) {
            Ok(ask) => Some(ask),
            Err(text) => return refuse(StatusCode::BAD_REQUEST, "invalid_request", text, 0),
        }
    } else {
        None
    };
    drop(body);
    let question = json!({
        "sandboxId": id, "method": parts.method.as_str(), "path": path, "requestBytes": asked,
        "model": ask.as_ref().map_or("", |ask| &ask.model), "maxOutput": ask.as_ref().map_or(0, |ask| ask.most),
    });
    let permit = match sandbox_panel::call("StartModelCall", &question).await {
        Ok(answer) => serde_json::from_value::<Permit>(answer).unwrap_or_default(),
        Err(error) => {
            warn!(error = %format!("{error:#}"), id, "a request to a model");
            return refuse(StatusCode::SERVICE_UNAVAILABLE, "no_panel", NO_PANEL, 5);
        }
    };
    if permit.status != 200 {
        let status = u16::try_from(permit.status).ok();
        let status = status.and_then(|status| StatusCode::from_u16(status).ok());
        return refuse(
            status.unwrap_or(StatusCode::BAD_GATEWAY),
            &permit.reason,
            &permit.message,
            permit.retry_seconds,
        );
    }
    let given = parts.headers.get("traceparent");
    let given = given.and_then(|value| value.to_str().ok());
    let mut open = (!permit.call_id.is_empty())
        .then(|| sandbox_spans::begin(&id, "chat", given))
        .flatten();
    if let (Some(open), Some(ask)) = (&mut open, &ask) {
        // https://opentelemetry.io/docs/specs/semconv/gen-ai/gen-ai-spans/
        let (provider, what) = match path.as_str() {
            "/v1/messages" => ("anthropic", "chat"),
            "/v1/embeddings" => ("openai", "embeddings"),
            "/v1/completions" => ("openai", "text_completion"),
            _ => ("openai", "chat"),
        };
        open.client();
        open.rename(format!("{what} {}", ask.model));
        open.set("gen_ai.operation.name", what);
        open.set("gen_ai.provider.name", provider);
        open.set("gen_ai.request.model", ask.model.as_str());
        if ask.most > 0 {
            open.set("gen_ai.request.max_tokens", ask.most);
        }
    }
    // From here on it goes on by itself: whatever happens to the program, the use has to be told.
    let (answered, answer) = oneshot::channel();
    let query = parts
        .uri
        .query()
        .map_or(String::new(), |query| format!("?{query}"));
    let mut call = Call {
        permit,
        open,
        asked,
        added: ask.as_ref().is_some_and(|ask| ask.added),
    };
    let mut headers = parts.headers;
    clean(&mut headers);
    for name in KEYS {
        headers.remove(name);
    }
    headers.remove(HOST);
    headers.remove(CONTENT_LENGTH);
    headers.insert(ACCEPT_ENCODING, HeaderValue::from_static("identity"));
    tokio::spawn(async move {
        let (method, body) = (parts.method, ask.map(|ask| ask.body));
        call.run(method, &query, headers, body, answered, (id, watch, room))
            .await;
    });
    answer.await.unwrap_or_else(|_| {
        refuse(
            StatusCode::BAD_GATEWAY,
            "no_answer",
            "the provider does not answer",
            5,
        )
    })
}

/// What the panel says of a request. Without `Debug`: it has the key.
#[derive(Default, Deserialize)]
#[serde(default, rename_all = "camelCase")]
struct Permit {
    status: i32,
    message: String,
    reason: String,
    retry_seconds: i32,
    call_id: String,
    url: String,
    header: String,
    value: String,
}

struct Call {
    permit: Permit,
    /// Its place in the traces.
    open: Option<sandbox_spans::Open>,
    asked: usize,
    added: bool,
}

impl Call {
    async fn run(
        &mut self,
        method: Method,
        query: &str,
        headers: HeaderMap,
        body: Option<Bytes>,
        mut answered: oneshot::Sender<Reply>,
        (id, watch, room): (String, Watching, SemaphorePermit<'static>),
    ) {
        let ask = match self
            .prepare(method, query, headers, body, &id, &watch)
            .await
        {
            Ok(ask) => ask,
            Err(error) => {
                debug!(error = %format!("{error:#}"), "a request to a model");
                return self.end(502, (Count::default(), false)).await;
            }
        };
        let answer = tokio::select! {
            answer = ask.send() => answer.map_err(reqwest::Error::without_url),
            // The program went away. The provider may have worked for it.
            () = answered.closed() => return self.end(0, (Count::default(), false)).await,
        };
        drop(room);
        let mut answer = match answer {
            Ok(answer) => answer,
            Err(error) => {
                debug!(%error, "a request to a model");
                drop(answered);
                let status = if error.is_connect() { 502 } else { 0 };
                return self.end(status, (Count::default(), false)).await;
            }
        };
        let status = answer.status();
        if status == StatusCode::UNAUTHORIZED {
            // Its text can have a part of the key.
            let text = "the provider refused the key of this model. An administrator can change it in Norix, in Sandboxes > Models";
            let _ = answered.send(refuse(
                StatusCode::BAD_GATEWAY,
                "model_key_refused",
                text,
                0,
            ));
            return self.end(401, (Count::default(), false)).await;
        }
        let mut reader = if self.permit.call_id.is_empty() {
            Reader::Blind
        } else {
            Reader::of(answer.headers(), self.added)
        };
        let mut headers = std::mem::take(answer.headers_mut());
        clean(&mut headers);
        if matches!(reader, Reader::Parts(_)) {
            headers.remove(CONTENT_LENGTH);
        }
        let (to, from) = mpsc::channel::<Result<Frame<Bytes>, Failure>>(4);
        let body = StreamBody::new(futures_util::stream::unfold(from, |mut from| async move {
            from.recv().await.map(|frame| (frame, from))
        }));
        let mut passed = Response::new(BodyExt::boxed(body));
        *passed.status_mut() = status;
        *passed.headers_mut() = headers;
        let _ = answered.send(passed);
        loop {
            let chunk = tokio::select! {
                chunk = answer.chunk() => chunk,
                () = to.closed() => break,
            };
            let part = match chunk {
                Ok(Some(bytes)) => reader.read(bytes),
                Ok(None) => {
                    let rest = reader.rest();
                    if !rest.is_empty() {
                        let _ = to.send(Ok(Frame::data(rest))).await;
                    }
                    break;
                }
                Err(error) => {
                    let _ = to.send(Err(error.without_url().into())).await;
                    break;
                }
            };
            if !part.is_empty() && to.send(Ok(Frame::data(part))).await.is_err() {
                break;
            }
        }
        // The program has everything: it does not wait for the panel.
        drop(to);
        self.end(i32::from(status.as_u16()), reader.end(self.asked))
            .await;
    }

    async fn prepare(
        &self,
        method: Method,
        query: &str,
        mut headers: HeaderMap,
        body: Option<Bytes>,
        id: &str,
        watch: &Watching,
    ) -> Result<reqwest::RequestBuilder> {
        let url = reqwest::Url::parse(&format!("{}{query}", self.permit.url))?;
        let host = url.host_str().context("the address of the model")?;
        let port = url.port_or_known_default().context("its port")?;
        let size = body.as_ref().map_or(0, Bytes::len) as u64;
        watch.lock().await.called(id, host, port, size);
        let private = match host.parse::<Ipv4Addr>() {
            Ok(ip) if is_private_place(ip, port, sandbox_panel::address()).await? => Some(ip),
            _ => None,
        };
        let client = client(host, port, private).await?;
        if !self.permit.header.is_empty() {
            let name: HeaderName = self.permit.header.parse()?;
            let mut value = HeaderValue::from_str(&self.permit.value)?;
            value.set_sensitive(true);
            headers.insert(name, value);
        }
        let ask = client.request(method, url).headers(headers);
        Ok(match body {
            Some(body) => ask.body(body),
            None => ask,
        })
    }

    /// The panel has to know it, also when it does not answer now. What it does not hear in an hour, it counts as not
    /// known.
    async fn end(&mut self, status: i32, (count, known): (Count, bool)) {
        if let Some(mut open) = self.open.take() {
            if status > 0 {
                open.set("http.response.status_code", status);
            }
            open.set("norix.usage.known", known);
            if known {
                open.set("gen_ai.usage.input_tokens", count.input + count.cached);
                open.set("gen_ai.usage.cache_read.input_tokens", count.cached);
                open.set("gen_ai.usage.output_tokens", count.output);
            }
            match status {
                0 => open.fail("the program went away, or the provider did not answer"),
                200..300 => {}
                _ => open.fail(format!("the provider answered {status}")),
            }
        }
        if self.permit.call_id.is_empty() {
            return;
        }
        let body = json!({
            "callId": self.permit.call_id, "status": status, "known": known,
            "input": count.input, "cached": count.cached, "output": count.output,
        });
        for wait in [1, 5, 15, 60, 300, 900, 1800] {
            match sandbox_panel::call("EndModelCall", &body).await {
                Ok(_) => return,
                Err(error) => {
                    debug!(error = %format!("{error:#}"), "the end of a request to a model")
                }
            }
            tokio::time::sleep(Duration::from_secs(wait)).await;
        }
        warn!("the panel does not know how a request to a model ended");
    }
}

#[cfg(test)]
#[path = "sandbox_models_test.rs"]
mod tests;
