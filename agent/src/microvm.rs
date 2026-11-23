use std::fs;
use std::path::{Path, PathBuf};
use std::process::Command;
use std::time::Duration;

use tracing::{info, warn};

use crate::client::{DesiredWorkload, ObservedWorkload};

/// Reconcile micro-VM desired workloads (#46 GA path):
/// - requires KVM (`/dev/kvm`)
/// - materializes OCI image → ext4 rootfs when `NORIX_MICROVM_ROOTFS` is unset
/// - launches Cloud Hypervisor with optional TAP networking + host_port DNAT
/// - streams recent hypervisor log lines into observed state
pub async fn reconcile_one(workdir: &Path, desired: &DesiredWorkload) -> ObservedWorkload {
    let dir = workdir.join("microvm").join(sanitize(&desired.id));
    if let Err(error) = fs::create_dir_all(&dir) {
        return failed(desired, error.to_string(), vec![]);
    }

    if desired.action == "stop" {
        stop_guest(&dir);
        cleanup_tap(&dir);
        let _ = fs::remove_dir_all(&dir);
        return ObservedWorkload {
            id: desired.id.clone(),
            status: "stopped".into(),
            container_id: String::new(),
            observed_generation: desired.desired_generation,
            message: String::new(),
            host_port: desired.host_port,
            log_lines: vec!["microvm stopped".into()],
            ready: true,
            probe_status_json: "{}".into(),
        };
    }

    if !Path::new("/dev/kvm").exists() {
        return failed(
            desired,
            "microvm requires /dev/kvm (KVM not available on this host)".into(),
            vec!["kvm_level check failed".into()],
        );
    }

    let mut logs: Vec<String> = Vec::new();
    let kernel = resolve_kernel(&dir, &mut logs);
    let rootfs = match resolve_rootfs(&dir, desired, &mut logs) {
        Ok(path) => path,
        Err(message) => return failed(desired, message, logs),
    };

    let ch_bin = env_or("NORIX_CLOUD_HYPERVISOR", "cloud-hypervisor");
    let memory_mb = desired.memory_limit_mb.max(128);
    let vcpus = 1u32.max((desired.cpu_shares.max(1024) / 1024) as u32);

    let intent = serde_json::json!({
        "workload_id": desired.id,
        "name": desired.name,
        "image": desired.image,
        "generation": desired.desired_generation,
        "vcpus": vcpus,
        "memory_mb": memory_mb,
        "kernel": kernel,
        "rootfs": rootfs,
        "hypervisor": ch_bin,
        "host_port": desired.host_port,
    });
    let intent_path = dir.join("boot-intent.json");
    if let Err(error) = fs::write(
        &intent_path,
        serde_json::to_string_pretty(&intent).unwrap_or_else(|_| "{}".into()),
    ) {
        return failed(desired, error.to_string(), logs);
    }
    logs.push(format!("wrote {}", intent_path.display()));

    if kernel.is_empty() || !Path::new(&kernel).exists() {
        let msg = "microvm boot deferred: set NORIX_MICROVM_KERNEL or run scripts/microvm/fetch-kernel.sh";
        info!(workload = %desired.id, "{msg}");
        logs.push(msg.into());
        return ObservedWorkload {
            id: desired.id.clone(),
            status: "pending".into(),
            container_id: String::new(),
            observed_generation: desired.desired_generation,
            message: msg.into(),
            host_port: desired.host_port,
            log_lines: logs,
            ready: true,
            probe_status_json: "{}".into(),
        };
    }

    if !command_exists(&ch_bin) {
        return failed(
            desired,
            format!("{ch_bin} not found on PATH; install Cloud Hypervisor for micro-VM boot"),
            logs,
        );
    }

    // Already running?
    if guest_alive(&dir) {
        append_log_tail(&dir, &mut logs);
        return ObservedWorkload {
            id: desired.id.clone(),
            status: "running".into(),
            container_id: format!("microvm:{}", read_pid(&dir).unwrap_or(0)),
            observed_generation: desired.desired_generation,
            message: String::new(),
            host_port: desired.host_port,
            log_lines: logs,
            ready: true,
            probe_status_json: "{}".into(),
        };
    }

    stop_guest(&dir);
    cleanup_tap(&dir);

    let api_sock = dir.join("api.sock");
    let _ = fs::remove_file(&api_sock);
    let mut args = vec![
        "--api-socket".into(),
        api_sock.display().to_string(),
        "--kernel".into(),
        kernel.clone(),
        "--disk".into(),
        // CH ≥v40 often requires an explicit image_type for raw ext4 disks.
        format!("path={rootfs},readonly=false,image_type=raw"),
        "--cpus".into(),
        format!("boot={vcpus}"),
        "--memory".into(),
        format!("size={memory_mb}M"),
        "--cmdline".into(),
        "console=ttyS0 root=/dev/vda rw reboot=k panic=1 init=/sbin/norix-init".into(),
        "--console".into(),
        "off".into(),
        "--serial".into(),
        "tty".into(),
    ];
    let initrd = resolve_initramfs(&kernel);
    if let Some(initrd) = initrd {
        args.extend(["--initramfs".into(), initrd]);
    }

    let tap_name = tap_name_for(&desired.id);
    let net_ok = setup_tap(&tap_name, &dir, &mut logs);
    if net_ok {
        let mac = guest_mac_for(&desired.id);
        args.extend([
            "--net".into(),
            format!("tap={tap_name},mac={mac},num_queues=1,queue_size=256"),
        ]);
        if desired.host_port > 0 {
            maybe_dnat_host_port(desired.host_port, &tap_name, &mut logs);
        }
    } else if desired.host_port > 0 {
        logs.push(format!(
            "networking unavailable (need CAP_NET_ADMIN for tap); host_port={} not published",
            desired.host_port
        ));
    }

    let log_path = dir.join("ch.log");
    let log_file = match fs::File::create(&log_path) {
        Ok(file) => file,
        Err(error) => return failed(desired, error.to_string(), logs),
    };
    match Command::new(&ch_bin)
        .args(&args)
        .stdout(
            log_file
                .try_clone()
                .unwrap_or_else(|_| fs::File::create("/dev/null").unwrap()),
        )
        .stderr(log_file)
        .spawn()
    {
        Ok(child) => {
            let pid = child.id();
            let _ = fs::write(dir.join("pid"), pid.to_string());
            // Brief settle so early boot errors land in ch.log.
            std::thread::sleep(Duration::from_millis(200));
            append_log_tail(&dir, &mut logs);
            if !guest_alive(&dir) {
                return failed(
                    desired,
                    "cloud-hypervisor exited immediately; see ch.log".into(),
                    logs,
                );
            }
            info!(workload = %desired.id, pid, "cloud-hypervisor started");
            logs.push(format!("cloud-hypervisor pid={pid}"));
            ObservedWorkload {
                id: desired.id.clone(),
                status: "running".into(),
                container_id: format!("microvm:{pid}"),
                observed_generation: desired.desired_generation,
                message: String::new(),
                host_port: desired.host_port,
                log_lines: logs,
                ready: true,
                probe_status_json: "{}".into(),
            }
        }
        Err(error) => {
            warn!(%error, "cloud-hypervisor spawn failed");
            cleanup_tap(&dir);
            failed(
                desired,
                format!("cloud-hypervisor spawn failed: {error}"),
                logs,
            )
        }
    }
}

fn resolve_kernel(dir: &Path, logs: &mut Vec<String>) -> String {
    let from_env = env_or("NORIX_MICROVM_KERNEL", "");
    if !from_env.is_empty() && Path::new(&from_env).exists() {
        return from_env;
    }
    let bundled = PathBuf::from("images/kernel/v54/vmlinux");
    if bundled.exists() {
        logs.push(format!("using bundled kernel {}", bundled.display()));
        return bundled.display().to_string();
    }
    let cached = dir.join("vmlinux");
    if cached.exists() {
        return cached.display().to_string();
    }
    from_env
}

fn resolve_initramfs(kernel: &str) -> Option<String> {
    let from_env = env_or("NORIX_MICROVM_INITRAMFS", "");
    if !from_env.is_empty() && Path::new(&from_env).exists() {
        return Some(from_env);
    }
    if let Some(parent) = Path::new(kernel).parent() {
        let candidate = parent.join("initramfs.cpio.gz");
        if candidate.exists() && candidate.metadata().map(|m| m.len() > 0).unwrap_or(false) {
            return Some(candidate.display().to_string());
        }
    }
    None
}

fn resolve_rootfs(
    dir: &Path,
    desired: &DesiredWorkload,
    logs: &mut Vec<String>,
) -> Result<String, String> {
    let from_env = env_or("NORIX_MICROVM_ROOTFS", "");
    if !from_env.is_empty() {
        if Path::new(&from_env).exists() {
            return Ok(from_env);
        }
        return Err(format!("NORIX_MICROVM_ROOTFS not found: {from_env}"));
    }

    let cached = dir.join("rootfs.ext4");
    let image = desired.image.trim();
    if image.is_empty() || image == "scratch" {
        if cached.exists() {
            return Ok(cached.display().to_string());
        }
        return Err(
            "microvm needs NORIX_MICROVM_ROOTFS or an OCI image to convert (scripts/microvm/oci-to-rootfs.sh)"
                .into(),
        );
    }

    // Rebuild when image or generation changes.
    let stamp = dir.join("rootfs.stamp");
    let stamp_val = format!("{}@{}", image, desired.desired_generation);
    let need_build = !cached.exists()
        || fs::read_to_string(&stamp)
            .map(|s| s.trim() != stamp_val)
            .unwrap_or(true);
    if need_build {
        logs.push(format!(
            "converting OCI image {image} → {}",
            cached.display()
        ));
        materialize_oci_rootfs(image, &cached)?;
        let _ = fs::write(&stamp, &stamp_val);
    } else {
        logs.push(format!("reusing rootfs {}", cached.display()));
    }
    Ok(cached.display().to_string())
}

fn materialize_oci_rootfs(image: &str, out: &Path) -> Result<(), String> {
    let script = find_oci_script()?;
    let status = Command::new("bash")
        .args([
            script.as_str(),
            image,
            &out.display().to_string(),
            &env_or("NORIX_MICROVM_ROOTFS_SIZE_MB", "512"),
        ])
        .status()
        .map_err(|e| format!("spawn oci-to-rootfs: {e}"))?;
    if !status.success() {
        return Err(format!(
            "oci-to-rootfs failed for {image} (exit {:?})",
            status.code()
        ));
    }
    if !out.exists() {
        return Err(format!("oci-to-rootfs did not produce {}", out.display()));
    }
    Ok(())
}

fn find_oci_script() -> Result<String, String> {
    let candidates = [
        "scripts/microvm/oci-to-rootfs.sh",
        "/usr/share/norix/scripts/microvm/oci-to-rootfs.sh",
        "/opt/norix/scripts/microvm/oci-to-rootfs.sh",
    ];
    for path in candidates {
        if Path::new(path).exists() {
            return Ok(path.to_string());
        }
    }
    if let Ok(exe) = std::env::current_exe() {
        if let Some(root) = exe.ancestors().nth(3) {
            let candidate = root.join("scripts/microvm/oci-to-rootfs.sh");
            if candidate.exists() {
                return Ok(candidate.display().to_string());
            }
        }
    }
    Err("scripts/microvm/oci-to-rootfs.sh not found on agent host".into())
}

fn setup_tap(name: &str, dir: &Path, logs: &mut Vec<String>) -> bool {
    let _ = Command::new("ip").args(["link", "delete", name]).status();
    let add = Command::new("ip")
        .args(["tuntap", "add", "dev", name, "mode", "tap"])
        .status();
    if add.map(|s| s.success()).unwrap_or(false) {
        let _ = Command::new("ip")
            .args(["link", "set", "dev", name, "up"])
            .status();
        let _ = fs::write(dir.join("tap"), name);
        logs.push(format!("tap {name} ready"));
        true
    } else {
        logs.push(format!("tap {name} unavailable (ip tuntap failed)"));
        false
    }
}

fn cleanup_tap(dir: &Path) {
    if let Ok(name) = fs::read_to_string(dir.join("tap")) {
        let name = name.trim();
        if !name.is_empty() {
            let _ = Command::new("ip").args(["link", "delete", name]).status();
        }
    }
    let _ = fs::remove_file(dir.join("tap"));
}

fn maybe_dnat_host_port(host_port: i32, tap: &str, logs: &mut Vec<String>) {
    // Best-effort DNAT to a conventional guest IP when the operator wires the tap
    // into a bridge with 192.168.249.0/24. Documented in isolation guide.
    let guest_ip = env_or("NORIX_MICROVM_GUEST_IP", "192.168.249.2");
    let guest_port = env_or("NORIX_MICROVM_GUEST_PORT", "80");
    let status = Command::new("iptables")
        .args([
            "-t",
            "nat",
            "-C",
            "PREROUTING",
            "-p",
            "tcp",
            "--dport",
            &host_port.to_string(),
            "-j",
            "DNAT",
            "--to-destination",
            &format!("{guest_ip}:{guest_port}"),
        ])
        .status();
    let exists = status.map(|s| s.success()).unwrap_or(false);
    if exists {
        logs.push(format!(
            "DNAT :{host_port} → {guest_ip}:{guest_port} already present (tap={tap})"
        ));
        return;
    }
    let add = Command::new("iptables")
        .args([
            "-t",
            "nat",
            "-A",
            "PREROUTING",
            "-p",
            "tcp",
            "--dport",
            &host_port.to_string(),
            "-j",
            "DNAT",
            "--to-destination",
            &format!("{guest_ip}:{guest_port}"),
        ])
        .status();
    if add.map(|s| s.success()).unwrap_or(false) {
        logs.push(format!(
            "DNAT :{host_port} → {guest_ip}:{guest_port} (tap={tap})"
        ));
    } else {
        logs.push(format!(
            "DNAT not applied for :{host_port} (iptables failed; bridge guest IP yourself)"
        ));
    }
}

fn stop_guest(dir: &Path) {
    if let Some(pid) = read_pid(dir) {
        let _ = Command::new("kill")
            .args(["-TERM", &pid.to_string()])
            .status();
        std::thread::sleep(Duration::from_millis(150));
        let _ = Command::new("kill")
            .args(["-KILL", &pid.to_string()])
            .status();
    }
    let _ = fs::remove_file(dir.join("pid"));
}

fn guest_alive(dir: &Path) -> bool {
    read_pid(dir)
        .map(|pid| Path::new(&format!("/proc/{pid}")).exists())
        .unwrap_or(false)
}

fn read_pid(dir: &Path) -> Option<u32> {
    fs::read_to_string(dir.join("pid"))
        .ok()
        .and_then(|raw| raw.trim().parse().ok())
}

fn append_log_tail(dir: &Path, logs: &mut Vec<String>) {
    let path = dir.join("ch.log");
    if let Ok(content) = fs::read_to_string(&path) {
        for line in content
            .lines()
            .rev()
            .take(40)
            .collect::<Vec<_>>()
            .into_iter()
            .rev()
        {
            let line = line.trim();
            if !line.is_empty() {
                logs.push(line.to_string());
            }
        }
    }
}

fn failed(desired: &DesiredWorkload, message: String, mut logs: Vec<String>) -> ObservedWorkload {
    logs.push(message.clone());
    ObservedWorkload {
        id: desired.id.clone(),
        status: "failed".into(),
        container_id: String::new(),
        observed_generation: desired.desired_generation,
        message,
        host_port: desired.host_port,
        log_lines: logs,
        ready: false,
        probe_status_json: "{}".into(),
    }
}

pub fn sanitize(value: &str) -> String {
    value
        .chars()
        .filter(|ch| ch.is_ascii_hexdigit() || *ch == '-')
        .take(36)
        .collect()
}

fn tap_name_for(id: &str) -> String {
    let short = sanitize(id).replace('-', "");
    let short = if short.len() > 8 { &short[..8] } else { &short };
    format!("nx{short}")
}

fn guest_mac_for(id: &str) -> String {
    let s = sanitize(id).replace('-', "");
    let bytes = s.as_bytes();
    let b = |i: usize| bytes.get(i).copied().unwrap_or(b'0');
    // Locally administered unicast MAC 02:nx:…
    format!(
        "02:{:02x}:{:02x}:{:02x}:{:02x}:{:02x}",
        b(0),
        b(1),
        b(2),
        b(3),
        b(4)
    )
}

fn env_or(key: &str, default: &str) -> String {
    std::env::var(key).unwrap_or_else(|_| default.to_string())
}

fn command_exists(bin: &str) -> bool {
    Command::new(bin)
        .arg("--version")
        .stdout(std::process::Stdio::null())
        .stderr(std::process::Stdio::null())
        .status()
        .map(|status| status.success())
        .unwrap_or(false)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn sanitize_keeps_uuid_chars() {
        assert_eq!(
            sanitize("a1b2c3d4-e5f6-7890-abcd-ef1234567890"),
            "a1b2c3d4-e5f6-7890-abcd-ef1234567890"
        );
        assert!(sanitize("weird!@#")
            .chars()
            .all(|c| c.is_ascii_hexdigit() || c == '-'));
    }

    #[test]
    fn tap_name_is_short() {
        let name = tap_name_for("a1b2c3d4-e5f6-7890-abcd-ef1234567890");
        assert!(name.starts_with("nx"));
        assert!(name.len() <= 15); // IFNAMSIZ-friendly
    }

    #[test]
    fn guest_mac_is_local_admin() {
        let mac = guest_mac_for("aabbccdd-eeff-0011-2233-445566778899");
        assert!(mac.starts_with("02:"));
        assert_eq!(mac.matches(':').count(), 5);
    }
}
