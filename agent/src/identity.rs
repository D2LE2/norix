//! The token that proves who an app or a sandbox is (#491). The panel signs it; here it is a file that its
//! container can only read, and that changes long before it ends.

use std::path::{Path, PathBuf};
use std::sync::{Arc, OnceLock};
use std::time::{Duration, SystemTime};

use anyhow::{ensure, Context, Result};
use serde_json::Value;
use tokio::sync::Mutex;
use tokio::time::sleep;
use tracing::warn;

use crate::client::{AgentClient, NodeState};
use crate::fsutil::private_dir;
use crate::log_drains::{docker, docker_socket};

const LOOK_EVERY: Duration = Duration::from_secs(60);
/// The panel gives 30 minutes: two attempts can fail.
const RENEW_AFTER: Duration = Duration::from_secs(10 * 60);
const INSIDE: &str = "/var/run/norix/identity";

struct Place {
    /// Where the agent writes.
    dir: PathBuf,
    /// The same directory, for Docker. It is another one when the agent runs in a container.
    host: PathBuf,
    client: AgentClient,
    state: Arc<Mutex<NodeState>>,
}

static PLACE: OnceLock<Place> = OnceLock::new();

pub(crate) async fn start(workdir: &Path, client: AgentClient, state: Arc<Mutex<NodeState>>) {
    let host = match host_path(workdir).await {
        Ok(host) => host,
        Err(error) => {
            let error = format!("{error:#}");
            return warn!(%error, "the apps of this node cannot have an identity");
        }
    };
    let place = PLACE.get_or_init(|| Place {
        dir: workdir.join("identity"),
        host: host.join("identity"),
        client,
        state,
    });
    tokio::spawn(async move {
        loop {
            sleep(LOOK_EVERY).await;
            if let Err(error) = place.renew().await {
                let error = format!("{error:#}");
                warn!(%error, "could not renew the identity of the apps");
            }
        }
    });
}

/// The mount of a container, for `docker run`.
pub(crate) fn mount(id: &str) -> [String; 2] {
    let host = PLACE.get().map(|place| place.host.join(id));
    let host = host.unwrap_or_else(|| Path::new("/nonexistent").join(id));
    ["-v".into(), format!("{}:{INSIDE}:ro", host.display())]
}

/// The token of one, for a micro-VM: its folders are not of the server.
pub(crate) fn file(id: &str) -> PathBuf {
    let dir = PLACE.get().map(|place| place.dir.join(id));
    dir.unwrap_or_default().join("token")
}

/// Leaves a new token in its place. Without it the container must not start.
pub(crate) async fn prepare(id: &str) -> Result<()> {
    let place = PLACE
        .get()
        .context("this node cannot give an identity: its agent needs Docker")?;
    let missing = place.renew_these(vec![id.to_string()]).await?;
    ensure!(missing.is_empty(), "the panel gave no identity for it");
    Ok(())
}

/// The path of the agent's directory outside of its container.
async fn host_path(workdir: &Path) -> Result<PathBuf> {
    if !Path::new("/.dockerenv").exists() {
        return Ok(workdir.to_path_buf());
    }
    let body = docker(&docker_socket()?, "/containers/json", 32 << 20).await?;
    let mut found = sources(&serde_json::from_slice(&body)?, workdir);
    found.dedup();
    ensure!(
        found.len() == 1,
        "{} containers have the directory of the agent",
        found.len()
    );
    Ok(found.remove(0))
}

fn sources(containers: &Value, workdir: &Path) -> Vec<PathBuf> {
    let list = containers.as_array().into_iter().flatten();
    list.filter_map(|item| item["Mounts"].as_array())
        .flatten()
        .filter(|mount| mount["Destination"].as_str().map(Path::new) == Some(workdir))
        .filter_map(|mount| mount["Source"].as_str().map(PathBuf::from))
        .collect()
}

fn has_mount(containers: &Value, source: &Path) -> bool {
    let list = containers.as_array().into_iter().flatten();
    list.filter_map(|item| item["Mounts"].as_array())
        .flatten()
        .any(|mount| mount["Source"].as_str().map(Path::new) == Some(source))
}

impl Place {
    /// The tokens that are getting old.
    async fn renew(&self) -> Result<()> {
        let old = old_tokens(&self.dir, RENEW_AFTER);
        if old.is_empty() {
            return Ok(());
        }
        // They have no identity any more, or they are not on this node.
        let without = self.renew_these(old).await?;
        if without.is_empty() {
            return Ok(());
        }
        let body = docker(&docker_socket()?, "/containers/json?all=1", 32 << 20).await?;
        let containers: Value = serde_json::from_slice(&body)?;
        for id in without {
            let own = self.dir.join(&id);
            let _ = std::fs::remove_file(own.join("token"));
            // A container that still has the folder would not see a new one with the same name.
            if !has_mount(&containers, &self.host.join(&id)) {
                let _ = std::fs::remove_dir_all(own);
            }
        }
        Ok(())
    }

    /// Returns the ones that the panel did not answer.
    async fn renew_these(&self, ids: Vec<String>) -> Result<Vec<String>> {
        let node = self.state.lock().await.clone();
        let tokens = self.client.identity_tokens(&node, &ids).await?;
        for (id, token) in &tokens {
            if ids.contains(id) {
                write(&self.dir, id, token)?;
            }
        }
        Ok(ids
            .into_iter()
            .filter(|id| !tokens.iter().any(|(other, _)| other == id))
            .collect())
    }
}

/// Only root can go through the parent, and the container, whatever its user is, can read the file.
fn write(dir: &Path, id: &str, token: &str) -> Result<()> {
    use std::os::unix::fs::PermissionsExt;
    ensure!(
        !id.is_empty() && id.chars().all(|c| c.is_ascii_hexdigit() || c == '-'),
        "the id is not valid"
    );
    private_dir(dir)?;
    let own = dir.join(id);
    std::fs::create_dir_all(&own)?;
    std::fs::set_permissions(&own, std::fs::Permissions::from_mode(0o755))?;
    let new = own.join(".token");
    std::fs::write(&new, token)?;
    std::fs::set_permissions(&new, std::fs::Permissions::from_mode(0o644))?;
    // The program never sees half of it.
    std::fs::rename(&new, own.join("token"))?;
    Ok(())
}

fn old_tokens(dir: &Path, age: Duration) -> Vec<String> {
    let entries = std::fs::read_dir(dir).into_iter().flatten().flatten();
    entries
        .filter(|entry| {
            let changed = std::fs::metadata(entry.path().join("token")).and_then(|m| m.modified());
            changed.map_or(true, |at| {
                SystemTime::now().duration_since(at).unwrap_or(age) >= age
            })
        })
        .map(|entry| entry.file_name().to_string_lossy().into_owned())
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::os::unix::fs::PermissionsExt;

    #[test]
    fn the_file_is_complete_and_only_its_container_reaches_it() {
        let dir = std::env::temp_dir().join(format!("norix-identity-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&dir);
        write(&dir, "ab-1", "one").unwrap();
        write(&dir, "ab-1", "two").unwrap();
        let mode = |path: &Path| std::fs::metadata(path).unwrap().permissions().mode() & 0o777;
        assert_eq!(
            std::fs::read_to_string(dir.join("ab-1/token")).unwrap(),
            "two"
        );
        assert_eq!(mode(&dir), 0o700);
        assert_eq!(mode(&dir.join("ab-1")), 0o755);
        assert_eq!(mode(&dir.join("ab-1/token")), 0o644);
        assert!(!dir.join("ab-1/.token").exists());
        assert!(write(&dir, "../x", "one").is_err());
        assert!(old_tokens(&dir, Duration::from_secs(60)).is_empty());
        assert_eq!(old_tokens(&dir, Duration::ZERO), ["ab-1"]);
    }

    #[test]
    fn where_the_directory_is_outside() {
        let list = serde_json::json!([
            { "Mounts": [{ "Source": "/srv/other", "Destination": "/data" }] },
            { "Mounts": [{ "Source": "/var/lib/docker/volumes/a/_data", "Destination": "/var/lib/norix-agent" }] },
        ]);
        assert_eq!(
            sources(&list, Path::new("/var/lib/norix-agent")),
            [PathBuf::from("/var/lib/docker/volumes/a/_data")]
        );
        assert!(has_mount(&list, Path::new("/srv/other")));
        assert!(!has_mount(&list, Path::new("/srv/other/ab-1")));
    }
}
