//! `norix sandbox trigger` (#495).

use std::path::PathBuf;

use anyhow::{Context, Result};
use base64::{engine::general_purpose::STANDARD as B64, Engine};
use clap::{Args, Subcommand};
use serde_json::{json, Value};

use crate::client::ApiClient;
use crate::output::{for_screen, print_value, OutputFormat};
use crate::sandbox::{call, one_id, table, variables, Kind, START};
use crate::sandbox_batches::show;

/// What starts it: one of these.
#[derive(Debug, Args)]
#[group(required = true, multiple = false)]
pub struct Start {
    /// A signed webhook
    #[arg(long)]
    webhook: bool,
    /// A time, with five fields: "0 9 * * 1-5"
    #[arg(long)]
    cron: Option<String>,
    /// A stream of NATS JetStream: nats://queue.example.com:4222
    #[arg(long, requires = "stream")]
    nats: Option<String>,
}

#[derive(Debug, Subcommand)]
// There is one in each run: its size does not matter.
#[allow(clippy::large_enum_variant)]
pub enum TriggerCmd {
    /// Run a command in a new sandbox each time that something comes. It gets it in its standard input
    Create {
        #[command(flatten)]
        start: Start,
        #[command(flatten)]
        kind: Kind,
        #[arg(long)]
        name: String,
        /// With --webhook: only this event of GitHub, such as issues. It can be repeated
        #[arg(long = "event", requires = "webhook")]
        events: Vec<String>,
        /// With --cron, such as Europe/Madrid. Without it, UTC
        #[arg(long, default_value = "", requires = "cron")]
        time_zone: String,
        /// With --nats
        #[arg(long, default_value = "", requires = "nats")]
        stream: String,
        /// With --nats. Without it, all the subjects of the stream
        #[arg(long, default_value = "", requires = "nats")]
        subject: String,
        /// With --nats: the name of a variable of this terminal with a token, user:password or the content of a .creds
        #[arg(long, requires = "nats")]
        nats_key: Option<String>,
        /// NAME=issue.title gives the command a variable with that part of the JSON that comes. It can be repeated
        #[arg(long = "take")]
        take: Vec<String>,
        /// Send the result of each one to this address, signed
        #[arg(long, default_value = "")]
        result_url: String,
        /// How many at the same time: 1 if you do not say it, and at most 50
        #[arg(long, default_value_t = 0)]
        at_once: i32,
        /// Seconds for each one: 600 if you do not say it
        #[arg(long, default_value_t = 0)]
        timeout: i32,
        /// How many times to try one that fails, at most 5
        #[arg(long, default_value_t = 1)]
        attempts: i32,
        /// A file or a folder to keep in the S3 of Backups. It can be repeated
        #[arg(long = "artifact")]
        artifacts: Vec<String>,
        #[arg(trailing_var_arg = true, allow_hyphen_values = true, required = true)]
        command: Vec<String>,
    },
    #[command(visible_alias = "ls")]
    List {
        #[arg(long, default_value = "")]
        project: String,
    },
    /// What came, the newest first, and how it ended
    Runs {
        /// Its name or its id
        trigger: String,
        /// At most 100
        #[arg(long, default_value_t = 20)]
        limit: i32,
    },
    /// Run it now, as if something came
    Fire {
        trigger: String,
        /// The file that comes. Without it, nothing
        #[arg(long)]
        input: Option<PathBuf>,
    },
    /// Nothing starts until `resume`. What runs goes on
    Pause {
        trigger: String,
    },
    Resume {
        trigger: String,
    },
    /// Make new secrets, and show them. The ones before stop working
    Renew {
        trigger: String,
    },
    /// Delete it, with its results. What runs stops
    Rm {
        trigger: String,
    },
}

fn find(client: &ApiClient, text: &str) -> Result<String> {
    let answer = call(client, "ListSandboxTriggers", &json!({}), START)?;
    one_id(&answer["triggers"], "trigger", text)
}

fn secrets(answer: &Value) {
    for (key, what) in [
        ("secret", "signs what you send"),
        ("resultSecret", "signs the results"),
    ] {
        if let Some(secret) = answer[key].as_str().filter(|it| !it.is_empty()) {
            println!("{secret}\t{what}");
        }
    }
    eprintln!("norix: the secrets are not shown again");
}

pub fn run(client: &ApiClient, output: OutputFormat, command: TriggerCmd) -> Result<()> {
    match command {
        TriggerCmd::Create {
            start,
            kind,
            name,
            events,
            time_zone,
            stream,
            subject,
            nats_key,
            take,
            result_url,
            at_once,
            timeout,
            attempts,
            artifacts,
            command,
        } => {
            let key = nats_key
                .map(|name| {
                    std::env::var(&name)
                        .with_context(|| format!("the variable {name} is not set in this terminal"))
                })
                .transpose()?;
            let mut body = json!({
                "name": name, "sandbox": kind.body(client)?, "command": command, "variables": variables(&take)?, "maxConcurrency": at_once,
                "timeoutSeconds": timeout, "attempts": attempts, "artifacts": artifacts, "resultUrl": result_url,
            });
            if start.webhook {
                body["webhook"] = json!({ "events": events });
            }
            if let Some(schedule) = start.cron {
                body["cron"] = json!({"schedule": schedule, "timeZone": time_zone});
            }
            if let Some(address) = start.nats {
                body["nats"] = json!({"address": address, "stream": stream, "subject": subject, "credentials": key});
            }
            let answer = call(client, "CreateSandboxTrigger", &body, START)?;
            if output == OutputFormat::Json {
                return print_value(output, &answer);
            }
            let trigger = &answer["trigger"];
            println!("{}", trigger["id"].as_str().unwrap_or_default());
            if let Some(path) = trigger["path"].as_str().filter(|it| !it.is_empty()) {
                println!("{}", client.url(path));
            }
            if answer["secret"].is_string() || answer["resultSecret"].is_string() {
                secrets(&answer);
            }
            Ok(())
        }
        TriggerCmd::List { project } => {
            let body = json!({ "projectId": project });
            let answer = call(client, "ListSandboxTriggers", &body, START)?;
            let columns = [
                "id",
                "name",
                "kind",
                "paused",
                "schedule",
                "path",
                "lastError",
            ];
            table(output, &answer, "triggers", &columns)
        }
        TriggerCmd::Runs { trigger, limit } => {
            let body =
                json!({"triggerId": find(client, &trigger)?, "limit": limit, "newestFirst": true});
            let answer = call(client, "ListSandboxRuns", &body, START)?;
            if output == OutputFormat::Json {
                return print_value(output, &answer);
            }
            for run in answer["runs"].as_array().into_iter().flatten() {
                show(run);
                if let Some(problem) = run["resultError"].as_str().filter(|it| !it.is_empty()) {
                    println!("the result was not sent: {}", for_screen(problem));
                }
            }
            Ok(())
        }
        TriggerCmd::Fire { trigger, input } => {
            let input = input
                .map(|path| {
                    std::fs::read(&path).with_context(|| format!("read {}", path.display()))
                })
                .transpose()?
                .unwrap_or_default();
            let body = json!({"id": find(client, &trigger)?, "input": B64.encode(input)});
            print_value(output, &call(client, "FireSandboxTrigger", &body, START)?)
        }
        TriggerCmd::Pause { trigger } => pause(client, output, &trigger, true),
        TriggerCmd::Resume { trigger } => pause(client, output, &trigger, false),
        TriggerCmd::Renew { trigger } => {
            let body = json!({"id": find(client, &trigger)?});
            let answer = call(client, "RenewSandboxTriggerSecrets", &body, START)?;
            if output == OutputFormat::Json {
                return print_value(output, &answer);
            }
            secrets(&answer);
            Ok(())
        }
        TriggerCmd::Rm { trigger } => {
            let body = json!({"id": find(client, &trigger)?});
            print_value(output, &call(client, "DeleteSandboxTrigger", &body, START)?)
        }
    }
}

fn pause(client: &ApiClient, output: OutputFormat, trigger: &str, paused: bool) -> Result<()> {
    let body = json!({"id": find(client, trigger)?, "paused": paused});
    print_value(output, &call(client, "PauseSandboxTrigger", &body, START)?)
}
