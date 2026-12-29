//! What git needs for a private repository, only while it uses it: a deploy key (#328), or a token of a
//! connected GitHub account (#327).

use std::path::{Path, PathBuf};
use std::sync::OnceLock;

use anyhow::{Context, Result};
use base64::{engine::general_purpose::STANDARD, Engine};
use serde::Deserialize;

use crate::fsutil::write_private;

/// A private key that no log can show.
#[derive(Clone, Default, Deserialize)]
#[serde(transparent)]
pub(crate) struct PrivateKey(String);

impl From<String> for PrivateKey {
    fn from(text: String) -> Self {
        Self(text)
    }
}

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

/// How git reads a private repository. Without it, git uses the access that the node already has.
pub(crate) enum GitAccess {
    Ssh(SshFiles),
    /// Only for the server of this address, and in no argument: other programs can see them.
    Token {
        origin: String,
        header: String,
    },
}

impl GitAccess {
    /// `None` without a key. `known_host` is what the panel saw: it adds a server, and never another identity
    /// of one that the agent knows.
    pub(crate) fn ssh(key: &PrivateKey, known_host: &str) -> Result<Option<Self>> {
        let more = MORE_HOSTS.get().map_or(Path::new(""), PathBuf::as_path);
        Ok(SshFiles::with_hosts(key, more, known_host)?.map(Self::Ssh))
    }

    pub(crate) fn token(git_url: &str, token: &PrivateKey) -> Option<Self> {
        let host = git_url.strip_prefix("https://")?.split('/').next()?;
        let user = STANDARD.encode(format!("x-access-token:{}", token.0));
        (!token.0.is_empty()).then(|| Self::Token {
            origin: format!("https://{host}/"),
            header: format!("Authorization: Basic {user}"),
        })
    }

    /// The value of the header `Authorization`, for the server of the address.
    pub(crate) fn authorization(&self) -> Option<&str> {
        match self {
            Self::Ssh(_) => None,
            Self::Token { header, .. } => header.strip_prefix("Authorization: "),
        }
    }

    pub(crate) fn set(&self, command: &mut tokio::process::Command) {
        match self {
            Self::Ssh(files) => command.env("GIT_SSH_COMMAND", &files.command),
            Self::Token { origin, header } => command
                .env("GIT_CONFIG_COUNT", "1")
                .env("GIT_CONFIG_KEY_0", format!("http.{origin}.extraHeader"))
                .env("GIT_CONFIG_VALUE_0", header),
        };
    }
}

/// Does a file of known_hosts have the server of this line?
fn knows(hosts: &str, line: &str) -> bool {
    let host = line.split(' ').next();
    hosts.lines().any(|known| known.split(' ').next() == host)
}

impl SshFiles {
    fn with_hosts(key: &PrivateKey, more_hosts: &Path, known_host: &str) -> Result<Option<Self>> {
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
        let mut known = format!("{KNOWN_HOSTS}\n{more}");
        if !knows(&known, known_host) {
            known = format!("{known}\n{known_host}\n");
        }
        write_private(&hosts, known).context("write known_hosts")?;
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
        assert!(GitAccess::ssh(&PrivateKey::default(), "")
            .unwrap()
            .is_none());
        let files = SshFiles::with_hosts(&key, Path::new(""), "")
            .unwrap()
            .unwrap();
        let dir = files.dir.clone();
        assert_eq!(
            (
                mode(&dir),
                mode(&dir.join("key")),
                mode(&dir.join("known_hosts"))
            ),
            (0o700, 0o600, 0o600)
        );
        assert!(!files.command.contains("BEGIN"));
        drop(files);
        assert!(!dir.exists());
    }

    #[test]
    fn the_panel_cannot_change_the_identity_of_a_known_server() {
        assert!(knows(KNOWN_HOSTS, "github.com ssh-ed25519 AAAA"));
        assert!(knows(
            "[git.example.com]:2222 a b",
            "[git.example.com]:2222 c d"
        ));
        assert!(!knows(KNOWN_HOSTS, "[github.com]:2222 ssh-ed25519 AAAA"));
    }

    #[tokio::test]
    async fn the_token_goes_only_to_its_server_and_to_no_argument() {
        let token = PrivateKey::from("ghs_secret".to_string());
        assert!(GitAccess::token("https://github.com/a/b.git", &PrivateKey::default()).is_none());
        assert!(GitAccess::token("git@github.com:a/b.git", &token).is_none());
        let access = GitAccess::token("https://github.com/a/b.git", &token).unwrap();
        for (url, sent) in [
            ("https://github.com/a/b.git", true),
            ("https://github.com.evil.example/a/b.git", false),
            ("https://example.com/a/b.git", false),
        ] {
            let mut git = tokio::process::Command::new("git");
            access.set(&mut git);
            git.args(["config", "--get-urlmatch", "http.extraHeader", url]);
            assert!(!format!("{:?}", git.as_std().get_args()).contains("Basic"));
            let out = git.output().await.unwrap();
            assert_eq!(
                String::from_utf8_lossy(&out.stdout).contains("Authorization: Basic"),
                sent,
                "{url}"
            );
        }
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
        let line = std::fs::read_to_string(dir.join("hosts")).unwrap();
        let false_line = line.replace("AAAAC3NzaC1lZDI1NTE5AAAAI", "AAAAC3NzaC1lZDI1NTE5AAAAJ");
        for (name, key, hosts, known) in [
            ("good", "good", "hosts", ""),
            ("other", "other", "hosts", ""),
            ("unknown", "good", "nothing", ""),
            // The panel saw this server when an app started to use it (#327).
            ("seen", "good", "nothing", line.as_str()),
            ("changed", "good", "nothing", false_line.as_str()),
        ] {
            let key = PrivateKey(std::fs::read_to_string(dir.join(key)).unwrap());
            let files = SshFiles::with_hosts(&key, &dir.join(hosts), known)
                .unwrap()
                .map(GitAccess::Ssh);
            let src = dir.join(format!("src-{name}"));
            let mut logs = Vec::new();
            let done = sync_checkout(
                &url,
                "main",
                &src.join(".git"),
                &src,
                files.as_ref(),
                &mut logs,
            )
            .await;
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
        assert!(results[3].0, "{results:?}");
        assert!(!results[4].0, "{results:?}");
        assert!(
            results.iter().all(|r| !r.2.contains("PRIVATE KEY")),
            "{results:?}"
        );
    }
}
