//! Agent-side web shell bridge (#196 / ADR-006).
//! WebSocket to the panel, `/api/agent/shell-ws`. Each session is a shell with its own terminal: in the
//! container of an app (`docker exec`), or on the node when that is allowed.

use std::collections::HashMap;
use std::sync::Arc;
use std::time::Duration;

use anyhow::{bail, ensure, Context, Result};
use base64::{engine::general_purpose::STANDARD as B64, Engine};
use futures_util::stream::SplitSink;
use futures_util::{SinkExt, StreamExt};
use serde::{Deserialize, Serialize};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::process::Command;
use tokio::sync::{mpsc, oneshot, Mutex};
use tokio::time::timeout;
use tokio_tungstenite::tungstenite::handshake::{client::generate_key, derive_accept_key};
use tokio_tungstenite::tungstenite::protocol::{Role, WebSocketConfig};
use tokio_tungstenite::tungstenite::Message;
use tokio_tungstenite::WebSocketStream;
use tracing::{debug, info, warn};

use crate::client::{AgentClient, NodeState};

pub(crate) type Socket = WebSocketStream<reqwest::Upgraded>;
type Sink = Arc<Mutex<SplitSink<Socket, Message>>>;

const LARGEST: usize = 128 << 20;
/// The panel sends a ping every 30 seconds: with no news in this time, the connection is lost.
pub(crate) const SILENCE: Duration = Duration::from_secs(90);

#[derive(Debug, Default, Deserialize)]
#[serde(default)]
struct InFrame {
    #[serde(rename = "type")]
    kind: String,
    data: String,
    session_id: String,
    mode: String,
    workload_id: String,
    shell: String,
    cols: u16,
    rows: u16,
}

#[derive(Debug, Default, Serialize)]
struct OutFrame<'a> {
    #[serde(rename = "type")]
    kind: &'a str,
    session_id: &'a str,
    #[serde(skip_serializing_if = "Option::is_none")]
    data: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    message: Option<String>,
}

enum Input {
    Data(Vec<u8>),
    Size(pty_process::Size),
}

/// What the bridge keeps of an open session. Dropping it closes the session.
struct Session {
    input: mpsc::Sender<Input>,
    _open: oneshot::Sender<()>,
}

/// Variable with the id of the session, to find its programs inside the container.
const MARK: &str = "NORIX_TERMINAL";

fn allowlisted_shell(requested: &str) -> Option<String> {
    let s = requested.trim();
    let path = if s.is_empty() {
        "/bin/sh".to_string()
    } else if s.starts_with('/') {
        s.to_string()
    } else {
        format!("/bin/{s}")
    };
    matches!(path.as_str(), "/bin/sh" | "/bin/bash" | "/bin/ash").then_some(path)
}

fn host_shell_enabled() -> bool {
    matches!(
        std::env::var("NORIX_NODE_HOST_SHELL")
            .unwrap_or_default()
            .to_ascii_lowercase()
            .as_str(),
        "1" | "true" | "yes" | "on"
    )
}

/// Reconnect loop — spawn from `main`.
pub async fn run_bridge(client: AgentClient, state: Arc<Mutex<NodeState>>, engine: &'static str) {
    let mut wait = Duration::from_secs(2);
    let mut last = String::new();
    loop {
        let token = state.lock().await.node_token.clone();
        match connect(&client, "shell-ws", &token).await {
            Ok(Some(socket)) => {
                info!("web terminal connected to the panel");
                last.clear();
                wait = Duration::from_secs(2);
                if let Err(error) = serve(socket, engine).await {
                    warn!(error = %format!("{error:#}"), "web terminal disconnected");
                }
            }
            Ok(None) => {
                debug!("the web terminal is off in the panel");
                wait = Duration::from_secs(30);
            }
            // The same reason only once: it tries again for as long as the agent runs.
            Err(error) => {
                let reason = format!("{error:#}");
                if reason != last {
                    warn!(error = %reason, "the web terminal cannot connect to the panel");
                    last = reason;
                }
            }
        }
        tokio::time::sleep(wait).await;
        wait = (wait * 2).min(Duration::from_secs(60));
    }
}

/// `None` when the panel has it off, or is older than this agent.
pub(crate) async fn connect(
    client: &AgentClient,
    path: &str,
    token: &str,
) -> Result<Option<Socket>> {
    let key = generate_key();
    let response = client.open_socket(path, token, &key).await?;
    match response.status().as_u16() {
        101 => {}
        404 | 412 => return Ok(None),
        status => {
            let body = response.text().await.unwrap_or_default();
            bail!(
                "the panel answered {status}: {}",
                body.lines().next().unwrap_or_default()
            );
        }
    }
    let accept = response.headers().get("sec-websocket-accept");
    ensure!(
        accept
            .is_some_and(|value| value.as_bytes() == derive_accept_key(key.as_bytes()).as_bytes()),
        "the answer is not from a WebSocket: is there a proxy that does not let them through?"
    );
    let stream = response.upgrade().await.context("open the WebSocket")?;
    // The list of the sandboxes of a node comes in one message, and it can be large.
    let config = WebSocketConfig::default()
        .max_message_size(Some(LARGEST))
        .max_frame_size(Some(LARGEST));
    Ok(Some(
        WebSocketStream::from_raw_socket(stream, Role::Client, Some(config)).await,
    ))
}

/// Returns when the connection ends. Its sessions end with it.
async fn serve(socket: Socket, engine: &'static str) -> Result<()> {
    let (sink, mut incoming) = socket.split();
    let sink = Arc::new(Mutex::new(sink));
    let mut sessions: HashMap<String, Session> = HashMap::new();
    while let Some(message) = timeout(SILENCE, incoming.next())
        .await
        .context("the panel does not answer")?
    {
        let text = match message.context("read")? {
            Message::Text(text) => text,
            Message::Close(_) => break,
            Message::Ping(_) => {
                // The library has the answer ready, and sends it with the next write.
                sink.lock().await.flush().await.context("write")?;
                continue;
            }
            _ => continue,
        };
        let Ok(frame) = serde_json::from_str::<InFrame>(&text) else {
            continue;
        };
        match frame.kind.as_str() {
            "session" => {
                sessions.retain(|_, session| !session.input.is_closed());
                let (input, keys) = mpsc::channel(1024);
                let (_open, closed) = oneshot::channel();
                sessions.insert(frame.session_id.clone(), Session { input, _open });
                let sink = Arc::clone(&sink);
                tokio::spawn(async move {
                    let (kind, message) =
                        match run_session(&sink, &frame, keys, closed, engine).await {
                            Ok(code) => ("exit", format!("exit {code}")),
                            Err(error) => ("error", format!("{error:#}")),
                        };
                    send(&sink, kind, &frame.session_id, None, Some(message)).await;
                });
            }
            "close" => drop(sessions.remove(&frame.session_id)),
            "stdin" | "resize" => {
                let input = if frame.kind == "resize" {
                    Input::Size(size(&frame))
                } else {
                    Input::Data(B64.decode(&frame.data).unwrap_or_default())
                };
                if let Some(session) = sessions.get(&frame.session_id) {
                    // Full: the program does not read. To wait would stop the other sessions.
                    let _ = session.input.try_send(input);
                }
            }
            _ => {}
        }
    }
    Ok(())
}

fn size(frame: &InFrame) -> pty_process::Size {
    pty_process::Size::new(frame.rows.max(1), frame.cols.max(1))
}

async fn send(sink: &Sink, kind: &str, id: &str, data: Option<&[u8]>, message: Option<String>) {
    let frame = OutFrame {
        kind,
        session_id: id,
        data: data.map(|bytes| B64.encode(bytes)),
        message,
    };
    if let Ok(text) = serde_json::to_string(&frame) {
        let _ = sink.lock().await.send(Message::Text(text.into())).await;
    }
}

/// The newest container of the app that is running here. Its name has the id of the replica.
async fn running_container(engine: &str, workload_id: &str) -> Result<String> {
    let label = format!("label=norix.workload_id={workload_id}");
    let output = Command::new(engine)
        // Not one of a stack: its image could have the label of another app.
        .args(["ps", "--filter", &label, "--filter", "status=running"])
        .args([
            "--format",
            "{{if not (.Label \"norix.stack_id\")}}{{.ID}}{{end}}",
        ])
        .output()
        .await
        .context("look for the container of the app")?;
    let ids = String::from_utf8_lossy(&output.stdout);
    let newest = ids.split_whitespace().next();
    Ok(newest
        .context("the app is not running on this node")?
        .into())
}

/// Runs the shell until it ends, or until the panel closes the session. Returns its exit code.
async fn run_session(
    sink: &Sink,
    frame: &InFrame,
    mut keys: mpsc::Receiver<Input>,
    closed: oneshot::Receiver<()>,
    engine: &'static str,
) -> Result<i32> {
    let id = &frame.session_id;
    let shell = allowlisted_shell(&frame.shell).context("this shell is not allowed")?;
    let container = if frame.mode == "host" {
        ensure!(
            host_shell_enabled(),
            "the terminal of the node is off: set NORIX_NODE_HOST_SHELL=1 on the node"
        );
        None
    } else {
        ensure!(!frame.workload_id.is_empty(), "the app is missing");
        Some(running_container(engine, &frame.workload_id).await?)
    };
    // Without a language, bash does not take accents.
    let start = format!("LANG=${{LANG:-C.UTF-8}} exec {shell} -i");
    let command = match &container {
        Some(container) => pty_process::Command::new(engine)
            .args(["exec", "-it", "-e", "TERM=xterm-256color", "-e"])
            .arg(format!("{MARK}={id}"))
            .args([container.as_str(), &shell, "-c", &start]),
        None => pty_process::Command::new(&shell)
            .env("TERM", "xterm-256color")
            .args(["-c", &start]),
    };

    let (pty, pts) = pty_process::open().context("open a terminal")?;
    pty.resize(size(frame)).context("size of the terminal")?;
    let mut child = command
        .kill_on_drop(true)
        .spawn(pts)
        .context("start the shell")?;
    let (mut output, mut input) = pty.into_split();
    send(sink, "ready", id, None, None).await;

    let write = async {
        while let Some(event) = keys.recv().await {
            let _ = match event {
                Input::Data(bytes) => input.write_all(&bytes).await,
                Input::Size(size) => input.resize(size).map_err(std::io::Error::other),
            };
        }
        // The session was closed.
    };
    let read = async {
        let mut buffer = [0u8; 8192];
        while let Ok(count @ 1..) = output.read(&mut buffer).await {
            send(sink, "stdout", id, Some(&buffer[..count]), None).await;
        }
    };
    let ended = async {
        tokio::pin!(read);
        tokio::select! {
            () = &mut read => {}
            // Something in the background can keep the terminal open.
            _ = child.wait() => { let _ = timeout(Duration::from_secs(1), &mut read).await; }
        }
        child.wait().await
    };
    tokio::select! {
        status = ended => return Ok(status.context("wait for the shell")?.code().unwrap_or(-1)),
        () = write => {}
        _ = closed => {}
    }

    // Docker does not end what it started with `exec` when its client goes away.
    if let Some(container) = &container {
        let hang_up = format!(
            "for p in /proc/[0-9]*; do grep -qs {MARK}={id} $p/environ && kill -HUP ${{p#/proc/}}; done"
        );
        let mut kill = Command::new(engine);
        kill.args(["exec", container, "/bin/sh", "-c", &hang_up])
            .kill_on_drop(true);
        let _ = timeout(Duration::from_secs(10), kill.output()).await;
    }
    // This hangs up a shell of the node.
    drop((output, input));
    let _ = timeout(Duration::from_secs(2), child.wait()).await;
    Ok(-1)
}

#[cfg(test)]
mod tests {
    use super::*;
    use tokio::net::TcpListener;
    use tokio_tungstenite::accept_hdr_async;
    use tokio_tungstenite::tungstenite::handshake::server::{Request, Response};

    async fn listen() -> (TcpListener, AgentClient) {
        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let url = format!("http://{}/api", listener.local_addr().unwrap());
        (listener, AgentClient::new(url).unwrap())
    }

    /// #698: a panel that is only a WebSocket server opens two shells of the node.
    #[tokio::test]
    async fn two_shells_with_their_own_terminal() {
        std::env::set_var("NORIX_NODE_HOST_SHELL", "1");
        let (listener, client) = listen().await;
        let panel = tokio::spawn(async move {
            let (stream, _) = listener.accept().await.unwrap();
            #[allow(clippy::result_large_err)]
            let check = |request: &Request, response: Response| {
                assert_eq!(request.uri().path(), "/api/agent/shell-ws");
                assert_eq!(request.headers()["authorization"], "Bearer secret");
                Ok(response)
            };
            let mut socket = accept_hdr_async(stream, check).await.unwrap();
            let say = |value: serde_json::Value| Message::Text(value.to_string().into());
            for (id, rows) in [("a", 30), ("b", 40)] {
                let start = serde_json::json!({"type": "session", "session_id": id, "mode": "host", "cols": 90, "rows": rows});
                socket.send(say(start)).await.unwrap();
            }
            let keys = B64.encode("printf '<áé%s>' \"$(stty size)\"; sleep 4343\r");
            for id in ["a", "b"] {
                let input = serde_json::json!({"type": "stdin", "session_id": id, "data": keys});
                socket.send(say(input)).await.unwrap();
            }
            let mut seen: HashMap<String, Vec<u8>> = HashMap::new();
            let mut ended = Vec::new();
            while ended.len() < 2 {
                let Message::Text(text) = socket.next().await.unwrap().unwrap() else {
                    continue;
                };
                let frame: InFrame = serde_json::from_str(&text).unwrap();
                match frame.kind.as_str() {
                    "stdout" => {
                        let output = seen.entry(frame.session_id.clone()).or_default();
                        output.extend(B64.decode(&frame.data).unwrap());
                        let rows = if frame.session_id == "a" { 30 } else { 40 };
                        if String::from_utf8_lossy(output).contains(&format!("<áé{rows} 90>")) {
                            // It ends although the program is still running.
                            let end = serde_json::json!({"type": "close", "session_id": frame.session_id});
                            socket.send(say(end)).await.unwrap();
                        }
                    }
                    "exit" => ended.push(frame.session_id),
                    kind => assert_eq!(kind, "ready"),
                }
            }
        });
        let socket = connect(&client, "shell-ws", "secret")
            .await
            .unwrap()
            .unwrap();
        let bridge = tokio::spawn(serve(socket, "docker"));
        timeout(Duration::from_secs(20), panel)
            .await
            .unwrap()
            .unwrap();
        let _ = timeout(Duration::from_secs(5), bridge).await.unwrap();
    }

    #[tokio::test]
    async fn says_why_it_cannot_connect() {
        for (answer, reason) in [
            ("412 Precondition Failed", None),
            (
                "401 Unauthorized",
                Some("the panel answered 401: bad token"),
            ),
        ] {
            let (listener, client) = listen().await;
            tokio::spawn(async move {
                let (mut stream, _) = listener.accept().await.unwrap();
                let _ = stream.read(&mut [0u8; 4096]).await;
                let answer = format!("HTTP/1.1 {answer}\r\nContent-Length: 9\r\n\r\nbad token");
                stream.write_all(answer.as_bytes()).await.unwrap();
            });
            match (connect(&client, "shell-ws", "secret").await, reason) {
                (Ok(None), None) => {}
                (Err(error), Some(reason)) => assert_eq!(format!("{error:#}"), reason),
                (other, _) => panic!("{answer}: {:?}", other.map(|socket| socket.is_some())),
            }
        }
    }
}
