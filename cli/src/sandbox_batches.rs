//! `norix sandbox batch` (#494).

use std::collections::BTreeMap;
use std::path::PathBuf;
use std::time::Duration;

use anyhow::{bail, ensure, Context, Result};
use base64::{engine::general_purpose::STANDARD as B64, Engine};
use clap::{Args, Subcommand};
use serde::Deserialize;
use serde_json::{json, Value};

use crate::client::ApiClient;
use crate::output::{for_errors, for_screen, print_value, OutputFormat};
use crate::sandbox::{call, leave_with, one_id, save, table, Kind, START};

/// What each item gets.
#[derive(Debug, Args)]
#[group(required = true, multiple = false)]
pub struct Items {
    /// The same command this many times. It has its number in NORIX_ITEM
    #[arg(long)]
    count: Option<usize>,
    /// A file: each line is the standard input of an item
    #[arg(long)]
    lines: Option<PathBuf>,
    /// A JSON file: a list of {"name", "command": ["…"], "input": "…", "env": {…}}. Nothing is needed in each one
    #[arg(long)]
    items: Option<PathBuf>,
}

#[derive(Debug, Subcommand)]
// There is one in each run: its size does not matter.
#[allow(clippy::large_enum_variant)]
pub enum BatchCmd {
    /// Run a command for each item, and show what each one writes when it ends
    Run {
        #[command(flatten)]
        kind: Kind,
        #[command(flatten)]
        items: Items,
        #[arg(long, default_value = "batch")]
        name: String,
        /// How many at the same time: 5 if you do not say it, and at most 50
        #[arg(long, default_value_t = 0)]
        at_once: i32,
        /// Seconds for each item: 600 if you do not say it
        #[arg(long, default_value_t = 0)]
        timeout: i32,
        /// How many times to try an item that fails, at most 5
        #[arg(long, default_value_t = 1)]
        attempts: i32,
        /// A file or a folder to keep in the S3 of Backups, such as /root/report. It can be repeated
        #[arg(long = "artifact")]
        artifacts: Vec<String>,
        /// Print its id and leave it running
        #[arg(long)]
        detach: bool,
        /// Without it, each item needs its own in --items
        #[arg(trailing_var_arg = true, allow_hyphen_values = true)]
        command: Vec<String>,
    },
    #[command(visible_alias = "ls")]
    List {
        #[arg(long, default_value = "")]
        project: String,
    },
    /// How it goes, and what its items wrote. It waits for the ones that did not end with --wait
    Results {
        /// Its id, or its name if there is only one
        batch: String,
        #[arg(long)]
        wait: bool,
        /// Only these: succeeded, failed, timeout, cancelled, waiting or running
        #[arg(long, default_value = "", conflicts_with = "wait")]
        state: String,
    },
    /// Save the files of an item, a .tar.gz
    Artifacts {
        batch: String,
        /// Its name or its number
        item: String,
        #[arg(long, default_value = "artifacts.tar.gz")]
        file: PathBuf,
    },
    /// Stop what runs. What ended stays
    Cancel { batch: String },
    /// Forget its results and its files
    Rm { batch: String },
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct Item {
    #[serde(default)]
    name: String,
    #[serde(default)]
    command: Vec<String>,
    #[serde(default)]
    input: String,
    #[serde(default)]
    env: BTreeMap<String, String>,
}

impl Items {
    fn read(self) -> Result<Vec<Value>> {
        let open = |path: &PathBuf| {
            std::fs::read_to_string(path).with_context(|| format!("read {}", path.display()))
        };
        if let Some(path) = &self.items {
            let items: Vec<Item> = serde_json::from_str(&open(path)?)
                .context("--items is a JSON list of {\"name\", \"command\", \"input\", \"env\"}")?;
            let to_json = |it: Item| json!({"name": it.name, "command": it.command, "input": B64.encode(it.input), "env": it.env});
            return Ok(items.into_iter().map(to_json).collect());
        }
        if let Some(path) = &self.lines {
            let text = open(path)?;
            let lines = text.lines().filter(|line| !line.trim().is_empty());
            return Ok(lines
                .map(|line| json!({"input": B64.encode(format!("{line}\n"))}))
                .collect());
        }
        let count = self.count.unwrap_or(0);
        ensure!((1..=1000).contains(&count), "--count is from 1 to 1000");
        Ok(vec![json!({}); count])
    }
}

fn find(client: &ApiClient, text: &str) -> Result<String> {
    let answer = call(client, "ListSandboxBatches", &json!({}), START)?;
    one_id(&answer["batches"], "batch", text)
}

fn page(client: &ApiClient, batch: &str, after: i64, state: &str) -> Result<Vec<Value>> {
    let body = json!({"batchId": batch, "after": after, "state": state, "limit": 100});
    let mut answer = call(client, "ListSandboxRuns", &body, START)?;
    Ok(match answer["runs"].take() {
        Value::Array(runs) => runs,
        _ => vec![],
    })
}

fn ended(run: &Value) -> bool {
    !["waiting", "running"].contains(&run["state"].as_str().unwrap_or_default())
}

pub(crate) fn show(run: &Value) {
    let text = |key: &str| run[key].as_str().unwrap_or_default();
    let message = text("message");
    let more = if message.is_empty() { "" } else { ": " };
    println!(
        "== {} {} {}{more}{}",
        run["position"],
        for_screen(text("name")),
        for_screen(text("state")),
        for_screen(message)
    );
    for key in ["stdout", "stderr"] {
        if !text(key).is_empty() {
            println!("{}", for_screen(text(key).trim_end_matches('\n')));
        }
    }
}

/// Shows the items in order, each one when it ends. True: all of them were good.
fn results(
    client: &ApiClient,
    output: OutputFormat,
    batch: &str,
    wait: bool,
    state: &str,
) -> Result<bool> {
    let (mut all, mut after, mut said) = (Vec::new(), 0, String::new());
    loop {
        let runs = page(client, batch, after, state)?;
        let (got, mut stuck) = (runs.len(), false);
        for run in runs {
            if wait && !ended(&run) {
                stuck = true;
                break;
            }
            after = run["position"].as_i64().unwrap_or(i64::MAX);
            if output == OutputFormat::Text {
                show(&run);
            }
            all.push(run);
        }
        if stuck {
            let now = call(client, "GetSandboxBatch", &json!({"id": batch}), START)?;
            let why = now["batch"]["summary"]["waitingFor"]
                .as_str()
                .unwrap_or_default();
            if !why.is_empty() && why != said {
                eprintln!("norix: {}", for_errors(why));
                said = why.into();
            }
            std::thread::sleep(Duration::from_secs(1));
        } else if got < 100 {
            break;
        }
    }
    let good = all.iter().all(|run| run["state"] == "succeeded");
    if output == OutputFormat::Json {
        print_value(output, &json!({"runs": all}))?;
    } else {
        let now = call(client, "GetSandboxBatch", &json!({"id": batch}), START)?;
        let summary = &now["batch"]["summary"];
        let number = |key: &str| summary[key].as_i64().unwrap_or(0);
        let parts: Vec<String> = [
            "succeeded",
            "failed",
            "timeout",
            "cancelled",
            "running",
            "waiting",
        ]
        .iter()
        .filter(|key| number(key) > 0)
        .map(|key| format!("{} {key}", number(key)))
        .collect();
        println!("{} items: {}", number("total"), parts.join(", "));
    }
    Ok(good)
}

pub fn run(client: &ApiClient, output: OutputFormat, command: BatchCmd) -> Result<()> {
    match command {
        BatchCmd::Run {
            kind,
            items,
            name,
            at_once,
            timeout,
            attempts,
            artifacts,
            detach,
            command,
        } => {
            let body = json!({
                "name": name, "sandbox": kind.body(client)?, "command": command, "items": items.read()?, "maxConcurrency": at_once,
                "timeoutSeconds": timeout, "attempts": attempts, "artifacts": artifacts,
            });
            let answer = call(client, "CreateSandboxBatch", &body, START)?;
            let id = answer["batch"]["id"].as_str().unwrap_or_default();
            if detach {
                if output == OutputFormat::Json {
                    return print_value(output, &answer);
                }
                println!("{id}");
                return Ok(());
            }
            eprintln!("norix: the batch {id} goes on if you close this");
            leave_with(i64::from(!results(client, output, id, true, "")?));
            Ok(())
        }
        BatchCmd::List { project } => {
            let body = json!({"projectId": project});
            let mut answer = call(client, "ListSandboxBatches", &body, START)?;
            if output == OutputFormat::Text {
                for it in answer["batches"].as_array_mut().into_iter().flatten() {
                    for key in ["total", "succeeded", "failed", "timeout", "running"] {
                        it[key] = it["summary"][key].take();
                    }
                }
            }
            let columns = [
                "id",
                "name",
                "total",
                "succeeded",
                "failed",
                "timeout",
                "running",
            ];
            table(output, &answer, "batches", &columns)
        }
        BatchCmd::Results { batch, wait, state } => {
            let good = results(client, output, &find(client, &batch)?, wait, &state)?;
            leave_with(i64::from(wait && !good));
            Ok(())
        }
        BatchCmd::Artifacts { batch, item, file } => {
            let (id, mut after) = (find(client, &batch)?, 0);
            let run = loop {
                let runs = page(client, &id, after, "")?;
                let Some(last) = runs.last() else {
                    bail!("there is no item {item} in this batch");
                };
                after = last["position"].as_i64().unwrap_or(i64::MAX);
                let number = item.parse::<i64>().ok();
                let wanted = |run: &&Value| {
                    run["name"] == item || number.is_some() && run["position"].as_i64() == number
                };
                if let Some(run) = runs.iter().find(wanted) {
                    break run["id"].as_str().unwrap_or_default().to_string();
                }
            };
            let path = format!("/api/sandbox-runs/{run}/artifacts");
            let request = client
                .request(reqwest::Method::GET, &path)
                .timeout(Duration::from_secs(600));
            save(client.send(request)?, &file)
        }
        BatchCmd::Cancel { batch } => {
            let body = json!({"id": find(client, &batch)?});
            print_value(output, &call(client, "CancelSandboxBatch", &body, START)?)
        }
        BatchCmd::Rm { batch } => {
            let body = json!({"id": find(client, &batch)?});
            print_value(output, &call(client, "DeleteSandboxBatch", &body, START)?)
        }
    }
}
