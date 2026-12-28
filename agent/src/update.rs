use std::env;
use std::fs;
use std::os::unix::fs::PermissionsExt;
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use std::sync::Mutex;
use std::time::{Duration, Instant};

use anyhow::{bail, Context, Result};
use sha2::{Digest, Sha256};
use tokio::io::AsyncWriteExt;
use tracing::{info, warn};

use crate::config::Config;

fn normalize_version(raw: &str) -> String {
    raw.trim().trim_start_matches('v').to_string()
}

fn version_tag(raw: &str) -> String {
    let n = normalize_version(raw);
    if n.is_empty() {
        return String::new();
    }
    format!("v{n}")
}

fn detect_arch() -> Result<&'static str> {
    match env::consts::ARCH {
        "x86_64" => Ok("amd64"),
        "aarch64" => Ok("arm64"),
        other => bail!("unsupported architecture for agent update: {other}"),
    }
}

fn current_exe_path() -> Result<PathBuf> {
    env::current_exe().context("resolve current agent binary path")
}

/// The same version and hashes as `scripts/install-agent.sh`: a test compares them.
const COSIGN_VERSION: &str = "v3.1.7";
const COSIGN_SHA256_AMD64: &str =
    "51c91de4d1a42872db0067b48518175e8cb08f6c1d53c21bdc8cb1c552f53afe";
const COSIGN_SHA256_ARM64: &str =
    "c84ae4e7cf6e53144927a255cc74f160d737d916332d2e78eec681ec33b90977";
/// An update that failed is not tried again on every heartbeat: each try is about 100 MB.
const RETRY_AFTER: Duration = Duration::from_secs(30 * 60);

enum Step {
    Preparing,
    Ready(PathBuf),
    Failed(Instant),
}

static UPDATE: Mutex<Option<(String, Step)>> = Mutex::new(None);

/// The control plane wants `desired`. The download runs in the background, so the node stays online. The
/// binary is replaced in a later call, between two cycles, when nothing else is being changed.
pub fn request_version(config: &Config, desired: &str) -> Result<()> {
    let version = checked_version(desired)?;
    let mut update = UPDATE.lock().unwrap();
    match update.as_ref() {
        Some((_, Step::Preparing)) => return Ok(()),
        Some((ready, Step::Ready(binary))) if *ready == version => {
            let result = install(config, &version, binary);
            *update = Some((version, Step::Failed(Instant::now())));
            return result;
        }
        Some((failed, Step::Failed(at))) if *failed == version && at.elapsed() < RETRY_AFTER => {
            return Ok(());
        }
        _ => {}
    }
    info!(from = %config.agent_version, to = %version, "control plane requested agent update");
    *update = Some((version.clone(), Step::Preparing));
    let workdir = config.workdir.clone();
    tokio::spawn(async move {
        let step = match prepare(&workdir, &version).await {
            Ok(binary) => Step::Ready(binary),
            Err(error) => {
                warn!(error = format!("{error:#}"), "agent self-update failed");
                Step::Failed(Instant::now())
            }
        };
        *UPDATE.lock().unwrap() = Some((version, step));
    });
    Ok(())
}

/// The version is part of the address of the download: `../` would reach the files of another repository.
fn checked_version(raw: &str) -> Result<String> {
    let version = normalize_version(raw);
    let valid = version
        .chars()
        .all(|c| c.is_ascii_alphanumeric() || matches!(c, '.' | '-' | '+'));
    if version.is_empty() || !valid || version.contains("..") {
        bail!("invalid version {version:?}");
    }
    Ok(version)
}

/// Downloads the release and checks its hash and its signature. Returns the path of the new binary.
async fn prepare(workdir: &Path, version: &str) -> Result<PathBuf> {
    let tag = version_tag(version);
    let arch = detect_arch()?;
    let repo = env::var("NORIX_GITHUB_REPO").unwrap_or_else(|_| "D2LE2/norix".into());
    let asset = format!("norix-agent-linux-{arch}");
    let base = format!("https://github.com/{repo}/releases/download/{tag}");
    let dir = workdir.join("update-staging");
    let _ = fs::remove_dir_all(&dir);
    crate::fsutil::private_dir(&dir).context("create update staging dir")?;
    let binary = dir.join(&asset);
    let sums = dir.join("SHA256SUMS");

    let result = async {
        info!(%tag, "downloading agent release");
        download_file(&format!("{base}/{asset}"), &binary).await?;
        download_file(&format!("{base}/SHA256SUMS"), &sums).await?;
        verify_sha256(&sums, &binary, &asset)?;
        // The hash comes from the same place as the binary: only the signature proves who built it.
        verify_signature(
            &dir,
            &binary,
            &format!("{base}/{asset}.cosign.bundle"),
            &repo,
        )
        .await
    }
    .await;
    if let Err(error) = result {
        let _ = fs::remove_dir_all(&dir);
        return Err(error);
    }
    Ok(binary)
}

async fn verify_signature(dir: &Path, binary: &Path, bundle_url: &str, repo: &str) -> Result<()> {
    if env::var("NORIX_SKIP_COSIGN").is_ok_and(|value| value == "1") {
        warn!("NORIX_SKIP_COSIGN=1: the signature of the new agent is not checked");
        return Ok(());
    }
    let bundle = dir.join("bundle");
    download_file(bundle_url, &bundle)
        .await
        .context("download the signature")?;
    let cosign = find_cosign(dir).await?;
    let identity = env::var("NORIX_COSIGN_IDENTITY_REGEXP").unwrap_or_else(|_| {
        format!(r"^https://github[.]com/{repo}/[.]github/workflows/release[.]yml@.*")
    });
    let issuer = env::var("NORIX_COSIGN_OIDC_ISSUER")
        .unwrap_or_else(|_| "https://token.actions.githubusercontent.com".into());
    let output = tokio::process::Command::new(&cosign)
        .env("HOME", dir)
        .arg("verify-blob")
        .arg("--bundle")
        .arg(&bundle)
        .args(["--certificate-identity-regexp", &identity])
        .args(["--certificate-oidc-issuer", &issuer])
        .arg(binary)
        .output()
        .await
        .with_context(|| format!("run {}", cosign.display()))?;
    if !output.status.success() {
        bail!(
            "the signature of the new agent is not valid: {}",
            String::from_utf8_lossy(&output.stderr).trim()
        );
    }
    info!("signature of the new agent verified");
    Ok(())
}

/// The installed cosign, or a fixed version whose hash is in this file.
async fn find_cosign(dir: &Path) -> Result<PathBuf> {
    let installed = env::var_os("PATH").and_then(|path| {
        env::split_paths(&path)
            .map(|dir| dir.join("cosign"))
            .find(|p| p.is_file())
    });
    if let Some(cosign) = installed {
        return Ok(cosign);
    }
    let arch = detect_arch()?;
    let expected = if arch == "amd64" {
        COSIGN_SHA256_AMD64
    } else {
        COSIGN_SHA256_ARM64
    };
    let cosign = dir.join("cosign");
    info!(
        version = COSIGN_VERSION,
        "downloading cosign to check the signature (about 100 MB)"
    );
    download_file(
        &format!("https://github.com/sigstore/cosign/releases/download/{COSIGN_VERSION}/cosign-linux-{arch}"),
        &cosign,
    )
    .await?;
    if file_sha256(&cosign)? != expected {
        bail!("the cosign that was downloaded is not the expected one");
    }
    fs::set_permissions(&cosign, fs::Permissions::from_mode(0o700))?;
    Ok(cosign)
}

fn install(config: &Config, version: &str, binary: &Path) -> Result<()> {
    let dest = current_exe_path()?;
    let dest_tmp = dest.with_extension("new");
    fs::copy(binary, &dest_tmp).with_context(|| format!("copy to {}", dest_tmp.display()))?;
    fs::set_permissions(&dest_tmp, fs::Permissions::from_mode(0o755))?;
    fs::rename(&dest_tmp, &dest).with_context(|| format!("replace {}", dest.display()))?;
    patch_agent_env(&config.workdir, version)?;
    let _ = fs::remove_dir_all(config.workdir.join("update-staging"));
    info!(from = %config.agent_version, to = %version, "agent binary replaced; restarting");
    restart_self(config, &dest)
}

/// Writes to disk while it downloads: the agent has to stay small in memory.
async fn download_file(url: &str, dest: &Path) -> Result<()> {
    let client = reqwest::Client::builder()
        .user_agent(format!("norix-agent-updater/{}", env!("CARGO_PKG_VERSION")))
        .connect_timeout(Duration::from_secs(30))
        .read_timeout(Duration::from_secs(60))
        .timeout(Duration::from_secs(2 * 60 * 60))
        .https_only(true)
        .build()?;
    let mut response = client
        .get(url)
        .send()
        .await
        .with_context(|| format!("GET {url}"))?
        .error_for_status()
        .with_context(|| format!("HTTP error for {url}"))?;
    let mut file = tokio::fs::File::create(dest)
        .await
        .with_context(|| format!("create {}", dest.display()))?;
    while let Some(chunk) = response.chunk().await.context("read body")? {
        file.write_all(&chunk).await?;
    }
    file.flush().await?;
    Ok(())
}

fn file_sha256(path: &Path) -> Result<String> {
    let mut file = fs::File::open(path).with_context(|| format!("open {}", path.display()))?;
    let mut hasher = Sha256::new();
    let mut part = vec![0; 1 << 16];
    loop {
        match std::io::Read::read(&mut file, &mut part)? {
            0 => break,
            size => hasher.update(&part[..size]),
        }
    }
    Ok(hasher
        .finalize()
        .iter()
        .map(|b| format!("{b:02x}"))
        .collect())
}

fn verify_sha256(sums_path: &Path, bin_path: &Path, asset_name: &str) -> Result<()> {
    let sums = fs::read_to_string(sums_path).context("read SHA256SUMS")?;
    let expected = sums
        .lines()
        .filter_map(|line| line.split_once(char::is_whitespace))
        .find(|(_, name)| name.trim().trim_start_matches('*') == asset_name)
        .map(|(hash, _)| hash.to_lowercase())
        .with_context(|| format!("SHA256SUMS missing entry for {asset_name}"))?;
    let actual = file_sha256(bin_path)?;
    if actual != expected {
        bail!("checksum mismatch for {asset_name}: got {actual}, want {expected}");
    }
    Ok(())
}

fn patch_agent_env(workdir: &Path, version: &str) -> Result<()> {
    let env_path = workdir.join("agent.env");
    if !env_path.exists() {
        warn!(path = %env_path.display(), "agent.env missing; skip NORIX_AGENT_VERSION patch");
        return Ok(());
    }
    let raw = fs::read_to_string(&env_path).context("read agent.env")?;
    let mut lines: Vec<String> = raw
        .lines()
        .filter(|line| !line.starts_with("NORIX_AGENT_VERSION="))
        .map(|line| line.to_string())
        .collect();
    lines.push(format!("NORIX_AGENT_VERSION={version}"));
    let mut out = lines.join("\n");
    out.push('\n');
    fs::write(&env_path, out).context("write agent.env")?;
    Ok(())
}

fn restart_self(config: &Config, bin: &Path) -> Result<()> {
    // Prefer systemd when available; otherwise re-exec under nohup using agent.env.
    let has_systemd = Path::new("/run/systemd/system").exists()
        || fs::read_to_string("/proc/1/comm")
            .unwrap_or_default()
            .trim()
            == "systemd";
    if has_systemd {
        let status = Command::new("systemctl")
            .args(["restart", "norix-agent"])
            .status();
        match status {
            Ok(s) if s.success() => {
                // Current process will be killed by systemd; exit cleanly if not.
                std::process::exit(0);
            }
            Ok(s) => {
                warn!(code = ?s.code(), "systemctl restart norix-agent failed; falling back to nohup")
            }
            Err(error) => warn!(%error, "systemctl unavailable; falling back to nohup"),
        }
    }

    let env_file = config.workdir.join("agent.env");
    let log_file = config.workdir.join("norix-agent.log");
    let pid_file = config.workdir.join("norix-agent.pid");
    let script = format!(
        r#"set -euo pipefail
sleep 1
if [[ -f '{env}' ]]; then set -a; source '{env}'; set +a; fi
nohup '{bin}' >>'{log}' 2>&1 &
echo $! >'{pid}'
"#,
        env = env_file.display(),
        bin = bin.display(),
        log = log_file.display(),
        pid = pid_file.display(),
    );
    Command::new("bash")
        .args(["-c", &script])
        .spawn()
        .context("spawn restarted agent")?;
    std::process::exit(0);
}

pub async fn run_cli_update(version: Option<String>) -> Result<()> {
    let config = Config::from_env()?;
    config.ensure_workdir()?;
    let desired = version
        .or_else(|| env::var("NORIX_VERSION").ok())
        .or_else(|| env::var("NORIX_AGENT_VERSION").ok())
        .unwrap_or_default();
    if desired.trim().is_empty() {
        bail!("usage: norix-agent update --version vX.Y.Z (or set NORIX_VERSION)");
    }
    let version = checked_version(&desired)?;
    if version == normalize_version(&config.agent_version) {
        info!(%version, "agent already on desired version");
        return Ok(());
    }
    let binary = prepare(&config.workdir, &version).await?;
    install(&config, &version, &binary)
}

/// The script is part of the binary: running one from the Internet as root would trust whoever can
/// change it.
const UNINSTALL_SCRIPT: &str = include_str!(concat!(
    env!("CARGO_MANIFEST_DIR"),
    "/../scripts/uninstall-agent.sh"
));

pub fn run_cli_uninstall(purge: bool) -> Result<()> {
    let workdir = env::var("NORIX_AGENT_WORKDIR").unwrap_or_else(|_| "/var/lib/norix-agent".into());
    let install_dir =
        env::var("NORIX_AGENT_INSTALL_DIR").unwrap_or_else(|_| "/usr/local/bin".into());
    let status = Command::new("bash")
        .args(["-c", UNINSTALL_SCRIPT, "uninstall-agent.sh"])
        .args(["--workdir", &workdir, "--install-dir", &install_dir])
        .args(purge.then_some("--purge"))
        .stdin(Stdio::null())
        .status()
        .context("run uninstall-agent.sh")?;
    if !status.success() {
        bail!("uninstall-agent.sh failed");
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_version_cannot_change_the_address() {
        assert_eq!(checked_version(" v1.0.0-rc.1 ").unwrap(), "1.0.0-rc.1");
        for bad in [
            "",
            "v",
            "../../../other/repo/releases/download/v1",
            "1.0.0/x",
            "1..0",
            "1.0?x",
            "1 0",
        ] {
            assert!(checked_version(bad).is_err(), "accepted: {bad}");
        }
    }

    #[test]
    fn the_hash_is_the_one_of_this_file() {
        let dir = env::temp_dir().join(format!("norix-update-{}", std::process::id()));
        fs::create_dir_all(&dir).unwrap();
        let (sums, binary) = (dir.join("SHA256SUMS"), dir.join("agent"));
        fs::write(&binary, "hello").unwrap();
        let good = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824";
        fs::write(&sums, format!("{good}  agent\n")).unwrap();
        verify_sha256(&sums, &binary, "agent").unwrap();
        // The name of another file that ends the same is not this one.
        fs::write(&sums, format!("{good}  other-agent\n")).unwrap();
        assert!(verify_sha256(&sums, &binary, "agent").is_err());
        fs::write(&sums, format!("{}  agent\n", "0".repeat(64))).unwrap();
        assert!(verify_sha256(&sums, &binary, "agent").is_err());
        fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn cosign_is_the_one_of_the_installer() {
        let script = include_str!(concat!(
            env!("CARGO_MANIFEST_DIR"),
            "/../scripts/install-agent.sh"
        ));
        for value in [
            format!("COSIGN_VERSION={COSIGN_VERSION}\n"),
            format!("amd64) want={COSIGN_SHA256_AMD64} "),
            format!("arm64) want={COSIGN_SHA256_ARM64} "),
        ] {
            assert!(
                script.contains(&value),
                "install-agent.sh has another {value}"
            );
        }
    }
}
