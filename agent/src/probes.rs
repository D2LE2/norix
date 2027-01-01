use anyhow::{bail, Context, Result};
use serde::{Deserialize, Serialize};
use serde_json::json;
use std::time::{Duration, Instant};
use tokio::net::TcpStream;
use tokio::time::timeout;

use crate::client::DesiredWorkload;
use crate::runtime::{CommandRunner, Runtime};

#[derive(Debug, Clone, Deserialize, Serialize, Default)]
pub struct ProbeConfig {
    #[serde(default)]
    pub r#type: String,
    #[serde(default)]
    pub path: String,
    #[serde(default)]
    pub port: i32,
    #[serde(default)]
    pub command: Vec<String>,
    #[serde(default)]
    pub initial_delay_seconds: i32,
    #[serde(default)]
    pub period_seconds: i32,
    #[serde(default)]
    pub timeout_seconds: i32,
    #[serde(default)]
    pub failure_threshold: i32,
}

#[derive(Debug, Clone, Deserialize, Serialize, Default)]
pub struct ProbeSpec {
    #[serde(default)]
    pub readiness: ProbeConfig,
    #[serde(default)]
    pub liveness: ProbeConfig,
}

#[derive(Debug, Clone, Serialize, Default)]
pub struct ProbeStatus {
    pub readiness: String,
    pub liveness: String,
    pub message: String,
}

/// Fails with a configuration that it does not understand: guessing would say that an application is
/// fine, or restart it, without a reason (#373).
pub fn parse_probe_spec(raw: &str) -> Result<ProbeSpec> {
    let raw = raw.trim();
    if raw.is_empty() || raw == "{}" {
        return Ok(ProbeSpec {
            readiness: ProbeConfig {
                r#type: "http".into(),
                path: "/".into(),
                period_seconds: 10,
                timeout_seconds: 3,
                failure_threshold: 3,
                ..Default::default()
            },
            liveness: ProbeConfig {
                r#type: "none".into(),
                ..Default::default()
            },
        });
    }
    let spec: ProbeSpec =
        serde_json::from_str(raw).context("the health check configuration is not valid")?;
    for probe in [&spec.readiness, &spec.liveness] {
        if !probe.is_off() && !["http", "tcp", "exec"].contains(&probe.kind().as_str()) {
            bail!("the health check type {:?} does not exist", probe.r#type);
        }
    }
    Ok(spec)
}

impl ProbeConfig {
    fn kind(&self) -> String {
        self.r#type.trim().to_ascii_lowercase()
    }
    pub fn is_off(&self) -> bool {
        matches!(self.kind().as_str(), "" | "none" | "off")
    }
}

pub fn probe_spec(desired: &DesiredWorkload) -> Result<ProbeSpec> {
    if !desired.probe_spec_json.trim().is_empty() {
        return parse_probe_spec(&desired.probe_spec_json);
    }
    let path = desired.readiness_path.clone();
    Ok(ProbeSpec {
        readiness: ProbeConfig {
            r#type: if path.is_empty() { "tcp" } else { "http" }.into(),
            path,
            ..Default::default()
        },
        ..Default::default()
    })
}

/// What the agent remembers of the liveness of one container.
#[derive(Debug)]
pub struct Liveness {
    seen: Instant,
    checked: Option<Instant>,
    failures: i32,
    reason: String,
}

impl Default for Liveness {
    fn default() -> Self {
        Self {
            seen: Instant::now(),
            checked: None,
            failures: 0,
            reason: String::new(),
        }
    }
}

impl Liveness {
    /// Whether the container has had its initial time, and the period since the last check passed.
    pub fn is_due(&self, probe: &ProbeConfig, now: Instant) -> bool {
        let seconds = |value: i32| Duration::from_secs(value.max(0) as u64);
        now.duration_since(self.seen) >= seconds(probe.initial_delay_seconds)
            && self
                .checked
                .is_none_or(|last| now.duration_since(last) >= seconds(probe.period_seconds))
    }

    pub fn record(&mut self, result: Result<()>, now: Instant) {
        self.checked = Some(now);
        match result {
            Ok(()) => self.failures = 0,
            Err(error) => {
                self.failures += 1;
                self.reason = format!("{error:#}");
            }
        }
    }

    pub fn needs_restart(&self, probe: &ProbeConfig) -> bool {
        self.failures >= threshold(probe)
    }

    /// Writes the state for the panel.
    pub fn describe(&self, probe: &ProbeConfig, status: &mut ProbeStatus) {
        status.liveness = match (self.checked, self.failures) {
            (None, _) => "waiting",
            (_, 0) => "pass",
            _ => "fail",
        }
        .into();
        if self.failures > 0 {
            let message = format!(
                "liveness: {} ({} of {})",
                self.reason,
                self.failures,
                threshold(probe)
            );
            status.message = if status.message.is_empty() {
                message
            } else {
                format!("{}; {message}", status.message)
            };
        }
    }
}

fn threshold(probe: &ProbeConfig) -> i32 {
    if probe.failure_threshold > 0 {
        probe.failure_threshold
    } else {
        3
    }
}

pub fn probe_status_json(status: &ProbeStatus) -> String {
    json!({
        "readiness": status.readiness,
        "liveness": status.liveness,
        "message": status.message,
    })
    .to_string()
}

pub async fn run_probe<R: CommandRunner>(
    runtime: &Runtime<R>,
    probe: &ProbeConfig,
    desired: &DesiredWorkload,
    container_name: &str,
) -> Result<()> {
    if probe.is_off() {
        return Ok(());
    }
    let port = if probe.port > 0 {
        probe.port
    } else {
        desired.host_port
    };
    let port = crate::idle::behind(port);
    let timeout_secs = if probe.timeout_seconds > 0 {
        probe.timeout_seconds as u64
    } else {
        3
    };
    match probe.kind().as_str() {
        "tcp" => {
            timeout(
                Duration::from_secs(timeout_secs),
                TcpStream::connect(("127.0.0.1", crate::runtime::checked_port(port)?)),
            )
            .await
            .context("tcp timeout")?
            .context("tcp connect")?;
            Ok(())
        }
        "http" => {
            let path = if probe.path.trim().is_empty() {
                "/"
            } else {
                probe.path.trim()
            };
            let url = format!("http://127.0.0.1:{port}{path}");
            let client = reqwest::Client::builder()
                .timeout(Duration::from_secs(timeout_secs))
                .build()
                .context("http client")?;
            let resp = client.get(&url).send().await.context("http get")?;
            if resp.status().as_u16() >= 500 {
                bail!("http status {}", resp.status());
            }
            Ok(())
        }
        "exec" => {
            if probe.command.is_empty() {
                bail!("exec probe missing command");
            }
            let mut args = vec!["exec", container_name];
            args.extend(probe.command.iter().map(String::as_str));
            let output = timeout(Duration::from_secs(timeout_secs), runtime.exec_args(&args))
                .await
                .context("exec timeout")??;
            if !output.success {
                bail!("exec failed: {}", output.stderr.trim());
            }
            Ok(())
        }
        other => bail!("unknown probe type {other}"),
    }
}
