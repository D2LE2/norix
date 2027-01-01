use std::collections::HashMap;
use std::fs;
use std::path::{Path, PathBuf};
use std::process::{Child, Command};
use std::sync::{LazyLock, Mutex};
use std::time::{Duration, Instant};

use tracing::{info, warn};

use crate::client::{DesiredWorkload, ObservedWorkload};
use crate::process::{mentions, running_program};

/// Where scripts/microvm/fetch.sh puts the hypervisor and its kernel.
const ASSETS: &str = "/opt/norix/microvm";

/// The hypervisors that this process started. One that ends stays as a zombie, and looks alive, until
/// somebody asks for its result (#371).
static CHILDREN: LazyLock<Mutex<HashMap<PathBuf, Child>>> = LazyLock::new(Mutex::default);

/// What this node starts guests with.
struct Host {
    hv: Hypervisor,
    hv_bin: String,
    kernel: String,
    /// `NORIX_MICROVM_ROOTFS`: the disk of the operator, that Norix never writes.
    fixed_rootfs: String,
    build_rootfs: fn(&str, &Path) -> Result<(), String>,
}

/// Reconcile micro-VM desired workloads (#46 GA + #51 Firecracker):
/// - requires KVM (`/dev/kvm`)
/// - materializes OCI image → ext4 rootfs when `NORIX_MICROVM_ROOTFS` is unset
/// - launches Cloud Hypervisor **or** Firecracker (`NORIX_MICROVM_HYPERVISOR`)
/// - optional TAP networking + host_port DNAT; tails hypervisor logs
pub async fn reconcile_one(workdir: &Path, desired: &DesiredWorkload) -> ObservedWorkload {
    let dir = workdir.join("microvm").join(sanitize(&desired.id));
    if let Err(error) = fs::create_dir_all(&dir) {
        return failed(desired, error.to_string(), vec![]);
    }

    if desired.action == "stop" {
        if let Err(message) = stop_guest(&dir) {
            return failed(desired, message, vec![]);
        }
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
            idle: None,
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
    let hv = match select_hypervisor(&mut logs) {
        Ok(hv) => hv,
        Err(message) => return failed(desired, message, logs),
    };
    let host = Host {
        hv,
        hv_bin: hypervisor_bin(&hv),
        kernel: resolve_kernel(&dir, &mut logs),
        fixed_rootfs: env_or("NORIX_MICROVM_ROOTFS", ""),
        build_rootfs: materialize_oci_rootfs,
    };
    run_guest(&dir, desired, &host, logs)
}

/// Starts the guest, or leaves the one that already runs this version. Its disk only changes while it
/// is stopped.
fn run_guest(
    dir: &Path,
    desired: &DesiredWorkload,
    host: &Host,
    mut logs: Vec<String>,
) -> ObservedWorkload {
    let (hv, hv_bin, kernel) = (host.hv, &host.hv_bin, &host.kernel);
    let stamp = dir.join("rootfs.stamp");
    let version = format!("{}@{}", desired.image.trim(), desired.desired_generation);
    let same_version = fs::read_to_string(&stamp).is_ok_and(|text| text.trim() == version);
    if same_version && guest_alive(dir) {
        append_log_tail(dir, &mut logs);
        return running(desired, hv, read_pid(dir).unwrap_or(0), logs);
    }
    if same_version && read_pid(dir).is_some() {
        // It ended on its own. The panel sees it, and the next cycle starts it again.
        append_log_tail(dir, &mut logs);
        forget_guest(dir);
        cleanup_tap(dir);
        let message = format!("{} stopped; starting it again", hv.as_str());
        logs.push(message.clone());
        return ObservedWorkload {
            status: "unready".into(),
            ..failed(desired, message, logs)
        };
    }

    if let Err(message) = stop_guest(dir) {
        return failed(desired, message, logs);
    }
    cleanup_tap(dir);
    let rootfs = match prepare_rootfs(dir, desired, host, same_version, &mut logs) {
        Ok(path) => path,
        Err(message) => return failed(desired, message, logs),
    };
    if let Err(error) = fs::write(&stamp, &version) {
        return failed(desired, format!("write {}: {error}", stamp.display()), logs);
    }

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
        "hypervisor": hv.as_str(),
        "hypervisor_bin": hv_bin,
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

    if kernel.is_empty() || !Path::new(kernel).exists() {
        let msg = "microvm boot deferred: set NORIX_MICROVM_KERNEL or run scripts/microvm/fetch.sh";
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
            idle: None,
        };
    }

    if !command_exists(hv_bin) {
        return failed(
            desired,
            format!(
                "{hv_bin} not found on PATH; install {name} or set NORIX_MICROVM_HYPERVISOR",
                name = hv.as_str()
            ),
            logs,
        );
    }

    let tap_name = tap_name_for(&desired.id);
    let net_ok = setup_tap(&tap_name, dir, &mut logs);
    let mac = guest_mac_for(&desired.id);
    if net_ok {
        if desired.host_port > 0 {
            maybe_dnat_host_port(desired.host_port, &tap_name, &mut logs);
        }
    } else if desired.host_port > 0 {
        logs.push(format!(
            "networking unavailable (need CAP_NET_ADMIN for tap); host_port={} not published",
            desired.host_port
        ));
    }

    let boot = BootParams {
        hv,
        hv_bin: hv_bin.clone(),
        kernel: kernel.clone(),
        rootfs: rootfs.clone(),
        initrd: resolve_initramfs(kernel),
        vcpus,
        memory_mb,
        tap: net_ok.then(|| tap_name.clone()),
        mac: net_ok.then_some(mac),
    };

    match spawn_hypervisor(dir, &boot, &mut logs) {
        Ok(pid) => {
            std::thread::sleep(Duration::from_millis(200));
            append_log_tail(dir, &mut logs);
            if !guest_alive(dir) {
                forget_guest(dir);
                cleanup_tap(dir);
                return failed(
                    desired,
                    format!("{} exited immediately; see hv.log", hv.as_str()),
                    logs,
                );
            }
            // After a restart of the agent, this says if the PID is still the same program.
            if let Some(exe) = running_program(pid) {
                let _ = fs::write(dir.join("exe"), exe.as_os_str().as_encoded_bytes());
            }
            info!(workload = %desired.id, pid, hypervisor = hv.as_str(), "microvm started");
            logs.push(format!("{} pid={pid}", hv.as_str()));
            running(desired, hv, pid, logs)
        }
        Err(error) => {
            warn!(%error, hypervisor = hv.as_str(), "microvm spawn failed");
            cleanup_tap(dir);
            failed(desired, error, logs)
        }
    }
}

fn running(
    desired: &DesiredWorkload,
    hv: Hypervisor,
    pid: u32,
    logs: Vec<String>,
) -> ObservedWorkload {
    ObservedWorkload {
        id: desired.id.clone(),
        status: "running".into(),
        container_id: format!("microvm:{}:{pid}", hv.as_str()),
        observed_generation: desired.desired_generation,
        message: String::new(),
        host_port: desired.host_port,
        log_lines: logs,
        ready: true,
        probe_status_json: "{}".into(),
        idle: None,
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
enum Hypervisor {
    CloudHypervisor,
    Firecracker,
}

impl Hypervisor {
    fn as_str(self) -> &'static str {
        match self {
            Self::CloudHypervisor => "cloud-hypervisor",
            Self::Firecracker => "firecracker",
        }
    }
}

struct BootParams {
    hv: Hypervisor,
    hv_bin: String,
    kernel: String,
    rootfs: String,
    initrd: Option<String>,
    vcpus: u32,
    memory_mb: i64,
    tap: Option<String>,
    mac: Option<String>,
}

fn select_hypervisor(logs: &mut Vec<String>) -> Result<Hypervisor, String> {
    let raw = env_or("NORIX_MICROVM_HYPERVISOR", "cloud-hypervisor");
    choose_hypervisor(&raw, |hv| command_exists(&hypervisor_bin(&hv)), logs)
}

/// `auto`: Cloud Hypervisor, the main one (ADR-010), and Firecracker only when it is the one there is.
fn choose_hypervisor(
    raw: &str,
    installed: impl Fn(Hypervisor) -> bool,
    logs: &mut Vec<String>,
) -> Result<Hypervisor, String> {
    match raw.to_ascii_lowercase().as_str() {
        "firecracker" | "fc" => Ok(Hypervisor::Firecracker),
        "auto" if installed(Hypervisor::CloudHypervisor) => Ok(Hypervisor::CloudHypervisor),
        "auto" if installed(Hypervisor::Firecracker) => {
            logs.push("Cloud Hypervisor is not installed: using Firecracker".into());
            Ok(Hypervisor::Firecracker)
        }
        "auto" => {
            Err("neither Cloud Hypervisor nor Firecracker is installed on this server".into())
        }
        _ => Ok(Hypervisor::CloudHypervisor),
    }
}

fn hypervisor_bin(hv: &Hypervisor) -> String {
    match hv {
        Hypervisor::CloudHypervisor => {
            let fetched = format!("{ASSETS}/cloud-hypervisor");
            let there = Path::new(&fetched).exists();
            env_or(
                "NORIX_CLOUD_HYPERVISOR",
                if there { &fetched } else { "cloud-hypervisor" },
            )
        }
        Hypervisor::Firecracker => env_or("NORIX_FIRECRACKER", "firecracker"),
    }
}

fn spawn_hypervisor(dir: &Path, boot: &BootParams, logs: &mut Vec<String>) -> Result<u32, String> {
    match boot.hv {
        Hypervisor::CloudHypervisor => spawn_cloud_hypervisor(dir, boot, logs),
        Hypervisor::Firecracker => spawn_firecracker(dir, boot, logs),
    }
}

fn spawn_cloud_hypervisor(
    dir: &Path,
    boot: &BootParams,
    logs: &mut Vec<String>,
) -> Result<u32, String> {
    let api_sock = dir.join("api.sock");
    let _ = fs::remove_file(&api_sock);
    let mut args = vec![
        "--api-socket".into(),
        api_sock.display().to_string(),
        "--kernel".into(),
        boot.kernel.clone(),
        "--disk".into(),
        format!("path={},readonly=false,image_type=raw", boot.rootfs),
        "--cpus".into(),
        format!("boot={}", boot.vcpus),
        "--memory".into(),
        format!("size={}M", boot.memory_mb),
        "--cmdline".into(),
        "console=ttyS0 root=/dev/vda rw reboot=k panic=1 init=/sbin/norix-init".into(),
        "--console".into(),
        "off".into(),
        "--serial".into(),
        "tty".into(),
    ];
    if let Some(initrd) = &boot.initrd {
        args.extend(["--initramfs".into(), initrd.clone()]);
    }
    if let (Some(tap), Some(mac)) = (&boot.tap, &boot.mac) {
        args.extend([
            "--net".into(),
            format!("tap={tap},mac={mac},num_queues=1,queue_size=256"),
        ]);
    }
    logs.push("launching cloud-hypervisor".into());
    spawn_logged(&boot.hv_bin, &args, &dir.join("hv.log"))
}

fn spawn_firecracker(dir: &Path, boot: &BootParams, logs: &mut Vec<String>) -> Result<u32, String> {
    // Firecracker prefers an ELF vmlinux (not bzImage). Operators should set
    // NORIX_MICROVM_KERNEL to a Firecracker-compatible kernel (scripts/microvm/fetch.sh).
    let boot_args = "console=ttyS0 reboot=k panic=1 pci=off root=/dev/vda rw init=/sbin/norix-init";

    let mut config = serde_json::json!({
        "boot-source": {
            "kernel_image_path": boot.kernel,
            "boot_args": boot_args,
        },
        "drives": [{
            "drive_id": "rootfs",
            "path_on_host": boot.rootfs,
            "is_root_device": true,
            "is_read_only": false
        }],
        "machine-config": {
            "vcpu_count": boot.vcpus,
            "mem_size_mib": boot.memory_mb.max(128) as u64,
            "smt": false
        }
    });
    if let Some(initrd) = &boot.initrd {
        config["boot-source"]["initrd_path"] = serde_json::json!(initrd);
    }
    if let (Some(tap), Some(mac)) = (&boot.tap, &boot.mac) {
        config["network-interfaces"] = serde_json::json!([{
            "iface_id": "eth0",
            "guest_mac": mac,
            "host_dev_name": tap
        }]);
    }

    let config_path = dir.join("firecracker.json");
    fs::write(
        &config_path,
        serde_json::to_string_pretty(&config).map_err(|e| e.to_string())?,
    )
    .map_err(|e| e.to_string())?;
    logs.push(format!("wrote {}", config_path.display()));

    let api_sock = dir.join("firecracker.sock");
    let _ = fs::remove_file(&api_sock);

    let use_jailer = matches!(
        env_or("NORIX_FIRECRACKER_JAILER", "0")
            .to_ascii_lowercase()
            .as_str(),
        "1" | "true" | "yes" | "on"
    );
    if use_jailer {
        let jailer = env_or("NORIX_FIRECRACKER_JAILER_BIN", "jailer");
        if !command_exists(&jailer) {
            return Err("NORIX_FIRECRACKER_JAILER=1 but jailer not on PATH".into());
        }
        // Minimal jailer launch: same uid/gid as agent; chroot base under workdir.
        let id = sanitize(
            dir.file_name()
                .and_then(|s| s.to_str())
                .unwrap_or("norix-fc"),
        );
        let args = vec![
            "--id".into(),
            id,
            "--exec-file".into(),
            boot.hv_bin.clone(),
            "--uid".into(),
            env_or("NORIX_FIRECRACKER_UID", &uid_string()),
            "--gid".into(),
            env_or("NORIX_FIRECRACKER_GID", &gid_string()),
            "--chroot-base-dir".into(),
            dir.join("jail").display().to_string(),
            "--".into(),
            "--config-file".into(),
            config_path.display().to_string(),
            "--api-sock".into(),
            api_sock.display().to_string(),
        ];
        logs.push("launching firecracker via jailer".into());
        return spawn_logged(&jailer, &args, &dir.join("hv.log"));
    }

    let args = vec![
        "--api-sock".into(),
        api_sock.display().to_string(),
        "--config-file".into(),
        config_path.display().to_string(),
    ];
    logs.push("launching firecracker".into());
    spawn_logged(&boot.hv_bin, &args, &dir.join("hv.log"))
}

fn spawn_logged(bin: &str, args: &[String], log_path: &Path) -> Result<u32, String> {
    let log_file = fs::File::create(log_path).map_err(|e| e.to_string())?;
    let child = Command::new(bin)
        .args(args)
        .stdout(
            log_file
                .try_clone()
                .unwrap_or_else(|_| fs::File::create("/dev/null").unwrap()),
        )
        .stderr(log_file)
        .spawn()
        .map_err(|e| format!("{bin} spawn failed: {e}"))?;
    let pid = child.id();
    let dir = log_path.parent().unwrap_or_else(|| Path::new("."));
    let _ = fs::write(dir.join("pid"), pid.to_string());
    children().insert(dir.into(), child);
    Ok(pid)
}

fn uid_string() -> String {
    std::env::var("SUDO_UID")
        .ok()
        .filter(|s| !s.is_empty())
        .or_else(|| read_proc_id("Uid:"))
        .unwrap_or_else(|| "1000".into())
}

fn gid_string() -> String {
    std::env::var("SUDO_GID")
        .ok()
        .filter(|s| !s.is_empty())
        .or_else(|| read_proc_id("Gid:"))
        .unwrap_or_else(|| "1000".into())
}

fn read_proc_id(prefix: &str) -> Option<String> {
    let content = fs::read_to_string("/proc/self/status").ok()?;
    for line in content.lines() {
        if let Some(rest) = line.strip_prefix(prefix) {
            return rest.split_whitespace().next().map(|s| s.to_string());
        }
    }
    None
}

fn resolve_kernel(dir: &Path, logs: &mut Vec<String>) -> String {
    let from_env = env_or("NORIX_MICROVM_KERNEL", "");
    if !from_env.is_empty() && Path::new(&from_env).exists() {
        return from_env;
    }
    let fetched = PathBuf::from(ASSETS).join("vmlinux");
    if fetched.exists() {
        logs.push(format!("using the kernel {}", fetched.display()));
        return fetched.display().to_string();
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

/// The guest must be stopped. The new disk takes the place of the old one only when it is complete.
fn prepare_rootfs(
    dir: &Path,
    desired: &DesiredWorkload,
    host: &Host,
    same_version: bool,
    logs: &mut Vec<String>,
) -> Result<String, String> {
    let fixed = &host.fixed_rootfs;
    if !fixed.is_empty() {
        if Path::new(fixed).exists() {
            return Ok(fixed.clone());
        }
        return Err(format!("NORIX_MICROVM_ROOTFS not found: {fixed}"));
    }
    let cached = dir.join("rootfs.ext4");
    let image = desired.image.trim();
    let no_image = image.is_empty() || image == "scratch";
    if cached.exists() && (same_version || no_image) {
        logs.push(format!("reusing rootfs {}", cached.display()));
    } else if no_image {
        return Err(
            "microvm needs NORIX_MICROVM_ROOTFS or an OCI image to convert (scripts/microvm/oci-to-rootfs.sh)"
                .into(),
        );
    } else {
        logs.push(format!(
            "converting OCI image {image} → {}",
            cached.display()
        ));
        let new = dir.join("rootfs.ext4.new");
        (host.build_rootfs)(image, &new)?;
        fs::rename(&new, &cached).map_err(|error| format!("replace the rootfs: {error}"))?;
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

fn children() -> std::sync::MutexGuard<'static, HashMap<PathBuf, Child>> {
    CHILDREN.lock().unwrap_or_else(|poison| poison.into_inner())
}

/// Never sends a signal to a process that is not the hypervisor of this guest. An error means that it
/// still runs, so its disk cannot be touched.
fn stop_guest(dir: &Path) -> Result<(), String> {
    for (signal, wait) in [("-TERM", 2), ("-KILL", 5)] {
        if !guest_alive(dir) {
            break;
        }
        let Some(pid) = read_pid(dir) else { break };
        let _ = Command::new("kill")
            .args([signal, &pid.to_string()])
            .status();
        let limit = Instant::now() + Duration::from_secs(wait);
        while guest_alive(dir) && Instant::now() < limit {
            std::thread::sleep(Duration::from_millis(50));
        }
    }
    if guest_alive(dir) {
        return Err("the hypervisor of the guest does not stop".into());
    }
    forget_guest(dir);
    Ok(())
}

fn forget_guest(dir: &Path) {
    children().remove(dir);
    let _ = fs::remove_file(dir.join("pid"));
    let _ = fs::remove_file(dir.join("exe"));
}

fn guest_alive(dir: &Path) -> bool {
    if let Some(child) = children().get_mut(dir) {
        // It also removes the zombie.
        return matches!(child.try_wait(), Ok(None));
    }
    // From before the agent restarted: the number may belong to another program now.
    read_pid(dir).is_some_and(|pid| is_hypervisor_of(pid, dir))
}

fn is_hypervisor_of(pid: u32, dir: &Path) -> bool {
    let Some(exe) = running_program(pid) else {
        return false;
    };
    let expected = match fs::read(dir.join("exe")) {
        Ok(saved) => exe.as_os_str().as_encoded_bytes() == saved,
        // Started by an agent that did not save it.
        Err(_) => [Hypervisor::CloudHypervisor, Hypervisor::Firecracker]
            .iter()
            .any(|hv| exe.file_name() == Path::new(&hypervisor_bin(hv)).file_name()),
    };
    // Each guest has its own folder, and its hypervisor receives files of it.
    expected && mentions(pid, dir.as_os_str().as_encoded_bytes())
}

fn read_pid(dir: &Path) -> Option<u32> {
    fs::read_to_string(dir.join("pid"))
        .ok()
        .and_then(|raw| raw.trim().parse().ok())
}

fn append_log_tail(dir: &Path, logs: &mut Vec<String>) {
    for name in ["hv.log", "ch.log"] {
        let path = dir.join(name);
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
            break;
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
        idle: None,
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

    #[test]
    fn auto_prefers_cloud_hypervisor() {
        use Hypervisor::{CloudHypervisor, Firecracker};
        let choose = |raw: &str, there: &[Hypervisor]| {
            choose_hypervisor(raw, |hv| there.contains(&hv), &mut Vec::new())
        };
        let both = [CloudHypervisor, Firecracker];
        assert_eq!(choose("auto", &both), Ok(CloudHypervisor));
        assert_eq!(choose("auto", &[Firecracker]), Ok(Firecracker));
        let error = choose("auto", &[]).unwrap_err();
        assert!(error.contains("Cloud Hypervisor") && error.contains("Firecracker"));
        assert_eq!(choose("firecracker", &both), Ok(Firecracker));
        assert_eq!(choose("cloud-hypervisor", &[]), Ok(CloudHypervisor));
    }

    /// A guest folder and a false hypervisor: a copy of bash with the name of the real one, that runs a
    /// script. So `/proc/<pid>/exe` has the right name.
    struct Lab(PathBuf);

    impl Lab {
        fn new(name: &str, script: &str) -> Self {
            use std::os::unix::fs::PermissionsExt;
            let root = std::env::temp_dir().join(format!("norix-vm-{name}-{}", std::process::id()));
            let _ = fs::remove_dir_all(&root);
            for dir in ["guest", "real", "bin"] {
                fs::create_dir_all(root.join(dir)).unwrap();
            }
            let real = root.join("real/cloud-hypervisor");
            fs::copy("/bin/bash", &real).unwrap();
            let bin = root.join("bin/cloud-hypervisor");
            fs::write(
                &bin,
                format!(
                    "#!{}\n[ \"$1\" = --version ] && exit\n{script}\n",
                    real.display()
                ),
            )
            .unwrap();
            fs::set_permissions(&bin, fs::Permissions::from_mode(0o755)).unwrap();
            // Another test that starts a process now may keep these files open for a moment.
            while !command_exists(&bin.display().to_string()) {
                std::thread::sleep(Duration::from_millis(10));
            }
            fs::write(root.join("vmlinux"), "kernel").unwrap();
            Self(root)
        }

        fn guest(&self) -> PathBuf {
            self.0.join("guest")
        }

        fn run(&self, image: &str, generation: i64) -> ObservedWorkload {
            let host = Host {
                hv: Hypervisor::CloudHypervisor,
                hv_bin: self.0.join("bin/cloud-hypervisor").display().to_string(),
                kernel: self.0.join("vmlinux").display().to_string(),
                fixed_rootfs: String::new(),
                build_rootfs: |image, out| {
                    assert_eq!(out.file_name().unwrap(), "rootfs.ext4.new");
                    let guest = out.parent().unwrap();
                    assert!(!guest_alive(guest), "the disk changes under a live guest");
                    if image == "broken" {
                        return Err("no such image".into());
                    }
                    fs::write(out, image).map_err(|e| e.to_string())
                },
            };
            let desired = DesiredWorkload {
                id: "a1b2c3d4-e5f6-7890-abcd-ef1234567890".into(),
                image: image.into(),
                desired_generation: generation,
                action: "run".into(),
                ..Default::default()
            };
            run_guest(&self.guest(), &desired, &host, Vec::new())
        }

        fn disk(&self) -> String {
            fs::read_to_string(self.guest().join("rootfs.ext4")).unwrap()
        }
    }

    impl Drop for Lab {
        fn drop(&mut self) {
            let _ = stop_guest(&self.guest());
            let _ = fs::remove_dir_all(&self.0);
        }
    }

    const FOREVER: &str = "while :; do sleep 0.1; done";

    #[test]
    fn a_dead_hypervisor_is_not_running_and_starts_again() {
        let lab = Lab::new("dead", FOREVER);
        assert_eq!(lab.run("app:1", 1).status, "running");
        let pid = read_pid(&lab.guest()).unwrap();
        assert_eq!(
            lab.run("app:1", 1).container_id,
            format!("microvm:cloud-hypervisor:{pid}")
        );

        Command::new("kill")
            .args(["-KILL", &pid.to_string()])
            .status()
            .unwrap();
        std::thread::sleep(Duration::from_millis(100));
        assert!(!guest_alive(&lab.guest()), "a zombie is not alive");
        assert!(
            !Path::new(&format!("/proc/{pid}")).exists(),
            "and it is gone"
        );
        fs::write(lab.guest().join("rootfs.ext4"), "app:1 with data").unwrap();
        let seen = lab.run("app:1", 1);
        assert_eq!((seen.status.as_str(), seen.ready), ("unready", false));
        assert_eq!(lab.run("app:1", 1).status, "running");
        assert_ne!(read_pid(&lab.guest()), Some(pid));
        assert_eq!(
            lab.disk(),
            "app:1 with data",
            "the same version keeps its disk"
        );
    }

    #[test]
    fn a_zombie_that_is_not_ours_to_collect_is_not_alive() {
        let lab = Lab::new("zombie", FOREVER);
        lab.run("app:1", 1);
        let pid = read_pid(&lab.guest()).unwrap();
        let mut child = children().remove(&lab.guest()).unwrap();
        assert!(
            guest_alive(&lab.guest()),
            "found again after a restart of the agent"
        );
        child.kill().unwrap();
        std::thread::sleep(Duration::from_millis(100));
        assert!(Path::new(&format!("/proc/{pid}")).exists());
        assert!(!guest_alive(&lab.guest()));
        child.wait().unwrap();
    }

    #[test]
    fn the_pid_of_another_program_gets_no_signal() {
        let lab = Lab::new("pid", FOREVER);
        let mut others = [
            Command::new("sleep").arg("60").spawn().unwrap(),
            // The hypervisor of another guest.
            Command::new(lab.0.join("bin/cloud-hypervisor"))
                .arg("/other/guest")
                .spawn()
                .unwrap(),
        ];
        std::thread::sleep(Duration::from_millis(100));
        for other in &mut others {
            fs::write(lab.guest().join("pid"), other.id().to_string()).unwrap();
            assert!(!guest_alive(&lab.guest()));
            stop_guest(&lab.guest()).unwrap();
            assert!(other.try_wait().unwrap().is_none(), "it still runs");
            assert!(!lab.guest().join("pid").exists());
            other.kill().unwrap();
            other.wait().unwrap();
        }
    }

    #[test]
    fn a_new_version_stops_the_guest_before_its_disk_changes() {
        let lab = Lab::new("version", FOREVER);
        lab.run("app:1", 1);
        let first = read_pid(&lab.guest()).unwrap();
        // The assert of Host::build_rootfs checks the order.
        let seen = lab.run("app:2", 2);
        assert_eq!(
            (seen.status.as_str(), seen.observed_generation),
            ("running", 2)
        );
        assert_ne!(read_pid(&lab.guest()), Some(first));
        assert_eq!(lab.disk(), "app:2");
        assert!(!lab.guest().join("rootfs.ext4.new").exists());

        let seen = lab.run("broken", 3);
        assert_eq!(seen.status, "failed");
        assert_eq!(
            lab.disk(),
            "app:2",
            "a disk that is not complete is not used"
        );
    }

    #[test]
    fn a_guest_that_ignores_term_is_killed() {
        let lab = Lab::new("term", &format!("trap '' TERM; {FOREVER}"));
        assert_eq!(lab.run("app:1", 1).status, "running");
        stop_guest(&lab.guest()).unwrap();
        assert!(!guest_alive(&lab.guest()));
    }

    #[test]
    fn a_hypervisor_that_ends_at_once_failed() {
        let lab = Lab::new("ends", "exit 1");
        let seen = lab.run("app:1", 1);
        assert_eq!(seen.status, "failed");
        assert!(seen.message.contains("exited immediately"));
    }
}
