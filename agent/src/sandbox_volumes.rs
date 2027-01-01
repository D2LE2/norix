//! Volumes of the sandboxes (#404): files that stay when their sandbox ends. Each one is a disk with its size, in
//! this node, and one sandbox at a time has it.
//!
//! The kernel of this server only mounts a disk that no micro-VM touched: a guest can write anything in its disk,
//! also what a kernel does not expect. So a volume is for micro-VMs or for containers, and never for both.
//!
//! Nothing here is deleted because a list does not have it. Only an order for that volume deletes it.

use std::os::unix::fs::PermissionsExt;
use std::path::{Path, PathBuf};
use std::time::{Duration, Instant};

use anyhow::{ensure, Context, Result};
use serde::Deserialize;

use crate::vm::command;

const LONG: Duration = Duration::from_secs(900);
const SHORT: Duration = Duration::from_secs(60);

/// In a sandbox: which one, and where its programs see it.
#[derive(Debug, Clone, Default, PartialEq, Deserialize)]
pub(crate) struct Attached {
    pub id: String,
    pub path: String,
}

pub(crate) struct Volumes(PathBuf);

impl Volumes {
    pub(crate) fn new(workdir: &Path) -> Self {
        Self(workdir.join("sandbox-volumes"))
    }

    fn folder(&self, id: &str) -> Result<PathBuf> {
        ensure!(
            id.len() == 36 && id.chars().all(|c| c.is_ascii_hexdigit() || c == '-'),
            "a wrong name for a volume"
        );
        Ok(self.0.join(id))
    }

    /// The disk, for a micro-VM. `alive` says if the micro-VM that had it before is still there: two of them that
    /// write in the same disk destroy it.
    pub(crate) async fn disk(
        &self,
        id: &str,
        sandbox: &str,
        alive: impl Fn(&str) -> bool,
    ) -> Result<PathBuf> {
        let disk = self.folder(id)?.join("disk");
        ensure!(disk.exists(), "the volume is not on this node");
        ensure!(
            !self.folder(id)?.join("files").exists(),
            "this volume is for containers"
        );
        let note = self.folder(id)?.join("sandbox");
        let before = std::fs::read_to_string(&note).unwrap_or_default();
        if before != sandbox {
            gone(&before, alive).await?;
        }
        std::fs::write(&note, sandbox)?;
        Ok(disk)
    }

    /// Doing it twice changes nothing. With `from`, it has the files of another one that nobody is using.
    pub(crate) async fn create(
        &self,
        id: &str,
        mb: u64,
        container: bool,
        from: &str,
        alive: impl Fn(&str) -> bool,
    ) -> Result<()> {
        let folder = self.folder(id)?;
        if folder.exists() {
            return Ok(());
        }
        let new = self.0.join(format!("{id}.new"));
        let _ = std::fs::remove_dir_all(&new);
        std::fs::create_dir_all(&new)?;
        std::fs::set_permissions(&self.0, std::fs::Permissions::from_mode(0o700))?;
        let mb = mb.max(16);
        let disk = crate::images::space(&self.0.to_string_lossy()).await;
        let free = disk
            .context("the node does not say how much disk it has")?
            .free_mb as u64;
        ensure!(
            free > mb,
            "the node has {free} MB free in its disk, and the volume can need {mb}"
        );
        let disk = new.join("disk");
        let text = disk.to_string_lossy();
        let made = async {
            if from.is_empty() {
                std::fs::File::create(&disk)?.set_len(mb << 20)?;
                let lazy = "lazy_itable_init=1,lazy_journal_init=1";
                let args = ["-q", "-F", "-m", "0", "-E", lazy, &text];
                command("mkfs.ext4", &args, SHORT).await?;
            } else {
                let from = self.folder(from)?;
                ensure!(
                    from.join("files").exists() == container,
                    "a copy has the same isolation as its volume"
                );
                if container {
                    self.unmount(&from).await?;
                }
                let before = std::fs::read_to_string(from.join("sandbox")).unwrap_or_default();
                gone(&before, alive).await?;
                let source = from.join("disk");
                let args = [
                    "--reflink=auto",
                    "--sparse=always",
                    &source.to_string_lossy(),
                    &text,
                ];
                command("cp", &args, LONG).await?;
            }
            if container {
                std::fs::create_dir(new.join("files"))?;
            }
            Ok(std::fs::rename(&new, &folder)?)
        };
        let made: Result<()> = made.await;
        if made.is_err() {
            let _ = std::fs::remove_dir_all(&new);
        }
        made
    }

    /// The folder with its files, for a container.
    pub(crate) async fn mount(&self, id: &str) -> Result<PathBuf> {
        let folder = self.folder(id)?;
        let files = folder.join("files");
        ensure!(
            files.exists(),
            "the volume is not on this node, or it is for micro-VMs"
        );
        if !mounted(&files).await {
            let disk = folder.join("disk");
            let args = [
                "-o",
                "loop,nosuid,nodev",
                &disk.to_string_lossy(),
                &files.to_string_lossy(),
            ];
            command("mount", &args, SHORT)
                .await
                .context("mount the volume")?;
            // The programs of an image can be of any user.
            std::fs::set_permissions(&files, std::fs::Permissions::from_mode(0o777))?;
        }
        Ok(files)
    }

    async fn unmount(&self, folder: &Path) -> Result<()> {
        let files = folder.join("files");
        if mounted(&files).await {
            command("umount", &[&files.to_string_lossy()], SHORT)
                .await
                .context("a sandbox still uses the volume")?;
        }
        Ok(())
    }

    pub(crate) async fn delete(&self, id: &str) -> Result<()> {
        let folder = self.folder(id)?;
        // A sandbox that somebody destroyed a moment ago can take some seconds.
        let limit = Instant::now() + Duration::from_secs(20);
        while let Err(error) = self.unmount(&folder).await {
            if Instant::now() > limit {
                return Err(error);
            }
            tokio::time::sleep(Duration::from_millis(500)).await;
        }
        match std::fs::remove_dir_all(&folder) {
            Err(error) if error.kind() != std::io::ErrorKind::NotFound => Err(error.into()),
            _ => Ok(()),
        }
    }
}

/// Waits until the micro-VM that had a volume is not there: it can still write in it.
async fn gone(sandbox: &str, alive: impl Fn(&str) -> bool) -> Result<()> {
    let limit = Instant::now() + LONG;
    while !sandbox.is_empty() && alive(sandbox) {
        ensure!(
            Instant::now() < limit,
            "another sandbox still uses the volume"
        );
        tokio::time::sleep(Duration::from_millis(100)).await;
    }
    Ok(())
}

async fn mounted(path: &Path) -> bool {
    let path = path.to_string_lossy();
    command("mountpoint", &["-q", &path], SHORT).await.is_ok()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test]
    async fn a_volume_is_of_one_kind_and_stays_in_its_folder() {
        let dir = std::env::temp_dir().join(format!("norix-volumes-{}", std::process::id()));
        let volumes = Volumes::new(&dir);
        let id = |n: u32| format!("{n:08x}-0000-0000-0000-000000000000");
        for bad in ["", "..", "../../etc", "x"] {
            assert!(volumes.create(bad, 16, false, "", |_| false).await.is_err());
            assert!(volumes.delete(bad).await.is_err());
        }
        volumes
            .create(&id(1), 16, false, "", |_| false)
            .await
            .unwrap();
        volumes
            .create(&id(1), 16, false, "", |_| false)
            .await
            .unwrap();
        assert!(volumes.disk(&id(1), "a", |_| false).await.unwrap().exists());
        assert!(volumes.mount(&id(1)).await.is_err(), "of a micro-VM");
        volumes
            .create(&id(2), 16, true, "", |_| false)
            .await
            .unwrap();
        assert!(
            volumes.disk(&id(2), "a", |_| false).await.is_err(),
            "of a container"
        );
        volumes
            .create(&id(3), 0, false, &id(1), |_| false)
            .await
            .unwrap();
        assert!(volumes
            .create(&id(4), 0, true, &id(1), |_| false)
            .await
            .is_err());
        for n in 1..5 {
            volumes.delete(&id(n)).await.unwrap();
        }
        assert_eq!(
            std::fs::read_dir(dir.join("sandbox-volumes"))
                .unwrap()
                .count(),
            0
        );
        std::fs::remove_dir_all(dir).unwrap();
    }
}
