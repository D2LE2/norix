use anyhow::{bail, Result};
use std::collections::HashSet;
use std::net::{IpAddr, Ipv4Addr, SocketAddr};
use std::path::Path;
use std::sync::Mutex;
use tracing::warn;

use crate::client::{DesiredManagedDatabase, ObservedManagedDatabase};
use crate::compose_model::project_network_name;
use crate::managed_db_ops;
use crate::managed_replica;
use crate::runtime::Runtime;

impl Runtime {
    pub async fn reconcile_managed_databases(
        &self,
        desired: &[DesiredManagedDatabase],
        workdir: &Path,
    ) -> Vec<ObservedManagedDatabase> {
        let mut out = Vec::with_capacity(desired.len());
        managed_replica::close_doors(desired);
        managed_replica::load_generations(workdir);
        for item in desired {
            if managed_replica::superseded(item) {
                // A late order is replaced in a moment. A panel that went back in time is not.
                if let Some(observed) = managed_replica::explain_old_orders(item) {
                    out.push(observed);
                }
                continue;
            }
            // Before following it: the agent can stop at any moment.
            managed_replica::save_generations(workdir);
            let mut observed = match self.reconcile_managed_one(item, workdir).await {
                Ok(observed) => observed,
                Err(error) => ObservedManagedDatabase {
                    id: item.id.clone(),
                    status: "failed".into(),
                    message: error.to_string(),
                    host_port: item.host_port,
                    ..Default::default()
                },
            };
            if observed.status == "ready" && item.action == "run" {
                match managed_replica::role(item) {
                    "primary" => {
                        observed.replication =
                            Some(self.serve_replica(item, &container_name(&item.id)).await)
                    }
                    "" if item.replication.is_some() => {
                        if let Err(error) =
                            self.forget_replica(item, &container_name(&item.id)).await
                        {
                            warn!(database = %item.id, %error, "could not clean what was for the replica; trying again");
                        }
                    }
                    _ => {}
                }
            }
            observed.deleted_backup_files = managed_db_ops::delete_backups(workdir, item);
            out.push(observed);
        }
        out
    }

    async fn reconcile_managed_one(
        &self,
        desired: &DesiredManagedDatabase,
        workdir: &Path,
    ) -> Result<ObservedManagedDatabase> {
        let name = container_name(&desired.id);
        match managed_replica::role(desired) {
            "replica" | "promote" | "remove" => {
                return Ok(self.reconcile_replica(desired, &name).await)
            }
            "stop_primary" => return self.stop_primary(desired, &name).await,
            _ => {}
        }
        if desired.action == "stop" {
            self.remove_for_good(&name).await?;
            return Ok(ObservedManagedDatabase {
                id: desired.id.clone(),
                status: "stopped".into(),
                container_id: String::new(),
                message: String::new(),
                host_port: desired.host_port,
                ..Default::default()
            });
        }
        // A restore stops the container on purpose, so nothing else may touch it meanwhile.
        if let Some(observed) = managed_db_ops::poll(self.bin(), workdir, &name, desired) {
            return Ok(observed);
        }

        // Apps of its environment reach the database by the name of its container (#512).
        let network = network_of(desired)?;
        self.ensure_network(&network).await?;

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
                    "{{.State.Running}} {{.Id}} ,{{range $name, $_ := .NetworkSettings.Networks}}{{$name}},{{end}} {{range .HostConfig.PortBindings}}{{range .}}{{.HostIp}}{{end}}{{end}}"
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
            warn_if_public(&name, inspect.split_whitespace().nth(3));
            // Containers from older versions join without a restart.
            let mut message = String::new();
            if !inspect.contains(&format!(",{network},")) {
                let args =
                    ["network", "connect", network.as_str(), name.as_str()].map(String::from);
                let (joined, out) = self.engine_capture(&args, None).await?;
                if !joined {
                    message = format!("apps cannot reach this database: {}", out.trim());
                    warn!(container = %name, %network, error = %out.trim(), "database is not in the project network");
                }
            }
            return Ok(ObservedManagedDatabase {
                id: desired.id.clone(),
                status: "ready".into(),
                container_id: cid,
                message,
                host_port: desired.host_port,
                ..Default::default()
            });
        }

        let _ = self
            .engine_capture(&["rm".into(), "-f".into(), name.clone()], None)
            .await;

        // An image that is already here is enough: a registry that is down must not stop a database.
        if let Err(error) = self.ensure_image(&desired.image).await {
            warn!(image = %desired.image, %error, "could not pull the image; trying to run it");
        }

        let args = build_run_argv(desired, &name, bind_address(), &network);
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
            ..Default::default()
        })
    }
}

pub(crate) fn network_of(desired: &DesiredManagedDatabase) -> Result<String> {
    match desired.network_name.trim() {
        "" => project_network_name(&desired.project_id),
        of_environment => Ok(of_environment.to_string()),
    }
}

fn container_name(id: &str) -> String {
    let short: String = id.replace('-', "").chars().take(12).collect();
    format!("norix-mdb-{short}")
}

/// Docker publishes ports past ufw, so a database is not reachable from other machines unless the
/// operator asks for it (#370).
pub(crate) fn bind_address() -> IpAddr {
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

pub(crate) fn build_run_argv(
    desired: &DesiredManagedDatabase,
    name: &str,
    bind: IpAddr,
    network: &str,
) -> Vec<String> {
    let host = SocketAddr::new(bind, desired.host_port as u16);
    let mut args = vec![
        "run".into(),
        "-d".into(),
        "--name".into(),
        name.into(),
        "--restart".into(),
        match managed_replica::role(desired) {
            "primary" => "no".into(), // see managed_replica::serve_replica
            // Until managed_replica::forget_replica cleans what was for it.
            "" if desired.replication.is_some() => "no".into(),
            _ => "unless-stopped".into(),
        },
        "--label".into(),
        format!("norix.managed_database_id={}", desired.id),
        "--network".into(),
        network.into(),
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
            let args = build_run_argv(
                &desired,
                "norix-mdb-x",
                parse_bind(bind).unwrap(),
                "norix-p-1",
            );
            assert!(args.windows(2).any(|w| w == ["--network", "norix-p-1"]));
            assert!(args.windows(2).any(|w| w == ["-p", port]), "{args:?}");
            let visible = crate::private_args::hide_values(&args).args;
            assert!(!visible.iter().any(|arg| arg.contains("s3cret")));
        }
        assert_eq!(parse_bind("localhost"), None);
    }
}
