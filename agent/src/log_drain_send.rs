//! How each kind of destination receives the logs and the metrics (#481): JSON lines with a signature,
//! syslog with TLS (RFC 5424 and 5425), and OTLP in JSON over HTTP.

use std::collections::BTreeMap;
use std::sync::Arc;
use std::time::Duration;

use anyhow::{Context, Result};
use hmac::{Hmac, KeyInit, Mac};
use reqwest::{redirect, Client, StatusCode, Url};
use serde_json::{json, Value};
use sha2::Sha256;
use tokio::io::{AsyncRead, AsyncReadExt, AsyncWrite, AsyncWriteExt};
use tokio::net::TcpStream;
use tokio::time::timeout;
use tokio_rustls::rustls::crypto::{ring, CryptoProvider};
use tokio_rustls::rustls::pki_types::ServerName;
use tokio_rustls::rustls::{ClientConfig, RootCertStore};
use tokio_rustls::TlsConnector;

use crate::client::{DesiredLogDrain, LogDrainApp};
use crate::gitssrf::addresses_outside;
use crate::log_drains::{now, Content, Record};

const SEND_TIME: Duration = Duration::from_secs(20);

pub(crate) struct Target {
    pub plan: DesiredLogDrain,
    pub allow: Vec<String>,
    pub organization: String,
    pub node: String,
}

/// The text is for the person, and it never has the address or the keys.
#[derive(Debug, PartialEq)]
pub(crate) enum Failure {
    /// Nothing arrived: it can be tried again.
    Again(String),
    /// The destination does not want this.
    Refused(String),
}

fn again(error: anyhow::Error) -> Failure {
    Failure::Again(format!("{error:#}"))
}

/// Sends the records, all or none, and says how many of them the destination did not want.
pub(crate) async fn send(target: &Target, number: u64, records: &[Record]) -> Result<i64, Failure> {
    match target.plan.kind.as_str() {
        "http" => {
            let body = json_lines(target, records);
            let stamp = now() / 1_000_000_000;
            let headers = [
                ("content-type", "application/x-ndjson".to_string()),
                ("x-norix-delivery", format!("{}-{number}", target.plan.id)),
                (
                    "x-norix-signature",
                    signature(&target.plan.signing_secret, stamp, &body),
                ),
            ];
            post(target, &target.plan.address, &headers, body).await?;
            Ok(0)
        }
        "otlp" => {
            let mut refused = 0;
            for (path, body) in otlp(target, records) {
                let address = format!("{}{path}", target.plan.address);
                let headers = [("content-type", "application/json".to_string())];
                let answer = post(target, &address, &headers, body.to_string()).await?;
                let partial =
                    &serde_json::from_str::<Value>(&answer).unwrap_or_default()["partialSuccess"];
                // In JSON an int64 is a text, but not every server does it.
                let count = |field: &str| match &partial[field] {
                    Value::String(text) => text.parse().unwrap_or_default(),
                    other => other.as_i64().unwrap_or_default(),
                };
                refused += count("rejectedLogRecords")
                    + count("rejectedDataPoints")
                    + count("rejectedSpans");
            }
            Ok(refused)
        }
        "syslog" => {
            let roots = RootCertStore::from_iter(webpki_roots::TLS_SERVER_ROOTS.iter().cloned());
            syslog(target, records, roots).await.map_err(again)?;
            Ok(0)
        }
        _ => Err(Failure::Refused(
            "this agent does not know this kind: update it".into(),
        )),
    }
}

async fn post(
    target: &Target,
    address: &str,
    headers: &[(&str, String)],
    body: String,
) -> Result<String, Failure> {
    let url =
        Url::parse(address).map_err(|_| Failure::Refused("the address is not valid".into()))?;
    let host = url.host_str().unwrap_or_default().to_string();
    let port = url.port_or_known_default().unwrap_or(443);
    let addresses = addresses_outside(&host, port, &target.allow)
        .await
        .map_err(again)?;
    let client = Client::builder()
        .redirect(redirect::Policy::none()) // it could go to an address that was not checked
        .timeout(SEND_TIME)
        .resolve_to_addrs(&host, &addresses)
        .build()
        .context("prepare the request")
        .map_err(again)?;
    let mut request = client.post(url).body(body);
    for (name, value) in &target.plan.headers {
        request = request.header(name, value);
    }
    for (name, value) in headers {
        request = request.header(*name, value);
    }
    let answer = request
        .send()
        .await
        .map_err(|_| Failure::Again("the destination does not answer".into()))?;
    let status = answer.status();
    if status.is_success() {
        return Ok(first_bytes(answer).await);
    }
    let problem = format!("the destination answered {}", status.as_u16());
    match status {
        StatusCode::BAD_REQUEST
        | StatusCode::PAYLOAD_TOO_LARGE
        | StatusCode::UNPROCESSABLE_ENTITY => Err(Failure::Refused(problem)),
        _ => Err(Failure::Again(problem)),
    }
}

/// A destination could answer without end.
async fn first_bytes(mut answer: reqwest::Response) -> String {
    let mut body = Vec::new();
    while let Ok(Some(piece)) = answer.chunk().await {
        body.extend_from_slice(&piece);
        if body.len() > 64 << 10 {
            break;
        }
    }
    String::from_utf8_lossy(&body).into_owned()
}

/// As the webhooks of Stripe: the time is part of what is signed, so an old delivery cannot be repeated.
fn signature(secret: &str, stamp: u64, body: &str) -> String {
    let mut mac =
        Hmac::<Sha256>::new_from_slice(secret.as_bytes()).expect("any size of key is good");
    mac.update(format!("{stamp}.").as_bytes());
    mac.update(body.as_bytes());
    let bytes = mac.finalize().into_bytes();
    let hex: String = bytes.iter().map(|byte| format!("{byte:02x}")).collect();
    format!("t={stamp},v1={hex}")
}

/// `2026-11-18T10:00:00.123456789Z`
fn time_text(nanos: u64) -> String {
    let (seconds, nanos) = (nanos / 1_000_000_000, nanos % 1_000_000_000);
    let (days, clock) = ((seconds / 86_400) as i64, seconds % 86_400);
    // https://howardhinnant.github.io/date_algorithms.html#civil_from_days
    let shifted = days + 719_468;
    let (era, of_era) = (shifted.div_euclid(146_097), shifted.rem_euclid(146_097));
    let year = (of_era - of_era / 1460 + of_era / 36_524 - of_era / 146_096) / 365;
    let of_year = of_era - (365 * year + year / 4 - year / 100);
    let part = (5 * of_year + 2) / 153;
    let day = of_year - (153 * part + 2) / 5 + 1;
    let month = if part < 10 { part + 3 } else { part - 9 };
    let year = year + era * 400 + i64::from(month <= 2);
    let (hour, minute, second) = (clock / 3600, clock / 60 % 60, clock % 60);
    format!("{year:04}-{month:02}-{day:02}T{hour:02}:{minute:02}:{second:02}.{nanos:09}Z")
}

/// The name of its fields at the destination.
fn what(app: &LogDrainApp) -> &'static str {
    if app.sandbox {
        "sandbox"
    } else {
        "app"
    }
}

fn json_lines(target: &Target, records: &[Record]) -> String {
    let mut body = String::new();
    for record in records {
        let Content::Line { stderr, text } = &record.content else {
            continue;
        };
        let what = what(&record.app);
        let line = json!({
            "time": time_text(record.time),
            "message": text,
            "stream": if *stderr { "stderr" } else { "stdout" },
            (what): record.app.name,
            (format!("{what}_id")): record.app.id,
            "instance": record.instance,
            "project": record.app.project_name,
            "project_id": record.app.project_id,
            "environment": record.app.environment_name,
            "organization_id": target.organization,
            "node": target.node,
        });
        body.push_str(&line.to_string());
        body.push('\n');
    }
    body
}

fn attribute(key: &str, value: &str) -> Value {
    json!({ "key": key, "value": { "stringValue": value } })
}

fn resource(target: &Target, app: &LogDrainApp, instance: &str) -> Value {
    let id = if app.sandbox {
        "norix.sandbox.id"
    } else {
        "norix.workload.id"
    };
    json!({ "attributes": [
        attribute("service.name", &app.name),
        attribute("service.namespace", &app.project_name),
        attribute("service.instance.id", instance),
        attribute("deployment.environment.name", &app.environment_name),
        attribute("host.name", &target.node),
        attribute("norix.organization.id", &target.organization),
        attribute("norix.project.id", &app.project_id),
        attribute(id, &app.id),
    ]})
}

/// What goes to each path. https://opentelemetry.io/docs/specs/otlp/#json-protobuf-encoding
fn otlp(target: &Target, records: &[Record]) -> Vec<(&'static str, Value)> {
    let mut logs: BTreeMap<(&str, &str), (Value, Vec<Value>)> = BTreeMap::new();
    let mut metrics = Vec::new();
    let mut traces: BTreeMap<&str, (Value, Vec<Value>)> = BTreeMap::new();
    let scope = json!({ "name": "norix" });
    for record in records {
        let of = resource(target, &record.app, &record.instance);
        let time = record.time.to_string();
        match &record.content {
            Content::Line { stderr, text } => {
                let stream = if *stderr { "stderr" } else { "stdout" };
                let line = json!({
                    "timeUnixNano": time,
                    "observedTimeUnixNano": time,
                    "body": { "stringValue": text },
                    "attributes": [attribute("log.iostream", stream)],
                });
                logs.entry((&record.app.id, &record.instance))
                    .or_insert_with(|| (of, Vec::new()))
                    .1
                    .push(line);
            }
            Content::Span(span) => traces
                .entry(&record.app.id)
                .or_insert_with(|| (of, Vec::new()))
                .1
                .push(span.otlp()),
            Content::Usage {
                cpu_nanos,
                memory_bytes,
                received_bytes,
                sent_bytes,
            } => {
                let total = |name: &str, unit: &str, points: Value| {
                    json!({ "name": name, "unit": unit,
                        "sum": { "aggregationTemporality": 2, "isMonotonic": true, "dataPoints": points } })
                };
                let bytes = |count: &u64, direction: &str| {
                    json!({ "timeUnixNano": time, "asInt": count.to_string(),
                        "attributes": [attribute("network.io.direction", direction)] })
                };
                let seconds = *cpu_nanos as f64 / 1e9;
                metrics.push(json!({ "resource": of, "scopeMetrics": [{ "scope": scope, "metrics": [
                    total("container.cpu.time", "s", json!([{ "timeUnixNano": time, "asDouble": seconds }])),
                    { "name": "container.memory.usage", "unit": "By",
                        "gauge": { "dataPoints": [{ "timeUnixNano": time, "asInt": memory_bytes.to_string() }] } },
                    total("container.network.io", "By",
                        json!([bytes(received_bytes, "receive"), bytes(sent_bytes, "transmit")])),
                ] }] }));
            }
        }
    }
    let mut out = Vec::new();
    if !logs.is_empty() {
        let list: Vec<_> = (logs.into_values())
            .map(|(of, lines)| {
                json!({ "resource": of, "scopeLogs": [{ "scope": scope, "logRecords": lines }] })
            })
            .collect();
        out.push(("/v1/logs", json!({ "resourceLogs": list })));
    }
    if !metrics.is_empty() {
        out.push(("/v1/metrics", json!({ "resourceMetrics": metrics })));
    }
    if !traces.is_empty() {
        let list: Vec<_> = (traces.into_values())
            .map(|(of, spans)| json!({ "resource": of, "scopeSpans": [{ "scope": scope, "spans": spans }] }))
            .collect();
        out.push(("/v1/traces", json!({ "resourceSpans": list })));
    }
    out
}

/// The same one that reqwest uses.
fn provider() -> Arc<CryptoProvider> {
    Arc::new(ring::default_provider())
}

/// Syslog has no answer: what was on its way when the connection broke can be lost.
async fn syslog(target: &Target, records: &[Record], roots: RootCertStore) -> Result<()> {
    let (host, port) =
        (target.plan.address.rsplit_once(':')).context("the address is not valid")?;
    let host = host.trim_matches(['[', ']']).to_string();
    let addresses = addresses_outside(&host, port.parse()?, &target.allow).await?;
    let config = ClientConfig::builder_with_provider(provider())
        .with_safe_default_protocol_versions()?
        .with_root_certificates(roots)
        .with_no_client_auth();
    let name = ServerName::try_from(host).context("the name is not valid")?;
    let talk = async {
        let stream = (TcpStream::connect(&addresses[..]).await)
            .map_err(|_| anyhow::anyhow!("the destination does not answer"))?;
        let mut stream = TlsConnector::from(Arc::new(config))
            .connect(name, stream)
            .await
            .context("the destination has no valid certificate")?;
        write_syslog(&mut stream, target, records).await
    };
    timeout(SEND_TIME, talk)
        .await
        .context("the destination does not answer")?
}

async fn write_syslog<S: AsyncRead + AsyncWrite + Unpin>(
    stream: &mut S,
    target: &Target,
    records: &[Record],
) -> Result<()> {
    let mut body = Vec::new();
    for record in records {
        if let Some(line) = syslog_line(target, record) {
            body.extend(format!("{} ", line.len()).into_bytes());
            body.extend(line.into_bytes());
        }
    }
    stream.write_all(&body).await?;
    stream.shutdown().await?;
    // The other side closes when it has read everything. A server that writes something is not syslog.
    let mut rest = [0; 64];
    let _ = timeout(Duration::from_secs(5), stream.read(&mut rest)).await;
    Ok(())
}

/// https://datatracker.ietf.org/doc/html/rfc5424#section-6
fn syslog_line(target: &Target, record: &Record) -> Option<String> {
    let Content::Line { stderr, text } = &record.content else {
        return None;
    };
    let word = |text: &str, most: usize| {
        let clean: String = (text.chars())
            .map(|c| if c.is_ascii_graphic() { c } else { '_' })
            .take(most)
            .collect();
        if clean.is_empty() {
            "-".into()
        } else {
            clean
        }
    };
    let value = |text: &str| {
        let mut out = String::new();
        for c in text.chars() {
            if matches!(c, '"' | '\\' | ']') {
                out.push('\\');
            }
            out.push(c);
        }
        out
    };
    let app = &record.app;
    // Facility local0. 3 is error, and 6 information. RFC 5424 writes 6 digits of a second at most.
    let priority = 16 * 8 + if *stderr { 3 } else { 6 };
    let time = time_text(record.time);
    Some(format!(
        "<{priority}>1 {}Z {} {} {} - [norix@32473 organization=\"{}\" project=\"{}\" project_id=\"{}\" environment=\"{}\" {}_id=\"{}\"] {}",
        &time[..26],
        word(&target.node, 255),
        word(&app.name, 48),
        word(&record.instance, 128),
        value(&target.organization),
        value(&app.project_name),
        value(&app.project_id),
        value(&app.environment_name),
        what(app),
        value(&app.id),
        text,
    ))
}

#[cfg(test)]
#[path = "log_drain_send_test.rs"]
pub(crate) mod tests;
