//! `norix databases`: the databases, and the live replica of a PostgreSQL one (#738).

use std::time::{SystemTime, UNIX_EPOCH};

use anyhow::{bail, Context, Result};
use clap::Subcommand;
use serde_json::{json, Value};

use crate::client::ApiClient;
use crate::output::{for_screen, print_value, OutputFormat};

#[derive(Debug, Subcommand)]
pub enum DatabasesCmd {
    /// List them
    Ls {
        /// Only the ones of this project
        #[arg(long)]
        project: Option<String>,
    },
    /// One database and its replica
    Show {
        /// Its name or its id
        database: String,
    },
    /// The most memory that it can use. It changes without stopping the database
    Memory {
        database: String,
        /// In MB, 64 or more. Or `none`: without a limit
        #[arg(value_parser = memory)]
        limit: i64,
    },
    /// A live copy of a PostgreSQL database on another server
    #[command(subcommand)]
    Replica(ReplicaCmd),
}

#[derive(Debug, Subcommand)]
pub enum ReplicaCmd {
    /// Make a replica. The database does not stop
    Add {
        database: String,
        /// The server for it. If you do not say it, Norix chooses one
        #[arg(long)]
        node: Option<String>,
    },
    /// Remove the replica and its data. If a change is half done, the main database starts again
    Rm {
        database: String,
        #[arg(long)]
        yes: bool,
    },
    /// Make the replica the main database, and deploy its apps there
    Promote {
        database: String,
        #[arg(long)]
        yes: bool,
        /// The server of the main database is off or lost, and will not come back to write. What did
        /// not reach the replica is lost
        #[arg(long)]
        primary_is_lost: bool,
    },
}

pub fn run(client: &ApiClient, output: OutputFormat, command: DatabasesCmd) -> Result<()> {
    let call = |method: &str, body: Value| {
        client.connect_json(&format!("/v1.DatabaseService/{method}"), &body)
    };
    let find = |wanted: &str| -> Result<Value> {
        let body = call("ListManagedDatabases", json!({}))?;
        let all = body["databases"].as_array().cloned().unwrap_or_default();
        let mut found = all
            .into_iter()
            .filter(|item| item["id"] == wanted || item["name"] == wanted);
        let first = found
            .next()
            .with_context(|| format!("there is no database {wanted:?}"))?;
        if found.next().is_some() {
            bail!("more than one database is called {wanted:?}: use the id (norix databases ls)");
        }
        Ok(first)
    };
    let body = match command {
        DatabasesCmd::Ls { project } => {
            let body = call("ListManagedDatabases", json!({ "projectId": project }))?;
            if output != OutputFormat::Json {
                for item in body["databases"].as_array().into_iter().flatten() {
                    let kind = text(item, "engine")
                        .rsplit('_')
                        .next()
                        .unwrap_or_default()
                        .to_lowercase();
                    println!(
                        "{}  {:<10} {:<12} {}",
                        text(item, "id"),
                        for_screen(&kind),
                        text(item, "status"),
                        for_screen(text(item, "name"))
                    );
                }
                return Ok(());
            }
            body
        }
        DatabasesCmd::Show { database } => {
            let body = call(
                "GetManagedDatabase",
                json!({ "id": find(&database)?["id"] }),
            )?;
            if output != OutputFormat::Json {
                for line in describe(&body, now()) {
                    println!("{}", for_screen(&line));
                }
                return Ok(());
            }
            body
        }
        DatabasesCmd::Memory { database, limit } => {
            let body = call(
                "SetManagedDatabaseMemory",
                json!({ "id": find(&database)?["id"], "memoryLimitMb": limit }),
            )?;
            if output != OutputFormat::Json {
                println!("Saved. Its node applies it in a few seconds.");
                return Ok(());
            }
            body
        }
        DatabasesCmd::Replica(ReplicaCmd::Add { database, node }) => {
            let node = match node {
                Some(node) => crate::find_node(client, &node)?.0,
                None => String::new(),
            };
            let body = call(
                "AddManagedDatabaseReplica",
                json!({ "id": find(&database)?["id"], "nodeId": node }),
            )?;
            if output != OutputFormat::Json {
                println!(
                    "Norix is copying it to {}. See how it goes: norix databases show {}",
                    for_screen(text(&body["replica"], "nodeName")),
                    for_screen(&database)
                );
                return Ok(());
            }
            body
        }
        DatabasesCmd::Replica(ReplicaCmd::Rm { database, yes }) => {
            let id = find(&database)?["id"].clone();
            let body = call("GetManagedDatabase", json!({ "id": id }))?;
            let replicas = body["replicas"].as_array().cloned().unwrap_or_default();
            let mut chosen: Vec<&Value> = replicas
                .iter()
                .filter(|r| !matches!(text(r, "status"), "removing" | "old_primary"))
                .collect();
            if chosen.is_empty() {
                chosen = replicas
                    .iter()
                    .filter(|r| r["status"] == "old_primary")
                    .collect();
            }
            let replica = chosen.first().context("this database has no replica")?;
            if !yes {
                bail!(
                    "this removes the copy on {}; repeat it with --yes",
                    text(replica, "nodeName")
                );
            }
            let body = call(
                "RemoveManagedDatabaseReplica",
                json!({ "id": id, "replicaId": replica["id"] }),
            )?;
            if output != OutputFormat::Json {
                println!(
                    "Removed the copy on {}",
                    for_screen(text(replica, "nodeName"))
                );
                return Ok(());
            }
            body
        }
        DatabasesCmd::Replica(ReplicaCmd::Promote {
            database,
            yes,
            primary_is_lost,
        }) => {
            let id = find(&database)?["id"].clone();
            if !yes {
                let body = call("GetManagedDatabase", json!({ "id": id }))?;
                for line in describe(&body, now()) {
                    println!("{}", for_screen(&line));
                }
                bail!("the database stops for some seconds, and its apps are deployed on the other server; repeat it with --yes");
            }
            let body = call(
                "PromoteManagedDatabaseReplica",
                json!({ "id": id, "primaryIsLost": primary_is_lost }),
            )?;
            if output != OutputFormat::Json {
                println!(
                    "The replica on {} takes its place. See how it goes: norix databases show {}",
                    for_screen(text(&body["replica"], "nodeName")),
                    for_screen(&database)
                );
                return Ok(());
            }
            body
        }
    };
    print_value(output, &body)
}

fn memory(text: &str) -> Result<i64> {
    if text == "none" {
        return Ok(0);
    }
    text.parse().context("write a number of MB, or none")
}

fn text<'a>(value: &'a Value, key: &str) -> &'a str {
    value[key].as_str().unwrap_or_default()
}

/// The API writes the large numbers as text.
fn number(value: &Value) -> i64 {
    value
        .as_i64()
        .or_else(|| value.as_str()?.parse().ok())
        .unwrap_or_default()
}

fn now() -> i64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map_or(0, |time| time.as_secs() as i64)
}

fn describe(body: &Value, now: i64) -> Vec<String> {
    let database = &body["database"];
    let mut lines = vec![format!(
        "{}  {}",
        text(database, "name"),
        text(database, "status")
    )];
    if !text(database, "lastError").is_empty() {
        lines.push(format!("  {}", text(database, "lastError")));
    }
    lines.push(match number(&database["memoryLimitMb"]) {
        0 => "  memory: no limit".into(),
        mb => format!("  memory: {mb} MB at most"),
    });
    for replica in body["replicas"].as_array().into_iter().flatten() {
        let node = text(replica, "nodeName");
        let safe = number(&replica["safeUntil"]);
        lines.push(match text(replica, "status") {
            "old_primary" if replica["stopped"] == true => format!("  the main one was on {node}. It is stopped, and its data is still in the volume {}", text(replica, "volumeName")),
            "old_primary" => format!("  the main one was on {node}. Norix stops it when that server answers"),
            "removing" => format!("  the replica on {node} is being removed"),
            "stopping_primary" => format!("  changing to {node}: the main one is stopping"),
            "promoting" => format!("  changing to {node}: the replica is taking its place"),
            _ if safe == 0 => format!("  replica on {node}: making the first copy"),
            status => format!(
                "  replica on {node}: {}, {} KB behind. It has all that was written until {} seconds ago",
                if status == "failed" { "stopped" } else if replica["connected"] == true { "connected" } else { "not connected" },
                number(&replica["behindBytes"]).div_euclid(1024),
                (now - safe).max(0),
            ),
        });
        if !text(replica, "lastError").is_empty() {
            lines.push(format!("  {}", text(replica, "lastError")));
        }
    }
    lines
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn says_how_far_the_replica_is() {
        let body = json!({
            "database": {"name": "shop", "status": "ready"},
            "replicas": [{"nodeName": "b", "status": "ready", "connected": true, "behindBytes": "2048", "safeUntil": "90"}],
        });
        assert_eq!(
            describe(&body, 100)[2],
            "  replica on b: connected, 2 KB behind. It has all that was written until 10 seconds ago"
        );
    }
}
