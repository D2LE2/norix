//! Copies of a micro-VM: its files, and its memory with the programs where they were (#423, #429, #430). A
//! sandbox that is made from a copy gets its own identity before anybody can use it (#426).

use std::os::fd::AsRawFd;
use std::os::unix::fs::{chown, fchown, lchown, MetadataExt, OpenOptionsExt, PermissionsExt};
use std::path::{Path, PathBuf};
use std::time::Duration;

use anyhow::{bail, ensure, Context, Result};
use norix_guest::Request;
use serde::Serialize;
use serde_json::{json, Value};
use tracing::warn;

use crate::sandbox::Wanted;
use crate::sandbox_net::Network;
use crate::vm::{
    ask, command, disk_speed, landlock, landlock_rules, mac, read_saved, socket, tap, Saved, Vms,
    RUN, WRITE_TIME,
};

/// In the folder of a micro-VM: its memory, that the next start takes.
pub(crate) const MEMORY: &str = "memory";
/// Next to the micro-VMs: `<id>` for each copy.
pub(crate) const SNAPSHOTS: &str = "snapshots";
const SHORT: Duration = Duration::from_secs(10);
const LONG: Duration = Duration::from_secs(900);
/// Of what the hypervisor says of a micro-VM. It is a few kilobytes.
const MOST_WORDS: u64 = 16 << 20;

/// What the panel has to know of a copy.
#[derive(Debug, Serialize)]
pub(crate) struct Copied {
    pub bytes: u64,
}

fn slow_disk() -> Value {
    match disk_speed() {
        0 => Value::Null,
        speed => json!({"bandwidth": {"size": speed, "refill_time": 1000}}),
    }
}

impl Vms {
    /// From a copy of the memory. The file with the memory is only read, and its pages come when somebody uses
    /// them, so many micro-VMs of the same copy share them.
    pub(crate) async fn boot_again(
        &self,
        item: &Wanted,
        saved: &Saved,
        network: Option<&Network>,
        volumes: &[PathBuf],
    ) -> Result<()> {
        let folder = self.folder(&item.id);
        let user = Self::user(&item.id, saved);
        let memory = folder.join(MEMORY);
        let path = memory.join("config.json");
        let mut config: Value = serde_json::from_slice(&std::fs::read(&path)?)?;
        // The hypervisor wrote it, and somebody can control that one.
        let list = |name: &str| match &config[name] {
            Value::Null => true,
            Value::Array(items) => items.iter().all(Value::is_object),
            _ => false,
        };
        ensure!(
            config.is_object() && list("net") && list("disks"),
            "the copy of the memory is damaged"
        );
        let card = config["net"].get_mut(0);
        ensure!(
            card.is_some() == saved.address.is_some() && card.is_some() == network.is_some(),
            "the copy of the memory and this node do not have the same network"
        );
        if let (Some(network), Some(address), Some(card)) = (network, saved.address, card) {
            let name = tap(&item.id);
            network.plug(&name, &mac(address), address, user).await?;
            card["tap"] = name.into();
        }
        // The limits of this node, and not of the one that made the copy.
        let slow = slow_disk();
        for disk in config["disks"].as_array_mut().into_iter().flatten() {
            disk["rate_limiter_config"] = slow.clone();
        }
        config["landlock_enable"] = landlock().into();
        let memory = [("/memory".to_string(), "r")];
        let rules = landlock_rules(volumes.len()).into_iter().chain(memory);
        let rules = rules.map(|(path, access)| json!({"path": path, "access": access}));
        config["landlock_rules"] = rules.collect::<Vec<_>>().into();
        std::fs::write(&path, serde_json::to_vec(&config)?)?;
        for path in [&folder.join("disk")].into_iter().chain(volumes) {
            chown(path, Some(user), Some(user))?;
        }
        let from =
            "source_url=file:///memory,memory_restore_mode=copyonwrite,resume=true".to_string();
        let options = ["--api-socket", "/vm/api", "--restore", &from].map(String::from);
        self.spawn(item, &saved.image, user, &options, volumes)
            .await?;
        self.meet(item, saved, network).await
    }

    /// Asks the hypervisor. Its answer has nothing for the agent.
    async fn order(&self, id: &str, what: &str, body: Option<Value>) -> Result<()> {
        let (_open, path) = socket(&self.folder(id), "api")?;
        let client = reqwest::Client::builder()
            .unix_socket(path)
            .timeout(Duration::from_secs(300))
            .build()?;
        let mut request = client.put(format!("http://vm/api/v1/vm.{what}"));
        if let Some(body) = body {
            request = request.json(&body);
        }
        let answer = request.send().await;
        let mut answer = answer.context("the hypervisor does not answer")?;
        if !answer.status().is_success() {
            let text = answer.chunk().await.ok().flatten().unwrap_or_default();
            let text: String = String::from_utf8_lossy(&text).chars().take(300).collect();
            bail!("the hypervisor could not {what} the micro-VM: {text}");
        }
        Ok(())
    }

    /// While it runs. They are the same files that `spawn` put there.
    pub(crate) async fn plug_volumes(&self, id: &str, count: usize) -> Result<()> {
        for n in 0..count {
            let disk = json!({
                "path": format!("/volume{n}"), "image_type": "Raw", "sparse": true, "rate_limiter_config": slow_disk(),
            });
            self.order(id, "add-disk", Some(disk)).await?;
        }
        Ok(())
    }

    /// Leaves the memory in its folder, with the micro-VM stopped in the middle and its disk complete. Whoever
    /// asks decides what comes next: `thaw`, or the end.
    async fn save_memory(&self, id: &str, memory_mb: i64) -> Result<PathBuf> {
        let folder = self.folder(id);
        let from = folder.join(RUN).join("saving");
        let _ = std::fs::remove_dir_all(&from);
        std::fs::create_dir(&from)?;
        let user = Self::user(id, &self.saved(id)?);
        lchown(&from, Some(user), Some(user))?;
        ask(&folder, &Request::Freeze, WRITE_TIME).await?;
        self.order(id, "pause", None).await?;
        let place = json!({"destination_url": "file:///vm/saving"});
        self.order(id, "snapshot", Some(place)).await?;
        let to = folder.join("saved");
        let _ = std::fs::remove_dir_all(&to);
        std::fs::create_dir(&to)?;
        std::fs::set_permissions(&to, std::fs::Permissions::from_mode(0o755))?;
        for name in ["config.json", "state.json", "memory-ranges"] {
            let most = match name {
                // Besides the memory of the sandbox, the hypervisor has the one of its screen and little more.
                "memory-ranges" => (memory_mb.max(0) as u64 + 64) << 20,
                _ => MOST_WORDS,
            };
            take(&from, name, &to, most).with_context(|| format!("the memory: {name}"))?;
        }
        // The pages that nobody used take no place.
        let memory = to.join("memory-ranges");
        let holes = ["--dig-holes", &memory.to_string_lossy()];
        if let Err(error) = command("fallocate", &holes, LONG).await {
            warn!(%error, "the copy of a memory takes all of its size");
        }
        Ok(to)
    }

    pub(crate) async fn thaw(&self, id: &str) -> Result<()> {
        let running = self.order(id, "resume", None).await;
        ask(&self.folder(id), &Request::Thaw, SHORT).await?;
        running
    }

    /// Its programs stop where they are, and use no memory of the node (#429).
    pub(crate) async fn pause(&self, id: &str, memory_mb: i64) -> Result<()> {
        if !self.running(id).await? {
            ensure!(self.paused(id), "the micro-VM is not running");
            return Ok(());
        }
        let folder = self.folder(id);
        let saved = self.save_memory(id, memory_mb).await.and_then(|saved| {
            let memory = folder.join(MEMORY);
            let _ = std::fs::remove_dir_all(&memory);
            Ok(std::fs::rename(saved, memory)?)
        });
        match saved {
            // Its memory is there first: who waits for a program has to see that it is paused, and not that it ended.
            Ok(()) => {
                self.halt(id).await;
                Ok(())
            }
            Err(error) => {
                let _ = self.thaw(id).await;
                let _ = std::fs::remove_dir_all(folder.join("saved"));
                Err(error)
            }
        }
    }

    pub(crate) fn paused(&self, id: &str) -> bool {
        self.folder(id).join(MEMORY).exists()
    }

    /// A copy of a sandbox: its files, and also its memory when somebody asked for it. The sandbox goes on.
    /// With `memory_mb`, also its memory, of that size.
    pub(crate) async fn copy(
        &self,
        id: &str,
        name: &str,
        memory_mb: Option<i64>,
    ) -> Result<Copied> {
        let with_memory = memory_mb.is_some();
        let folder = self.folder(id);
        let running = self.running(id).await?;
        ensure!(
            running || !with_memory,
            "only a sandbox that is running has a memory to copy"
        );
        let all = self.dir.join(SNAPSHOTS);
        std::fs::create_dir_all(&all)?;
        let (new, done) = (all.join(format!("{name}.new")), all.join(name));
        let _ = std::fs::remove_dir_all(&new);
        std::fs::create_dir(&new)?;
        let work = async {
            if let Some(size) = memory_mb {
                std::fs::rename(self.save_memory(id, size).await?, new.join(MEMORY))?;
            } else if running {
                ask(&folder, &Request::Freeze, WRITE_TIME).await?;
            }
            copy_file(&folder.join("disk"), &new.join("disk")).await?;
            let saved = Saved {
                platform: self.platform().await?,
                ..self.saved(id)?
            };
            Ok(std::fs::write(
                new.join("vm.json"),
                serde_json::to_vec(&saved)?,
            )?)
        };
        let work: Result<()> = work.await;
        // Whatever happened, the sandbox goes on.
        let back = if with_memory {
            self.thaw(id).await
        } else if running {
            ask(&folder, &Request::Thaw, SHORT).await.map(drop)
        } else {
            Ok(())
        };
        let _ = std::fs::remove_dir_all(folder.join("saved"));
        if let Err(error) = work.and(back) {
            let _ = std::fs::remove_dir_all(&new);
            return Err(error);
        }
        let _ = std::fs::remove_dir_all(&done);
        std::fs::rename(&new, &done)?;
        Ok(Copied {
            bytes: size_of_all(&done),
        })
    }

    /// With the disk of its image: another node would make one with other blocks, and a memory has the ones of this.
    pub(crate) fn pack(&self, name: &str) -> Result<tokio::process::Child> {
        let from = self.dir.join(SNAPSHOTS).join(name);
        let saved = read_saved(&from).context("the copy is not on this node")?;
        let script = "tar -cSz -C \"$1\" . -C \"$2\" -- \"./$3\"";
        let images = self.dir.join("images");
        crate::sandbox_store::pack(script, &[&from, &images, saved.image.as_ref()], false)
    }

    pub(crate) async fn fetch(&self, name: &str, url: &str, key: &str) -> Result<()> {
        let all = self.dir.join(SNAPSHOTS);
        let done = all.join(name);
        if done.exists() {
            return Ok(());
        }
        let new = all.join(format!("{name}.new"));
        let _ = std::fs::remove_dir_all(&new);
        std::fs::create_dir_all(&new)?;
        let work = async {
            let into = crate::sandbox_store::pack("tar -xSz -C \"$1\"", &[&new], true)?;
            crate::sandbox_store::receive(url, key, into).await?;
            let mut saved = read_saved(&new).context("the copy has nothing")?;
            ensure!(
                !new.join(MEMORY).exists() || saved.platform == self.platform().await?,
                "the memory of this copy needs the same hypervisor and the same processor as the node that made it"
            );
            let image = std::mem::take(&mut saved.image);
            // Never in the place of the one that this node made: they are not the same blocks.
            let stem = image.trim_end_matches(".ext4");
            saved.image = match stem.split_once('-') {
                Some(_) => image.clone(),
                None => format!("{stem}-{}.ext4", &name[..8]),
            };
            let place = self.dir.join("images").join(&saved.image);
            std::fs::rename(new.join(&image), place)?;
            std::fs::write(new.join("vm.json"), serde_json::to_vec(&saved)?)?;
            Ok(std::fs::rename(&new, &done)?)
        };
        let work: Result<()> = work.await;
        if work.is_err() {
            let _ = std::fs::remove_dir_all(&new);
        }
        work
    }

    async fn platform(&self) -> Result<String> {
        crate::sandbox_store::platform(&self.version().await?)
    }

    /// The folder of a new sandbox, from a copy.
    pub(crate) async fn make_from(&self, folder: &Path, name: &str) -> Result<Saved> {
        let from = self.dir.join(SNAPSHOTS).join(name);
        let saved = read_saved(&from).context("the copy is not on this node")?;
        ensure!(
            self.dir.join("images").join(&saved.image).exists(),
            "the image of the copy is not on this node"
        );
        copy_file(&from.join("disk"), &folder.join("disk")).await?;
        let memory = from.join(MEMORY);
        if memory.exists() {
            let to = folder.join(MEMORY);
            std::fs::create_dir(&to)?;
            for file in ["config.json", "state.json"] {
                std::fs::copy(memory.join(file), to.join(file))?;
            }
            // The same file: it stays for this one also when the copy is deleted.
            std::fs::hard_link(memory.join("memory-ranges"), to.join("memory-ranges"))?;
        }
        Ok(Saved {
            copy: true,
            ..saved
        })
    }

    /// It goes back to a copy: what it has now goes away, once in each generation.
    pub(crate) async fn leave_for_copy(&self, item: &Wanted) -> Result<bool> {
        let made = self.saved(&item.id).ok().map(|saved| saved.made);
        if made.is_none_or(|made| made == item.generation) {
            return Ok(false);
        }
        // Before anything goes away.
        let from = self.dir.join(SNAPSHOTS).join(&item.snapshot);
        let copy = read_saved(&from).context("the copy is not on this node")?;
        ensure!(
            self.dir.join("images").join(&copy.image).exists(),
            "the image of the copy is not on this node"
        );
        self.remove(&item.id).await?;
        Ok(true)
    }

    /// Removes the copies that are not in the list.
    pub(crate) fn keep_copies(&self, wanted: &[String]) {
        let entries = std::fs::read_dir(self.dir.join(SNAPSHOTS));
        for entry in entries.into_iter().flatten().flatten() {
            let name = entry.file_name().to_string_lossy().into_owned();
            let id = name.strip_suffix(".new").unwrap_or(&name);
            if !wanted.iter().any(|it| it == id) {
                if let Err(error) = std::fs::remove_dir_all(entry.path()) {
                    warn!(%error, name, "could not remove a copy of a sandbox");
                }
            }
        }
    }
}

/// The blocks that are used, and at once where the file system can share them.
async fn copy_file(from: &Path, to: &Path) -> Result<()> {
    let (from, to) = (from.to_string_lossy(), to.to_string_lossy());
    let args = ["--reflink=auto", "--sparse=always", &from, &to];
    command("cp", &args, LONG).await?;
    Ok(())
}

/// Moves a file that the hypervisor made to a folder of root. Somebody who controls it can leave a link there, to a
/// file of the server: nothing here follows one.
fn take(from: &Path, name: &str, to: &Path, most: u64) -> Result<()> {
    let open = |path: &Path, flags| {
        let mut how = std::fs::OpenOptions::new();
        how.read(true)
            .custom_flags(flags | libc::O_NOFOLLOW | libc::O_NONBLOCK)
            .open(path)
    };
    let folder = open(from, libc::O_DIRECTORY)?;
    let source = PathBuf::from(format!("/proc/self/fd/{}/{name}", folder.as_raw_fd()));
    let file = open(&source, 0)?;
    let about = file.metadata()?;
    ensure!(
        about.is_file() && about.nlink() == 1,
        "it is not a normal file"
    );
    ensure!(about.len() <= most, "it is too large");
    let done = to.join(name);
    std::fs::rename(&source, &done)?;
    ensure!(
        std::fs::symlink_metadata(&done)?.ino() == about.ino(),
        "somebody changed it"
    );
    fchown(&file, Some(0), Some(0))?;
    Ok(file.set_permissions(std::fs::Permissions::from_mode(0o444))?)
}

/// What it takes of the disk.
pub(crate) fn size_of_all(folder: &Path) -> u64 {
    let entries = std::fs::read_dir(folder).into_iter().flatten().flatten();
    entries
        .filter_map(|entry| Some((entry.metadata().ok()?, entry.path())))
        .map(|(file, path)| match file.is_dir() {
            true => size_of_all(&path),
            false => file.blocks() * 512,
        })
        .sum()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_file_of_the_hypervisor_is_normal_and_not_too_large() {
        let all = std::env::temp_dir().join(format!("norix-take-{}", std::process::id()));
        let (from, to) = (all.join("from"), all.join("to"));
        std::fs::create_dir_all(&from).unwrap();
        std::fs::create_dir_all(&to).unwrap();
        // Without a block on the disk, and root would read all of it.
        let file = std::fs::File::create(from.join("config.json")).unwrap();
        file.set_len(MOST_WORDS + 1).unwrap();
        assert!(take(&from, "config.json", &to, MOST_WORDS).is_err());
        file.set_len(10).unwrap();
        // It ends as a file of root, and only root can do that.
        let root = std::fs::metadata(&from).unwrap().uid() == 0;
        let taken = take(&from, "config.json", &to, MOST_WORDS);
        assert_eq!(taken.is_ok(), root, "{taken:?}");
        std::os::unix::fs::symlink("/etc/passwd", from.join("state.json")).unwrap();
        assert!(take(&from, "state.json", &to, MOST_WORDS).is_err());
        std::fs::remove_dir_all(all).unwrap();
    }
}
