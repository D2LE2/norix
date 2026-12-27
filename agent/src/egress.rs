//! Limits which internet addresses an app can reach (#645).
//!
//! The rules match the Docker bridge of the project, not only the app: there, a container that
//! the agent does not know yet has no internet. So a limited app that starts with a new IP is not
//! open. The rest of the project gets its internet back in the next refresh.

use std::collections::{BTreeMap, BTreeSet};
use std::fs;
use std::net::IpAddr;
use std::path::{Path, PathBuf};
use std::process::Stdio;
use std::sync::Arc;
use std::time::Duration;

use anyhow::{bail, Context, Result};
use serde_json::Value;
use tokio::io::AsyncWriteExt;
use tokio::process::Command;
use tokio::sync::Mutex;
use tracing::warn;

use crate::client::DesiredEgressLimit;
use crate::compose_model::project_network_name;
use crate::fsutil::{private_dir, write_private};
use crate::runtime::Runtime;

const REFRESH: Duration = Duration::from_secs(5);
/// The container engine or `nft` may hang; the agent must not wait for them forever.
const COMMAND_TIMEOUT: Duration = Duration::from_secs(20);

#[derive(Clone)]
pub struct EgressGuard {
    runtime: Runtime,
    file: PathBuf,
    limits: Arc<Mutex<Vec<DesiredEgressLimit>>>,
}

impl EgressGuard {
    /// Uses the limits of the last run at once: the panel may be down when the node starts.
    pub fn start(runtime: Runtime, workdir: &Path) -> Self {
        let file = workdir.join("network").join("egress.json");
        let saved = fs::read(&file)
            .ok()
            .and_then(|raw| serde_json::from_slice(&raw).ok())
            .unwrap_or_default();
        let guard = Self {
            runtime,
            file,
            limits: Arc::new(Mutex::new(saved)),
        };
        let background = guard.clone();
        tokio::spawn(async move {
            let mut last_error = String::new();
            loop {
                if !background.limits.lock().await.is_empty() {
                    let error = match background.refresh().await {
                        Ok(()) => String::new(),
                        Err(error) => format!("{error:#}"),
                    };
                    if !error.is_empty() && error != last_error {
                        warn!(%error, "could not limit the internet access of the apps");
                    }
                    last_error = error;
                }
                tokio::time::sleep(REFRESH).await;
            }
        });
        guard
    }

    /// Call it before the apps start: their network is limited first.
    pub async fn set(&self, limits: &[DesiredEgressLimit]) {
        {
            let mut current = self.limits.lock().await;
            if *current != limits {
                *current = limits.to_vec();
                if let Err(error) = self.save(limits) {
                    warn!(%error, "could not save the internet limits");
                }
            }
        }
        for limit in limits {
            if let Some(network) = network_of(limit) {
                if let Err(error) = self.runtime.ensure_network(&network).await {
                    warn!(%error, %network, "could not create the network of a limited app");
                }
            }
        }
        // The result is reported by the refresh after the apps start.
        let _ = self.refresh().await;
    }

    fn save(&self, limits: &[DesiredEgressLimit]) -> Result<()> {
        if let Some(dir) = self.file.parent() {
            private_dir(dir)?;
        }
        write_private(&self.file, serde_json::to_vec(limits)?)?;
        Ok(())
    }

    /// Reads the containers and replaces the rules in one step.
    pub async fn refresh(&self) -> Result<()> {
        // The lock is held until the end: an old view must not replace a newer one.
        let limits = self.limits.lock().await;
        let mut networks = Vec::new();
        if !limits.is_empty() {
            let containers = self.containers().await?;
            let names = limited_networks(&limits, &containers);
            if !names.is_empty() {
                let mut args = vec!["network", "inspect"];
                args.extend(names.iter().map(String::as_str));
                // A network that does not exist fails the command, but the rest is printed.
                let raw = run(self.runtime.bin(), &args, None, true).await?;
                networks = parse_networks(&raw, &containers)?;
            }
        }
        let rules = render(&limits, &networks, &resolvers());
        run("nft", &["-f", "-"], Some(&rules), false).await?;
        Ok(())
    }

    /// All of them, also stopped and not from Norix: one that is in a network but not here has just
    /// started, and nobody knows yet if it has a limit.
    async fn containers(&self) -> Result<Vec<Container>> {
        let raw = run(
            self.runtime.bin(),
            &[
                "ps",
                "--all",
                "--no-trunc",
                "--format",
                "{{.ID}}|{{.Label \"norix.workload_id\"}}|{{.Label \"norix.replica_id\"}}|{{.Networks}}",
            ],
            None,
            false,
        )
        .await?;
        Ok(raw.lines().filter_map(Container::parse).collect())
    }
}

async fn run(bin: &str, args: &[&str], stdin: Option<&str>, partial_ok: bool) -> Result<String> {
    let mut child = Command::new(bin)
        .args(args)
        .stdin(if stdin.is_some() {
            Stdio::piped()
        } else {
            Stdio::null()
        })
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .kill_on_drop(true)
        .spawn()
        .map_err(|error| match error.kind() {
            std::io::ErrorKind::NotFound => anyhow::anyhow!("{bin} is not installed on this node"),
            _ => anyhow::anyhow!("{bin}: {error}"),
        })?;
    let work = async {
        if let (Some(text), Some(mut pipe)) = (stdin, child.stdin.take()) {
            // `nft` may end early on an error, and that error is what matters.
            let _ = pipe.write_all(text.as_bytes()).await;
        }
        child.wait_with_output().await
    };
    let output = tokio::time::timeout(COMMAND_TIMEOUT, work)
        .await
        .with_context(|| format!("{bin} did not answer"))??;
    if !output.status.success() && !partial_ok {
        let stderr = String::from_utf8_lossy(&output.stderr);
        bail!(
            "{bin}: {}",
            stderr.lines().next().unwrap_or("failed").trim()
        );
    }
    Ok(String::from_utf8_lossy(&output.stdout).into_owned())
}

#[derive(Debug, Clone, PartialEq)]
struct Container {
    id: String,
    workload_id: String,
    /// False before #315: there `norix.workload_id` had the replica id, so the app is not known.
    known: bool,
    networks: Vec<String>,
}

impl Container {
    fn parse(line: &str) -> Option<Self> {
        let mut parts = line.trim().split('|');
        let (id, workload_id, replica_id, networks) =
            (parts.next()?, parts.next()?, parts.next()?, parts.next()?);
        Some(Self {
            id: id.into(),
            workload_id: workload_id.into(),
            known: workload_id.is_empty() || !replica_id.is_empty(),
            networks: networks
                .split(',')
                .filter(|name| !name.is_empty())
                .map(String::from)
                .collect(),
        })
    }
}

#[derive(Debug, Default, PartialEq)]
struct Network {
    bridge: String,
    /// Address of each member and the app that it belongs to. `None`: it is not from Norix.
    members: Vec<(IpAddr, Option<String>)>,
}

/// `None`: the app does not start here, but an old copy may still run.
fn network_of(limit: &DesiredEgressLimit) -> Option<String> {
    match limit.network_name.trim() {
        "" => project_network_name(&limit.project_id).ok(),
        name => Some(name.into()),
    }
}

fn limited_networks(limits: &[DesiredEgressLimit], containers: &[Container]) -> BTreeSet<String> {
    let of_containers = containers
        .iter()
        .filter(|c| {
            limits
                .iter()
                .any(|limit| limit.workload_id == c.workload_id)
        })
        .flat_map(|c| c.networks.iter().cloned());
    limits
        .iter()
        .filter_map(network_of)
        .chain(of_containers)
        .collect()
}

fn parse_networks(raw: &str, containers: &[Container]) -> Result<Vec<Network>> {
    let parsed: Vec<Value> = serde_json::from_str(raw).context("read the container networks")?;
    let by_id: BTreeMap<&str, &Container> = containers.iter().map(|c| (c.id.as_str(), c)).collect();
    parsed
        .iter()
        .map(|network| {
            let id = network["Id"].as_str().unwrap_or_default();
            let bridge = match network["Options"]["com.docker.network.bridge.name"].as_str() {
                Some(name) if !name.is_empty() => name.to_string(),
                _ => format!("br-{}", id.get(..12).unwrap_or_default()),
            };
            let valid = |c: char| c.is_ascii_alphanumeric() || "-_.".contains(c);
            if network["Driver"] != "bridge" || bridge.len() < 4 || !bridge.chars().all(valid) {
                bail!("this container engine does not say which bridge it uses");
            }
            let mut members = Vec::new();
            for (id, info) in network["Containers"].as_object().into_iter().flatten() {
                let Some(owner) = by_id.get(id.as_str()).filter(|c| c.known) else {
                    continue; // Not known, so it stays without internet.
                };
                let app = (!owner.workload_id.is_empty()).then(|| owner.workload_id.clone());
                for key in ["IPv4Address", "IPv6Address"] {
                    let address = info[key].as_str().unwrap_or_default();
                    if let Ok(ip) = address.split('/').next().unwrap_or_default().parse() {
                        members.push((ip, app.clone()));
                    }
                }
            }
            Ok(Network { bridge, members })
        })
        .collect()
}

/// DNS servers of the node. Docker may ask them from the network of the container.
fn resolvers() -> Vec<IpAddr> {
    let mut found = BTreeSet::new();
    for path in ["/etc/resolv.conf", "/run/systemd/resolve/resolv.conf"] {
        for line in fs::read_to_string(path).unwrap_or_default().lines() {
            let mut words = line.split_whitespace();
            if words.next() == Some("nameserver") {
                if let Some(Ok(ip)) = words.next().map(str::parse::<IpAddr>) {
                    if !ip.is_loopback() {
                        found.insert(ip);
                    }
                }
            }
        }
    }
    found.into_iter().collect()
}

/// The panel checks the addresses too. Only parsed values go into the rules, never the text.
fn parse_range(text: &str) -> Option<(IpAddr, u8)> {
    let (address, prefix) = match text.trim().split_once('/') {
        Some((address, prefix)) => (address, Some(prefix.parse::<u8>().ok()?)),
        None => (text.trim(), None),
    };
    let ip: IpAddr = address.parse().ok()?;
    let max = if ip.is_ipv4() { 32 } else { 128 };
    let prefix = prefix.unwrap_or(max);
    (prefix <= max).then_some((ip, prefix))
}

fn family(ip: &IpAddr) -> &'static str {
    if ip.is_ipv4() {
        "ip"
    } else {
        "ip6"
    }
}

fn render(limits: &[DesiredEgressLimit], networks: &[Network], resolvers: &[IpAddr]) -> String {
    // `table` first, so that `delete` works when the table does not exist.
    let mut out = String::from("table inet norix_egress\ndelete table inet norix_egress\n");
    if networks.is_empty() {
        return out;
    }
    out.push_str(
        "table inet norix_egress {\n  chain forward {\n    type filter hook forward priority -10; policy accept;\n    ct direction reply accept\n",
    );
    for network in networks {
        let from = format!("    iifname \"{}\"", network.bridge);
        out.push_str(&format!("{from} oifname \"{}\" accept\n", network.bridge));
        for (ip, workload_id) in &network.members {
            let source = format!("{from} {} saddr {ip}", family(ip));
            let limit = workload_id
                .as_ref()
                .and_then(|id| limits.iter().find(|limit| &limit.workload_id == id));
            let Some(limit) = limit else {
                out.push_str(&format!("{source} accept\n"));
                continue;
            };
            let same_family = |other: &IpAddr| other.is_ipv4() == ip.is_ipv4();
            for (address, prefix) in limit.allowed.iter().filter_map(|text| parse_range(text)) {
                if same_family(&address) {
                    let to = family(&address);
                    out.push_str(&format!("{source} {to} daddr {address}/{prefix} accept\n"));
                }
            }
            if !limit.allowed.is_empty() {
                for server in resolvers.iter().filter(|server| same_family(server)) {
                    let to = family(server);
                    out.push_str(&format!(
                        "{source} {to} daddr {server} meta l4proto {{ tcp, udp }} th dport 53 accept\n"
                    ));
                }
            }
        }
        out.push_str(&format!("{from} reject with icmpx type admin-prohibited\n"));
    }
    out.push_str("  }\n}\n");
    out
}

#[cfg(test)]
#[path = "egress_test.rs"]
mod tests;
