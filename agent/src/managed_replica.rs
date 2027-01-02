//! A PostgreSQL database with a live replica on another node (#738). The primary opens a door in the
//! private network of the nodes, only for connections with TLS, and the replica copies from there.

use std::collections::HashMap;
use std::net::{IpAddr, Ipv4Addr, SocketAddr};
use std::path::Path;
use std::sync::Mutex;
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use anyhow::{bail, Context, Result};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::{TcpListener, TcpStream};
use tokio::process::Command;
use tokio::task::{JoinHandle, JoinSet};
use tracing::{info, warn};

use crate::client::{
    DesiredManagedDatabase, DesiredReplication, ObservedManagedDatabase, ObservedReplication,
};
use crate::managed_db_ops::last_lines;
use crate::runtime::Runtime;

/// The first thing that PostgreSQL clients say to ask for TLS.
const TLS_REQUEST: [u8; 8] = [0, 0, 0, 8, 4, 210, 22, 47];
const MAX_CONNECTIONS: usize = 8;
/// A server that dies does not close its connections. PostgreSQL would wait for it for many minutes, and
/// meanwhile it keeps all that it writes, past its limit.
const STUCK: Duration = Duration::from_secs(60);
const OLD_ORDERS: Duration = Duration::from_secs(60);
const RETRY: Duration = Duration::from_secs(15);

/// None of it needs a restart. `max_slot_wal_keep_size` is the most disk that a stopped replica costs.
const SERVE: &str = r##"set -e
cd "$PGDATA"
umask 077
put() { printf '%s\n' "$2" > "$1.new"; chown postgres:postgres "$1.new"; mv "$1.new" "$1"; }
put norix-replica.crt "$R_CERT"
put norix-replica.key "$R_KEY"
if ! grep -q '^# Norix replica' pg_hba.conf; then
  put pg_hba.conf "# Norix replica: only with TLS, and only to copy
hostssl replication norix_replica all scram-sha-256
host replication norix_replica all reject
host all norix_replica all reject
$(cat pg_hba.conf)"
fi
exec psql -qAt -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" >/dev/null <<'SQL'
\getenv password R_PASSWORD
\getenv slot R_SLOT
SET log_statement = none;
SET log_min_duration_statement = -1;
SET log_min_error_statement = panic;
SELECT 'CREATE ROLE norix_replica LOGIN REPLICATION' WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'norix_replica') \gexec
ALTER ROLE norix_replica PASSWORD :'password';
ALTER SYSTEM SET ssl_cert_file = 'norix-replica.crt';
ALTER SYSTEM SET ssl_key_file = 'norix-replica.key';
ALTER SYSTEM SET ssl = on;
ALTER SYSTEM SET max_slot_wal_keep_size = '2GB';
SELECT pg_reload_conf();
SELECT pg_drop_replication_slot(slot_name) FROM pg_replication_slots WHERE slot_name LIKE 'norix\_%' AND slot_name <> :'slot' AND NOT active;
SELECT pg_create_physical_replication_slot(:'slot', true) WHERE NOT EXISTS (SELECT 1 FROM pg_replication_slots WHERE slot_name = :'slot');
SQL"##;

/// The replica went away: what the primary kept for it goes too.
const FORGET: &str = r#"psql -qAt -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "SELECT pg_terminate_backend(active_pid) FROM pg_replication_slots WHERE slot_name LIKE 'norix\_%' AND active" -c "SELECT pg_sleep(1) FROM pg_replication_slots WHERE slot_name LIKE 'norix\_%' AND active LIMIT 1" -c "SELECT pg_drop_replication_slot(slot_name) FROM pg_replication_slots WHERE slot_name LIKE 'norix\_%'" >/dev/null"#;

const PRIMARY_STATUS: &str = r#"exec psql -qAt -F ' ' -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" <<'SQL'
\getenv slot R_SLOT
SELECT pg_wal_lsn_diff(pg_current_wal_lsn(), '0/0')::bigint, COALESCE(pg_wal_lsn_diff(r.flush_lsn, '0/0')::bigint, 0),
       COALESCE(r.state = 'streaming', false), COALESCE(s.wal_status = 'lost', true)
FROM (SELECT :'slot' AS name) wanted LEFT JOIN pg_replication_slots s ON s.slot_name = wanted.name
LEFT JOIN pg_stat_replication r ON r.pid = s.active_pid;
SQL"#;

const REPLICA_STATUS: &str = r#"exec psql -qAt -F ' ' -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "SELECT pg_is_in_recovery(), COALESCE(pg_wal_lsn_diff(GREATEST(pg_last_wal_receive_lsn(), pg_last_wal_replay_lsn()), '0/0')::bigint, 0), EXISTS (SELECT 1 FROM pg_stat_wal_receiver WHERE status = 'streaming')""#;

const PROMOTE: &str = r#"[ "$(psql -qAt -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c 'SELECT pg_promote(true, 60)')" = t ]"#;

/// `standby.signal` is the last thing written, so it means that the copy is complete. A database that
/// is or was a primary has neither of the two files, and nothing here may touch it.
const COPY: &str = r#"set -e
cd /var/lib/postgresql/data
[ ! -e standby.signal ] || exit 0
if [ -e PG_VERSION ] && [ ! -e backup_label ]; then echo 'the volume has another database' >&2; exit 1; fi
find . -mindepth 1 -delete
chmod 700 .
umask 077
printf '%s\n' "$R_CERT" > /tmp/norix.crt
link="host=$R_HOST port=$R_PORT user=norix_replica sslmode=verify-ca connect_timeout=10"
PGPASSWORD="$R_PASSWORD" pg_basebackup -D . -d "$link sslrootcert=/tmp/norix.crt" -X stream -S "$R_SLOT" --checkpoint=fast --no-password
printf '%s\n' "$R_CERT" > norix-replica.crt
cat >> postgresql.auto.conf <<EOF
primary_conninfo = '$link sslrootcert=/var/lib/postgresql/data/norix-replica.crt password=$R_PASSWORD application_name=$R_SLOT'
primary_slot_name = '$R_SLOT'
EOF
touch standby.signal
sync"#;

const ONLY_A_COPY: &str =
    "cd /var/lib/postgresql/data && { [ ! -e PG_VERSION ] || [ -e standby.signal ] || [ -e backup_label ]; }";

enum Copy {
    Running,
    Done,
    Failed(Instant, String),
}

#[derive(Default)]
struct Memory {
    /// The newest order of each database. Also in a file: after a restart, an old order is still old.
    generations: HashMap<String, i64>,
    loaded: bool,
    changed: bool,
    /// Since when the panel only gives old orders.
    behind: HashMap<String, Instant>,
    /// The slot that each primary already has.
    served: HashMap<String, String>,
    stopped: HashMap<(String, i64), ObservedReplication>,
    copies: HashMap<String, Copy>,
    doors: HashMap<String, (SocketAddr, SocketAddr, JoinHandle<()>)>,
}

static MEMORY: Mutex<Option<Memory>> = Mutex::new(None);

fn memory<T>(with: impl FnOnce(&mut Memory) -> T) -> T {
    let mut memory = MEMORY.lock().unwrap_or_else(|error| error.into_inner());
    with(memory.get_or_insert_default())
}

/// An order can arrive after a newer one. Following it could start a primary that has to stay stopped.
pub(crate) fn superseded(desired: &DesiredManagedDatabase) -> bool {
    let generation = desired.replication.as_ref().map_or(0, |r| r.generation);
    memory(|m| {
        let newest = m.generations.get(&desired.id).copied().unwrap_or_default();
        if generation < newest {
            m.behind
                .entry(desired.id.clone())
                .or_insert_with(Instant::now);
            return true;
        }
        m.behind.remove(&desired.id);
        if generation > newest {
            m.generations.insert(desired.id.clone(), generation);
            m.changed = true;
        }
        false
    })
}

/// What the page of the database says when the panel was restored from a copy older than the last change.
pub(crate) fn explain_old_orders(
    desired: &DesiredManagedDatabase,
) -> Option<ObservedManagedDatabase> {
    let since = memory(|m| m.behind.get(&desired.id).copied())?;
    (since.elapsed() >= OLD_ORDERS).then(|| ObservedManagedDatabase {
        id: desired.id.clone(),
        status: "failed".into(),
        message: "this server has a newer order than the panel, so it changes nothing. It happens after restoring the panel from an old copy: see “After restoring the panel” in the guide of the databases".into(),
        host_port: desired.host_port,
        ..Default::default()
    })
}

const GENERATIONS: &str = "database-orders.json";

pub(crate) fn load_generations(workdir: &Path) {
    if memory(|m| std::mem::replace(&mut m.loaded, true)) {
        return;
    }
    let Ok(text) = std::fs::read(workdir.join(GENERATIONS)) else {
        return;
    };
    match serde_json::from_slice::<HashMap<String, i64>>(&text) {
        Ok(saved) => memory(|m| m.generations = saved),
        Err(error) => warn!(%error, "could not read the last orders of the databases"),
    }
}

pub(crate) fn save_generations(workdir: &Path) {
    let Some(text) = memory(|m| {
        std::mem::take(&mut m.changed)
            .then(|| serde_json::to_vec(&m.generations).ok())
            .flatten()
    }) else {
        return;
    };
    let new = workdir.join("database-orders.tmp");
    let saved = crate::fsutil::write_private(&new, text)
        .and_then(|()| std::fs::rename(&new, workdir.join(GENERATIONS)));
    if let Err(error) = saved {
        memory(|m| m.changed = true);
        warn!(%error, "could not save the last orders of the databases");
    }
}

/// Closes the doors of the databases that do not have a replica anymore.
pub(crate) fn close_doors(desired: &[DesiredManagedDatabase]) {
    memory(|m| {
        m.doors.retain(|id, (_, _, task)| {
            let keep = desired
                .iter()
                .any(|item| item.id == *id && matches!(role(item), "primary" | "stop_primary"));
            if !keep {
                task.abort();
            }
            keep
        })
    });
}

pub(crate) fn role(desired: &DesiredManagedDatabase) -> &str {
    desired.replication.as_ref().map_or("", |r| r.role.as_str())
}

fn open_door(id: &str, listen: SocketAddr, target: SocketAddr) -> Result<()> {
    let open = memory(|m| {
        m.doors
            .get(id)
            .is_some_and(|(at, to, task)| *at == listen && *to == target && !task.is_finished())
    });
    if open {
        return Ok(());
    }
    if let Some((_, _, task)) = memory(|m| m.doors.remove(id)) {
        task.abort();
    }
    let listener = std::net::TcpListener::bind(listen).with_context(|| {
        format!("cannot listen on {listen}: is this server in the private network?")
    })?;
    listener.set_nonblocking(true)?;
    let task = tokio::spawn(serve_door(TcpListener::from_std(listener)?, target));
    memory(|m| m.doors.insert(id.to_string(), (listen, target, task)));
    info!(database = %id, %listen, "the primary waits for its replica");
    Ok(())
}

async fn serve_door(listener: TcpListener, target: SocketAddr) {
    let mut connections = JoinSet::new();
    loop {
        let Ok((client, _)) = listener.accept().await else {
            tokio::time::sleep(Duration::from_secs(1)).await;
            continue;
        };
        while connections.try_join_next().is_some() {}
        if connections.len() < MAX_CONNECTIONS {
            connections.spawn(pass(client, target));
        }
    }
}

/// PostgreSQL would also accept its other users without TLS: here nobody enters without it.
async fn pass(mut client: TcpStream, target: SocketAddr) -> Option<()> {
    let mut first = [0; 8];
    let read = tokio::time::timeout(Duration::from_secs(10), client.read_exact(&mut first)).await;
    read.ok()?.ok()?;
    if first != TLS_REQUEST {
        return None;
    }
    let mut server = TcpStream::connect(target).await.ok()?;
    server.write_all(&first).await.ok()?;
    let (mut from_client, mut to_client) = client.split();
    let (mut from_server, mut to_server) = server.split();
    // The end of one side ends both: half a connection would stay forever.
    tokio::select! {
        _ = copy(&mut from_client, &mut to_server, STUCK) => {}
        _ = copy(&mut from_server, &mut to_client, STUCK) => {}
    }
    Some(())
}

async fn copy(
    from: &mut (impl AsyncReadExt + Unpin),
    to: &mut (impl AsyncWriteExt + Unpin),
    stuck: Duration,
) -> Option<()> {
    let mut buffer = vec![0; 32 * 1024];
    loop {
        let read = from.read(&mut buffer).await.ok().filter(|read| *read > 0)?;
        let written = tokio::time::timeout(stuck, to.write_all(&buffer[..read])).await;
        written.ok()?.ok()?;
    }
}

fn secrets(r: &DesiredReplication) -> [(&'static str, String); 6] {
    [
        ("R_HOST", r.host.clone()),
        ("R_PORT", r.port.to_string()),
        ("R_SLOT", r.slot.clone()),
        ("R_PASSWORD", r.password.clone()),
        ("R_CERT", r.certificate.trim().to_string()),
        ("R_KEY", r.private_key.trim().to_string()),
    ]
}

/// Runs an engine command. The values go in its environment, so they are not in the arguments (#370).
async fn engine(
    bin: &str,
    before: &[&str],
    env: &[(&'static str, String)],
    after: &[&str],
) -> Result<String> {
    let mut command = Command::new(bin);
    crate::compose_guard::hide_own_settings(&mut command);
    command.args(before);
    for (name, value) in env {
        command.args(["-e", name]).env(name, value);
    }
    let output = command.args(after).kill_on_drop(true).output().await?;
    if !output.status.success() {
        bail!("{}", last_lines(&String::from_utf8_lossy(&output.stderr)));
    }
    Ok(String::from_utf8_lossy(&output.stdout).trim().to_string())
}

fn now_ms() -> i64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map_or(0, |time| time.as_millis() as i64)
}

fn observed(
    desired: &DesiredManagedDatabase,
    status: &str,
    mut r: ObservedReplication,
) -> ObservedManagedDatabase {
    r.generation = desired.replication.as_ref().map_or(0, |r| r.generation);
    r.taken_at = now_ms();
    ObservedManagedDatabase {
        id: desired.id.clone(),
        status: status.into(),
        host_port: desired.host_port,
        replication: Some(r),
        ..Default::default()
    }
}

fn state(name: &str) -> ObservedReplication {
    ObservedReplication {
        state: name.into(),
        ..Default::default()
    }
}

fn failed(error: anyhow::Error) -> ObservedReplication {
    ObservedReplication {
        error: format!("{error:#}"),
        ..state("failed")
    }
}

/// What `pg_controldata` says of a stopped database: where its data ends, and if it stopped well.
fn end_of_data(text: &str) -> Result<i64> {
    let value = |name: &str| {
        text.lines()
            .find_map(|line| line.strip_prefix(name))
            .map(str::trim)
            .with_context(|| format!("pg_controldata does not say {name:?}"))
    };
    let state = value("Database cluster state:")?;
    if state != "shut down" {
        bail!("its state is {state:?}");
    }
    let (high, low) = value("Latest checkpoint location:")?
        .split_once('/')
        .context("not a position")?;
    Ok((i64::from_str_radix(high, 16)? << 32) | i64::from_str_radix(low, 16)?)
}

impl Runtime {
    /// Runs in the primary each time, after its container is there.
    pub(crate) async fn serve_replica(
        &self,
        desired: &DesiredManagedDatabase,
        name: &str,
    ) -> ObservedReplication {
        let Some(r) = desired.replication.as_ref() else {
            return ObservedReplication::default();
        };
        let mut result = self
            .try_serve_replica(desired, r, name)
            .await
            .unwrap_or_else(failed);
        result.generation = r.generation;
        result
    }

    async fn try_serve_replica(
        &self,
        desired: &DesiredManagedDatabase,
        r: &DesiredReplication,
        name: &str,
    ) -> Result<ObservedReplication> {
        // Docker must not start it alone after a restart of the server: by then the replica may be the
        // primary. This agent starts it when the panel says so.
        self.set_restart(name, "no").await?;
        if memory(|m| m.served.get(&desired.id) != Some(&r.slot)) {
            engine(
                self.bin(),
                &["exec"],
                &secrets(r),
                &[name, "sh", "-c", SERVE],
            )
            .await
            .context("prepare the database for its replica")?;
            memory(|m| m.served.insert(desired.id.clone(), r.slot.clone()));
        }
        let published = engine(
            self.bin(),
            &[
                "inspect",
                "-f",
                "{{range .HostConfig.PortBindings}}{{range .}}{{.HostIp}}{{end}}{{end}}",
                name,
            ],
            &[],
            &[],
        )
        .await?;
        let ip = match published.parse::<IpAddr>() {
            Ok(ip) if !ip.is_unspecified() => ip,
            _ => Ipv4Addr::LOCALHOST.into(),
        };
        let listen = SocketAddr::new(
            r.host.parse().context("the address of this server")?,
            r.port as u16,
        );
        open_door(
            &desired.id,
            listen,
            SocketAddr::new(ip, desired.host_port as u16),
        )?;
        let taken_at = now_ms();
        let text = engine(
            self.bin(),
            &["exec"],
            &secrets(r)[2..3],
            &[name, "sh", "-c", PRIMARY_STATUS],
        )
        .await?;
        let fields: Vec<&str> = text.split_whitespace().collect();
        let [lsn, confirmed, connected, too_late] = fields[..] else {
            bail!("unexpected answer of PostgreSQL");
        };
        Ok(ObservedReplication {
            lsn: lsn.parse()?,
            confirmed_lsn: confirmed.parse()?,
            connected: connected == "t",
            too_late: too_late == "t",
            taken_at,
            ..state("primary")
        })
    }

    /// The replica is gone: the database is again like the ones that never had one.
    pub(crate) async fn forget_replica(
        &self,
        desired: &DesiredManagedDatabase,
        name: &str,
    ) -> Result<()> {
        memory(|m| m.served.remove(&desired.id));
        if self.restart_policy(name).await? != "no" {
            return Ok(());
        }
        engine(self.bin(), &["exec", name, "sh", "-c", FORGET], &[], &[]).await?;
        self.set_restart(name, "unless-stopped").await
    }

    async fn restart_policy(&self, name: &str) -> Result<String> {
        engine(
            self.bin(),
            &["inspect", "-f", "{{.HostConfig.RestartPolicy.Name}}", name],
            &[],
            &[],
        )
        .await
    }

    async fn set_restart(&self, name: &str, policy: &str) -> Result<()> {
        if self.restart_policy(name).await? != policy {
            engine(self.bin(), &["update", "--restart", policy, name], &[], &[]).await?;
        }
        Ok(())
    }

    /// An error is not a "no": a primary that nobody can see may still accept data.
    async fn is_running(&self, name: &str) -> Result<bool> {
        self.listed(name, "-q").await
    }

    async fn listed(&self, name: &str, which: &str) -> Result<bool> {
        let filter = format!("name=^/?{name}$");
        let ids = engine(self.bin(), &["ps", which, "--filter", &filter], &[], &[]).await?;
        Ok(!ids.is_empty())
    }

    /// Fails while the container is there.
    pub(crate) async fn remove_for_good(&self, name: &str) -> Result<()> {
        let removed = engine(self.bin(), &["rm", "-f", name], &[], &[]).await;
        if self.listed(name, "-aq").await? {
            removed?;
            bail!("the container {name} is still there");
        }
        Ok(())
    }

    /// Stops the primary and says where its data ends. PostgreSQL sends all of it to the replica before.
    pub(crate) async fn stop_primary(
        &self,
        desired: &DesiredManagedDatabase,
        name: &str,
    ) -> Result<ObservedManagedDatabase> {
        let key = (
            desired.id.clone(),
            desired.replication.as_ref().map_or(0, |r| r.generation),
        );
        if self.is_running(name).await? {
            info!(database = %desired.id, "stopping the primary: its replica takes its place");
            self.set_restart(name, "no").await?;
            engine(self.bin(), &["stop", "-t", "120", name], &[], &[]).await?;
        } else if let Some(before) = memory(|m| m.stopped.get(&key).cloned()) {
            return Ok(observed(desired, "stopped", before));
        }
        if self.is_running(name).await? {
            bail!("the primary is still running");
        }
        let volume = format!("{}:/data:ro", desired.volume_name);
        let end = engine(
            self.bin(),
            &[
                "run",
                "--rm",
                "--network",
                "none",
                "-e",
                "LC_ALL=C",
                "-v",
                &volume,
                "--entrypoint",
                "pg_controldata",
                &desired.image,
                "-D",
                "/data",
            ],
            &[],
            &[],
        )
        .await
        .and_then(|text| end_of_data(&text));
        let result = match end {
            Ok(lsn) => ObservedReplication {
                lsn,
                ..state("primary_stopped")
            },
            Err(error) => ObservedReplication {
                error: format!("{error:#}"),
                ..state("primary_stopped")
            },
        };
        memory(|m| m.stopped.insert(key, result.clone()));
        Ok(observed(desired, "stopped", result))
    }

    pub(crate) async fn reconcile_replica(
        &self,
        desired: &DesiredManagedDatabase,
        name: &str,
    ) -> ObservedManagedDatabase {
        let Some(r) = desired.replication.as_ref() else {
            return ObservedManagedDatabase::default();
        };
        let result = match r.role.as_str() {
            "remove" => self.remove_copy(desired, r, name).await,
            "promote" => self.promote_replica(desired, r, name).await,
            "replica" => self.follow_primary(desired, r, name).await,
            other => Err(anyhow::anyhow!(
                "this agent does not know {other:?}; update it"
            )),
        };
        observed(desired, "ready", result.unwrap_or_else(failed))
    }

    async fn follow_primary(
        &self,
        desired: &DesiredManagedDatabase,
        r: &DesiredReplication,
        name: &str,
    ) -> Result<ObservedReplication> {
        if !self.is_running(name).await? {
            return self.start_replica(desired, r, name).await;
        }
        let (in_recovery, lsn, connected) = self.replica_status(name).await?;
        if !in_recovery {
            self.engine_capture(&["stop".into(), name.into()], None)
                .await?;
            bail!("this copy is not a replica anymore, so it was stopped");
        }
        let error = if connected {
            let id = engine(self.bin(), &["inspect", "-f", "{{.Id}}", name], &[], &[]).await?;
            match self.fit_memory(desired, name, &id).await {
                Ok(()) => String::new(),
                Err(error) => format!("its memory could not be changed: {error:#}"),
            }
        } else {
            self.why_alone(r, name).await
        };
        Ok(ObservedReplication {
            lsn,
            connected,
            error,
            ..state("following")
        })
    }

    async fn why_alone(&self, r: &DesiredReplication, name: &str) -> String {
        let (_, logs) = self
            .engine_capture(&["logs", "--tail", "20", name].map(String::from), None)
            .await
            .unwrap_or_default();
        let reason = logs
            .lines()
            .rev()
            .find(|line| line.contains("FATAL"))
            .unwrap_or_default();
        format!(
            "it does not receive data from {}:{}. If the server of the main database has a firewall, it has to let the private network in (wg-norix). {reason}",
            r.host, r.port
        )
    }

    async fn replica_status(&self, name: &str) -> Result<(bool, i64, bool)> {
        let text = engine(
            self.bin(),
            &["exec", name, "sh", "-c", REPLICA_STATUS],
            &[],
            &[],
        )
        .await?;
        let fields: Vec<&str> = text.split_whitespace().collect();
        let [in_recovery, lsn, connected] = fields[..] else {
            bail!("unexpected answer of PostgreSQL");
        };
        Ok((in_recovery == "t", lsn.parse()?, connected == "t"))
    }

    /// The first copy can take hours, so it has its own task.
    async fn start_replica(
        &self,
        desired: &DesiredManagedDatabase,
        r: &DesiredReplication,
        name: &str,
    ) -> Result<ObservedReplication> {
        let done = memory(|m| match m.copies.get(&r.slot) {
            Some(Copy::Running) => Some(Ok(false)),
            Some(Copy::Done) => Some(Ok(true)),
            Some(Copy::Failed(at, error)) if at.elapsed() < RETRY => Some(Err(error.clone())),
            _ => {
                m.copies.insert(r.slot.clone(), Copy::Running);
                None
            }
        });
        match done {
            Some(Ok(true)) => {
                memory(|m| m.copies.remove(&r.slot)); // if it stops, look at its files again
                let _ = self
                    .engine_capture(&["rm", "-f", name].map(String::from), None)
                    .await?;
                let mut container = desired.clone();
                container.image = r.image.clone();
                // Outside of the network of the apps: they must not write to a replica by mistake.
                let args = crate::managed_db::build_run_argv(
                    &container,
                    name,
                    crate::managed_db::bind_address(),
                    "bridge",
                );
                let (ok, out) = self.engine_capture(&args, None).await?;
                if !ok {
                    bail!("start the replica: {}", last_lines(&out));
                }
            }
            Some(Ok(false)) => {}
            Some(Err(error)) => bail!("copy the database: {error}"),
            None => {
                let (runtime, slot) = (self.clone(), r.slot.clone());
                let (r, volume, name) = (
                    r.clone(),
                    desired.volume_name.clone(),
                    format!("{name}-copy"),
                );
                tokio::spawn(async move {
                    let end = match runtime.copy_primary(&r, &volume, &name).await {
                        Ok(()) => Copy::Done,
                        Err(error) => {
                            warn!(%volume, error = %format!("{error:#}"), "could not copy a database");
                            Copy::Failed(Instant::now(), format!("{error:#}"))
                        }
                    };
                    memory(|m| m.copies.insert(slot, end));
                });
            }
        }
        Ok(state("creating"))
    }

    async fn copy_primary(&self, r: &DesiredReplication, volume: &str, name: &str) -> Result<()> {
        if let Err(error) = self.ensure_image(&r.image).await {
            warn!(image = %r.image, %error, "could not pull the image; trying to run it");
        }
        // From before a restart of the agent.
        let _ = self
            .engine_capture(&["rm", "-f", name].map(String::from), None)
            .await?;
        let mount = format!("{volume}:/var/lib/postgresql/data");
        let before = [
            "run",
            "--rm",
            "--name",
            name,
            "--network",
            "bridge",
            "--user",
            "postgres",
            "-v",
            &mount,
        ];
        engine(
            self.bin(),
            &before,
            &secrets(r)[..5],
            &["--entrypoint", "sh", &r.image, "-c", COPY],
        )
        .await?;
        Ok(())
    }

    async fn promote_replica(
        &self,
        desired: &DesiredManagedDatabase,
        r: &DesiredReplication,
        name: &str,
    ) -> Result<ObservedReplication> {
        if !self.is_running(name).await? {
            return self.start_replica(desired, r, name).await;
        }
        let (in_recovery, lsn, _) = self.replica_status(name).await?;
        if in_recovery {
            if lsn < r.required_lsn {
                return Ok(ObservedReplication {
                    lsn,
                    error: format!("{} bytes are missing", r.required_lsn - lsn),
                    ..state("incomplete")
                });
            }
            info!(database = %desired.id, "the replica is now the primary");
            engine(self.bin(), &["exec", name, "sh", "-c", PROMOTE], &[], &[])
                .await
                .context("PostgreSQL did not finish the promotion")?;
        }
        // Its apps know it by this name, in this network. If this fails, the next reconcile says why.
        let network = crate::managed_db::network_of(desired)?;
        if self.ensure_network(&network).await.is_ok() {
            for args in [
                ["network", "connect", &network, name],
                ["network", "disconnect", "bridge", name],
            ] {
                let _ = self.engine_capture(&args.map(String::from), None).await?;
            }
        }
        Ok(state("promoted"))
    }

    async fn remove_copy(
        &self,
        desired: &DesiredManagedDatabase,
        r: &DesiredReplication,
        name: &str,
    ) -> Result<ObservedReplication> {
        self.remove_for_good(&format!("{name}-copy")).await?;
        self.remove_for_good(name).await?;
        let volume = desired.volume_name.as_str();
        if engine(self.bin(), &["volume", "inspect", volume], &[], &[])
            .await
            .is_ok()
        {
            let mount = format!("{volume}:/var/lib/postgresql/data");
            let check = [
                "run",
                "--rm",
                "--network",
                "none",
                "-v",
                &mount,
                "--entrypoint",
                "sh",
                &r.image,
                "-c",
                ONLY_A_COPY,
            ];
            if engine(self.bin(), &check, &[], &[]).await.is_ok() {
                engine(self.bin(), &["volume", "rm", volume], &[], &[]).await?;
            } else {
                warn!(%volume, "the volume was a primary, so it stays");
                return Ok(ObservedReplication {
                    error: "it had already taken the place of the main database, so its data stays here".into(),
                    ..state("removed")
                });
            }
        }
        Ok(state("removed"))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn order(id: &str, generation: i64) -> DesiredManagedDatabase {
        serde_json::from_value(serde_json::json!({
            "id": id, "replication": {"role": "primary", "generation": generation.to_string()},
        }))
        .unwrap()
    }

    #[test]
    fn an_old_order_does_not_start_a_primary() {
        assert!(!superseded(&order("old-order", 3)));
        assert!(!superseded(&order("old-order", 3)));
        assert!(!superseded(&order("old-order", 4)));
        assert!(superseded(&order("old-order", 3)));
        // The panel always says the generation of a database that had a replica.
        let without = serde_json::from_value(serde_json::json!({"id": "old-order"})).unwrap();
        assert!(superseded(&without));
    }

    #[test]
    fn reads_where_the_data_ends() {
        let text = "Database cluster state:               shut down\nLatest checkpoint location:           1/3000028\n";
        assert_eq!(end_of_data(text).unwrap(), 0x1_0300_0028);
        assert!(end_of_data(&text.replace("shut down", "in production")).is_err());
    }

    #[tokio::test]
    async fn leaves_a_replica_that_takes_nothing() {
        let (mut client, _nobody_reads) = tokio::io::duplex(1024);
        let mut endless = tokio::io::repeat(1);
        let end = copy(&mut endless, &mut client, Duration::from_millis(50));
        let end = tokio::time::timeout(Duration::from_secs(5), end).await;
        assert_eq!(end.expect("it waits forever"), None);
    }

    #[tokio::test]
    async fn nobody_enters_without_tls() {
        let server = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let door = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let (target, address) = (server.local_addr().unwrap(), door.local_addr().unwrap());
        let task = tokio::spawn(serve_door(door, target));
        // The start of a connection of the user "norix" without TLS.
        let mut plain = TcpStream::connect(address).await.unwrap();
        plain
            .write_all(&[0, 0, 0, 20, 0, 3, 0, 0, b'u', b's', b'e', b'r', 0])
            .await
            .unwrap();
        assert_eq!(plain.read(&mut [0; 1]).await.unwrap_or(0), 0);
        let mut tls = TcpStream::connect(address).await.unwrap();
        tls.write_all(&TLS_REQUEST).await.unwrap();
        let (mut inside, _) = server.accept().await.unwrap();
        let mut first = [0; 8];
        inside.read_exact(&mut first).await.unwrap();
        assert_eq!(first, TLS_REQUEST);
        drop(inside);
        assert_eq!(tls.read(&mut [0; 1]).await.unwrap_or(0), 0);
        task.abort();
    }
}
