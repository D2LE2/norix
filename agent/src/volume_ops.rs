//! Backups and restores of the volumes of the apps (#484). The data goes through this process in small
//! pieces: to S3 without a copy on the disk, or to a file of the node when there is no S3.

use std::collections::HashMap;
use std::path::{Path, PathBuf};
use std::process::Stdio;
use std::sync::Mutex;
use std::time::Duration;

use anyhow::{bail, Context, Result};
use sha2::{Digest, Sha256};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::process::{Child, Command};
use tracing::{info, warn};

use crate::client::{AgentClient, DesiredVolumeOperation, NodeState, ObservedVolumeOperation};
use crate::fsutil::private_dir;
use crate::managed_db_ops::{create, is_plain_name, last_lines, succeeded};

/// S3 accepts 10,000 parts: 156 GiB.
const PART: usize = 16 * 1024 * 1024;
const IMAGE: &str = "alpine:3.20";
/// S3 can be busy for a moment, and a large volume should not start again for that.
const TRIES: u32 = 4;

const PACK: &str = "exec tar czf - --exclude './.norix-*' -C /volume .";
/// The new files wait next to the current ones until the checksum is right. Without `.norix-moved`, an
/// agent that stopped in the middle had not changed anything for good: the current files go back first.
const UNPACK: &str = r#"set -e
cd /volume
if [ -d .norix-old ] && [ ! -e .norix-moved ]; then
  find .norix-old -mindepth 1 -maxdepth 1 -exec mv {} . \;
  rmdir .norix-old
fi
rm -rf .norix-new
mkdir .norix-new
exec tar xzf - --numeric-owner -C .norix-new"#;
const DISCARD: &str = "rm -rf /volume/.norix-new";
/// It can stop after any line and start again.
const REPLACE: &str = r#"set -e
cd /volume
if [ -d .norix-new ]; then
  if [ ! -e .norix-moved ]; then
    mkdir -p .norix-old
    find . -mindepth 1 -maxdepth 1 ! -name '.norix-*' -exec mv {} .norix-old/ \;
    touch .norix-moved
  fi
  chown "$(stat -c %u:%g .norix-new)" .
  chmod "$(stat -c %a .norix-new)" .
  find .norix-new -mindepth 1 -maxdepth 1 -exec mv {} . \;
  rmdir .norix-new
fi
rm -rf .norix-old .norix-moved"#;
const HALF_REPLACED: &str = "[ -e /volume/.norix-moved ]";
const HALF_REPLACED_TEXT: &str =
    "the files are half replaced: restore again before you start the app";

/// Operations of this process, by id. `None`: still running. The control plane repeats an operation until it
/// knows the end.
static OPERATIONS: Mutex<Option<HashMap<String, Option<ObservedVolumeOperation>>>> =
    Mutex::new(None);

/// Starts each operation the first time, and says again how it ended if the control plane still asks.
pub(crate) fn reconcile(
    bin: &'static str,
    workdir: &Path,
    client: &AgentClient,
    state: &NodeState,
    desired: &[DesiredVolumeOperation],
) {
    let mut operations = OPERATIONS.lock().unwrap_or_else(|error| error.into_inner());
    let operations = operations.get_or_insert_default();
    // A backup and its later deletion have the same id.
    let key = |op: &DesiredVolumeOperation| format!("{}:{}", op.id, op.kind);
    operations.retain(|id, end| end.is_none() || desired.iter().any(|op| key(op) == *id));
    for op in desired {
        let known = operations.get(&key(op)).cloned();
        if known == Some(None) {
            continue;
        }
        operations.entry(key(op)).or_insert(None);
        let (op, key) = (op.clone(), key(op));
        let (client, state) = (client.clone(), state.clone());
        let job = Job {
            bin,
            dir: workdir.join("volume-backups"),
        };
        tokio::spawn(async move {
            let end = match known.flatten() {
                Some(end) => end,
                None => {
                    let end = job.run(&client, &state, &op).await;
                    let mut operations =
                        OPERATIONS.lock().unwrap_or_else(|error| error.into_inner());
                    operations
                        .get_or_insert_default()
                        .insert(key, Some(end.clone()));
                    end
                }
            };
            if let Err(error) = client.report_volume_operation(&state, &end).await {
                warn!(operation = %op.id, %error, "could not report a volume operation; it goes again");
            }
        });
    }
}

struct Job {
    bin: &'static str,
    dir: PathBuf,
}

impl Job {
    async fn run(
        &self,
        client: &AgentClient,
        state: &NodeState,
        op: &DesiredVolumeOperation,
    ) -> ObservedVolumeOperation {
        let mut end = ObservedVolumeOperation {
            operation_id: op.id.clone(),
            status: "running".into(),
            ..Default::default()
        };
        if op.kind != "delete" {
            if let Err(error) = client.report_volume_operation(state, &end).await {
                warn!(operation = %op.id, %error, "could not say that a volume operation started");
            }
        }
        let url = |part| client.volume_upload_part(state, &op.id, part);
        let result = self.dispatch(op, url, &mut end).await;
        match result {
            Ok(()) => {
                end.status = "done".into();
                info!(operation = %op.id, kind = %op.kind, volume = %op.docker_volume, "volume operation done");
            }
            Err(error) => {
                warn!(operation = %op.id, kind = %op.kind, volume = %op.docker_volume, error = %format!("{error:#}"), "volume operation failed");
                end.status = "failed".into();
                end.error = format!("{error:#}");
            }
        }
        end
    }

    async fn dispatch<F, Fut>(
        &self,
        op: &DesiredVolumeOperation,
        url: F,
        end: &mut ObservedVolumeOperation,
    ) -> Result<()>
    where
        F: Fn(usize) -> Fut,
        Fut: std::future::Future<Output = Result<String>>,
    {
        for name in [&op.id, &op.docker_volume, &op.file] {
            if !is_plain_name(name) {
                bail!("invalid name {name:?}");
            }
        }
        // Only volumes of apps: never the one of a database or of another program.
        if !op.docker_volume.starts_with("norix-wv-") {
            bail!("{} is not a volume of an app", op.docker_volume);
        }
        match op.kind.as_str() {
            "backup" => self.backup(op, url, end).await,
            "restore" => self.restore(op).await,
            "delete" => match std::fs::remove_file(self.dir.join(&op.file)) {
                Err(error) if error.kind() != std::io::ErrorKind::NotFound => Err(error.into()),
                _ => Ok(()),
            },
            other => bail!("this agent cannot run {other:?}; update it"),
        }
    }

    async fn backup<F, Fut>(
        &self,
        op: &DesiredVolumeOperation,
        url: F,
        end: &mut ObservedVolumeOperation,
    ) -> Result<()>
    where
        F: Fn(usize) -> Fut,
        Fut: std::future::Future<Output = Result<String>>,
    {
        if !self.volume_exists(&op.docker_volume).await? {
            bail!("the volume does not exist on this server yet: start the app once");
        }
        let file = self.dir.join(&op.file);
        let partial = file.with_extension("partial");
        let result = async {
            let mut child = self
                .container(op, PACK, true, Stdio::null(), Stdio::piped())
                .await?;
            let mut output = child.stdout.take().context("output of tar")?;
            let mut local = if op.remote {
                None
            } else {
                private_dir(&self.dir).with_context(|| format!("create {}", self.dir.display()))?;
                Some(tokio::fs::File::from_std(create(&partial)?))
            };
            let http = http_client()?;
            let mut hash = Sha256::new();
            for part in 1.. {
                let mut chunk = Vec::with_capacity(PART);
                (&mut output)
                    .take(PART as u64)
                    .read_to_end(&mut chunk)
                    .await?;
                // S3 needs one part, also for a volume without files; tar always writes something.
                if chunk.is_empty() {
                    break;
                }
                hash.update(&chunk);
                end.size_bytes += chunk.len() as i64;
                match &mut local {
                    Some(file) => file.write_all(&chunk).await.context("write the backup")?,
                    None => end.etags.push(send_part(&http, &url, part, chunk).await?),
                }
            }
            finish(child).await.context("read the volume")?;
            end.sha256 = hex(&hash.finalize());
            if let Some(local) = local {
                local.sync_all().await?;
                std::fs::rename(&partial, &file)?;
            }
            Ok(())
        }
        .await;
        if result.is_err() {
            self.remove_container(op).await;
            let _ = std::fs::remove_file(&partial);
        }
        result
    }

    async fn restore(&self, op: &DesiredVolumeOperation) -> Result<()> {
        if op.new_volume {
            self.create_volume(op).await?;
        } else if self.volume_exists(&op.docker_volume).await?
            && self.script(op, HALF_REPLACED).await.is_ok()
        {
            // A restore stopped between the current files and the new ones, maybe of another backup. Only
            // its end leaves the volume in a known state.
            self.script(op, REPLACE).await.context(HALF_REPLACED_TEXT)?;
        }
        let result = async {
            let mut child = self
                .container(op, UNPACK, false, Stdio::piped(), Stdio::null())
                .await?;
            let mut input = child.stdin.take().context("input of tar")?;
            let mut hash = Sha256::new();
            let copied = self.feed(op, &mut input, &mut hash).await;
            drop(input);
            // tar says why it stopped reading better than the broken pipe does.
            finish(child).await.context("unpack the backup")?;
            copied?;
            if hex(&hash.finalize()) != op.sha256 {
                bail!("the backup is damaged: its checksum is not the one it had");
            }
            Ok(())
        }
        .await;
        if let Err(error) = result {
            self.remove_container(op).await;
            if op.new_volume {
                let _ = self.engine(&["volume", "rm", &op.docker_volume]).await;
            } else {
                let _ = self.script(op, DISCARD).await;
            }
            return Err(error.context("the data was not changed"));
        }
        self.script(op, REPLACE).await.context(HALF_REPLACED_TEXT)
    }

    async fn feed(
        &self,
        op: &DesiredVolumeOperation,
        input: &mut tokio::process::ChildStdin,
        hash: &mut Sha256,
    ) -> Result<()> {
        if !op.remote {
            let file = self.dir.join(&op.file);
            let mut file = tokio::fs::File::open(&file)
                .await
                .with_context(|| format!("the backup is not on this server: {}", file.display()))?;
            let mut chunk = vec![0; 64 * 1024];
            loop {
                let read = file.read(&mut chunk).await?;
                if read == 0 {
                    return Ok(());
                }
                hash.update(&chunk[..read]);
                input.write_all(&chunk[..read]).await?;
            }
        }
        if op.download_url.is_empty() {
            bail!("S3 is not set up correctly in the panel");
        }
        let response = http_client()?.get(&op.download_url).send().await;
        let mut response = succeeded(response, "download from S3").await?;
        while let Some(chunk) = response
            .chunk()
            .await
            .map_err(|error| error.without_url())
            .context("download from S3")?
        {
            hash.update(&chunk);
            input.write_all(&chunk).await?;
        }
        Ok(())
    }

    /// The label says that this restore made the volume, so it can start again after a stop.
    async fn create_volume(&self, op: &DesiredVolumeOperation) -> Result<()> {
        let label = format!("norix.restore={}", op.id);
        if self.volume_exists(&op.docker_volume).await? {
            let format = r#"{{index .Labels "norix.restore"}}"#;
            let owner = self
                .engine(&["volume", "inspect", "-f", format, &op.docker_volume])
                .await?;
            if owner != op.id {
                bail!("this server already has a volume with this name: choose another one");
            }
            self.engine(&["volume", "rm", &op.docker_volume]).await?;
        }
        self.engine(&["volume", "create", "--label", &label, &op.docker_volume])
            .await
            .map(|_| ())
    }

    async fn volume_exists(&self, name: &str) -> Result<bool> {
        let names = self.engine(&["volume", "ls", "-q"]).await?;
        Ok(names.lines().any(|line| line.trim() == name))
    }

    /// A container with the volume. Only one at a time for each operation.
    async fn container(
        &self,
        op: &DesiredVolumeOperation,
        script: &str,
        read_only: bool,
        input: Stdio,
        output: Stdio,
    ) -> Result<Child> {
        self.remove_container(op).await;
        let volume = format!(
            "{}:/volume{}",
            op.docker_volume,
            if read_only { ":ro" } else { "" }
        );
        Command::new(self.bin)
            .args(["run", "--rm", "-i", "--network", "none"])
            .args(["--name", &container_name(op), "-v", &volume])
            .args([IMAGE, "sh", "-c", script])
            .stdin(input)
            .stdout(output)
            .stderr(Stdio::piped())
            .kill_on_drop(true)
            .spawn()
            .context("start a container with the volume")
    }

    async fn script(&self, op: &DesiredVolumeOperation, script: &str) -> Result<()> {
        let child = self
            .container(op, script, false, Stdio::null(), Stdio::null())
            .await?;
        finish(child).await
    }

    async fn remove_container(&self, op: &DesiredVolumeOperation) {
        let _ = self.engine(&["rm", "-f", &container_name(op)]).await;
    }

    async fn engine(&self, args: &[&str]) -> Result<String> {
        let output = Command::new(self.bin).args(args).output().await?;
        if !output.status.success() {
            bail!("{}", last_lines(&String::from_utf8_lossy(&output.stderr)));
        }
        Ok(String::from_utf8_lossy(&output.stdout).trim().to_string())
    }
}

fn container_name(op: &DesiredVolumeOperation) -> String {
    format!("norix-volume-{}", op.id)
}

pub(crate) async fn finish(child: Child) -> Result<()> {
    let output = child.wait_with_output().await?;
    if !output.status.success() {
        bail!("{}", last_lines(&String::from_utf8_lossy(&output.stderr)));
    }
    Ok(())
}

/// Without a limit for the whole request: a large file takes hours. A connection that says nothing ends.
pub(crate) fn http_client() -> Result<reqwest::Client> {
    Ok(reqwest::Client::builder()
        .connect_timeout(Duration::from_secs(30))
        .read_timeout(Duration::from_secs(120))
        .build()?)
}

pub(crate) async fn send_part<F, Fut>(
    http: &reqwest::Client,
    url: &F,
    part: usize,
    chunk: Vec<u8>,
) -> Result<String>
where
    F: Fn(usize) -> Fut,
    Fut: std::future::Future<Output = Result<String>>,
{
    let target = url(part).await.context("upload to S3")?;
    let body = bytes::Bytes::from(chunk);
    let mut attempt = 1;
    loop {
        let response = http.put(&target).body(body.clone()).send().await;
        match succeeded(response, "upload to S3").await {
            Ok(response) => {
                let etag = response.headers().get(reqwest::header::ETAG);
                return Ok(etag
                    .and_then(|etag| etag.to_str().ok())
                    .context("S3 did not answer with the mark of the part")?
                    .to_string());
            }
            Err(error) if attempt == TRIES => return Err(error),
            Err(error) => {
                warn!(part, attempt, error = %format!("{error:#}"), "S3 did not take a part; again")
            }
        }
        tokio::time::sleep(Duration::from_secs(1 << attempt)).await;
        attempt += 1;
    }
}

fn hex(bytes: &[u8]) -> String {
    bytes.iter().map(|byte| format!("{byte:02x}")).collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    fn operation(id: &str, kind: &str) -> DesiredVolumeOperation {
        DesiredVolumeOperation {
            id: format!("{id}-{}", std::process::id()),
            kind: kind.into(),
            docker_volume: format!("norix-wv-484-{}", std::process::id()),
            file: format!("backup-{}.tar.gz", std::process::id()),
            ..Default::default()
        }
    }

    async fn no_url(_: usize) -> Result<String> {
        bail!("no S3 in this test")
    }

    #[tokio::test]
    async fn only_volumes_of_apps_and_plain_names() {
        let job = Job {
            bin: "false",
            dir: std::env::temp_dir(),
        };
        for (volume, file, want) in [
            ("norix-mdb-1-data", "a.tar.gz", "not a volume of an app"),
            ("../etc", "a.tar.gz", "invalid name"),
            ("norix-wv-1-data", "../a", "invalid name"),
        ] {
            let mut op = operation("bad", "delete");
            op.docker_volume = volume.into();
            op.file = file.into();
            let error = job
                .dispatch(&op, no_url, &mut Default::default())
                .await
                .unwrap_err();
            assert!(format!("{error:#}").contains(want), "{error:#}");
        }
    }

    /// Back up, damage, stop in the middle and restore, with real volumes (#484).
    #[tokio::test]
    #[ignore = "needs Docker"]
    async fn real_containers_restore_a_volume() {
        let job = Job {
            bin: "docker",
            dir: std::env::temp_dir().join(format!("norix-484-{}", std::process::id())),
        };
        let op = operation("one", "backup");
        let volume = op.docker_volume.clone();
        let shell = |script: &'static str| {
            let mut op = operation("shell", "restore");
            op.docker_volume = volume.clone();
            let job = &job;
            async move { job.script(&op, script).await }
        };
        const SAME: &str = r#"cd /volume; [ "$(cat a/b)" = data ] && [ "$(readlink link)" = a/b ] \
            && [ "$(stat -c %u:%a a/b)" = 999:640 ] && [ "$(stat -c %u:%a .)" = 999:700 ] && [ -e .hidden ] \
            && [ ! -e later ] && [ "$(ls -A | wc -l)" = 3 ]"#;

        let error = job.dispatch(&op, no_url, &mut Default::default()).await;
        assert!(format!("{:#}", error.unwrap_err()).contains("does not exist"));
        shell("cd /volume; mkdir a; echo data > a/b; touch .hidden; ln -s a/b link; chmod 640 a/b; chmod 700 .; chown -R 999:999 .")
            .await
            .unwrap();
        let mut saved = ObservedVolumeOperation::default();
        job.dispatch(&op, no_url, &mut saved).await.unwrap();
        let file = job.dir.join(&op.file);
        assert_eq!(crate::fsutil::mode(&file), 0o600);
        assert_eq!(
            std::fs::metadata(&file).unwrap().len() as i64,
            saved.size_bytes
        );

        // The data changes, and a wrong checksum leaves it as it is.
        shell("cd /volume; rm -rf a; echo now > later; chmod 755 .")
            .await
            .unwrap();
        const CHANGED: &str =
            r#"cd /volume; [ "$(cat later)" = now ] && [ ! -e a ] && [ "$(ls -A | wc -l)" = 3 ]"#;
        let mut restore = operation("two", "restore");
        restore.sha256 = "0".repeat(64);
        let error = job
            .dispatch(&restore, no_url, &mut Default::default())
            .await;
        let text = format!("{:#}", error.unwrap_err());
        assert!(
            text.contains("not changed") && text.contains("damaged"),
            "{text}"
        );
        shell(CHANGED).await.unwrap();

        // The agent stopped while it was putting the current files aside.
        shell("cd /volume; mkdir .norix-old .norix-new; mv later .norix-old/")
            .await
            .unwrap();
        let error = job
            .dispatch(&restore, no_url, &mut Default::default())
            .await;
        assert!(error.is_err());
        shell(CHANGED).await.unwrap();

        restore.sha256 = saved.sha256.clone();
        job.dispatch(&restore, no_url, &mut Default::default())
            .await
            .unwrap();
        shell(SAME).await.unwrap();

        // It stopped when some files of another backup were already in place.
        shell("cd /volume; mkdir .norix-old .norix-new; echo x > .norix-old/later; touch .norix-moved; mv a .norix-new/; chown 999:999 .norix-new; chmod 700 .norix-new")
            .await
            .unwrap();
        job.dispatch(&restore, no_url, &mut Default::default())
            .await
            .unwrap();
        shell(SAME).await.unwrap();

        // To a new volume, twice: the second time is a repeated operation. Another one cannot use the name.
        restore.new_volume = true;
        restore.docker_volume = format!("{volume}-copy");
        for _ in 0..2 {
            job.dispatch(&restore, no_url, &mut Default::default())
                .await
                .unwrap();
        }
        job.script(&restore, SAME).await.unwrap();
        restore.id = "other".into();
        let error = job
            .dispatch(&restore, no_url, &mut Default::default())
            .await;
        assert!(format!("{:#}", error.unwrap_err()).contains("already has a volume"));

        let mut delete = op.clone();
        delete.kind = "delete".into();
        for _ in 0..2 {
            job.dispatch(&delete, no_url, &mut Default::default())
                .await
                .unwrap();
        }
        assert!(!file.exists());
        for name in [volume.clone(), format!("{volume}-copy")] {
            job.engine(&["volume", "rm", &name]).await.unwrap();
        }
        std::fs::remove_dir_all(&job.dir).unwrap();
    }
}
