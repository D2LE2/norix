use anyhow::{bail, Result};
use std::collections::HashSet;
use std::net::{IpAddr, Ipv4Addr, SocketAddr};
use std::sync::Mutex;
use tracing::{info, warn};

use crate::client::{DesiredManagedDatabase, ObservedManagedDatabase};
use crate::runtime::Runtime;

impl Runtime {
    pub async fn reconcile_managed_databases(
        &self,
        desired: &[DesiredManagedDatabase],
    ) -> Vec<ObservedManagedDatabase> {
        let mut out = Vec::with_capacity(desired.len());
        for item in desired {
            match self.reconcile_managed_one(item).await {
                Ok(obs) => out.push(obs),
                Err(error) => out.push(ObservedManagedDatabase {
                    id: item.id.clone(),
                    status: "failed".into(),
                    container_id: String::new(),
                    message: error.to_string(),
                    host_port: item.host_port,
                }),
            }
        }
        out
    }

    async fn reconcile_managed_one(
        &self,
        desired: &DesiredManagedDatabase,
    ) -> Result<ObservedManagedDatabase> {
        let name = format!(
            "norix-mdb-{}",
            desired
                .id
                .replace('-', "")
                .chars()
                .take(12)
                .collect::<String>()
        );
        if desired.action == "stop" {
            let _ = self
                .engine_capture(&["rm".into(), "-f".into(), name.clone()], None)
                .await?;
            return Ok(ObservedManagedDatabase {
                id: desired.id.clone(),
                status: "stopped".into(),
                container_id: String::new(),
                message: String::new(),
                host_port: desired.host_port,
            });
        }

        if !desired.volume_name.is_empty() {
            let _ = self
                .engine_capture(
                    &[
                        "volume".into(),
                        "create".into(),
                        desired.volume_name.clone(),
                    ],
                    None,
                )
                .await;
        }

        let (running, inspect) = self
            .engine_capture(
                &[
                    "inspect".into(),
                    "-f".into(),
                    "{{.State.Running}} {{.Id}} {{range .HostConfig.PortBindings}}{{range .}}{{.HostIp}}{{end}}{{end}}"
                        .into(),
                    name.clone(),
                ],
                None,
            )
            .await?;
        if running && inspect.trim().starts_with("true") {
            let cid = inspect
                .split_whitespace()
                .nth(1)
                .unwrap_or_default()
                .to_string();
            warn_if_public(&name, inspect.split_whitespace().nth(2));
            return Ok(ObservedManagedDatabase {
                id: desired.id.clone(),
                status: "ready".into(),
                container_id: cid,
                message: String::new(),
                host_port: desired.host_port,
            });
        }

        let _ = self
            .engine_capture(&["rm".into(), "-f".into(), name.clone()], None)
            .await;

        let (ok_pull, pull_out) = self
            .engine_capture(&["pull".into(), desired.image.clone()], None)
            .await?;
        if !ok_pull {
            info!(image = %desired.image, out = %pull_out, "managed db pull soft-failed; trying run");
        }

        let args = build_run_argv(desired, &name, bind_address());
        let (ok, out) = self.engine_capture(&args, None).await?;
        if !ok {
            bail!("docker run managed db failed: {}", out.trim());
        }
        let cid = out.trim().chars().take(64).collect::<String>();
        // Brief wait so engines can accept connections before we mark ready.
        tokio::time::sleep(std::time::Duration::from_secs(2)).await;
        Ok(ObservedManagedDatabase {
            id: desired.id.clone(),
            status: "ready".into(),
            container_id: cid,
            message: String::new(),
            host_port: desired.host_port,
        })
    }
}

/// Docker publishes ports past ufw, so a database is not reachable from other machines unless the
/// operator asks for it (#370).
fn bind_address() -> IpAddr {
    let value = std::env::var("NORIX_MANAGED_DB_BIND").unwrap_or_default();
    parse_bind(&value).unwrap_or_else(|| {
        warn!(%value, "NORIX_MANAGED_DB_BIND is not an IP address; using 127.0.0.1");
        Ipv4Addr::LOCALHOST.into()
    })
}

fn parse_bind(value: &str) -> Option<IpAddr> {
    match value.trim() {
        "" => Some(Ipv4Addr::LOCALHOST.into()),
        value => value.parse().ok(),
    }
}

/// Containers from older versions keep their address: a new one means a restart of the database.
fn warn_if_public(name: &str, host_ip: Option<&str>) {
    static WARNED: Mutex<Option<HashSet<String>>> = Mutex::new(None);
    let public = host_ip
        .and_then(|ip| ip.parse::<IpAddr>().ok())
        .is_none_or(|ip| ip.is_unspecified());
    if !public || bind_address().is_unspecified() {
        return;
    }
    let mut warned = WARNED.lock().unwrap_or_else(|error| error.into_inner());
    if warned.get_or_insert_default().insert(name.to_string()) {
        warn!(
            container = name,
            "this database accepts connections from other machines; to close it, remove the \
             container and the agent creates it again with the same data"
        );
    }
}

fn build_run_argv(desired: &DesiredManagedDatabase, name: &str, bind: IpAddr) -> Vec<String> {
    let host = SocketAddr::new(bind, desired.host_port as u16);
    let mut args = vec![
        "run".into(),
        "-d".into(),
        "--name".into(),
        name.into(),
        "--restart".into(),
        "unless-stopped".into(),
        "--label".into(),
        format!("norix.managed_database_id={}", desired.id),
        "-p".into(),
        format!("{host}:{}", desired.container_port),
    ];
    for (k, v) in &desired.env_vars {
        args.push("-e".into());
        args.push(format!("{k}={v}"));
    }
    if !desired.volume_name.is_empty() && !desired.volume_mount_path.is_empty() {
        args.push("-v".into());
        args.push(format!(
            "{}:{}",
            desired.volume_name, desired.volume_mount_path
        ));
    }
    args.push(desired.image.clone());
    args.extend(desired.command.iter().cloned());
    args
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn publishes_only_where_asked() {
        let desired: DesiredManagedDatabase = serde_json::from_value(serde_json::json!({
            "id": "db", "image": "redis:7-alpine", "hostPort": 18500, "containerPort": 6379,
            "envVars": {"REDISCLI_AUTH": "s3cret"}, "command": ["sh", "-c", "x"],
        }))
        .unwrap();
        for (bind, port) in [
            ("", "127.0.0.1:18500:6379"),
            ("10.8.0.2", "10.8.0.2:18500:6379"),
            ("::1", "[::1]:18500:6379"),
            ("0.0.0.0", "0.0.0.0:18500:6379"),
        ] {
            let args = build_run_argv(&desired, "norix-mdb-x", parse_bind(bind).unwrap());
            assert!(args.windows(2).any(|w| w == ["-p", port]), "{args:?}");
            let visible = crate::private_args::hide_values(&args).args;
            assert!(!visible.iter().any(|arg| arg.contains("s3cret")));
        }
        assert_eq!(parse_bind("localhost"), None);
    }
}
