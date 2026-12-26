//! Agent-side web shell bridge (#196 / ADR-006).
//! WebSocket to CP `/api/agent/shell-ws` → allowlisted `docker exec` or host shell.

use std::collections::HashMap;
use std::process::Stdio;
use std::sync::Arc;

use anyhow::{Context, Result};
use base64::{engine::general_purpose::STANDARD as B64, Engine};
use futures_util::{SinkExt, StreamExt};
use serde::{Deserialize, Serialize};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::process::{ChildStdin, Command};
use tokio::sync::Mutex;
use tokio_tungstenite::tungstenite::http::Request;
use tokio_tungstenite::tungstenite::Message;
use tokio_tungstenite::{connect_async, MaybeTlsStream, WebSocketStream};
use tracing::{info, warn};

use crate::client::NodeState;
use crate::runtime;

type WsStream = WebSocketStream<MaybeTlsStream<tokio::net::TcpStream>>;

#[derive(Debug, Deserialize)]
struct InFrame {
    #[serde(rename = "type")]
    kind: String,
    #[serde(default)]
    data: String,
    #[serde(default)]
    session_id: String,
    #[serde(default)]
    mode: String,
    #[serde(default)]
    workload_id: String,
    #[serde(default)]
    shell: String,
}

#[derive(Debug, Serialize)]
struct OutFrame<'a> {
    #[serde(rename = "type")]
    kind: &'a str,
    #[serde(skip_serializing_if = "Option::is_none")]
    data: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    message: Option<&'a str>,
    #[serde(skip_serializing_if = "Option::is_none")]
    session_id: Option<&'a str>,
}

fn ws_url(control_plane_url: &str) -> String {
    let base = control_plane_url.trim_end_matches('/');
    if let Some(rest) = base.strip_prefix("https://") {
        format!("wss://{rest}/api/agent/shell-ws")
    } else if let Some(rest) = base.strip_prefix("http://") {
        format!("ws://{rest}/api/agent/shell-ws")
    } else {
        format!("{base}/api/agent/shell-ws")
    }
}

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
pub async fn run_bridge(
    control_plane_url: String,
    state: Arc<Mutex<NodeState>>,
    engine: &'static str,
) {
    let mut backoff = std::time::Duration::from_secs(2);
    let max_backoff = std::time::Duration::from_secs(60);
    loop {
        let token = { state.lock().await.node_token.clone() };
        match bridge_once(&control_plane_url, &token, engine).await {
            Ok(()) => backoff = std::time::Duration::from_secs(2),
            Err(err) => {
                let msg = format!("{err:#}");
                // Feature off / not routed: stay quiet (operator enables NORIX_WEB_SHELL=1).
                let quiet = msg.contains("412")
                    || msg.contains("Precondition")
                    || msg.contains("disabled")
                    || msg.contains("404")
                    || msg.contains("403")
                    || msg.contains("connect shell ws");
                if quiet {
                    tracing::debug!(%err, "shell bridge unavailable; backing off");
                    backoff = std::time::Duration::from_secs(30);
                } else {
                    warn!(%err, "shell bridge disconnected");
                }
            }
        }
        tokio::time::sleep(backoff).await;
        backoff = (backoff * 2).min(max_backoff);
    }
}

async fn bridge_once(control_plane_url: &str, token: &str, engine: &'static str) -> Result<()> {
    let url = ws_url(control_plane_url);
    let req = Request::builder()
        .uri(&url)
        .header("Authorization", format!("Bearer {token}"))
        .body(())
        .context("build shell ws request")?;
    let (ws, _) = connect_async(req).await.context("connect shell ws")?;
    info!("shell bridge connected");
    let (write_half, mut read_half) = ws.split();
    let write = Arc::new(Mutex::new(write_half));
    let stdins: Arc<Mutex<HashMap<String, ChildStdin>>> = Arc::new(Mutex::new(HashMap::new()));

    while let Some(msg) = read_half.next().await {
        let msg = msg.context("read shell ws")?;
        let text = match msg {
            Message::Text(t) => t.to_string(),
            Message::Binary(b) => String::from_utf8_lossy(&b).to_string(),
            Message::Ping(p) => {
                let mut w = write.lock().await;
                let _ = w.send(Message::Pong(p)).await;
                continue;
            }
            Message::Close(_) => break,
            _ => continue,
        };
        let frame: InFrame = match serde_json::from_str(&text) {
            Ok(f) => f,
            Err(_) => continue,
        };
        match frame.kind.as_str() {
            "session" => {
                let write_c = Arc::clone(&write);
                let stdins_c = Arc::clone(&stdins);
                tokio::spawn(async move {
                    if let Err(err) = run_session(write_c, stdins_c, frame, engine).await {
                        warn!(%err, "shell session failed");
                    }
                });
            }
            "stdin" => {
                if let Ok(bytes) = B64.decode(frame.data.as_bytes()) {
                    let mut map = stdins.lock().await;
                    let stdin = if !frame.session_id.is_empty() {
                        map.get_mut(&frame.session_id)
                    } else {
                        map.values_mut().next()
                    };
                    if let Some(stdin) = stdin {
                        let _ = stdin.write_all(&bytes).await;
                        let _ = stdin.flush().await;
                    }
                }
            }
            "resize" | "pong" => {}
            _ => {}
        }
    }
    Ok(())
}

async fn send_out(
    write: &Arc<Mutex<futures_util::stream::SplitSink<WsStream, Message>>>,
    frame: OutFrame<'_>,
) {
    if let Ok(payload) = serde_json::to_string(&frame) {
        let mut w = write.lock().await;
        let _ = w.send(Message::Text(payload.into())).await;
    }
}

async fn run_session(
    write: Arc<Mutex<futures_util::stream::SplitSink<WsStream, Message>>>,
    stdins: Arc<Mutex<HashMap<String, ChildStdin>>>,
    frame: InFrame,
    engine: &'static str,
) -> Result<()> {
    let session_id = frame.session_id.clone();
    let shell = allowlisted_shell(&frame.shell).context("shell not allowlisted")?;
    let mode = if frame.mode.is_empty() {
        "workload"
    } else {
        frame.mode.as_str()
    };

    let mut cmd = if mode == "host" {
        if !host_shell_enabled() {
            anyhow::bail!("host shell disabled on agent (NORIX_NODE_HOST_SHELL)");
        }
        let mut c = Command::new(&shell);
        c.arg("-i");
        c
    } else {
        let wl = frame.workload_id.trim();
        if wl.is_empty() {
            anyhow::bail!("workload_id required");
        }
        let cname = runtime::container_name_for_shell(wl);
        let mut c = Command::new(engine);
        c.args(["exec", "-i", &cname, &shell, "-i"]);
        c
    };
    cmd.stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .kill_on_drop(true);

    let mut child = match cmd.spawn() {
        Ok(c) => c,
        Err(err) => {
            send_out(
                &write,
                OutFrame {
                    kind: "error",
                    data: None,
                    message: Some(&format!("spawn: {err}")),
                    session_id: Some(&session_id),
                },
            )
            .await;
            return Err(err.into());
        }
    };

    let stdin = child.stdin.take().context("stdin")?;
    let mut stdout = child.stdout.take().context("stdout")?;
    let mut stderr = child.stderr.take().context("stderr")?;
    stdins.lock().await.insert(session_id.clone(), stdin);

    send_out(
        &write,
        OutFrame {
            kind: "ready",
            data: None,
            message: None,
            session_id: Some(&session_id),
        },
    )
    .await;

    let w_out = Arc::clone(&write);
    let sid = session_id.clone();
    let out_task = tokio::spawn(async move {
        let mut buf = [0u8; 4096];
        loop {
            match stdout.read(&mut buf).await {
                Ok(0) => break,
                Ok(n) => {
                    send_out(
                        &w_out,
                        OutFrame {
                            kind: "stdout",
                            data: Some(B64.encode(&buf[..n])),
                            message: None,
                            session_id: Some(&sid),
                        },
                    )
                    .await;
                }
                Err(_) => break,
            }
        }
    });
    let w_err = Arc::clone(&write);
    let sid_e = session_id.clone();
    let err_task = tokio::spawn(async move {
        let mut buf = [0u8; 4096];
        loop {
            match stderr.read(&mut buf).await {
                Ok(0) => break,
                Ok(n) => {
                    send_out(
                        &w_err,
                        OutFrame {
                            kind: "stderr",
                            data: Some(B64.encode(&buf[..n])),
                            message: None,
                            session_id: Some(&sid_e),
                        },
                    )
                    .await;
                }
                Err(_) => break,
            }
        }
    });

    let status = child.wait().await;
    out_task.abort();
    err_task.abort();
    stdins.lock().await.remove(&session_id);

    let msg = match status {
        Ok(s) => format!("exit {}", s.code().unwrap_or(-1)),
        Err(e) => format!("wait: {e}"),
    };
    send_out(
        &write,
        OutFrame {
            kind: "exit",
            data: None,
            message: Some(&msg),
            session_id: Some(&session_id),
        },
    )
    .await;
    Ok(())
}
