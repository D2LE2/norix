//! Calls to an API with a key that the sandbox never has (#435). Its programs ask `http://<host>.norix:4180`, the node
//! adds the key and asks the real one with HTTPS. The key is only in the memory of the agent, so nothing that runs
//! inside can read it, and neither can a copy of the sandbox.
//!
//! It does not open the HTTPS of the programs, so no certificate of Norix has to be trusted inside. The step without
//! encryption does not leave the server.

use std::collections::HashMap;
use std::net::{IpAddr, Ipv4Addr, SocketAddr};
use std::sync::Arc;
use std::time::Duration;

use anyhow::{Context, Result};
use bytes::Bytes;
use http_body_util::{combinators::BoxBody, BodyExt, Full};
use hyper::body::{Body, Incoming};
use hyper::header::{HeaderMap, HeaderName, HeaderValue, CONTENT_LENGTH, HOST};
use hyper::service::service_fn;
use hyper::{Request, Response, StatusCode};
use hyper_util::rt::TokioIo;
use serde::Deserialize;
use tokio::net::TcpListener;
use tokio::sync::Semaphore;
use tracing::debug;

use crate::sandbox_models;
use crate::sandbox_net::{Members, Watching};
use crate::sandbox_panel::{self, Answer};
use crate::sandbox_spans;

pub(crate) const PORT: u16 = 4180;
/// What goes after the name of the API.
pub(crate) const ENDING: &str = ".norix";
/// At the same time, for all the sandboxes and for one.
const MOST: usize = 1024;
const MOST_OF_ONE: usize = 64;

pub(crate) type Failure = Box<dyn std::error::Error + Send + Sync>;
pub(crate) type Reply = Response<BoxBody<Bytes, Failure>>;

#[derive(Clone, PartialEq, Deserialize, Default)]
#[serde(default)]
pub(crate) struct Credential {
    /// `api.example.com`, and with `http://` or a port when it is not HTTPS in the usual one.
    pub host: String,
    pub header: String,
    pub value: String,
    /// `GET /v1/models`, `POST /v1/chat/*`, `* /v1/*`. Empty: everything.
    pub allow: Vec<String>,
    /// A person has to say yes, and the panel knows if somebody did (#490).
    pub hold: bool,
}

/// Without its value: it is a secret.
impl std::fmt::Debug for Credential {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "Credential({} {})", self.host, self.header)
    }
}

impl Credential {
    fn target(&self) -> (&str, &str, u16) {
        let (scheme, rest) = self.host.split_once("://").unwrap_or(("https", &self.host));
        let usual = if scheme == "http" { 80 } else { 443 };
        match rest.rsplit_once(':') {
            Some((name, port)) => (scheme, name, port.parse().unwrap_or(usual)),
            None => (scheme, rest, usual),
        }
    }

    /// If a name that a program asks for is the one of this API.
    pub(crate) fn is(&self, name: &str) -> bool {
        name.strip_suffix(ENDING)
            .is_some_and(|name| name.eq_ignore_ascii_case(self.target().1))
    }

    fn allows(&self, method: &str, path: &str) -> bool {
        // The answer to a TRACE has the call inside, with the key.
        if ["TRACE", "TRACK", "CONNECT"]
            .iter()
            .any(|bad| bad.eq_ignore_ascii_case(method))
        {
            return false;
        }
        if self.allow.is_empty() {
            return true;
        }
        // The server could read these ones as another path.
        let lower = path.to_ascii_lowercase();
        if ["..", "//", "%2e", "%2f", "%5c", "\\"]
            .iter()
            .any(|bad| lower.contains(bad))
        {
            return false;
        }
        self.allow.iter().any(|rule| {
            let (way, pattern) = rule.split_once(' ').unwrap_or(("*", rule));
            (way == "*" || way.eq_ignore_ascii_case(method))
                && match pattern.strip_suffix('*') {
                    Some(start) => path.starts_with(start),
                    None => path == pattern,
                }
        })
    }
}

fn say(status: StatusCode, text: &str) -> Reply {
    let body = Full::new(Bytes::from(format!("norix: {text}\n")));
    let mut answer = Response::new(body.map_err(|never| match never {}).boxed());
    *answer.status_mut() = status;
    answer
}

/// Only for one connection, and not for the next one.
pub(crate) fn clean(headers: &mut HeaderMap) {
    let named: Vec<HeaderName> = headers
        .get_all("connection")
        .iter()
        .filter_map(|value| value.to_str().ok())
        .flat_map(|value| value.split(','))
        .filter_map(|name| name.trim().parse().ok())
        .collect();
    let known = [
        "connection",
        "keep-alive",
        "proxy-authenticate",
        "proxy-authorization",
        "proxy-connection",
        "te",
        "trailer",
        "transfer-encoding",
        "upgrade",
    ];
    for name in named.iter().map(HeaderName::as_str).chain(known) {
        headers.remove(name);
    }
}

pub(crate) async fn listen(gateway: Ipv4Addr) -> Result<TcpListener> {
    TcpListener::bind((gateway, PORT)).await.with_context(|| {
        format!("the port {PORT} of {gateway}, for the credentials of the sandboxes")
    })
}

pub(crate) async fn serve(listener: TcpListener, members: Members, watch: Watching) {
    let all = Arc::new(Semaphore::new(MOST));
    // Also the ones that say nothing: one sandbox must not take the place of the others.
    let open: Arc<std::sync::Mutex<HashMap<IpAddr, Arc<Semaphore>>>> = Arc::default();
    loop {
        let Ok((stream, from)) = listener.accept().await else {
            tokio::time::sleep(Duration::from_millis(50)).await;
            continue;
        };
        let mine = {
            let mut open = open.lock().unwrap_or_else(|error| error.into_inner());
            open.retain(|_, one| one.available_permits() < MOST_OF_ONE);
            let new = || Arc::new(Semaphore::new(MOST_OF_ONE));
            Arc::clone(open.entry(from.ip()).or_insert_with(new)).try_acquire_owned()
        };
        let (Ok(slot), Ok(mine)) = (Arc::clone(&all).try_acquire_owned(), mine) else {
            continue;
        };
        let (members, watch) = (Arc::clone(&members), Arc::clone(&watch));
        tokio::spawn(async move {
            let _slots = (slot, mine);
            let handle = |request| {
                let (members, watch) = (Arc::clone(&members), Arc::clone(&watch));
                async move {
                    Ok::<_, std::convert::Infallible>(
                        pass(request, from.ip(), members, watch).await,
                    )
                }
            };
            let done = hyper::server::conn::http1::Builder::new()
                .timer(hyper_util::rt::TokioTimer::new())
                .header_read_timeout(Duration::from_secs(30))
                .serve_connection(TokioIo::new(stream), service_fn(handle))
                .await;
            if let Err(error) = done {
                debug!(%error, "a call with a credential");
            }
        });
    }
}

async fn pass(
    request: Request<Incoming>,
    from: IpAddr,
    members: Members,
    watch: Watching,
) -> Reply {
    let host = request
        .headers()
        .get(HOST)
        .and_then(|host| host.to_str().ok());
    let name = host
        .unwrap_or_default()
        .split(':')
        .next()
        .unwrap_or_default()
        .to_string();
    let found = {
        let members = members.lock().await;
        let mut all = members.iter();
        let mine = all.find(|(_, member)| IpAddr::V4(member.ip) == from);
        if let Some((id, _)) = mine.filter(|(_, member)| member.model && sandbox_models::is(&name))
        {
            let id = id.clone();
            drop(members);
            return sandbox_models::pass(request, id, watch).await;
        }
        mine.and_then(|(id, member)| {
            let credential = member.credentials.iter().find(|it| it.is(&name))?;
            Some((id.clone(), credential.clone(), Arc::clone(&member.calls)))
        })
    };
    let Some((id, credential, calls)) = found else {
        return say(
            StatusCode::FORBIDDEN,
            "this sandbox has no credential for this address",
        );
    };
    let Ok(_one) = calls.try_acquire_owned() else {
        return say(
            StatusCode::TOO_MANY_REQUESTS,
            "too many calls at the same time",
        );
    };
    let (scheme, target, port) = credential.target();
    let path = request
        .uri()
        .path_and_query()
        .map_or("/", |path| path.as_str());
    if !credential.allows(request.method().as_str(), request.uri().path()) {
        watch.lock().await.refused(&id, target);
        return say(
            StatusCode::FORBIDDEN,
            "the credential of this sandbox is not for this method and path",
        );
    }
    if credential.hold {
        let detail = format!("{} {}", request.method(), request.uri().path());
        let text = match sandbox_panel::ask(&id, "credential", target, &detail).await {
            Answer::Yes => "",
            Answer::No => "APPROVAL_DENIED: a person said no to this key",
            Answer::Late => "APPROVAL_EXPIRED: nobody accepted the use of this key",
        };
        if !text.is_empty() {
            watch.lock().await.refused(&id, target);
            return say(StatusCode::FORBIDDEN, text);
        }
    }
    let size = request.body().size_hint().lower();
    watch.lock().await.called(&id, target, port, size);
    let url = format!("{scheme}://{target}:{port}{path}");
    let given = request.headers().get("traceparent");
    let given = given.and_then(|value| value.to_str().ok());
    let mut open = sandbox_spans::begin(&id, "egress.request", given);
    if let Some(open) = &mut open {
        open.client();
        open.set("server.address", target);
        open.set("server.port", port);
        open.set("http.request.method", request.method().as_str());
        open.set("norix.egress.allowed", true);
        open.fail("it does not answer"); // Until it does.
    }
    match call(request, &credential, &url).await {
        Ok(answer) => {
            if let Some(open) = &mut open {
                open.fail("");
                open.set("http.response.status_code", answer.status().as_u16());
            }
            answer
        }
        Err(error) => {
            debug!(error = %format!("{error:#}"), target, "a call with a credential");
            say(
                StatusCode::BAD_GATEWAY,
                &format!("{target} does not answer"),
            )
        }
    }
}

/// Its public address too: from here, a call to it does not pass through the firewall.
fn is_of_this_server(ip: std::net::Ipv4Addr) -> bool {
    std::net::UdpSocket::bind((ip, 0)).is_ok()
}

/// A client that only goes to the public addresses of a name, or to `private` and nowhere else.
pub(crate) async fn client(
    target: &str,
    port: u16,
    private: Option<Ipv4Addr>,
) -> Result<reqwest::Client> {
    // The same servers as the sandboxes. A name of the internet cannot be an address of this network.
    let found = crate::sandbox_net::find(target).await;
    let public: Vec<SocketAddr> = found
        .into_iter()
        .filter(|ip| {
            (!crate::sandbox_net::is_private(*ip) || private == Some(*ip))
                && !is_of_this_server(*ip)
        })
        .map(|ip| SocketAddr::from((ip, port)))
        .collect();
    anyhow::ensure!(!public.is_empty(), "it has no public address");
    Ok(reqwest::Client::builder()
        .no_proxy()
        .redirect(reqwest::redirect::Policy::none())
        .connect_timeout(Duration::from_secs(20))
        .read_timeout(Duration::from_secs(600))
        .resolve_to_addrs(target, &public)
        .build()?)
}

async fn call(request: Request<Incoming>, credential: &Credential, url: &str) -> Result<Reply> {
    let (_, target, port) = credential.target();
    let client = client(target, port, None).await?;
    let (parts, body) = request.into_parts();
    let mut headers = parts.headers;
    clean(&mut headers);
    headers.remove(HOST);
    let name: HeaderName = credential.header.parse()?;
    let mut value = HeaderValue::from_str(&credential.value)?;
    value.set_sensitive(true);
    headers.insert(name, value);
    let mut ask = client.request(parts.method, url);
    if headers.contains_key(CONTENT_LENGTH) || !body.is_end_stream() {
        ask = ask.body(reqwest::Body::wrap(body));
    }
    let answer = ask
        .headers(headers)
        .send()
        .await
        .map_err(|error| error.without_url())?;
    let answer: Response<reqwest::Body> = answer.into();
    let (mut parts, body) = answer.into_parts();
    clean(&mut parts.headers);
    parts.version = hyper::Version::HTTP_11;
    Ok(Response::from_parts(
        parts,
        body.map_err(Failure::from).boxed(),
    ))
}

pub(crate) fn calls() -> Arc<Semaphore> {
    Arc::new(Semaphore::new(MOST_OF_ONE))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_credential_is_for_its_host_and_its_paths() {
        let one = |host: &str, allow: &[&str]| Credential {
            host: host.into(),
            allow: allow.iter().map(|text| text.to_string()).collect(),
            ..Credential::default()
        };
        assert_eq!(
            one("api.example.com", &[]).target(),
            ("https", "api.example.com", 443)
        );
        assert_eq!(
            one("http://a.test:8080", &[]).target(),
            ("http", "a.test", 8080)
        );
        let api = one(
            "api.example.com",
            &["GET /v1/models", "post /v1/chat/*", "* /open"],
        );
        assert!(api.is("api.example.com.norix") && api.is("API.example.com.norix"));
        assert!(!api.is("api.example.com") && !api.is("x.api.example.com.norix"));
        for (method, path, good) in [
            ("GET", "/v1/models", true),
            ("POST", "/v1/models", false),
            ("GET", "/v1/models/x", false),
            ("POST", "/v1/chat/completions", true),
            ("POST", "/v1/chat/../models", false),
            ("POST", "/v1/chat/%2E%2e/keys", false),
            ("POST", "/v1/chat//x", false),
            ("DELETE", "/open", true),
            ("DELETE", "/", false),
        ] {
            assert_eq!(api.allows(method, path), good, "{method} {path}");
        }
        assert!(one("a.test", &[]).allows("DELETE", "/any/../thing"));
        assert!(
            !one("a.test", &[]).allows("TRACE", "/")
                && !one("a.test", &["* /*"]).allows("trace", "/")
        );
        assert!(is_of_this_server([127, 0, 0, 1].into()));
        assert!(!is_of_this_server([192, 0, 2, 1].into()));
        let secret = Credential {
            value: "sk-1".into(),
            ..one("a.test", &[])
        };
        assert!(!format!("{secret:?}").contains("sk-1"));
    }

    #[test]
    fn the_headers_of_one_connection_stay_there() {
        let mut headers = HeaderMap::new();
        headers.insert("connection", HeaderValue::from_static("close, X-Mine"));
        headers.insert("x-mine", HeaderValue::from_static("1"));
        headers.insert("transfer-encoding", HeaderValue::from_static("chunked"));
        headers.insert("accept", HeaderValue::from_static("*/*"));
        clean(&mut headers);
        assert_eq!(headers.len(), 1);
    }
}
