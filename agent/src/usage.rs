//! What each app and each managed database uses (#820).
//!
//! Every 30 seconds it asks Docker, through its socket, and the next heartbeat takes the answer. The use of
//! the processor is the difference between two readings, so a new container has no data in the first one.

use std::collections::HashMap;
use std::sync::Mutex;
use std::time::Duration;

use anyhow::Result;
use reqwest::Client;
use serde::Serialize;
use serde_json::Value;
use tokio::time::{interval, MissedTickBehavior};
use tracing::{debug, warn};

use crate::log_drains::{docker, docker_socket};

const EVERY: Duration = Duration::from_secs(30);

static LAST: Mutex<Vec<AppUsage>> = Mutex::new(Vec::new());

/// Of one container, or of all the ones of a service of a Compose app. The panel checks that it is of this node.
#[derive(Debug, Clone, PartialEq, Serialize)]
#[serde(rename_all = "camelCase")]
pub(crate) struct AppUsage {
    #[serde(skip_serializing_if = "String::is_empty")]
    replica_id: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    database_id: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    stack_id: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    service: String,
    /// Of the whole node.
    cpu_percent: f64,
    memory_bytes: u64,
    /// 0: without a limit.
    memory_limit_bytes: u64,
}

impl AppUsage {
    fn same_service(&self, other: &Self) -> bool {
        !self.stack_id.is_empty()
            && (&self.stack_id, &self.service) == (&other.stack_id, &other.service)
    }

    /// Another container of the same service. If one of them has no limit, the service has none.
    fn add(&mut self, other: &Self) {
        self.cpu_percent = (self.cpu_percent + other.cpu_percent).min(100.0);
        self.memory_bytes += other.memory_bytes;
        self.memory_limit_bytes = match (self.memory_limit_bytes, other.memory_limit_bytes) {
            (0, _) | (_, 0) => 0,
            (one, another) => one + another,
        };
    }
}

/// What the counters of a container say at one moment.
#[derive(Debug, Clone, Copy, PartialEq)]
pub(crate) struct Reading {
    /// Since the container started.
    pub cpu_nanos: u64,
    /// Of all the processors of the node together, since the node started.
    system_nanos: u64,
    pub memory_bytes: u64,
    memory_limit_bytes: u64,
    pub received_bytes: u64,
    pub sent_bytes: u64,
}

/// The heartbeat takes the last measure: nobody sends it twice.
pub(crate) fn take() -> Vec<AppUsage> {
    std::mem::take(&mut *last())
}

/// The heartbeat did not arrive. A newer measure is better.
pub(crate) fn give_back(usage: Vec<AppUsage>) {
    let mut last = last();
    if last.is_empty() {
        *last = usage;
    }
}

fn last() -> std::sync::MutexGuard<'static, Vec<AppUsage>> {
    LAST.lock().unwrap_or_else(|broken| broken.into_inner())
}

pub(crate) fn start(node_memory_mb: i64) {
    let socket = match docker_socket() {
        Ok(socket) => socket,
        Err(error) => return warn!(%error, "the use of the apps cannot be measured"),
    };
    tokio::spawn(async move {
        let mut before = HashMap::new();
        let mut turns = interval(EVERY);
        turns.set_missed_tick_behavior(MissedTickBehavior::Delay);
        loop {
            turns.tick().await;
            match measure(&socket, &mut before, (node_memory_mb.max(0) as u64) << 20).await {
                Ok(usage) => *last() = usage,
                Err(error) => {
                    warn!(error = %format!("{error:#}"), "could not measure the apps");
                }
            }
        }
    });
}

async fn measure(
    socket: &Client,
    before: &mut HashMap<String, Reading>,
    node_memory: u64,
) -> Result<Vec<AppUsage>> {
    let mut now = HashMap::new();
    let mut out: Vec<AppUsage> = Vec::new();
    for label in [
        "norix.workload_id",
        "norix.managed_database_id",
        "norix.stack_id",
    ] {
        let path = format!("/containers/json?filters=%7B%22label%22%3A%5B%22{label}%22%5D%7D");
        let list: Vec<Value> = serde_json::from_slice(&docker(socket, &path, 32 << 20).await?)?;
        for (id, owner) in list.iter().filter_map(container) {
            if now.contains_key(&id) {
                continue; // it has two of the labels
            }
            let reading = match read(socket, &id).await {
                Ok(reading) => reading,
                Err(error) => {
                    debug!(error = %format!("{error:#}"), container = id, "could not measure it");
                    continue; // it has just stopped, for example
                }
            };
            if let Some(cpu_percent) = before.get(&id).and_then(|old| cpu(old, &reading)) {
                let limit = reading.memory_limit_bytes;
                let one = AppUsage {
                    cpu_percent,
                    memory_bytes: reading.memory_bytes,
                    // Docker says the memory of the node when there is no limit.
                    memory_limit_bytes: if limit >= node_memory { 0 } else { limit },
                    ..owner
                };
                match out.iter_mut().find(|other| other.same_service(&one)) {
                    Some(service) => service.add(&one),
                    None => out.push(one),
                }
            }
            now.insert(id, reading);
        }
    }
    *before = now;
    Ok(out)
}

/// Its id, and whose it is. An image can have these labels too, so what Norix puts itself decides: a replica
/// always has both labels, and a database has the name that Norix gives it. A container of a Compose app cannot
/// have a name of Norix that is not the one of its app (compose_guard.rs).
fn container(item: &Value) -> Option<(String, AppUsage)> {
    let label = |name: &str| {
        item["Labels"][name]
            .as_str()
            .unwrap_or_default()
            .to_string()
    };
    let id = item["Id"]
        .as_str()
        .filter(|id| id.chars().all(|c| c.is_ascii_hexdigit()))?;
    let (mut replica_id, mut database_id) = (String::new(), String::new());
    let (mut stack_id, mut service) = (label("norix.stack_id"), String::new());
    let name = item["Names"][0].as_str().unwrap_or_default();
    let project: String = stack_id.replace('-', "").chars().take(12).collect();
    if !stack_id.is_empty()
        && (!name.starts_with("/norix-") || name.starts_with(&format!("/norix-{project}-")))
    {
        service = label("com.docker.compose.service");
        if service.is_empty() {
            return None;
        }
    } else if label("norix.workload_id").is_empty() {
        stack_id.clear();
        database_id = label("norix.managed_database_id");
        if !name.starts_with("/norix-mdb-") || database_id.is_empty() {
            return None;
        }
    } else {
        stack_id.clear();
        replica_id = label("norix.replica_id");
        if replica_id.is_empty() {
            return None;
        }
    }
    let owner = AppUsage {
        replica_id,
        database_id,
        stack_id,
        service,
        cpu_percent: 0.0,
        memory_bytes: 0,
        memory_limit_bytes: 0,
    };
    Some((id.into(), owner))
}

/// Which part of the whole node it used between two readings. None when the counter went down, because the
/// container started again, or when no time passed.
fn cpu(before: &Reading, now: &Reading) -> Option<f64> {
    let used = now.cpu_nanos.checked_sub(before.cpu_nanos)?;
    let all = now
        .system_nanos
        .checked_sub(before.system_nanos)
        .filter(|all| *all > 0)?;
    Some((used as f64 / all as f64 * 100.0).min(100.0))
}

pub(crate) async fn read(socket: &Client, id: &str) -> Result<Reading> {
    let path = format!("/containers/{id}/stats?stream=false&one-shot=true");
    let stats: Value = serde_json::from_slice(&docker(socket, &path, 1 << 20).await?)?;
    Ok(parse(&stats))
}

fn parse(stats: &Value) -> Reading {
    let number = |value: &Value| value.as_u64().unwrap_or_default();
    let memory = &stats["memory_stats"];
    let network = |field: &str| {
        let list = stats["networks"].as_object().into_iter().flatten();
        list.map(|(_, card)| number(&card[field])).sum()
    };
    Reading {
        cpu_nanos: number(&stats["cpu_stats"]["cpu_usage"]["total_usage"]),
        system_nanos: number(&stats["cpu_stats"]["system_cpu_usage"]),
        // As `docker stats`: the files that the system can forget do not count.
        memory_bytes: number(&memory["usage"])
            .saturating_sub(number(&memory["stats"]["inactive_file"])),
        memory_limit_bytes: number(&memory["limit"]),
        received_bytes: network("rx_bytes"),
        sent_bytes: network("tx_bytes"),
    }
}

#[cfg(test)]
#[path = "usage_test.rs"]
mod tests;
