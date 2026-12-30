use std::collections::hash_map::DefaultHasher;
use std::collections::HashMap;
use std::fs;
use std::hash::{Hash, Hasher};
use std::io::{BufRead, BufReader};
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::{Duration, Instant};

use anyhow::{bail, Context, Result};
use tracing::{debug, info, warn};

use crate::client::{DesiredWasmFunction, DesiredWasmPlan, ObservedWasm, ObservedWasmFunction};
use crate::process::{mentions, running_program};

/// The `wasmtime serve` of each function, by id.
static SERVERS: Mutex<Option<HashMap<String, Server>>> = Mutex::new(None);

struct Server {
    child: Child,
    /// A hash of what it serves.
    content: u64,
    started: Instant,
    /// How many times in a row it ended soon.
    failures: u32,
    last_error: Arc<Mutex<String>>,
}

/// One that lived this long was working, so the count of failures starts again.
const WORKED: Duration = Duration::from_secs(60);
const MAX_WAIT: Duration = Duration::from_secs(300);
/// How long a new process may take to answer before the plan goes on.
const START: Duration = Duration::from_secs(5);

fn servers() -> MutexGuard<'static, Option<HashMap<String, Server>>> {
    SERVERS.lock().unwrap_or_else(PoisonError::into_inner)
}

fn stop(mut child: Child) {
    let _ = child.kill();
    let _ = child.wait();
}

/// The first restart is at once, and then each one waits longer.
fn wait_before_restart(failures: u32) -> Duration {
    match failures {
        0 | 1 => Duration::ZERO,
        n => MAX_WAIT.min(Duration::from_secs(10) * 2u32.saturating_pow(n - 2)),
    }
}

/// Stops the functions that are not in the plan and deletes their files (#307).
pub fn remove_missing(workdir: &Path, functions: &[DesiredWasmFunction]) {
    if let Some(running) = servers().as_mut() {
        let gone: Vec<String> = running
            .keys()
            .filter(|id| !functions.iter().any(|function| &function.id == *id))
            .cloned()
            .collect();
        for server in gone.iter().filter_map(|id| running.remove(id)) {
            stop(server.child);
        }
    }
    let wanted: Vec<String> = functions.iter().map(file_name).collect();
    let files = fs::read_dir(workdir.join("wasm").join("artifacts"));
    for file in files.into_iter().flatten().flatten() {
        let name = file.file_name().to_string_lossy().into_owned();
        if name.ends_with(".wasm") && !wanted.contains(&name) {
            stop_forgotten(&file.path());
            let _ = fs::remove_file(file.path());
        }
    }
}

/// With the id: two projects can have a function with the same name.
fn file_name(function: &DesiredWasmFunction) -> String {
    format!(
        "{}-{}.wasm",
        sanitize(&function.name),
        sanitize(&function.id)
    )
}

/// Reconcile DesiredWasmPlan: pull OCI/HTTP/local `.wasm`, validate magic, run under
/// Wasmtime with fuel/memory limits, optionally serve WASI HTTP (#47).
pub async fn apply_wasm_plan(workdir: &Path, plan: &DesiredWasmPlan) -> ObservedWasm {
    let mut logs = vec![format!(
        "wasm generation {} functions={}",
        plan.generation,
        plan.functions.len()
    )];
    let config_dir = workdir.join("wasm");
    if let Err(error) = fs::create_dir_all(&config_dir) {
        return fail(plan, logs, error.to_string());
    }
    remove_missing(workdir, &plan.functions);
    let artifacts = config_dir.join("artifacts");
    if let Err(error) = fs::create_dir_all(&artifacts) {
        return fail(plan, logs, error.to_string());
    }

    let mut observed_fns = Vec::with_capacity(plan.functions.len());
    let mut any_failed = false;
    for function in &plan.functions {
        match stage_function(&artifacts, function, &mut logs).await {
            Ok(item) => {
                if item.status != "ready" && item.status != "running" {
                    any_failed = true;
                }
                observed_fns.push(item);
            }
            Err(error) => {
                any_failed = true;
                warn!(name = %function.name, %error, "wasm function staging failed");
                logs.push(format!("{}: {error}", function.name));
                observed_fns.push(ObservedWasmFunction {
                    id: function.id.clone(),
                    status: "failed".into(),
                    message: error.to_string(),
                    artifact_path: String::new(),
                });
            }
        }
    }

    let snapshot = serde_json::json!({
        "generation": plan.generation,
        "functions": observed_fns.iter().map(|item| serde_json::json!({
            "id": item.id,
            "status": item.status,
            "message": item.message,
            "artifact_path": item.artifact_path,
        })).collect::<Vec<_>>(),
    });
    let config_path = config_dir.join("functions.json");
    if let Err(error) = fs::write(
        &config_path,
        serde_json::to_string_pretty(&snapshot).unwrap_or_else(|_| "{}".into()),
    ) {
        return fail(plan, logs, error.to_string());
    }
    logs.push(format!("wrote {}", config_path.display()));
    debug!(
        path = %config_path.display(),
        count = observed_fns.len(),
        "wasm plan applied"
    );

    ObservedWasm {
        generation: plan.generation,
        status: if any_failed {
            "degraded".into()
        } else {
            "ready".into()
        },
        message: if any_failed {
            "one or more wasm functions failed staging".into()
        } else {
            "wasm functions staged".into()
        },
        log_lines: logs,
        functions: observed_fns,
    }
}

async fn stage_function(
    artifacts: &Path,
    function: &DesiredWasmFunction,
    logs: &mut Vec<String>,
) -> Result<ObservedWasmFunction> {
    let file = file_name(function);
    let safe = file.trim_end_matches(".wasm").to_string();
    let dest = artifacts.join(file);
    let image = function.image_ref.trim();
    if image.is_empty() {
        bail!("image_ref is required");
    }

    if image.ends_with(".wasm")
        && (image.starts_with("http://")
            || image.starts_with("https://")
            || Path::new(image).exists())
    {
        fetch_wasm_file(image, &dest, logs)?;
    } else if !materialize_oci(image, &dest, artifacts, &safe, logs)? {
        bail!("could not materialize OCI wasm from {image} (tried oras + docker)");
    }

    validate_wasm_magic(&dest)?;
    logs.push(format!("{}: staged {}", function.name, dest.display()));

    let fuel = if function.fuel_limit > 0 {
        function.fuel_limit as u64
    } else {
        1_000_000
    };
    let mem_mb = if function.memory_limit_mb > 0 {
        function.memory_limit_mb
    } else {
        64
    };
    let listen_port = if function.listen_port > 0 {
        function.listen_port
    } else {
        19000
    };
    let addr = format!("127.0.0.1:{listen_port}");

    let mut message = format!(
        "artifact ready fuel={fuel} memory_mb={mem_mb} addr={addr} host={}",
        function.hostname
    );
    let mut status = "ready".to_string();
    if let Some((state, text)) = serve(&function.id, &dest, fuel, mem_mb, &addr, logs).await {
        status = state.into();
        message = text;
    } else if let Some(smoke) = smoke_wasmtime(&dest, fuel, mem_mb) {
        logs.push(format!("{}: {smoke}", function.name));
        // Empty modules / missing _start often fail smoke — still mark ready if magic ok.
        if smoke.contains("failed") && !smoke.contains("no exports") && !smoke.contains("_start") {
            status = "degraded".into();
            message = smoke;
        } else {
            status = "running".into();
            message = format!("{smoke}; limits fuel={fuel} memory_mb={mem_mb}");
        }
    } else {
        logs.push(format!(
            "{}: wasmtime not installed — artifact staged with limits fuel={fuel} memory_mb={mem_mb}",
            function.name
        ));
    }

    Ok(ObservedWasmFunction {
        id: function.id.clone(),
        status,
        message,
        artifact_path: dest.display().to_string(),
    })
}

fn fetch_wasm_file(source: &str, dest: &Path, logs: &mut Vec<String>) -> Result<()> {
    if Path::new(source).exists() {
        fs::copy(source, dest).with_context(|| format!("copy {source}"))?;
        logs.push(format!("copied local wasm {source}"));
        return Ok(());
    }
    let output = Command::new("curl")
        .args(["-fsSL", "-o"])
        .arg(dest)
        .arg(source)
        .output()
        .context("curl wasm artifact")?;
    if !output.status.success() {
        bail!(
            "download failed: {}",
            String::from_utf8_lossy(&output.stderr).trim()
        );
    }
    logs.push(format!("downloaded {source}"));
    Ok(())
}

/// Pull OCI ref via oras and/or docker; return true when dest has a valid blob path written.
fn materialize_oci(
    image: &str,
    dest: &Path,
    artifacts: &Path,
    safe: &str,
    logs: &mut Vec<String>,
) -> Result<bool> {
    if try_oras_pull(image, dest, artifacts, safe, logs)? {
        return Ok(true);
    }
    if try_extract_from_oci(image, dest, logs)? {
        return Ok(true);
    }
    if try_docker_export_find(image, dest, logs)? {
        return Ok(true);
    }
    Ok(false)
}

fn try_oras_pull(
    image: &str,
    dest: &Path,
    artifacts: &Path,
    safe: &str,
    logs: &mut Vec<String>,
) -> Result<bool> {
    let which = Command::new("oras").arg("version").output();
    let Ok(which) = which else {
        return Ok(false);
    };
    if !which.status.success() {
        return Ok(false);
    }
    let dir = artifacts.join(format!("{safe}.oras"));
    let _ = fs::remove_dir_all(&dir);
    fs::create_dir_all(&dir)?;
    let pull = Command::new("oras")
        .args(["pull", image, "-o"])
        .arg(&dir)
        .output()
        .context("oras pull")?;
    if !pull.status.success() {
        logs.push(format!(
            "oras pull {image}: {}",
            String::from_utf8_lossy(&pull.stderr).trim()
        ));
        let _ = fs::remove_dir_all(&dir);
        return Ok(false);
    }
    if let Some(found) = find_wasm_file(&dir) {
        fs::copy(&found, dest)?;
        logs.push(format!("oras extracted {} from {image}", found.display()));
        let _ = fs::remove_dir_all(&dir);
        return Ok(true);
    }
    let _ = fs::remove_dir_all(&dir);
    logs.push(format!("oras pull {image}: no .wasm in artifact"));
    Ok(false)
}

fn try_extract_from_oci(image: &str, dest: &Path, logs: &mut Vec<String>) -> Result<bool> {
    let create = Command::new("docker").args(["create", image]).output();
    let Ok(create) = create else {
        return Ok(false);
    };
    if !create.status.success() {
        logs.push(format!(
            "docker create {image}: {}",
            String::from_utf8_lossy(&create.stderr).trim()
        ));
        return Ok(false);
    }
    let cid = String::from_utf8_lossy(&create.stdout).trim().to_string();
    let candidates = [
        "/app.wasm",
        "/component.wasm",
        "/module.wasm",
        "/wasm/app.wasm",
        "/function.wasm",
        "/main.wasm",
    ];
    let mut ok = false;
    for path in candidates {
        let cp = Command::new("docker")
            .args(["cp", &format!("{cid}:{path}"), &dest.display().to_string()])
            .output();
        if let Ok(cp) = cp {
            if cp.status.success() && dest.exists() {
                if validate_wasm_magic(dest).is_ok() {
                    logs.push(format!("extracted {path} from {image}"));
                    ok = true;
                    break;
                }
                let _ = fs::remove_file(dest);
            }
        }
    }
    let _ = Command::new("docker").args(["rm", "-f", &cid]).output();
    Ok(ok)
}

fn try_docker_export_find(image: &str, dest: &Path, logs: &mut Vec<String>) -> Result<bool> {
    let create = Command::new("docker").args(["create", image]).output();
    let Ok(create) = create else {
        return Ok(false);
    };
    if !create.status.success() {
        return Ok(false);
    }
    let cid = String::from_utf8_lossy(&create.stdout).trim().to_string();
    let tmp = dest.with_extension("tar");
    let export = Command::new("docker")
        .args(["export", &cid, "-o"])
        .arg(&tmp)
        .output();
    let _ = Command::new("docker").args(["rm", "-f", &cid]).output();
    let Ok(export) = export else {
        let _ = fs::remove_file(&tmp);
        return Ok(false);
    };
    if !export.status.success() {
        let _ = fs::remove_file(&tmp);
        return Ok(false);
    }
    let list = Command::new("tar").args(["-tf"]).arg(&tmp).output();
    let Ok(list) = list else {
        let _ = fs::remove_file(&tmp);
        return Ok(false);
    };
    let names = String::from_utf8_lossy(&list.stdout);
    let Some(member) = wasm_member(&names) else {
        let _ = fs::remove_file(&tmp);
        return Ok(false);
    };
    let extract = Command::new("tar")
        .args(["-xf"])
        .arg(&tmp)
        .arg("-O")
        // The name comes from the image: it must not be read as an option.
        .arg("--")
        .arg(member)
        .output();
    let _ = fs::remove_file(&tmp);
    let Ok(extract) = extract else {
        return Ok(false);
    };
    if !extract.status.success() || extract.stdout.len() < 4 {
        return Ok(false);
    }
    fs::write(dest, &extract.stdout)?;
    if validate_wasm_magic(dest).is_err() {
        let _ = fs::remove_file(dest);
        return Ok(false);
    }
    logs.push(format!("docker export found {member} in {image}"));
    Ok(true)
}

fn find_wasm_file(dir: &Path) -> Option<PathBuf> {
    let mut stack = vec![dir.to_path_buf()];
    while let Some(cur) = stack.pop() {
        let entries = fs::read_dir(&cur).ok()?;
        for entry in entries.flatten() {
            let path = entry.path();
            if path.is_dir() {
                stack.push(path);
            } else if path.extension().and_then(|e| e.to_str()) == Some("wasm") {
                return Some(path);
            }
        }
    }
    None
}

fn validate_wasm_magic(path: &Path) -> Result<()> {
    let bytes = fs::read(path).with_context(|| format!("read {}", path.display()))?;
    if bytes.len() < 4 || &bytes[0..4] != b"\0asm" {
        bail!(
            "{} is not a wasm binary (missing \\0asm magic)",
            path.display()
        );
    }
    Ok(())
}

/// Keeps a `wasmtime serve` for the function, unless NORIX_WASM_SERVE=0 (#47), and says its state. The
/// next plan starts again one that ended (#341).
async fn serve(
    id: &str,
    path: &Path,
    fuel: u64,
    mem_mb: i32,
    addr: &str,
    logs: &mut Vec<String>,
) -> Option<(&'static str, String)> {
    let opt_out = std::env::var("NORIX_WASM_SERVE")
        .is_ok_and(|v| matches!(v.to_lowercase().as_str(), "0" | "false" | "off" | "no"));
    if opt_out {
        logs.push("NORIX_WASM_SERVE=0 — skip wasmtime serve".into());
        return None;
    }
    let help = Command::new("wasmtime")
        .args(["serve", "--help"])
        .output()
        .ok()?;
    if !help.status.success() {
        return None;
    }
    let mut hasher = DefaultHasher::new();
    (fs::read(path).ok()?, fuel, mem_mb, addr).hash(&mut hasher);
    if let Some(waiting) = ensure_server(id, path, fuel, mem_mb, addr, hasher.finish(), logs) {
        return Some(("degraded", waiting));
    }
    let limit = Instant::now() + START;
    loop {
        // Before asking the port: another program may be the one that answers there.
        if let Some(error) = ended(id) {
            return Some(("degraded", format!("wasmtime stopped: {error}")));
        }
        let answers = tokio::net::TcpStream::connect(addr).await.is_ok();
        if answers {
            return Some(("running", format!("wasi-http serving on {addr}")));
        }
        if Instant::now() > limit {
            return Some(("ready", format!("wasmtime is starting on {addr}")));
        }
        tokio::time::sleep(Duration::from_millis(100)).await;
    }
}

/// Why the server of the function ended, or nothing while it runs.
fn ended(id: &str) -> Option<String> {
    let mut guard = servers();
    let Some(server) = guard.as_mut().and_then(|running| running.get_mut(id)) else {
        return Some("it was removed".into());
    };
    match server.child.try_wait() {
        Ok(None) => None,
        Ok(Some(status)) => Some(server.reason(&status.to_string())),
        Err(error) => Some(error.to_string()),
    }
}

impl Server {
    fn reason(&self, status: &str) -> String {
        let error = self
            .last_error
            .lock()
            .unwrap_or_else(PoisonError::into_inner);
        if error.is_empty() {
            status.into()
        } else {
            error.chars().take(300).collect()
        }
    }
}

/// Starts the server when there is none, when it serves another version, or when it ended. The answer
/// says why it does not start one now.
fn ensure_server(
    id: &str,
    path: &Path,
    fuel: u64,
    mem_mb: i32,
    addr: &str,
    content: u64,
    logs: &mut Vec<String>,
) -> Option<String> {
    let mut guard = servers();
    let running = guard.get_or_insert_with(HashMap::new);
    let mut failures = 0;
    match running.remove(id) {
        None => {
            // The port closes a moment after the process ends.
            if stop_forgotten(path) {
                for _ in 0..40 {
                    if std::net::TcpStream::connect(addr).is_err() {
                        break;
                    }
                    std::thread::sleep(Duration::from_millis(50));
                }
            }
        }
        Some(mut server) if server.content == content => {
            let Ok(Some(status)) = server.child.try_wait() else {
                running.insert(id.into(), server);
                return None;
            };
            let lived = server.started.elapsed();
            failures = if lived > WORKED {
                1
            } else {
                server.failures + 1
            };
            let reason = server.reason(&status.to_string());
            let wait = wait_before_restart(failures).saturating_sub(lived);
            if !wait.is_zero() {
                running.insert(id.into(), server);
                let seconds = wait.as_secs() + 1;
                return Some(format!(
                    "wasmtime stopped: {reason}. It starts again in {seconds} seconds"
                ));
            }
            warn!(id, %reason, "wasmtime stopped; starting it again");
        }
        Some(server) => stop(server.child), // It also frees the port.
    }
    let memory = i64::from(mem_mb.max(1)) << 20;
    let child = Command::new("wasmtime")
        .args(["serve", "--addr", addr, "-S", "cli", "-W"])
        .arg(format!("fuel={fuel},max-memory-size={memory}"))
        .arg(path)
        .stdin(Stdio::null())
        .stderr(Stdio::piped())
        .spawn();
    let mut child = match child {
        Ok(child) => child,
        Err(error) => return Some(format!("wasmtime does not start: {error}")),
    };
    let last_error = Arc::new(Mutex::new(String::new()));
    if let Some(stderr) = child.stderr.take() {
        let (last, id) = (Arc::clone(&last_error), id.to_string());
        // It ends with the process.
        std::thread::spawn(move || {
            for line in BufReader::new(stderr).lines().map_while(Result::ok) {
                info!(id, "wasmtime: {line}");
                let line = line.trim();
                if !line.is_empty() && !line.starts_with("Serving HTTP") {
                    let mut error = last.lock().unwrap_or_else(PoisonError::into_inner);
                    // "Error: …" is the summary, and its causes come after it.
                    if line.starts_with("Error") || error.len() > 1000 {
                        error.clear();
                    }
                    if !error.is_empty() {
                        error.push(' ');
                    }
                    error.push_str(line);
                }
            }
        });
    }
    let pid = child.id();
    let _ = fs::write(path.with_extension("pid"), pid.to_string());
    logs.push(format!("wasmtime serve started pid={pid} addr={addr}"));
    let server = Server {
        child,
        content,
        started: Instant::now(),
        failures,
        last_error,
    };
    running.insert(id.into(), server);
    None
}

/// Stops the process that an earlier agent left with this file: it still has the port.
fn stop_forgotten(path: &Path) -> bool {
    let file = path.with_extension("pid");
    let saved = fs::read_to_string(&file).unwrap_or_default();
    let _ = fs::remove_file(file);
    let Ok(pid) = saved.trim().parse::<u32>() else {
        return false;
    };
    let ours = running_program(pid).is_some_and(|exe| exe.ends_with("wasmtime"))
        && mentions(pid, path.as_os_str().as_encoded_bytes());
    if ours {
        let _ = Command::new("kill")
            .args(["-KILL", &pid.to_string()])
            .status();
    }
    ours
}

fn smoke_wasmtime(path: &Path, fuel: u64, mem_mb: i32) -> Option<String> {
    let which = Command::new("wasmtime").arg("--version").output().ok()?;
    if !which.status.success() {
        return None;
    }
    let output = Command::new("wasmtime")
        .args([
            "run",
            "-W",
            &format!(
                "fuel={fuel},max-memory-size={}",
                i64::from(mem_mb.max(1)) << 20
            ),
        ])
        .arg(path)
        .output()
        .ok()?;
    if output.status.success() {
        Some("wasmtime smoke ok".into())
    } else {
        let err = String::from_utf8_lossy(&output.stderr).trim().to_string();
        Some(format!(
            "wasmtime smoke failed: {}",
            if err.is_empty() {
                "non-zero exit".into()
            } else {
                err.chars().take(200).collect::<String>()
            }
        ))
    }
}

fn sanitize(value: &str) -> String {
    let mut out = String::new();
    for ch in value.to_lowercase().chars() {
        match ch {
            'a'..='z' | '0'..='9' | '-' | '_' => out.push(ch),
            _ => out.push('_'),
        }
    }
    if out.is_empty() {
        "fn".into()
    } else {
        out
    }
}

fn fail(plan: &DesiredWasmPlan, mut logs: Vec<String>, message: String) -> ObservedWasm {
    warn!(%message, "wasm apply failed");
    logs.push(message.clone());
    ObservedWasm {
        generation: plan.generation,
        status: "error".into(),
        message,
        log_lines: logs,
        functions: Vec::new(),
    }
}

#[allow(dead_code)]
pub fn artifact_dir(workdir: &Path) -> PathBuf {
    workdir.join("wasm").join("artifacts")
}

/// The first module of an image. Its name comes from the image, so it must not look like an option.
fn wasm_member(names: &str) -> Option<&str> {
    names
        .lines()
        .map(|line| line.trim().trim_start_matches("./"))
        .find(|name| name.ends_with(".wasm") && !name.contains("..") && !name.starts_with('-'))
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::io::Write;

    #[test]
    fn the_name_of_a_module_is_not_an_option() {
        let names = "etc/\n./--x=y.wasm\n-z.wasm\n../up.wasm\n./app/main.wasm\n";
        assert_eq!(wasm_member(names), Some("app/main.wasm"));
    }

    #[test]
    fn validate_magic_accepts_empty_module() {
        let dir = std::env::temp_dir().join("norix-wasm-test");
        let _ = fs::create_dir_all(&dir);
        let path = dir.join("empty.wasm");
        let mut f = fs::File::create(&path).unwrap();
        f.write_all(&[0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00])
            .unwrap();
        validate_wasm_magic(&path).unwrap();
        let _ = fs::remove_file(&path);
    }

    #[test]
    fn a_deleted_function_stops_and_loses_its_file() {
        let function = |id: &str| DesiredWasmFunction {
            id: id.into(),
            name: "api".into(),
            ..Default::default()
        };
        let (kept, gone) = (function("test-kept"), function("test-gone"));
        assert_ne!(file_name(&kept), file_name(&gone), "same name, two files");
        let dir = std::env::temp_dir().join(format!("norix-wasm-gone-{}", std::process::id()));
        let artifacts = dir.join("wasm").join("artifacts");
        fs::create_dir_all(&artifacts).unwrap();
        for item in [&kept, &gone] {
            fs::write(artifacts.join(file_name(item)), "x").unwrap();
            let child = Command::new("sleep").arg("60").spawn().unwrap();
            servers().get_or_insert_with(HashMap::new).insert(
                item.id.clone(),
                Server {
                    child,
                    content: 0,
                    started: Instant::now(),
                    failures: 0,
                    last_error: Arc::default(),
                },
            );
        }
        remove_missing(&dir, std::slice::from_ref(&kept));
        assert!(artifacts.join(file_name(&kept)).exists());
        assert!(!artifacts.join(file_name(&gone)).exists());
        assert!(!servers().as_ref().unwrap().contains_key("test-gone"));
        let mut child = servers()
            .as_mut()
            .unwrap()
            .remove("test-kept")
            .unwrap()
            .child;
        assert!(matches!(child.try_wait(), Ok(None)), "the other still runs");
        stop(child);
        let _ = fs::remove_dir_all(dir);
    }

    #[test]
    fn sanitize_fn_name() {
        assert_eq!(sanitize("Hello World!"), "hello_world_");
    }

    #[test]
    fn each_restart_waits_longer() {
        let seconds = |failures| wait_before_restart(failures).as_secs();
        assert_eq!([1, 2, 3, 4, 40].map(seconds), [0, 10, 20, 40, 300]);
    }

    /// Needs `wasmtime` and the function of `examples/hello-wasm`, in NORIX_TEST_WASM.
    #[tokio::test]
    #[ignore = "needs wasmtime"]
    async fn real_wasmtime() {
        let hello = std::env::var("NORIX_TEST_WASM").expect("NORIX_TEST_WASM");
        let dir = std::env::temp_dir().join(format!("norix-wasm-real-{}", std::process::id()));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();
        let empty = dir.join("empty.wasm");
        fs::write(&empty, b"\0asm\x01\0\0\0").unwrap();
        let function = |image: &str| DesiredWasmFunction {
            id: "real".into(),
            name: "hello".into(),
            image_ref: image.into(),
            fuel_limit: 100_000_000,
            memory_limit_mb: 64,
            listen_port: 19555,
            ..Default::default()
        };
        let apply = |functions: Vec<DesiredWasmFunction>| {
            let plan = DesiredWasmPlan {
                generation: 1,
                functions,
            };
            let dir = dir.clone();
            async move {
                let mut seen = apply_wasm_plan(&dir, &plan).await;
                seen.functions.pop().map(|item| (item.status, item.message))
            }
        };
        let get = || async {
            let client = reqwest::Client::builder().no_proxy().build().unwrap();
            let answer = client.get("http://127.0.0.1:19555/hi").send().await?;
            answer.text().await
        };
        let pid = || servers().as_ref().unwrap()["real"].child.id();
        let kill = |pid: u32| {
            Command::new("kill")
                .args(["-KILL", &pid.to_string()])
                .status()
                .unwrap();
            std::thread::sleep(Duration::from_millis(200));
        };

        let (status, message) = apply(vec![function(&hello)]).await.unwrap();
        assert_eq!(status, "running", "{message}");
        assert_eq!(get().await.unwrap(), "hello from wasm /hi\n");
        let first = pid();
        apply(vec![function(&hello)]).await;
        assert_eq!(pid(), first, "the same version is not started again");

        kill(first);
        assert!(get().await.is_err());
        let (status, message) = apply(vec![function(&hello)]).await.unwrap();
        assert_eq!(status, "running", "{message}");
        assert_eq!(get().await.unwrap(), "hello from wasm /hi\n", "it is back");

        // It ends again soon: now it waits, and says why.
        kill(pid());
        let (status, message) = apply(vec![function(&hello)]).await.unwrap();
        assert_eq!(status, "degraded");
        assert!(message.contains("starts again in"), "{message}");

        // As if the agent had restarted: the process that it left has the port.
        servers().as_mut().unwrap().clear();
        apply(vec![function(&hello)]).await;
        let left = servers().as_mut().unwrap().remove("real").unwrap();
        let (status, message) = apply(vec![function(&hello)]).await.unwrap();
        assert_eq!(status, "running", "{message}");
        assert_ne!(pid(), left.child.id());
        assert_eq!(get().await.unwrap(), "hello from wasm /hi\n");
        stop(left.child);

        let (status, message) = apply(vec![function(&empty.display().to_string())])
            .await
            .unwrap();
        assert_eq!(status, "degraded", "a file that does not answer HTTP");
        assert!(message.contains("wasmtime stopped: Error"), "{message}");

        apply(Vec::new()).await;
        assert!(get().await.is_err(), "deleted");
        let _ = fs::remove_dir_all(dir);
    }
}
