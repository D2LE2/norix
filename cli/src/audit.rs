//! `norix audit`: the audit log, sent to other systems as it is written (#485).

use anyhow::{Context, Result};
use clap::{Args, Subcommand};
use serde_json::{json, Value};

use crate::client::ApiClient;
use crate::output::{for_screen, print_value, OutputFormat};
use crate::secrets::from_file;

#[derive(Debug, Subcommand)]
pub enum AuditCmd {
    /// List the systems that receive the audit log, and what waits
    Ls,
    /// Send the audit log to another system, from now on
    Add(Add),
    /// Start to send again, with what waited
    On { id: String },
    /// Stop sending. What happens meanwhile waits
    Off { id: String },
    /// Delete one. What it already sent stays there
    Delete { id: String },
}

#[derive(Debug, Args)]
pub struct Add {
    #[arg(long)]
    name: String,
    /// webhook: JSON lines with a signature. syslog: RFC 5424 with TLS. s3: files of JSON lines
    #[arg(long, value_parser = ["webhook", "syslog", "s3"])]
    kind: String,
    /// A URL; host:port for syslog; the address of the service for s3, without the bucket
    #[arg(long)]
    address: String,
    #[arg(long, default_value = "", required_if_eq("kind", "s3"))]
    bucket: String,
    /// A folder of the bucket
    #[arg(long, default_value = "")]
    prefix: String,
    #[arg(long, default_value = "", required_if_eq("kind", "s3"))]
    access_key_id: String,
    /// @FILE reads it from a file, so it does not stay in the history of the terminal
    #[arg(long, default_value = "", required_if_eq("kind", "s3"))]
    secret_access_key: String,
    /// Only when Norix cannot read it from the address
    #[arg(long, default_value = "")]
    region: String,
}

pub fn run(client: &ApiClient, output: OutputFormat, command: AuditCmd) -> Result<()> {
    let call = |method: &str, body: Value| {
        client.connect_json(&format!("/v1.AuditService/{method}"), &body)
    };
    let body = match &command {
        AuditCmd::Ls => call("ListAuditSinks", json!({}))?,
        AuditCmd::Add(add) => call(
            "SaveAuditSink",
            json!({
                "sink": { "name": add.name, "kind": add.kind, "enabled": true },
                "address": add.address, "bucket": add.bucket, "prefix": add.prefix, "region": add.region,
                "accessKeyId": add.access_key_id, "secretAccessKey": from_file(&add.secret_access_key)?,
            }),
        )?,
        AuditCmd::On { id } | AuditCmd::Off { id } => {
            let all = call("ListAuditSinks", json!({}))?;
            let mut found = all["sinks"].as_array().into_iter().flatten();
            let mut sink = found
                .find(|sink| sink["id"] == id.as_str())
                .context("nothing has this id: see norix audit ls")?
                .clone();
            sink["enabled"] = matches!(command, AuditCmd::On { .. }).into();
            call("SaveAuditSink", json!({ "sink": sink }))?
        }
        AuditCmd::Delete { id } => call("DeleteAuditSink", json!({ "id": id }))?,
    };
    if output == OutputFormat::Json {
        return print_value(output, &body);
    }
    match command {
        AuditCmd::Ls => {
            for sink in body["sinks"].as_array().into_iter().flatten() {
                println!("{}", for_screen(&line(sink)));
            }
        }
        AuditCmd::Delete { .. } => println!("deleted"),
        _ => {
            println!("{}", for_screen(&line(&body["sink"])));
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

fn line(sink: &Value) -> String {
    let text = |key: &str| sink[key].as_str().unwrap_or_default().to_string();
    let number = |key: &str| text(key).parse::<i64>().unwrap_or(0);
    let mut out = format!(
        "{}  {}  {}  {}  {}: {} sent, {} waiting",
        text("id"),
        text("name"),
        text("kind"),
        text("target"),
        if sink["enabled"] == true { "on" } else { "off" },
        number("sent"),
        number("waiting"),
    );
    if !text("lastError").is_empty() {
        out += &format!(". Last problem: {}", text("lastError"));
    }
    out
}
