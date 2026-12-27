//! The deploy key of a private repository, only while git uses it (#328).

use std::path::{Path, PathBuf};
use std::sync::OnceLock;

use anyhow::{Context, Result};
use serde::Deserialize;

use crate::fsutil::write_private;

/// A private key that no log can show.
#[derive(Clone, Default, Deserialize)]
#[serde(transparent)]
pub(crate) struct PrivateKey(String);

impl std::fmt::Debug for PrivateKey {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str(if self.0.is_empty() { "none" } else { "***" })
    }
}

/// Servers whose identity is known. Their fingerprints are in docs/user/deploy-keys.md.
const KNOWN_HOSTS: &str = include_str!("known_hosts");

/// `known_hosts` in the folder of the agent: the operator adds other servers there. It may not exist.
pub(crate) static MORE_HOSTS: OnceLock<PathBuf> = OnceLock::new();

/// The files that ssh needs, in a folder that only the agent can read. It goes away with this value.
pub(crate) struct SshFiles {
    dir: PathBuf,
    command: String,
}

impl SshFiles {
    /// `None` without a key: git then uses the access that the node already has.
    pub(crate) fn new(key: &PrivateKey) -> Result<Option<Self>> {
        Self::with_hosts(
            key,
            MORE_HOSTS.get().map_or(Path::new(""), PathBuf::as_path),
        )
    }

    fn with_hosts(key: &PrivateKey, more_hosts: &Path) -> Result<Option<Self>> {
        if key.0.is_empty() {
            return Ok(None);
        }
        let id = crate::compose_model::random_bytes(8)?;
        let id: String = id.iter().map(|byte| format!("{byte:02x}")).collect();
        let dir = std::env::temp_dir().join(format!("norix-key-{id}"));
        let mut files = Self {
            dir,
            command: String::new(),
        };
        // Not recursive: it fails if somebody else created the folder first.
        use std::os::unix::fs::DirBuilderExt;
        std::fs::DirBuilder::new()
            .mode(0o700)
            .create(&files.dir)
            .context("create the folder of the deploy key")?;
        let (key_file, hosts) = (files.dir.join("key"), files.dir.join("known_hosts"));
        write_private(&key_file, &key.0).context("write the deploy key")?;
        let more = std::fs::read_to_string(more_hosts).unwrap_or_default();
        write_private(&hosts, format!("{KNOWN_HOSTS}\n{more}")).context("write known_hosts")?;
        // Nothing from the machine: neither its keys nor its settings. An unknown server is refused.
        files.command = format!(
            "ssh -F /dev/null -i '{}' -o IdentitiesOnly=yes -o IdentityAgent=none -o BatchMode=yes \
             -o StrictHostKeyChecking=yes -o GlobalKnownHostsFile=/dev/null -o UserKnownHostsFile='{}' \
             -o ConnectTimeout=20",
            key_file.display(),
            hosts.display(),
        );
        Ok(Some(files))
    }

    /// For GIT_SSH_COMMAND.
    pub(crate) fn command(&self) -> &str {
        &self.command
    }
}

impl Drop for SshFiles {
    fn drop(&mut self) {
        if let Err(error) = std::fs::remove_dir_all(&self.dir) {
            tracing::warn!(%error, "could not remove the folder of a deploy key");
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::compose::sync_checkout;
    use crate::fsutil::mode;
    use std::process::{Command, Stdio};

    #[test]
    fn the_key_is_private_and_goes_away() {
        let key = PrivateKey("-----BEGIN OPENSSH PRIVATE KEY-----".into());
        assert_eq!(format!("{key:?}"), "***");
        assert!(SshFiles::new(&PrivateKey::default()).unwrap().is_none());
        let files = SshFiles::new(&key).unwrap().unwrap();
        let dir = files.dir.clone();
        assert_eq!(
            (
                mode(&dir),
                mode(&dir.join("key")),
                mode(&dir.join("known_hosts"))
            ),
            (0o700, 0o600, 0o600)
        );
        assert!(!files.command().contains("BEGIN"));
        drop(files);
        assert!(!dir.exists());
    }

    /// Needs sshd and ssh. CI runs it with "--ignored real_ssh".
    #[tokio::test]
    #[ignore]
    async fn real_ssh_clones_only_with_the_key_and_from_a_known_server() {
        let dir = std::env::temp_dir().join(format!("norix-sshd-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&dir);
        std::fs::create_dir_all(&dir).unwrap();
        let port = {
            let free = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
            free.local_addr().unwrap().port()
        };
        let script = format!(
            r#"mkdir -p /run/sshd 2>/dev/null || true
            for key in host good other; do ssh-keygen -q -t ed25519 -N '' -f $key; done
            git init -q -b main repo && git -C repo -c user.name=t -c user.email=t@example.com commit -q --allow-empty -m one
            echo private > repo/file && git -C repo add . && git -C repo -c user.name=t -c user.email=t@example.com commit -qm two
            echo "command=\"git-shell -c \\\"\$SSH_ORIGINAL_COMMAND\\\"\",restrict $(cat good.pub)" > authorized
            echo "[127.0.0.1]:{port} $(cut -d' ' -f1,2 host.pub)" > hosts
            printf 'Port {port}\nListenAddress 127.0.0.1\nHostKey %s/host\nAuthorizedKeysFile %s/authorized\nStrictModes no\nPasswordAuthentication no\nPidFile none\n' "$PWD" "$PWD" > sshd_config"#
        );
        let made = Command::new("bash")
            .args(["-ec", &script])
            .current_dir(&dir)
            .output()
            .unwrap();
        assert!(made.status.success(), "{made:?}");
        let mut sshd = Command::new("/usr/sbin/sshd")
            .args(["-D", "-f"])
            .arg(dir.join("sshd_config"))
            .stderr(Stdio::null())
            .spawn()
            .unwrap();
        for _ in 0..50 {
            if std::net::TcpStream::connect(("127.0.0.1", port)).is_ok() {
                break;
            }
            std::thread::sleep(std::time::Duration::from_millis(100));
        }
        let user =
            String::from_utf8(Command::new("id").arg("-un").output().unwrap().stdout).unwrap();
        let url = format!(
            "ssh://{}@127.0.0.1:{port}{}/repo",
            user.trim(),
            dir.display()
        );
        let mut results = Vec::new();
        for (name, key, hosts) in [
            ("good", "good", "hosts"),
            ("other", "other", "hosts"),
            ("unknown", "good", "nothing"),
        ] {
            let key = PrivateKey(std::fs::read_to_string(dir.join(key)).unwrap());
            let files = SshFiles::with_hosts(&key, &dir.join(hosts)).unwrap();
            let src = dir.join(format!("src-{name}"));
            let mut logs = Vec::new();
            let done = sync_checkout(&url, "main", &src, files.as_ref(), &mut logs).await;
            let text = format!("{logs:?} {:?}", done.as_ref().err().map(|e| e.to_string()));
            results.push((done.is_ok(), src.join("file").exists(), text));
        }
        let _ = sshd.kill();
        let _ = sshd.wait();
        std::fs::remove_dir_all(&dir).unwrap();
        assert!(results[0].0 && results[0].1, "{results:?}");
        assert!(
            !results[1].0 && results[1].2.contains("Permission denied"),
            "{results:?}"
        );
        assert!(
            !results[2].0 && results[2].2.contains("Host key verification failed"),
            "{results:?}"
        );
        assert!(
            results.iter().all(|r| !r.2.contains("PRIVATE KEY")),
            "{results:?}"
        );
    }
}
