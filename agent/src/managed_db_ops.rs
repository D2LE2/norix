//! Backups and restores of managed databases (#511). They run here, next to the database, and a
//! file counts as a backup only after its own engine has read it.

use std::collections::HashMap;
use std::fs::OpenOptions;
use std::os::unix::fs::OpenOptionsExt;
use std::path::{Path, PathBuf};
use std::process::Stdio;
use std::sync::Mutex;
use std::time::Duration;

use anyhow::{bail, Context, Result};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::process::Command;
use tracing::{info, warn};

use crate::client::{DesiredManagedDatabase, ObservedManagedDatabase};
use crate::fsutil::{private_dir, write_private};

const CHUNK: usize = 64 * 1024;
/// Redis loads the whole file before it answers.
const REDIS_START: Duration = Duration::from_secs(600);

// The scripts are constants: names and passwords come from the environment of the container.
const PG_DUMP: &str =
    r#"exec pg_dump -U "$POSTGRES_USER" --format=custom --no-owner --no-acl "$POSTGRES_DB""#;
/// Reads every block of the archive, so it also finds a truncated file.
const PG_CHECK: &str = "exec pg_restore -f /dev/null";
/// One transaction: if anything fails, the database stays as it was.
const PG_RESTORE: &str = r#"exec pg_restore -U "$POSTGRES_USER" --single-transaction --clean --if-exists --no-owner --no-acl -d "$POSTGRES_DB""#;
const MYSQL_DUMP: &str = r#"MYSQL_PWD="$MYSQL_ROOT_PASSWORD" exec mysqldump -u root --single-transaction --routines --triggers --events --set-gtid-purged=OFF "$MYSQL_DATABASE""#;
const MYSQL_RESTORE: &str =
    r#"MYSQL_PWD="$MYSQL_ROOT_PASSWORD" exec mysql -u root "$MYSQL_DATABASE""#;
const MARIADB_DUMP: &str = r#"MYSQL_PWD="$MYSQL_ROOT_PASSWORD" exec mariadb-dump -u root --single-transaction --routines --triggers --events "$MYSQL_DATABASE""#;
const MARIADB_RESTORE: &str =
    r#"MYSQL_PWD="$MYSQL_ROOT_PASSWORD" exec mariadb -u root "$MYSQL_DATABASE""#;
/// Not to stdout: there, redis-cli leaves a mark of the replication protocol at the end, and Redis
/// refuses the file.
const REDIS_DUMP: &str =
    r#"f=$(mktemp) && redis-cli --rdb "$f" >&2 && cat "$f"; r=$?; rm -f "$f"; exit $r"#;
const REDIS_CHECK: &str =
    r#"f=$(mktemp) && cat > "$f" && redis-check-rdb "$f" >&2; r=$?; rm -f "$f"; exit $r"#;
/// With appendonly, Redis ignores dump.rdb at start. The backup becomes the base of a new AOF. The
/// previous data waits in norix-old, also if this script starts twice.
const REDIS_SWAP: &str = r#"set -e
cd /data
cat > norix-new.rdb
if [ ! -d norix-old ]; then
  mkdir norix-old
  for f in appendonlydir appendonly.aof dump.rdb; do [ ! -e "$f" ] || mv "$f" norix-old/; done
fi
rm -rf appendonlydir appendonly.aof dump.rdb
mkdir appendonlydir
mv norix-new.rdb appendonlydir/appendonly.aof.1.base.rdb
echo 'file appendonly.aof.1.base.rdb seq 1 type b' > appendonlydir/appendonly.aof.manifest
chown -R redis:redis appendonlydir"#;
const REDIS_UNDO: &str = r#"set -e
cd /data
[ -d norix-old ] || exit 0
rm -rf appendonlydir appendonly.aof dump.rdb norix-new.rdb
for f in appendonlydir appendonly.aof dump.rdb; do [ ! -e "norix-old/$f" ] || mv "norix-old/$f" .; done
rm -rf norix-old"#;
const REDIS_KEEP: &str = "rm -rf /data/norix-old";

#[derive(Debug, Clone, PartialEq)]
enum State {
    Running,
    Done(u64),
    Failed(String),
}

/// Operations of this process, by id. The control plane repeats an operation until it knows the end.
static OPERATIONS: Mutex<Option<HashMap<String, State>>> = Mutex::new(None);

fn set_state(id: &str, state: State) {
    let mut operations = OPERATIONS.lock().unwrap_or_else(|error| error.into_inner());
    operations
        .get_or_insert_default()
        .insert(id.to_string(), state);
}

/// Starts the operation the first time and returns where it is. `None`: nothing to do.
pub(crate) fn poll(
    bin: &'static str,
    root: &Path,
    container: &str,
    desired: &DesiredManagedDatabase,
) -> Option<ObservedManagedDatabase> {
    if desired.operation_id.is_empty() {
        return None;
    }
    let state = {
        let mut operations = OPERATIONS.lock().unwrap_or_else(|error| error.into_inner());
        let operations = operations.get_or_insert_default();
        match operations.get(&desired.operation_id) {
            Some(state) => state.clone(),
            None => {
                operations.insert(desired.operation_id.clone(), State::Running);
                let job = Job {
                    bin,
                    dir: root.join("db-backups").join(&desired.id),
                    container: container.to_string(),
                    desired: desired.clone(),
                };
                tokio::spawn(async move {
                    let id = job.desired.operation_id.clone();
                    let kind = job.desired.operation.clone();
                    match job.run().await {
                        Ok(size) => {
                            info!(database = %job.desired.id, %kind, size, "database operation done");
                            set_state(&id, State::Done(size));
                        }
                        Err(error) => {
                            warn!(database = %job.desired.id, %kind, error = %format!("{error:#}"), "database operation failed");
                            set_state(&id, State::Failed(format!("{error:#}")));
                        }
                    }
                });
                State::Running
            }
        }
    };
    let (status, error, size) = match state {
        State::Running => ("running", String::new(), 0),
        State::Done(size) => ("done", String::new(), size),
        State::Failed(error) => ("failed", error, 0),
    };
    Some(ObservedManagedDatabase {
        id: desired.id.clone(),
        status: "ready".into(),
        host_port: desired.host_port,
        operation_id: desired.operation_id.clone(),
        operation_status: status.into(),
        operation_error: error,
        operation_size_bytes: size as i64,
        ..Default::default()
    })
}

/// Deletes the old backups that the control plane names, and returns the ones that are gone.
pub(crate) fn delete_backups(root: &Path, desired: &DesiredManagedDatabase) -> Vec<String> {
    if !is_plain_name(&desired.id) {
        return Vec::new();
    }
    let dir = root.join("db-backups").join(&desired.id);
    let gone = |name: &&String| {
        if !is_plain_name(name) || !name.ends_with(".dump") || **name == desired.backup_file {
            warn!(database = %desired.id, file = %name, "not a backup to delete");
            return false;
        }
        match std::fs::remove_file(dir.join(name)) {
            Ok(()) => {
                info!(database = %desired.id, file = %name, "old backup deleted");
                true
            }
            Err(error) if error.kind() == std::io::ErrorKind::NotFound => true,
            Err(error) => {
                warn!(database = %desired.id, file = %name, %error, "could not delete an old backup");
                false
            }
        }
    };
    desired
        .delete_backup_files
        .iter()
        .filter(gone)
        .cloned()
        .collect()
}

struct Job {
    bin: &'static str,
    dir: PathBuf,
    container: String,
    desired: DesiredManagedDatabase,
}

impl Job {
    async fn run(&self) -> Result<u64> {
        for name in [
            &self.desired.id,
            &self.desired.operation_id,
            &self.desired.backup_file,
        ] {
            if !is_plain_name(name) {
                bail!("invalid name {name:?}");
            }
        }
        if !self.desired.transfer_error.is_empty() {
            bail!("S3: {}", self.desired.transfer_error);
        }
        private_dir(self.dir.parent().context("backup dir")?)
            .and_then(|()| private_dir(&self.dir))
            .with_context(|| format!("create {}", self.dir.display()))?;
        let file = self.dir.join(&self.desired.backup_file);
        match self.desired.operation.as_str() {
            "backup" => self.backup(&file).await,
            "restore" => self.restore(&file).await,
            other => bail!("this agent cannot run {other:?}; update it"),
        }
    }

    async fn backup(&self, file: &Path) -> Result<u64> {
        // The final name exists only after every check: the agent restarted before it could say so.
        if let Ok(metadata) = std::fs::metadata(file) {
            return Ok(metadata.len());
        }
        let partial = file.with_extension("partial");
        let result = async {
            self.dump(&partial).await?;
            self.check(&partial).await?;
            let size = std::fs::metadata(&partial)?.len();
            if !self.desired.transfer_url.is_empty() {
                upload(&self.desired.transfer_url, &partial, size).await?;
            }
            std::fs::rename(&partial, file)?;
            Ok(size)
        }
        .await;
        if result.is_err() {
            let _ = std::fs::remove_file(&partial);
        }
        result
    }

    async fn restore(&self, file: &Path) -> Result<u64> {
        // Restoring twice would remove what the app wrote after the first time.
        let marker = self
            .dir
            .join(format!("restored-{}", self.desired.operation_id));
        if marker.exists() {
            return Ok(0);
        }
        if !file.exists() {
            if self.desired.transfer_url.is_empty() {
                bail!("the backup file is not on this server: {}", file.display());
            }
            let partial = file.with_extension("partial");
            download(&self.desired.transfer_url, &partial).await?;
            std::fs::rename(&partial, file)?;
        }
        self.check(file)
            .await
            .context("the database was not changed")?;
        match self.desired.engine.as_str() {
            "postgres" => {
                self.exec(PG_RESTORE, Some(file), None)
                    .await
                    .context("the database was not changed")?;
            }
            "mysql" => self.restore_mysql(MYSQL_RESTORE, file).await?,
            "mariadb" => self.restore_mysql(MARIADB_RESTORE, file).await?,
            "redis" => self.restore_redis(file).await?,
            other => bail!("cannot restore {other}"),
        }
        write_private(&marker, "")?;
        Ok(std::fs::metadata(file)?.len())
    }

    async fn dump(&self, to: &Path) -> Result<()> {
        let script = match self.desired.engine.as_str() {
            "postgres" => PG_DUMP,
            "mysql" => MYSQL_DUMP,
            "mariadb" => MARIADB_DUMP,
            "redis" => REDIS_DUMP,
            other => bail!("cannot back up {other}"),
        };
        self.exec(script, None, Some(to)).await.context("dump")
    }

    async fn check(&self, file: &Path) -> Result<()> {
        let result = match self.desired.engine.as_str() {
            "postgres" => self.exec(PG_CHECK, Some(file), None).await,
            // Works too when a restore stopped in the middle and Redis is down.
            "redis" => self.on_volume(REDIS_CHECK, Some(file)).await,
            // The two programs write this line only when they reach the end.
            "mysql" | "mariadb" if ends_with_marker(file, b"-- Dump completed")? => Ok(()),
            _ => bail!("the backup is not complete"),
        };
        result.context("the backup is not valid")
    }

    /// MySQL and MariaDB cannot undo a DROP TABLE, so a copy of the current data goes back if the import fails.
    async fn restore_mysql(&self, import: &str, file: &Path) -> Result<()> {
        let before = self
            .dir
            .join(format!("before-{}.sql", self.desired.operation_id));
        // It exists if the agent stopped in the middle: the data of now can be half restored.
        if !before.exists() {
            let partial = before.with_extension("partial");
            self.dump(&partial).await?;
            self.check(&partial).await?;
            std::fs::rename(&partial, &before)?;
        }
        if let Err(error) = self.exec(import, Some(file), None).await {
            return match self.exec(import, Some(&before), None).await {
                Ok(()) => {
                    let _ = std::fs::remove_file(&before);
                    Err(error.context("the previous data is back"))
                }
                Err(undo) => Err(error.context(format!(
                    "the previous data could not go back ({undo:#}); it is in {}",
                    before.display()
                ))),
            };
        }
        let _ = std::fs::remove_file(&before);
        Ok(())
    }

    async fn restore_redis(&self, file: &Path) -> Result<()> {
        self.engine(&["stop", &self.container]).await?;
        let mut result = self.on_volume(REDIS_SWAP, Some(file)).await;
        if result.is_ok() {
            result = self.start_redis().await;
        }
        if let Err(error) = result {
            let _ = self.engine(&["stop", &self.container]).await;
            let undo = self.on_volume(REDIS_UNDO, None).await;
            self.engine(&["start", &self.container]).await?;
            undo.context("the previous data is in norix-old, inside the volume")?;
            return Err(error.context("the previous data is back"));
        }
        self.on_volume(REDIS_KEEP, None)
            .await
            .context("the backup is in place, but the copy of the previous data (norix-old) is still in the volume")
    }

    async fn start_redis(&self) -> Result<()> {
        self.engine(&["start", &self.container]).await?;
        let deadline = tokio::time::Instant::now() + REDIS_START;
        loop {
            let last = self
                .exec(
                    r#"r=$(redis-cli ping); [ "$r" = PONG ] || { echo "$r" >&2; exit 1; }"#,
                    None,
                    None,
                )
                .await;
            match last {
                Ok(()) => return Ok(()),
                Err(error) if tokio::time::Instant::now() >= deadline => {
                    return Err(error.context("Redis did not start with the backup"))
                }
                Err(_) => {}
            }
            // Docker starts it again and again: waiting longer changes nothing.
            if self.restarts().await? > 0 {
                bail!("Redis stops when it reads the backup");
            }
            tokio::time::sleep(Duration::from_secs(1)).await;
        }
    }

    /// Times that the engine started the container by itself since the last `start`.
    async fn restarts(&self) -> Result<u32> {
        let output = Command::new(self.bin)
            .args(["inspect", "-f", "{{.RestartCount}}", &self.container])
            .output()
            .await?;
        Ok(String::from_utf8_lossy(&output.stdout).trim().parse()?)
    }

    /// Runs a script in the container of the database.
    async fn exec(&self, script: &str, input: Option<&Path>, output: Option<&Path>) -> Result<()> {
        let mut command = Command::new(self.bin);
        command.args(["exec", "-i"]);
        // Containers from older versions do not have it. The CLI takes the value from its own
        // environment, so it is not in the arguments (#370).
        if let Some(password) = self.desired.env_vars.get("REDISCLI_AUTH") {
            command.args(["-e", "REDISCLI_AUTH"]);
            command.env("REDISCLI_AUTH", password);
        }
        command.args([&self.container, "sh", "-c", script]);
        finish(command, input, output).await
    }

    /// Runs a script with the data of the database while its container is stopped.
    async fn on_volume(&self, script: &str, input: Option<&Path>) -> Result<()> {
        let mut command = Command::new(self.bin);
        command.args(["run", "--rm", "-i", "--network", "none", "--volumes-from"]);
        command.args([&self.container, "--entrypoint", "sh"]);
        command.args([&self.desired.image, "-c", script]);
        finish(command, input, None).await
    }

    async fn engine(&self, args: &[&str]) -> Result<()> {
        let mut command = Command::new(self.bin);
        command.args(args);
        finish(command, None, None).await
    }
}

async fn finish(mut command: Command, input: Option<&Path>, output: Option<&Path>) -> Result<()> {
    command.stdin(match input {
        Some(path) => std::fs::File::open(path)?.into(),
        None => Stdio::null(),
    });
    command.stdout(match output {
        Some(path) => create(path)?.into(),
        None => Stdio::null(),
    });
    let result = command
        .stderr(Stdio::piped())
        .kill_on_drop(true)
        // Not output(): it would replace the stdout above with a pipe.
        .spawn()?
        .wait_with_output()
        .await?;
    if !result.status.success() {
        bail!("{}", last_lines(&String::from_utf8_lossy(&result.stderr)));
    }
    Ok(())
}

pub(crate) fn create(path: &Path) -> std::io::Result<std::fs::File> {
    OpenOptions::new()
        .write(true)
        .create(true)
        .truncate(true)
        .mode(0o600)
        .open(path)
}

/// The reason is at the end of the output.
pub(crate) fn last_lines(text: &str) -> String {
    let lines: Vec<&str> = text
        .lines()
        .filter(|line| !line.trim().is_empty())
        .collect();
    let text = lines[lines.len().saturating_sub(5)..].join("; ");
    let skip = text.chars().count().saturating_sub(600);
    match text.chars().skip(skip).collect::<String>() {
        empty if empty.is_empty() => "the command failed without a message".into(),
        text => text,
    }
}

pub(crate) fn is_plain_name(name: &str) -> bool {
    !name.is_empty()
        && !name.starts_with('.')
        && name
            .chars()
            .all(|c| c.is_ascii_alphanumeric() || matches!(c, '-' | '_' | '.'))
}

fn ends_with_marker(path: &Path, marker: &[u8]) -> Result<bool> {
    use std::io::{Read, Seek, SeekFrom};
    let mut file = std::fs::File::open(path)?;
    let length = file.metadata()?.len();
    file.seek(SeekFrom::Start(length.saturating_sub(200)))?;
    let mut tail = Vec::new();
    file.read_to_end(&mut tail)?;
    Ok(tail.windows(marker.len()).any(|window| window == marker))
}

async fn upload(url: &str, path: &Path, size: u64) -> Result<()> {
    let file = tokio::fs::File::open(path).await?;
    let chunks = futures_util::stream::try_unfold(file, |mut file| async move {
        let mut chunk = vec![0; CHUNK];
        let read = file.read(&mut chunk).await?;
        chunk.truncate(read);
        std::io::Result::Ok(
            (read > 0).then(|| (http_body::Frame::data(bytes::Bytes::from(chunk)), file)),
        )
    });
    let body = http_body_util::StreamBody::new(chunks);
    let response = reqwest::Client::new()
        .put(url)
        // S3 does not accept a chunked upload.
        .header(reqwest::header::CONTENT_LENGTH, size)
        .body(reqwest::Body::wrap(body))
        .send()
        .await;
    succeeded(response, "upload to S3").await.map(|_| ())
}

async fn download(url: &str, to: &Path) -> Result<()> {
    let response = reqwest::Client::new().get(url).send().await;
    let mut response = succeeded(response, "download from S3").await?;
    let mut file = tokio::fs::File::from_std(create(to)?);
    while let Some(chunk) = response
        .chunk()
        .await
        .map_err(|error| error.without_url())
        .context("download from S3")?
    {
        file.write_all(&chunk).await?;
    }
    file.flush().await?;
    Ok(())
}

/// The URL is a temporary key of the bucket, so it never goes into a message.
pub(crate) async fn succeeded(
    response: reqwest::Result<reqwest::Response>,
    what: &'static str,
) -> Result<reqwest::Response> {
    let response = response
        .map_err(|error| error.without_url())
        .context(what)?;
    if response.status().is_success() {
        return Ok(response);
    }
    let status = response.status();
    let text: String = response
        .text()
        .await
        .unwrap_or_default()
        .chars()
        .take(300)
        .collect();
    bail!("{what}: {status} {text}")
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_truncated_mysql_dump_is_not_a_backup() {
        let path = std::env::temp_dir().join(format!("norix-dump-{}", std::process::id()));
        for (content, complete) in [
            (
                "INSERT INTO t VALUES (1);\n-- Dump completed on 2026-12-24\n",
                true,
            ),
            ("INSERT INTO t VAL", false),
            ("", false),
        ] {
            write_private(&path, content).unwrap();
            assert_eq!(
                ends_with_marker(&path, b"-- Dump completed").unwrap(),
                complete
            );
        }
        std::fs::remove_file(path).unwrap();
    }

    #[test]
    fn only_the_named_backups_are_deleted() {
        let root = std::env::temp_dir().join(format!("norix-old-backups-{}", std::process::id()));
        let dir = root.join("db-backups/db");
        std::fs::create_dir_all(&dir).unwrap();
        for name in ["old.dump", "good.dump", "now.dump", "restored-1"] {
            std::fs::write(dir.join(name), "x").unwrap();
        }
        std::fs::write(root.join("db-backups/other.dump"), "x").unwrap();
        let desired = DesiredManagedDatabase {
            id: "db".into(),
            backup_file: "now.dump".into(),
            delete_backup_files: [
                "old.dump",
                "gone.dump",
                "now.dump",
                "restored-1",
                "../other.dump",
            ]
            .map(String::from)
            .to_vec(),
            ..Default::default()
        };
        assert_eq!(delete_backups(&root, &desired), ["old.dump", "gone.dump"]);
        let mut left: Vec<_> = std::fs::read_dir(&dir)
            .unwrap()
            .map(|entry| entry.unwrap().file_name().into_string().unwrap())
            .collect();
        left.sort();
        assert_eq!(left, ["good.dump", "now.dump", "restored-1"]);
        assert!(root.join("db-backups/other.dump").exists());
        std::fs::remove_dir_all(root).unwrap();
    }

    #[test]
    fn names_cannot_leave_the_directory() {
        assert!(is_plain_name("postgres-20261224T200000Z-ab12.dump"));
        for name in ["", "..", "../x", "a/b", ".hidden", "a b"] {
            assert!(!is_plain_name(name), "{name:?}");
        }
    }

    #[test]
    fn the_reason_of_a_failure_is_short() {
        assert_eq!(last_lines("a\n\nb\n"), "a; b");
        assert!(last_lines("").contains("without a message"));
        assert_eq!(last_lines(&"é".repeat(5000)).chars().count(), 600);
    }

    #[tokio::test]
    async fn a_failed_operation_is_reported_with_its_reason() {
        let desired = DesiredManagedDatabase {
            id: "db".into(),
            engine: "postgres".into(),
            operation: "backup".into(),
            operation_id: format!("op-{}", std::process::id()),
            backup_file: "../escape".into(),
            ..Default::default()
        };
        let root = std::env::temp_dir();
        let first = poll("false", &root, "c", &desired).unwrap();
        assert_eq!(first.operation_status, "running");
        for _ in 0..100 {
            let next = poll("false", &root, "c", &desired).unwrap();
            if next.operation_status == "failed" {
                assert!(next.operation_error.contains("invalid name"));
                return;
            }
            tokio::time::sleep(Duration::from_millis(10)).await;
        }
        panic!("the operation did not finish");
    }
}
