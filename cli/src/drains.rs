//! `norix drains`: the logs, the metrics and the traces of the apps, and the output of the sandboxes, outside of
//! Norix (#481).

use anyhow::{bail, Context, Result};
use clap::{Args, Subcommand};
use serde_json::{json, Map, Value};

use crate::client::ApiClient;
use crate::output::{for_screen, print_value, OutputFormat};
use crate::secrets::from_file;

#[derive(Debug, Subcommand)]
pub enum DrainsCmd {
    /// List them, with what each node sent
    Ls {
        /// Only the ones that take something from this project
        #[arg(long)]
        project: Option<String>,
    },
    /// Send the logs, the metrics or the traces of the apps, or the output of the sandboxes, to another place
    Add(Add),
    /// Start to send again
    On { id: String },
    /// Stop sending. What waits on the nodes is deleted
    Off { id: String },
    /// Delete one. What it already sent stays at the destination
    Delete {
        id: String,
        #[arg(long)]
        yes: bool,
    },
}

#[derive(Debug, Args)]
pub struct Add {
    #[arg(long)]
    name: String,
    /// http: JSON lines with a signature. syslog: RFC 5424 with TLS. otlp: OpenTelemetry
    #[arg(long, value_parser = ["http", "syslog", "otlp"])]
    kind: String,
    /// A URL, or host:port for syslog. For otlp, without /v1/logs
    #[arg(long)]
    address: String,
    /// Only the apps of this project
    #[arg(long)]
    project: Option<String>,
    /// Only this app
    #[arg(long, requires = "project")]
    workload_id: Option<String>,
    /// NAME=VALUE, or NAME=@FILE to read the value from a file. You can repeat it
    #[arg(long = "header")]
    headers: Vec<String>,
    /// [default, if you choose nothing]
    #[arg(long)]
    logs: bool,
    /// Processor, memory and network of each app. Only with otlp
    #[arg(long)]
    metrics: bool,
    /// The apps of the project send their traces. Only with otlp, and after their next deploy
    #[arg(long, requires = "project")]
    traces: bool,
    /// What the commands in the sandboxes write. Not their terminals
    #[arg(long, conflicts_with = "workload_id")]
    sandboxes: bool,
    /// What happens in the sandboxes as traces: commands, files, requests and models. Only with otlp
    #[arg(long, conflicts_with = "workload_id")]
    sandbox_traces: bool,
}

fn headers(list: &[String]) -> Result<Map<String, Value>> {
    let mut out = Map::new();
    for item in list {
        let (name, value) = item.split_once('=').context("a header is NAME=VALUE")?;
        out.insert(name.into(), from_file(value)?.into());
    }
    Ok(out)
}

pub fn run(client: &ApiClient, output: OutputFormat, command: DrainsCmd) -> Result<()> {
    let list = |project: &str| {
        client.connect_json(
            "/v1.MetricsService/ListLogDrains",
            &json!({ "projectId": project }),
        )
    };
    let body = match &command {
        DrainsCmd::Ls { project } => list(project.as_deref().unwrap_or_default())?,
        DrainsCmd::Add(add) => {
            let nothing =
                !(add.logs || add.metrics || add.traces || add.sandboxes || add.sandbox_traces);
            client.connect_json(
                "/v1.MetricsService/SaveLogDrain",
                &json!({
                    "drain": {
                        "name": add.name, "kind": add.kind, "projectId": add.project, "workloadId": add.workload_id,
                        "logs": add.logs || nothing, "metrics": add.metrics, "traces": add.traces,
                        "sandboxes": add.sandboxes, "sandboxTraces": add.sandbox_traces, "enabled": true,
                    },
                    "address": add.address,
                    "headers": headers(&add.headers)?,
                }),
            )?
        }
        DrainsCmd::On { id } | DrainsCmd::Off { id } => {
            let all = list("")?;
            let found = all["drains"].as_array().into_iter().flatten();
            let mut drain = found
                .into_iter()
                .find(|drain| drain["id"] == id.as_str())
                .context("no drain has this id: see norix drains ls")?
                .clone();
            drain["enabled"] = matches!(command, DrainsCmd::On { .. }).into();
            client.connect_json(
                "/v1.MetricsService/SaveLogDrain",
                &json!({ "drain": drain }),
            )?
        }
        DrainsCmd::Delete { id, yes } => {
            if !yes {
                bail!("the nodes delete what waits to be sent there; repeat it with --yes");
            }
            client.connect_json("/v1.MetricsService/DeleteLogDrain", &json!({ "id": id }))?
        }
    };
    if output == OutputFormat::Json {
        return print_value(output, &body);
    }
    match command {
        DrainsCmd::Ls { .. } => {
            for drain in body["drains"].as_array().into_iter().flatten() {
                println!("{}", for_screen(&lines(drain)));
            }
        }
        DrainsCmd::Delete { .. } => println!("deleted"),
        _ => {
            println!("{}", for_screen(&lines(&body["drain"])));
            if let Some(secret) = body["signingSecret"]
                .as_str()
                .filter(|text| !text.is_empty())
            {
                println!("Key of the signature, only this time: {secret}");
            }
        }
    }
    Ok(())
}

fn lines(drain: &Value) -> String {
    let text = |value: &Value| value.as_str().unwrap_or_default().to_string();
    let number =
        |value: &Value| -> i64 { value.as_str().and_then(|n| n.parse().ok()).unwrap_or(0) };
    let what: Vec<_> = [
        ("logs", "logs"),
        ("metrics", "metrics"),
        ("traces", "traces"),
        ("sandboxes", "sandboxes"),
        ("sandboxTraces", "sandbox-traces"),
    ]
    .into_iter()
    .filter_map(|(field, name)| (drain[field] == true).then_some(name))
    .collect();
    let mut out = format!(
        "{}  {}  {}  {}  {}  {}",
        text(&drain["id"]),
        text(&drain["name"]),
        text(&drain["kind"]),
        text(&drain["target"]),
        what.join("+"),
        if drain["enabled"] == true {
            "on"
        } else {
            "off"
        },
    );
    for node in drain["nodes"].as_array().into_iter().flatten() {
        out += &format!(
            "\n  {}: {} sent, {} lost, {} bytes waiting",
            text(&node["nodeName"]),
            number(&node["sent"]),
            number(&node["dropped"]),
            number(&node["waitingBytes"]),
        );
        let error = text(&node["lastError"]);
        if !error.is_empty() {
            out += &format!(". Last problem: {error}");
        }
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn headers_from_a_file() {
        let file = std::env::temp_dir().join(format!("norix-header-{}", std::process::id()));
        std::fs::write(&file, "Bearer a=b\n").unwrap();
        let list = [
            "X-Scope=team".to_string(),
            format!("Authorization=@{}", file.display()),
        ];
        let got = headers(&list).unwrap();
        assert_eq!(got["X-Scope"], "team");
        assert_eq!(got["Authorization"], "Bearer a=b");
        assert!(headers(&["wrong".into()]).is_err());
        std::fs::remove_file(file).unwrap();
    }

    #[test]
    fn says_what_was_lost() {
        let drain = json!({ "id": "d1", "name": "loki", "kind": "http", "target": "https://x", "logs": true, "enabled": true,
            "nodes": [{ "nodeName": "n1", "sent": "5", "dropped": "2", "lastError": "boom" }] });
        assert_eq!(
            lines(&drain),
            "d1  loki  http  https://x  logs  on\n  n1: 5 sent, 2 lost, 0 bytes waiting. Last problem: boom"
        );
    }
}
