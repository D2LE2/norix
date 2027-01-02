//! Sandboxes in a micro-VM (ADR-010, ADR-011): Cloud Hypervisor with a kernel only for that sandbox, and
//! `norix-guest` inside, which does what the agent asks over vsock.
//!
//! Each hypervisor is a service of systemd. So it goes on when the agent stops or changes its version, and
//! systemd gives it the limits, and only the files and devices that it needs. Everything of a micro-VM is in
//! its folder, so the next agent finds it there.

use std::collections::{BTreeMap, HashMap};
use std::net::Ipv4Addr;
use std::os::unix::fs::{FileExt, MetadataExt, OpenOptionsExt, PermissionsExt};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::Arc;
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use anyhow::{anyhow, bail, ensure, Context, Result};
use norix_guest::{
    frame, head, Answer, Identity, Program, Request, Size, Status, DATA, END, ERRORS, JSON,
};
use serde::{Deserialize, Serialize};
use tokio::io::{AsyncBufReadExt, AsyncReadExt, AsyncWriteExt, BufReader};
use tokio::net::unix::OwnedReadHalf;
use tokio::net::UnixStream;
use tokio::sync::{mpsc, Mutex};
use tokio::time::timeout;
use tracing::{info, warn};

use crate::egress::run;
use crate::sandbox::Wanted;
use crate::sandbox_channel::{Input, Outcome, Sink, COST, STDERR, STDOUT};
use crate::sandbox_net::Network;
use crate::vm_copies::{MEMORY, SNAPSHOTS};

/// Built with the agent (build.rs). Empty: this agent cannot start a micro-VM.
static GUEST: &[u8] = include_bytes!(concat!(env!("OUT_DIR"), "/norix-guest"));
/// Where scripts/microvm/fetch.sh leaves the hypervisor and the kernel.
const ASSETS: &str = "/opt/norix/microvm";
/// The copies of the memory of one version work in the next two, from this one (#461).
const OLDEST_HYPERVISOR: u32 = 54;
/// What Cloud Hypervisor needs of Landlock: its third version, of Linux 6.2.
const LANDLOCK: i64 = 3;
/// Of the hypervisor itself, besides the memory of the sandbox.
const OVERHEAD_MB: i64 = 128;
const START_TIME: Duration = Duration::from_secs(30);
const STOP_TIME: Duration = Duration::from_secs(5);
/// On a busy server one that is well can take many seconds. One that ended has no socket, and says so at once.
const ANSWER_TIME: Duration = Duration::from_secs(30);
/// To write what it had only in memory. A disk can be slow, also because of NORIX_SANDBOX_DISK_MBPS.
pub(crate) const WRITE_TIME: Duration = Duration::from_secs(120);
/// The only folder that the hypervisor can change. Root never trusts what is there.
pub(crate) const RUN: &str = "run";
/// In the folder of one that got its volumes, its network and its identity, until somebody stops it.
const MET: &str = "met";
/// In the folder of one with volumes.
const WITH_VOLUMES: &str = "volumes";
/// An image that no sandbox has, and that nobody used for this long, is made again when it is needed.
const IMAGE_STAYS: Duration = Duration::from_secs(7 * 86400);
const LARGEST_IMAGE_MB: u64 = 20 << 10;
/// Users that no person and no service has: one for each micro-VM, after its address.
const FIRST_USER: u32 = 1_879_048_192;

/// Inside of a rented server of Amazon, a micro-VM that moves from one processor to another can end: the
/// processor refuses to go on with it (`FailEntry(7`). With 50 at once, more than half of them ended, and none when
/// each one stays where it started (#802). In other places they move as always.
fn stays_in_one_processor() -> bool {
    static AMAZON: std::sync::LazyLock<bool> = std::sync::LazyLock::new(|| {
        let read = |path| std::fs::read_to_string(path).unwrap_or_default();
        virtual_of_amazon(
            &read("/sys/class/dmi/id/sys_vendor"),
            &read("/proc/cpuinfo"),
        )
    });
    *AMAZON
}

/// A whole server of Amazon is not inside of another one.
fn virtual_of_amazon(vendor: &str, processor: &str) -> bool {
    vendor.starts_with("Amazon")
        && processor
            .split_whitespace()
            .any(|word| word == "hypervisor")
}

fn processors() -> usize {
    std::thread::available_parallelism().map_or(1, usize::from)
}

/// Each new micro-VM starts in the next one.
fn next_processor() -> Option<usize> {
    static NEXT: AtomicUsize = AtomicUsize::new(0);
    stays_in_one_processor().then(|| NEXT.fetch_add(1, Ordering::Relaxed) % processors())
}

/// The first processor that a thread can use.
fn first_processor(thread: i32) -> Result<usize> {
    // SAFETY: `set` is a plain set of bits, and both calls only read or write it.
    unsafe {
        let mut set: libc::cpu_set_t = std::mem::zeroed();
        if libc::sched_getaffinity(thread, std::mem::size_of_val(&set), &mut set) != 0 {
            return Err(std::io::Error::last_os_error().into());
        }
        let size = libc::CPU_SETSIZE as usize;
        (0..size).find(|n| libc::CPU_ISSET(*n, &set))
    }
    .context("the thread has no processor")
}

pub(crate) struct Vms {
    /// `vm/<id>` for each sandbox, and `vm/images`.
    pub(crate) dir: PathBuf,
    /// One image at a time: two sandboxes with the same one wait for the same work.
    images: Mutex<()>,
    /// Of the identity that each one has.
    tokens: Mutex<HashMap<String, SystemTime>>,
}

/// What the image says about its programs.
#[derive(Debug, Clone, Default, Serialize, Deserialize)]
#[serde(rename_all = "PascalCase", default)]
pub(crate) struct ImageConfig {
    env: Option<Vec<String>>,
    user: String,
    working_dir: String,
}

/// `vm/<id>/vm.json`: what does not change in the life of a sandbox.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub(crate) struct Saved {
    /// The name of its file in `vm/images`.
    pub(crate) image: String,
    /// None: without network.
    pub(crate) address: Option<Ipv4Addr>,
    pub(crate) config: ImageConfig,
    /// It was made from a copy of another one, and it still has to forget who that one was (#426).
    #[serde(default)]
    pub(crate) copy: bool,
    /// The generation in which it was made.
    #[serde(default)]
    pub(crate) made: i64,
    /// In a copy: what its memory needs to go on (`sandbox_store::platform`).
    #[serde(default)]
    pub(crate) platform: String,
}

fn asset(variable: &str, name: &str) -> PathBuf {
    std::env::var_os(variable)
        .map(PathBuf::from)
        .unwrap_or_else(|| Path::new(ASSETS).join(name))
}

fn hypervisor() -> PathBuf {
    asset("NORIX_CLOUD_HYPERVISOR", "cloud-hypervisor")
}

fn kernel() -> PathBuf {
    asset("NORIX_MICROVM_KERNEL", "vmlinux")
}

/// What the sandbox writes goes straight to the disk. Through the memory of the server it would count as memory of
/// the micro-VM, and a program that writes fast would end it. Not all the file systems can.
fn straight(disk: &Path) -> &'static str {
    #[repr(align(4096))]
    struct Block([u8; 512]);
    let mut block = Block([0; 512]);
    let open = std::fs::File::options()
        .read(true)
        .custom_flags(libc::O_DIRECT)
        .open(disk);
    // The disk of the guest has blocks of 512 bytes, and some real ones are larger.
    match open.and_then(|file| file.read_exact_at(&mut block.0, 512)) {
        Ok(()) => ",direct=on",
        Err(_) => "",
    }
}

/// NORIX_SANDBOX_DISK_MBPS, in bytes in a second: what each sandbox can read, and write, of the disk of the node.
/// 0: no limit.
pub(crate) fn disk_speed() -> u64 {
    let megabytes = std::env::var("NORIX_SANDBOX_DISK_MBPS");
    let megabytes: u64 = megabytes
        .ok()
        .and_then(|text| text.parse().ok())
        .unwrap_or(0);
    megabytes.min(1 << 20) << 20
}

/// The version of Landlock in this kernel. 0: none.
#[allow(unsafe_code)]
fn landlock_version() -> i64 {
    // SAFETY: with this flag it only answers its version, and it reads no memory.
    unsafe {
        let nothing = std::ptr::null::<libc::c_void>();
        libc::syscall(libc::SYS_landlock_create_ruleset, nothing, 0_usize, 1_u32)
    }
    .max(0)
}

/// With Landlock, a hypervisor that somebody controls opens only the files of its micro-VM (#789).
pub(crate) fn landlock() -> bool {
    landlock_version() >= LANDLOCK
}

/// Why the micro-VMs of this node do not have it.
pub(crate) fn no_landlock(version: i64) -> Option<String> {
    let found = match version {
        LANDLOCK.. => return None,
        0 => "does not have Landlock".to_string(),
        _ => format!("has version {version} of Landlock"),
    };
    Some(format!("the micro-VMs work without one of their layers: the kernel of this server {found}, and it needs version {LANDLOCK}, of Linux 6.2 or newer"))
}

pub(crate) fn missing_layer() -> Option<String> {
    no_landlock(landlock_version())
}

/// Besides what it had when it was created: its folder, for the copies and its sockets, and the volumes, that can
/// come later. The hypervisor refuses a rule for a file that is not there.
pub(crate) fn landlock_rules(volumes: usize) -> Vec<(String, &'static str)> {
    let volumes = (0..volumes).map(|n| (format!("/volume{n}"), "rw"));
    [("/vm".to_string(), "rw")]
        .into_iter()
        .chain(volumes)
        .collect()
}

pub(crate) fn unit(id: &str) -> String {
    format!("norix-vm-{id}.service")
}

/// At most 15 letters.
pub(crate) fn tap(id: &str) -> String {
    format!(
        "nxv{}",
        id.replace('-', "").chars().take(12).collect::<String>()
    )
}

/// The address says it, so two cards of the same network never have the same one.
pub(crate) fn mac(address: Ipv4Addr) -> String {
    let [a, b, c, d] = address.octets();
    format!("02:4e:{a:02x}:{b:02x}:{c:02x}:{d:02x}")
}

/// For the kernel: a file system with one program (`newc` of cpio).
fn first_files(program: &[u8]) -> Vec<u8> {
    let mut out = Vec::with_capacity(program.len() + 512);
    for (name, mode, body) in [("init", 0o100_755, program), ("TRAILER!!!", 0, &[][..])] {
        let fields = [
            1,
            mode,
            0,
            0,
            1,
            0,
            body.len(),
            0,
            0,
            0,
            0,
            name.len() + 1,
            0,
        ];
        out.extend(b"070701");
        for field in fields {
            out.extend(format!("{field:08x}").bytes());
        }
        out.extend(name.bytes());
        out.push(0);
        out.resize(out.len().next_multiple_of(4), 0);
        out.extend(body);
        out.resize(out.len().next_multiple_of(4), 0);
    }
    out
}

fn random_hex(count: usize) -> Result<String> {
    let bytes = crate::compose_model::random_bytes(count)?;
    Ok(bytes.iter().map(|byte| format!("{byte:02x}")).collect())
}

fn now_nanos() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map_or(0, |time| time.as_nanos() as u64)
}

fn version_of(text: &str) -> Option<u32> {
    let version = text.split_whitespace().find_map(|w| w.strip_prefix('v'))?;
    version.split('.').next()?.parse().ok()
}

/// Without its socket, or with one that nobody reads, there is no hypervisor.
fn silent(error: std::io::Error) -> anyhow::Error {
    use std::io::ErrorKind::{ConnectionRefused, NotFound};
    match error.kind() {
        NotFound | ConnectionRefused => {
            anyhow!("the micro-VM does not answer: it is starting, or it ended")
        }
        _ => error.into(),
    }
}

/// A socket of the hypervisor. Its folder is of the hypervisor, and somebody who controls it can leave a link there
/// to the socket of another sandbox: this one is only its own. The path works while the file is open.
pub(crate) fn socket(dir: &Path, name: &str) -> Result<(std::fs::File, PathBuf)> {
    use std::os::fd::AsRawFd;
    use std::os::unix::fs::FileTypeExt;
    let open = |path: &Path, flags| {
        let mut how = std::fs::OpenOptions::new();
        how.read(true)
            .custom_flags(libc::O_PATH | libc::O_NOFOLLOW | flags);
        let file = how.open(path)?;
        let path = format!("/proc/self/fd/{}", file.as_raw_fd());
        std::io::Result::Ok((file, PathBuf::from(path)))
    };
    let (folder, path) = open(&dir.join(RUN), libc::O_DIRECTORY).map_err(silent)?;
    let (file, path) = open(&path.join(name), 0).map_err(silent)?;
    let about = file.metadata()?;
    ensure!(
        about.file_type().is_socket() && about.uid() == folder.metadata()?.uid(),
        "the socket of the micro-VM is not its own"
    );
    Ok((file, path))
}

/// One request, and what comes back. Dropping it ends its program, if it was not one that stays.
struct Call {
    read: BufReader<OwnedReadHalf>,
    write: tokio::net::unix::OwnedWriteHalf,
}

impl Call {
    async fn start(dir: &Path, request: &Request) -> Result<Self> {
        let connect = async {
            let (_open, path) = socket(dir, "vsock")?;
            let mut socket = UnixStream::connect(path).await.map_err(silent)?;
            let hello = format!("CONNECT {}\n", norix_guest::PORT);
            socket.write_all(hello.as_bytes()).await?;
            let (read, write) = socket.into_split();
            let mut read = BufReader::new(read);
            let mut line = String::new();
            // The hypervisor answers "OK <port>", or closes.
            (&mut read).take(64).read_line(&mut line).await?;
            ensure!(line.starts_with("OK "), "the micro-VM does not answer");
            Ok(Self { read, write })
        };
        let mut call = timeout(ANSWER_TIME, connect)
            .await
            .context("the micro-VM does not answer")??;
        call.send(JSON, &serde_json::to_vec(request)?).await?;
        Ok(call)
    }

    async fn send(&mut self, kind: u8, body: &[u8]) -> Result<()> {
        send(&mut self.write, kind, body).await
    }
}

async fn send(to: &mut (impl AsyncWriteExt + Unpin), kind: u8, body: &[u8]) -> Result<()> {
    ensure!(body.len() <= norix_guest::MOST, "the request is too large");
    Ok(to.write_all(&frame(kind, body)).await?)
}

/// What a guest sends is of somebody that nobody trusts: a size has a limit, and the memory comes with the
/// bytes.
async fn receive(from: &mut (impl AsyncReadExt + Unpin)) -> Result<(u8, Vec<u8>)> {
    let mut start = [0; 5];
    from.read_exact(&mut start).await?;
    let (kind, size) = head(start)?;
    let mut body = Vec::new();
    from.take(size as u64).read_to_end(&mut body).await?;
    ensure!(body.len() == size, "the micro-VM stopped in the middle");
    Ok((kind, body))
}

fn answer(body: &[u8]) -> Result<Answer> {
    let answer: Answer =
        serde_json::from_slice(body).context("the micro-VM answers something else")?;
    if !answer.error.is_empty() {
        // Its own programs can write this text.
        let text: String = answer.error.chars().filter(|c| !c.is_control()).collect();
        bail!("{}", text.chars().take(300).collect::<String>());
    }
    Ok(answer)
}

/// A request without output.
/// Its image goes to `tar` and to systemd: only a name that this agent makes.
pub(crate) fn read_saved(folder: &Path) -> Result<Saved> {
    let text = std::fs::read(folder.join("vm.json"))?;
    let saved: Saved = serde_json::from_slice(&text)?;
    let name = saved.image.strip_suffix(".ext4").unwrap_or_default();
    ensure!(
        !name.is_empty()
            && name.chars().all(|c| c.is_ascii_hexdigit() || c == '-')
            && !name.starts_with('-'),
        "a wrong image"
    );
    Ok(saved)
}

pub(crate) async fn ask(dir: &Path, request: &Request, limit: Duration) -> Result<Answer> {
    let work = async {
        let mut call = Call::start(dir, request).await?;
        let (_, body) = receive(&mut call.read).await?;
        answer(&body)
    };
    timeout(limit, work)
        .await
        .context("the micro-VM does not answer")?
}

impl Vms {
    pub(crate) fn new(workdir: &Path) -> Self {
        Self {
            dir: workdir.join("vm"),
            images: Mutex::default(),
            tokens: Mutex::default(),
        }
    }

    pub(crate) fn folder(&self, id: &str) -> PathBuf {
        self.dir.join(id)
    }

    /// Whether somebody prepared this server for micro-VMs. Without it there is nothing to say.
    pub(crate) fn wanted() -> bool {
        hypervisor().exists() && Path::new("/dev/kvm").exists()
    }

    /// Starts one and runs a program in it. A tier is offered only after that (#387).
    pub(crate) async fn test(&self, image: &str) -> Result<String> {
        ensure!(
            !GUEST.is_empty(),
            "this agent was built without norix-guest: use the one of a release"
        );
        ensure!(
            Path::new("/run/systemd/system").exists(),
            "the agent has to run on a server with systemd, and not in a container"
        );
        ensure!(
            kernel().exists(),
            "the kernel of the guests is missing: run scripts/microvm/fetch.sh"
        );
        let version = self.version().await?;
        ensure!(
            version_of(&version).is_some_and(|major| major >= OLDEST_HYPERVISOR),
            "Norix needs Cloud Hypervisor v{OLDEST_HYPERVISOR} or newer, and this one is \"{version}\": run scripts/microvm/fetch.sh"
        );
        std::fs::create_dir_all(&self.dir)?;
        self.write_programs()?;
        let id = format!("test-{}", std::process::id());
        let item = Wanted {
            id: id.clone(),
            fresh: true,
            image: image.into(),
            cpu: 1,
            memory_mb: 128,
            disk_mb: 64,
            ..Wanted::default()
        };
        let result = async {
            self.start(&item, None, &[]).await?;
            let program = Program {
                id: "test".into(),
                command: vec!["cat".into(), "/proc/version".into()],
                env: [("PATH".into(), "/bin:/usr/bin".into())].into(),
                ..Program::default()
            };
            let mut call = Call::start(&self.folder(&id), &Request::Run(program)).await?;
            let mut text = Vec::new();
            loop {
                match receive(&mut call.read).await? {
                    (JSON, body) => break drop(answer(&body)?),
                    (_, part) => text.extend(part),
                }
                ensure!(text.len() < 4096, "the micro-VM answers something else");
            }
            ensure!(
                text.starts_with(b"Linux version"),
                "a program does not run in a micro-VM"
            );
            Ok(version)
        };
        let result = timeout(Duration::from_secs(300), result)
            .await
            .unwrap_or_else(|_| Err(anyhow!("the test does not end")));
        self.remove(&id).await?;
        result
    }

    /// Other names when they change: a hypervisor that is running has the old ones open.
    fn write_programs(&self) -> Result<()> {
        for (name, body) in [
            ("norix-guest", GUEST.to_vec()),
            ("first-files", first_files(GUEST)),
        ] {
            let path = self.dir.join(name);
            if std::fs::read(&path).is_ok_and(|old| old == body) {
                continue;
            }
            let new = self.dir.join(format!("{name}.new"));
            std::fs::write(&new, body)?;
            std::fs::set_permissions(&new, std::fs::Permissions::from_mode(0o755))?;
            std::fs::rename(new, path)?;
        }
        Ok(())
    }

    pub(crate) async fn version(&self) -> Result<String> {
        let text = run(&hypervisor().to_string_lossy(), &["--version"], None, false).await?;
        Ok(text.trim().to_string())
    }

    /// The disk of an image, only to read, that all of its micro-VMs share. It has the name of its contents, so
    /// an image that changes is another file (#397).
    async fn image(&self, name: &str, pull: bool) -> Result<(String, ImageConfig)> {
        if pull {
            crate::sandbox::engine(&["pull", "-q", name], Duration::from_secs(600)).await?;
        }
        // One that is there does not wait for the work of another.
        if let Some((file, config, _)) = self.look_at(name, false).await? {
            if self.has_image(&file)? {
                return Ok((file, config));
            }
        }
        let _one = self.images.lock().await;
        let found = self.look_at(name, true).await?;
        let (file, config, mb) = found.context("Docker lost the image")?;
        if self.has_image(&file)? {
            return Ok((file, config));
        }
        let images = self.dir.join("images");
        std::fs::create_dir_all(&images)?;
        // Its files are there three times for a moment.
        let disk = crate::images::space(&images.to_string_lossy()).await;
        let free = disk
            .context("the node does not say how much disk it has")?
            .free_mb as u64;
        ensure!(
            free > 3 * mb,
            "the node has {free} MB free in its disk, and the image {name} needs {} for a moment",
            3 * mb
        );
        let path = images.join(&file);
        let start = Instant::now();
        let work = images.join("work");
        let _ = tokio::fs::remove_dir_all(&work).await;
        tokio::fs::create_dir_all(work.join("files")).await?;
        let create = ["create", name, "true"];
        let container = crate::sandbox::engine(&create, Duration::from_secs(60)).await?;
        let made = make_disk(&container, &work).await;
        let _ = crate::sandbox::engine(&["rm", "-fv", &container], Duration::from_secs(60)).await;
        let done = made.and_then(|()| Ok(std::fs::rename(work.join("disk"), &path)?));
        let _ = tokio::fs::remove_dir_all(&work).await;
        done.with_context(|| format!("make the disk of {name}"))?;
        info!(image = name, seconds = ?start.elapsed().as_secs_f32(), "made the disk of an image for the micro-VMs");
        Ok((file, config))
    }

    fn has_image(&self, file: &str) -> Result<bool> {
        let path = self.dir.join("images").join(file);
        if !path.exists() {
            return Ok(false);
        }
        // `clean` looks at this time.
        let file = std::fs::File::options().append(true).open(&path)?;
        file.set_modified(SystemTime::now())?;
        Ok(true)
    }

    /// The name of its disk, what it says of its programs, and its size. With `pull`, it can come now.
    async fn look_at(&self, name: &str, pull: bool) -> Result<Option<(String, ImageConfig, u64)>> {
        let docker = |args: &'static [&'static str]| {
            let args: Vec<String> = args.iter().map(|a| a.replace("IMAGE", name)).collect();
            async move {
                let args: Vec<&str> = args.iter().map(String::as_str).collect();
                crate::sandbox::engine(&args, Duration::from_secs(600)).await
            }
        };
        let look: &[&str] = &[
            "image",
            "inspect",
            "-f",
            "{{.Id}}\n{{.Size}}\n{{json .Config}}",
            "IMAGE",
        ];
        let text = match docker(look).await {
            Ok(text) => text,
            Err(_) if !pull => return Ok(None),
            Err(_) => {
                docker(&["pull", "-q", "IMAGE"]).await?;
                docker(look).await?
            }
        };
        let mut lines = text.lines();
        let id = lines.next().unwrap_or_default().replace("sha256:", "");
        ensure!(
            id.len() == 64 && id.chars().all(|c| c.is_ascii_hexdigit()),
            "Docker does not say what this image is"
        );
        let size: u64 = lines.next().unwrap_or_default().parse()?;
        ensure!(
            size >> 20 <= LARGEST_IMAGE_MB,
            "the image {name} has {} MB, and the most is {LARGEST_IMAGE_MB}",
            size >> 20
        );
        let config = serde_json::from_str(lines.next().unwrap_or("{}"))?;
        Ok(Some((format!("{id}.ext4"), config, size >> 20)))
    }

    pub(crate) fn saved(&self, id: &str) -> Result<Saved> {
        read_saved(&self.folder(id))
    }

    /// The ones that have a folder here.
    pub(crate) fn all(&self) -> Vec<String> {
        let entries = std::fs::read_dir(&self.dir).into_iter().flatten().flatten();
        entries
            .filter(|entry| {
                let name = entry.file_name();
                entry.path().is_dir() && name != "images" && name != SNAPSHOTS
            })
            .filter_map(|entry| entry.file_name().into_string().ok())
            .collect()
    }

    pub(crate) fn has_card(&self, id: &str) -> bool {
        self.saved(id).is_ok_and(|saved| saved.address.is_some())
    }

    pub(crate) fn exists(&self, id: &str) -> bool {
        self.folder(id).join("vm.json").exists()
    }

    pub(crate) async fn running(&self, id: &str) -> Result<bool> {
        let args = ["show", "-p", "ActiveState", "--value", &unit(id)];
        let state = run("systemctl", &args, None, false).await?;
        Ok(!matches!(state.trim(), "inactive" | "failed"))
    }

    /// The addresses that are taken, also by the ones that are stopped.
    pub(crate) fn addresses(&self) -> Vec<(String, Ipv4Addr)> {
        let ids = self.all().into_iter();
        ids.filter_map(|id| Some((id.clone(), self.saved(&id).ok()?.address?)))
            .collect()
    }

    /// Makes the sandbox the first time, and starts it. Its network has its rules already.
    pub(crate) async fn start(
        &self,
        item: &Wanted,
        network: Option<(&Network, Ipv4Addr)>,
        volumes: &[PathBuf],
    ) -> Result<()> {
        let folder = self.folder(&item.id);
        let saved = match self.saved(&item.id) {
            Ok(saved) => saved,
            Err(_) => {
                ensure!(
                    item.fresh || item.restore,
                    "its micro-VM is not on the node: it could never start, or somebody removed it. Create another sandbox"
                );
                let address = network.map(|(_, address)| address);
                let made = self.make(item, address).await;
                if made.is_err() {
                    let _ = std::fs::remove_dir_all(&folder);
                }
                made?
            }
        };
        let started = Instant::now();
        if let Err(error) = self.boot(item, &saved, network, volumes).await {
            let log = self.last_words(&item.id).await;
            warn!(id = %item.id, %log, "a micro-VM did not start");
            self.halt(&item.id).await;
            return Err(error);
        }
        info!(id = %item.id, milliseconds = started.elapsed().as_millis() as u64, "started a micro-VM");
        Ok(())
    }

    async fn make(&self, item: &Wanted, address: Option<Ipv4Addr>) -> Result<Saved> {
        let folder = self.folder(&item.id);
        std::fs::create_dir_all(&folder)?;
        std::fs::set_permissions(&folder, std::fs::Permissions::from_mode(0o700))?;
        if !item.snapshot.is_empty() {
            let mut saved = self.make_from(&folder, &item.snapshot).await?;
            saved.address = address;
            saved.made = item.generation;
            std::fs::write(folder.join("vm.json"), serde_json::to_vec(&saved)?)?;
            return Ok(saved);
        }
        let (image, config) = self.image(&item.image, item.pull).await?;
        let disk = folder.join("disk");
        // It takes the space that it uses, and never more than this.
        std::fs::File::create(&disk)?.set_len((item.disk_mb.max(16) as u64) << 20)?;
        let lazy = "lazy_itable_init=1,lazy_journal_init=1";
        let args = ["-q", "-F", "-m", "0", "-E", lazy, &disk.to_string_lossy()];
        run("mkfs.ext4", &args, None, false).await?;
        let saved = Saved {
            image,
            address,
            config,
            copy: false,
            made: item.generation,
            platform: String::new(),
        };
        std::fs::write(folder.join("vm.json"), serde_json::to_vec(&saved)?)?;
        Ok(saved)
    }

    pub(crate) fn user(id: &str, saved: &Saved) -> u32 {
        let own = || u32::from_str_radix(id.get(..5).unwrap_or_default(), 16).unwrap_or(0);
        FIRST_USER
            + saved.address.map_or_else(
                || 0x10_0000 + own(),
                |address| u32::from(address) & 0xf_ffff,
            )
    }

    async fn boot(
        &self,
        item: &Wanted,
        saved: &Saved,
        network: Option<(&Network, Ipv4Addr)>,
        volumes: &[PathBuf],
    ) -> Result<()> {
        let folder = self.folder(&item.id);
        let user = Self::user(&item.id, saved);
        if self.paused(&item.id) {
            let network = network.map(|(network, _)| network);
            let again = self.boot_again(item, saved, network, volumes).await;
            if again.is_err() {
                // The next start does not try the same: it goes on with the files.
                let bad = folder.join("memory.bad");
                let _ = std::fs::remove_dir_all(&bad);
                let _ = std::fs::rename(folder.join(MEMORY), bad);
            }
            return again.context(
                "its programs could not go on where they were. Start it again to go on with its files",
            );
        }
        for path in [&folder.join("disk")].into_iter().chain(volumes) {
            std::os::unix::fs::chown(path, Some(user), Some(user))?;
        }
        // The time to fill has to be longer than 100 ms, or it gets less than it should.
        let slow = match disk_speed() {
            0 => String::new(),
            speed => format!(",bw_size={speed},bw_refill_time=1000"),
        };
        let mut options: Vec<String> = [
            "--api-socket",
            "/vm/api",
            "--kernel",
            "/kernel",
            "--initramfs",
            "/first-files",
            "--cmdline",
            // Without `reboot=k` a kernel that stops waits for ever.
            &format!(
                "console={} quiet panic=1 reboot=k random.trust_cpu=on",
                if cfg!(target_arch = "aarch64") {
                    "ttyAMA0"
                } else {
                    "ttyS0"
                }
            ),
            "--serial",
            "tty",
            "--console",
            "off",
            "--guest-reset-action",
            "exit-vmm",
            "--cpus",
            &format!("boot={}", item.cpu.max(1)),
            "--memory",
            &format!("size={}M", item.memory_mb),
            // It gives back to the server the memory that the sandbox does not use any more.
            "--balloon",
            "size=0,deflate_on_oom=on,free_page_reporting=on",
            "--vsock",
            "cid=3,socket=/vm/vsock",
            "--disk",
            &format!("path=/image,readonly=on,image_type=raw,sparse=off{slow}"),
            &format!(
                "path=/disk,image_type=raw,sparse=on{}{slow}",
                straight(&folder.join("disk"))
            ),
        ]
        .map(String::from)
        .into();
        for (n, disk) in volumes.iter().enumerate() {
            options.push(format!(
                "path=/volume{n},image_type=raw,sparse=on{}{slow}",
                straight(disk)
            ));
        }
        if landlock() {
            options.push("--landlock-rules".into());
            let rules = landlock_rules(volumes.len()).into_iter();
            options.extend(rules.map(|(path, access)| format!("path={path},access={access}")));
        }
        if let (Some((network, _)), Some(address)) = (network, saved.address) {
            let card = tap(&item.id);
            network.plug(&card, &mac(address), address, user).await?;
            options.extend([
                "--net".into(),
                format!("tap={card},mac={},id=net", mac(address)),
            ]);
        }
        self.spawn(item, &saved.image, user, &options, volumes)
            .await?;
        self.meet(item, saved, network.map(|(network, _)| network))
            .await
    }

    /// The hypervisor sees its own files, and nothing else of the server.
    pub(crate) async fn spawn(
        &self,
        item: &Wanted,
        image: &str,
        user: u32,
        options: &[String],
        volumes: &[PathBuf],
    ) -> Result<()> {
        let kvm = std::fs::metadata("/dev/kvm")
            .context("this server has no KVM")?
            .gid();
        let folder = self.folder(&item.id);
        let _ = std::fs::remove_file(folder.join(MET));
        let run_folder = folder.join(RUN);
        let _ = std::fs::remove_dir_all(&run_folder);
        std::fs::create_dir(&run_folder)?;
        std::fs::set_permissions(&run_folder, std::fs::Permissions::from_mode(0o700))?;
        std::os::unix::fs::chown(&run_folder, Some(user), Some(user))?;
        if !volumes.is_empty() {
            std::fs::write(folder.join(WITH_VOLUMES), "")?;
        }
        let start = self.dir.join("norix-guest").display().to_string();
        let at = |path: PathBuf, to: &str| format!("BindReadOnlyPaths={}:{to}", path.display());
        let mut args: Vec<String> = [
            "--quiet",
            "--collect",
            "--service-type=exec",
            &format!("--unit={}", unit(&item.id)),
            "--description=A micro-VM of Norix",
        ]
        .map(String::from)
        .into();
        for property in [
            "TemporaryFileSystem=/:ro".into(),
            at(hypervisor(), "/cloud-hypervisor"),
            at(kernel(), "/kernel"),
            at(self.dir.join("first-files"), "/first-files"),
            // `systemd-run` looks for it here too.
            format!("BindReadOnlyPaths={start}"),
            at(self.dir.join("images").join(image), "/image"),
            format!("BindPaths={}:/vm", run_folder.display()),
            format!("BindPaths={}:/disk", folder.join("disk").display()),
            "BindPaths=/dev/kvm /dev/net/tun /dev/null /dev/urandom -/dev/userfaultfd".into(),
            "DevicePolicy=strict".into(),
            "DeviceAllow=/dev/kvm rw".into(),
            "DeviceAllow=/dev/net/tun rw".into(),
            "DeviceAllow=/dev/null rw".into(),
            "DeviceAllow=/dev/urandom r".into(),
            "DeviceAllow=/dev/userfaultfd rw".into(),
            "CapabilityBoundingSet=CAP_SETUID CAP_SETGID".into(),
            "NoNewPrivileges=yes".into(),
            "RestrictAddressFamilies=AF_UNIX".into(),
            "RestrictNamespaces=yes".into(),
            "RestrictSUIDSGID=yes".into(),
            "LockPersonality=yes".into(),
            "SystemCallArchitectures=native".into(),
            "IPAddressDeny=any".into(),
            "KeyringMode=private".into(),
            "UMask=0077".into(),
            "LimitCORE=0".into(),
            // Twice: when it writes a copy of its memory, what the disk does not have yet counts here too. With less,
            // the kernel ends a micro-VM with a full memory in the middle of its copy.
            format!("MemoryMax={}M", 2 * item.memory_mb + OVERHEAD_MB),
            "MemorySwapMax=0".into(),
            format!("CPUQuota={}%", item.cpu.max(1) * 100),
            "TasksMax=256".into(),
            // The console of the guest: it can write without end.
            "LogRateLimitIntervalSec=30s".into(),
            "LogRateLimitBurst=60".into(),
            "TimeoutStopSec=5s".into(),
        ] {
            args.extend(["-p".into(), property]);
        }
        if let Some(first) = next_processor() {
            args.extend(["-p".into(), format!("CPUAffinity={first}")]);
        }
        for (n, disk) in volumes.iter().enumerate() {
            let bind = format!("BindPaths={}:/volume{n}", disk.display());
            args.extend(["-p".into(), bind]);
        }
        if folder.join(MEMORY).exists() {
            args.extend(["-p".into(), at(folder.join(MEMORY), "/memory")]);
        }
        args.extend(["--".into(), start, user.to_string()]);
        args.extend([kvm.to_string(), "/cloud-hypervisor".into()]);
        args.extend(options.iter().cloned());
        if landlock() {
            args.push("--landlock".into());
        }
        let args: Vec<&str> = args.iter().map(String::as_str).collect();
        run("systemd-run", &args, None, false).await?;
        Ok(())
    }

    /// The processors of a micro-VM start together: each one goes to its own, once.
    async fn spread(&self, id: &str) -> Result<()> {
        let args = ["show", "-p", "MainPID", "--value", &unit(id)];
        let pid: u32 = run("systemctl", &args, None, false).await?.trim().parse()?;
        let mut first = None;
        for task in std::fs::read_dir(format!("/proc/{pid}/task"))? {
            let task = task?;
            let name = std::fs::read_to_string(task.path().join("comm"))?;
            let Some(n) = name.trim().strip_prefix("vcpu") else {
                continue;
            };
            let thread: i32 = task.file_name().to_string_lossy().parse()?;
            let now = match first {
                Some(now) => now,
                None => *first.insert(first_processor(thread)?),
            };
            // SAFETY: `set` is a plain set of bits, and both calls only read or write it.
            unsafe {
                let mut set: libc::cpu_set_t = std::mem::zeroed();
                libc::CPU_SET((now + n.parse::<usize>()?) % processors(), &mut set);
                let size = std::mem::size_of_val(&set);
                if libc::sched_setaffinity(thread, size, &set) != 0 {
                    return Err(std::io::Error::last_os_error().into());
                }
            }
        }
        Ok(())
    }

    /// Waits for the guest, and tells it who it is.
    pub(crate) async fn meet(
        &self,
        item: &Wanted,
        saved: &Saved,
        network: Option<&Network>,
    ) -> Result<()> {
        let id = &item.id;
        let folder = self.folder(id);
        let limit = Instant::now() + START_TIME;
        let hello = loop {
            match ask(&folder, &Request::Hello, Duration::from_secs(5)).await {
                Ok(answer) => {
                    break answer
                        .hello
                        .context("the micro-VM does not say its version")?
                }
                Err(error) => {
                    ensure!(
                        Instant::now() < limit && self.running(id).await?,
                        "the micro-VM did not start: {error:#}"
                    );
                }
            }
            tokio::time::sleep(Duration::from_millis(5)).await;
        };
        norix_guest::agree(&hello).map_err(|error| anyhow!(error))?;
        if item.cpu > 1 && stays_in_one_processor() {
            if let Err(error) = self.spread(id).await {
                warn!(sandbox = %id, %error, "this micro-VM uses only one processor of the server");
            }
        }
        let mut identity = Identity {
            hostname: id.replace('-', "").chars().take(12).collect(),
            time: now_nanos(),
            entropy: random_hex(64)?,
            copy: saved.copy,
            ..Identity::default()
        };
        if let (Some(network), Some(address)) = (network, saved.address) {
            identity.address = address.to_string();
            identity.mac = mac(address);
            (identity.gateway, identity.prefix) = network.way_out();
        }
        let paused = self.paused(id);
        // One that goes on where it was has its volumes. The memory of a copy does not know about them.
        if saved.copy || !paused {
            identity.volumes = item.volumes.iter().map(|v| v.path.clone()).collect();
        }
        if paused {
            if saved.copy {
                self.plug_volumes(id, item.volumes.len()).await?;
            }
            // From here on its disk changes, and this memory with another disk destroys it.
            std::fs::remove_dir_all(folder.join(MEMORY))?;
            // Its disk is as it was in the copy, without writes: the next request needs them.
            ask(&folder, &Request::Thaw, ANSWER_TIME).await?;
        }
        ask(&folder, &Request::Configure(identity), ANSWER_TIME).await?;
        // From here on it is somebody, with a memory of its own.
        if saved.copy {
            let own = Saved {
                copy: false,
                ..saved.clone()
            };
            std::fs::write(folder.join("vm.json"), serde_json::to_vec(&own)?)?;
        }
        Ok(std::fs::write(folder.join(MET), "")?)
    }

    /// Once, before the first list: what the agent of before left in the middle.
    pub(crate) async fn recover(&self) {
        for id in self.all() {
            let folder = self.folder(&id);
            if !self.running(&id).await.unwrap_or(false) {
                continue;
            }
            if !folder.join(MET).exists() {
                warn!(
                    id,
                    "a micro-VM was starting when the agent stopped: it starts again"
                );
                self.halt(&id).await;
                continue;
            }
            // It was being copied or paused.
            let _ = self.thaw(&id).await;
            for old in ["run/saving", "saved", MEMORY] {
                let _ = std::fs::remove_dir_all(folder.join(old));
            }
        }
    }

    /// Why one that nobody stopped is not running any more, for a person (#802).
    pub(crate) async fn ended(&self, id: &str) -> Option<String> {
        if !self.folder(id).join(MET).exists() {
            return None;
        }
        // Since the server started.
        let args = ["-b", "-u", &unit(id), "-n", "15", "-o", "cat", "--no-pager"];
        let log = clean(
            &run("journalctl", &args, None, true)
                .await
                .unwrap_or_default(),
        );
        warn!(id, %log, "a micro-VM ended by itself");
        Some(why_it_ended(&log).into())
    }

    /// The last lines of its console.
    async fn last_words(&self, id: &str) -> String {
        let args = ["-u", &unit(id), "-n", "15", "-o", "cat", "--no-pager"];
        let text = run("journalctl", &args, None, true).await;
        clean(&text.unwrap_or_default())
    }

    /// Its programs end, and its files stay.
    pub(crate) async fn stop(&self, id: &str) -> Result<()> {
        if self.running(id).await? {
            let folder = self.folder(id);
            let answers = ask(&folder, &Request::Hello, STOP_TIME).await.is_ok();
            // It does not answer this one: it ends.
            let _ = ask(&folder, &Request::PowerOff, STOP_TIME).await;
            let limit = Instant::now() + if answers { WRITE_TIME } else { STOP_TIME };
            while Instant::now() < limit && self.running(id).await? {
                tokio::time::sleep(Duration::from_millis(20)).await;
            }
            if self.running(id).await? {
                warn!(
                    id,
                    "a micro-VM did not end, and what it had not written is lost"
                );
            }
        }
        self.halt(id).await;
        ensure!(!self.running(id).await?, "the micro-VM does not stop");
        // Of one that was paused.
        let _ = std::fs::remove_dir_all(self.folder(id).join(MEMORY));
        Ok(())
    }

    /// What its files take in the node.
    pub(crate) fn disk(&self, id: &str) -> u64 {
        std::fs::metadata(self.folder(id).join("disk")).map_or(0, |file| file.blocks() * 512)
    }

    /// What the hypervisor left in its folder, where it can write without end.
    pub(crate) fn left(&self, id: &str) -> u64 {
        crate::vm_copies::size_of_all(&self.folder(id).join(RUN))
    }

    /// At once.
    pub(crate) async fn halt(&self, id: &str) {
        let _ = std::fs::remove_file(self.folder(id).join(MET));
        let _ = run("systemctl", &["kill", "-s", "KILL", &unit(id)], None, true).await;
        let _ = run("systemctl", &["stop", &unit(id)], None, true).await;
        let _ = run("ip", &["link", "delete", &tap(id)], None, true).await;
        self.tokens.lock().await.remove(id);
    }

    pub(crate) async fn remove(&self, id: &str) -> Result<()> {
        // Its own disk goes away, but not its volumes: what it wrote there a moment ago has to be in them.
        if self.folder(id).join(WITH_VOLUMES).exists() && self.running(id).await? {
            let written = ask(&self.folder(id), &Request::Freeze, WRITE_TIME).await;
            if let Err(error) = written {
                warn!(%error, id, "the last seconds of a volume can be lost");
            }
        }
        self.halt(id).await;
        ensure!(!self.running(id).await?, "the micro-VM does not stop");
        match std::fs::remove_dir_all(self.folder(id)) {
            Err(error) if error.kind() != std::io::ErrorKind::NotFound => Err(error.into()),
            _ => Ok(()),
        }
    }

    /// Gives the token of its identity (#491) to a sandbox when it is a new one.
    pub(crate) async fn give_token(&self, id: &str, file: &Path) -> Result<()> {
        let changed = std::fs::metadata(file)?.modified()?;
        if self.tokens.lock().await.get(id) == Some(&changed) {
            return Ok(());
        }
        let text = std::fs::read_to_string(file)?;
        let request = Request::Token { text };
        ask(&self.folder(id), &request, Duration::from_secs(10)).await?;
        self.tokens.lock().await.insert(id.into(), changed);
        Ok(())
    }

    /// Removes the disks of images that nobody needs.
    pub(crate) async fn clean(&self) {
        let _one = self.images.lock().await;
        let copies = std::fs::read_dir(self.dir.join(SNAPSHOTS));
        let copies = copies.into_iter().flatten().flatten();
        let folders = self.all().into_iter().map(|id| self.folder(&id));
        let used: Vec<String> = folders
            .chain(copies.map(|entry| entry.path()))
            .filter_map(|folder| std::fs::read(folder.join("vm.json")).ok())
            .filter_map(|text| Some(serde_json::from_slice::<Saved>(&text).ok()?.image))
            .collect();
        let images = std::fs::read_dir(self.dir.join("images"));
        for entry in images.into_iter().flatten().flatten() {
            let old = entry
                .metadata()
                .and_then(|file| file.modified())
                .is_ok_and(|time| time.elapsed().is_ok_and(|age| age > IMAGE_STAYS));
            if old && !used.iter().any(|name| entry.file_name() == name.as_str()) {
                info!(file = ?entry.file_name(), "removing the disk of an image that no micro-VM needs");
                let _ = std::fs::remove_file(entry.path());
            }
        }
    }

    /// The variables, the folder and the user come from the image, as in a container.
    fn program(&self, id: &str, program: &mut Program) -> Result<()> {
        let config = self.saved(id)?.config;
        let mut env: BTreeMap<String, String> = config
            .env
            .unwrap_or_default()
            .iter()
            .filter_map(|text| text.split_once('='))
            .map(|(name, value)| (name.into(), value.into()))
            .collect();
        let path = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin";
        env.entry("PATH".into()).or_insert(path.into());
        env.append(&mut program.env);
        program.env = env;
        if program.cwd.is_empty() {
            program.cwd = config.working_dir;
        }
        program.user = config.user;
        Ok(())
    }

    /// The ones that go on without this agent.
    pub(crate) async fn programs(&self, id: &str) -> Result<Vec<Status>> {
        let list = ask(&self.folder(id), &Request::List, Duration::from_secs(10)).await?;
        Ok(list.programs)
    }

    pub(crate) async fn signal(&self, id: &str, program: &str, signal: i32) -> Result<()> {
        let request = Request::Signal {
            id: program.into(),
            signal,
        };
        ask(&self.folder(id), &request, Duration::from_secs(10)).await?;
        Ok(())
    }

    /// Runs a program until it ends, or until nobody wants it. The other side of `exec` in the channel. With
    /// `again` it is running already. `stop` says that it passed its time, or that nobody waits for it.
    pub(crate) async fn exec(
        &self,
        id: &str,
        mut program: Program,
        again: bool,
        mut keys: mpsc::UnboundedReceiver<Input>,
        stop: impl std::future::Future<Output = bool>,
        output: &Sink<'_>,
    ) -> Result<Outcome> {
        let (mark, keep, terminal) = (program.id.clone(), program.keep, program.terminal);
        let mut request = if again {
            Request::Attach {
                id: mark.clone(),
                seen: 0,
            }
        } else {
            self.program(id, &mut program)?;
            Request::Run(program)
        };
        let folder = self.folder(id);
        let work = async {
            let mut seen = 0;
            loop {
                let call = Call::start(&folder, &request).await?;
                let (mut read, mut write) = (call.read, call.write);
                let show = async {
                    loop {
                        match receive(&mut read).await {
                            Ok((kind @ (DATA | ERRORS), part)) => {
                                // It would count nothing, and never end.
                                ensure!(!part.is_empty(), "the micro-VM sends nothing");
                                let to = if kind == DATA { STDOUT } else { STDERR };
                                output.data(to, &part).await?;
                                seen += part.len() as u64;
                            }
                            Ok((JSON, body)) => return Ok(Some(answer(&body)?.code)),
                            Ok(_) => bail!("the micro-VM answers something else"),
                            Err(_) => return Ok(None),
                        }
                    }
                };
                let listen = async {
                    while let Some(event) = keys.recv().await {
                        let done = match event {
                            Input::Data(bytes) => {
                                let done = send(&mut write, DATA, &bytes).await;
                                output.took(bytes.len() + COST).await;
                                done
                            }
                            Input::End => send(&mut write, END, b"").await,
                            Input::Size(rows, columns) if terminal => {
                                output.resized(rows, columns);
                                let size = Size { rows, columns };
                                send(&mut write, JSON, &serde_json::to_vec(&size)?).await
                            }
                            Input::Size(..) => Ok(()),
                        };
                        if done.is_err() {
                            // `show` sees the end too, and it knows the result.
                            std::future::pending::<()>().await;
                        }
                    }
                    anyhow::Ok(())
                };
                let code = tokio::select! {
                    done = show => done?,
                    done = listen => {
                        done?;
                        return Ok(Outcome::cut(false)); // Nobody wants it any more.
                    }
                };
                if let Some(code) = code {
                    return Ok(Outcome::code(code.into()));
                }
                // The connection was cut. One that stays goes on inside, if the micro-VM is still there.
                if !keep || !self.wait_until_back(id).await {
                    return Ok(Outcome::code(137));
                }
                tokio::time::sleep(Duration::from_millis(200)).await;
                request = Request::Attach {
                    id: mark.clone(),
                    seen,
                };
            }
        };
        let cut = tokio::select! {
            done = work => return done,
            timed_out = stop => timed_out,
        };
        // The guest ends the others when their connection closes.
        if keep {
            let _ = self.signal(id, &mark, 9).await;
        }
        Ok(Outcome::cut(cut))
    }

    /// Whether a micro-VM whose connections ended still answers.
    async fn wait_until_back(&self, id: &str) -> bool {
        loop {
            if !self.running(id).await.unwrap_or(true) {
                if !self.paused(id) {
                    return false;
                }
                tokio::time::sleep(Duration::from_secs(1)).await;
                continue;
            }
            let hello = ask(&self.folder(id), &Request::Hello, Duration::from_secs(5)).await;
            if hello.is_ok() {
                return true;
            }
            tokio::time::sleep(Duration::from_millis(200)).await;
        }
    }
}

/// The console of a guest, in one line.
fn clean(text: &str) -> String {
    text.lines()
        .map(|line| line.chars().filter(|c| !c.is_control()).take(200).collect())
        .collect::<Vec<String>>()
        .join(" | ")
}

/// Its own programs can write in the console, so this is only to explain it.
fn why_it_ended(log: &str) -> &'static str {
    if log.contains("result 'oom-kill'") {
        "its micro-VM used more memory than it can, and it starts again"
    } else if log.contains("norix-vm-") {
        "its micro-VM ended by itself, and it starts again"
    } else {
        "the server started again, and the sandbox too"
    }
}

/// The files of a container that never ran, in a disk.
async fn make_disk(container: &str, work: &Path) -> Result<()> {
    let (tar, files, disk) = (work.join("tar"), work.join("files"), work.join("disk"));
    let (tar, files, disk) = (
        tar.to_string_lossy(),
        files.to_string_lossy(),
        disk.to_string_lossy(),
    );
    let long = Duration::from_secs(900);
    crate::sandbox::engine(&["export", "-o", &tar, container], long).await?;
    let all = "--xattrs-include=*";
    let args = [
        "-C",
        &files,
        "-xpf",
        &tar,
        "--numeric-owner",
        "--xattrs",
        all,
    ];
    command("tar", &args, long).await?;
    std::fs::remove_file(&*tar)?;
    let used = command("du", &["-sk", "--apparent-size", &files], long).await?;
    let used: u64 = used.split_whitespace().next().unwrap_or("0").parse()?;
    let count = command("find", &[&files, "-printf", "."], long)
        .await?
        .len() as u64;
    // Only to read: it needs room for the files and nothing more. Small files take a block each.
    let size = used * 11 / 10 + count * 4 + (32 << 10);
    std::fs::File::create(&*disk)?.set_len(size << 10)?;
    let nodes = (count + 1024).to_string();
    let args = [
        "-q",
        "-F",
        "-m",
        "0",
        "-O",
        "^has_journal",
        "-N",
        &nodes,
        "-E",
        "root_owner=0:0",
        "-d",
        &files,
        &disk,
    ];
    command("mkfs.ext4", &args, long).await?;
    // All of the micro-VMs read it, each one with its own user.
    std::fs::set_permissions(&*disk, std::fs::Permissions::from_mode(0o444))?;
    Ok(())
}

pub(crate) async fn command(bin: &str, args: &[&str], limit: Duration) -> Result<String> {
    let mut command = tokio::process::Command::new(bin);
    command.args(args).stdin(std::process::Stdio::null());
    let output = timeout(limit, command.kill_on_drop(true).output())
        .await
        .with_context(|| format!("{bin} does not end"))?
        .with_context(|| format!("{bin} is not installed on this node"))?;
    if !output.status.success() {
        let text = String::from_utf8_lossy(&output.stderr);
        bail!("{bin}: {}", text.trim().lines().last().unwrap_or("failed"));
    }
    Ok(String::from_utf8_lossy(&output.stdout).into_owned())
}

pub(crate) type Shared = Arc<Vms>;

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_inside_of_amazon_they_stay_in_one_processor() {
        let inside = "flags : fpu hypervisor lahf_lm";
        assert!(virtual_of_amazon("Amazon EC2\n", inside));
        assert!(!virtual_of_amazon("Amazon EC2\n", "flags : fpu lahf_lm"));
        assert!(!virtual_of_amazon("Microsoft Corporation\n", inside));
    }

    #[test]
    fn names_of_a_micro_vm() {
        let id = "a1b2c3d4-e5f6-7890-abcd-ef1234567890";
        assert_eq!(tap(id), "nxva1b2c3d4e5f6");
        assert!(tap(id).len() <= 15);
        assert_eq!(mac(Ipv4Addr::new(10, 213, 1, 9)), "02:4e:0a:d5:01:09");
        assert_eq!(version_of("cloud-hypervisor v55.0"), Some(55));
        assert_eq!(version_of("cloud-hypervisor v54.2-dirty"), Some(54));
        assert_eq!(version_of("something"), None);
    }

    #[tokio::test]
    async fn a_link_to_the_socket_of_another_sandbox_goes_nowhere() {
        let all = std::env::temp_dir().join(format!("norix-sockets-{}", std::process::id()));
        let (one, other) = (all.join("one"), all.join("other"));
        for folder in [&one, &other] {
            std::fs::create_dir_all(folder.join(RUN)).unwrap();
        }
        let listen = tokio::net::UnixListener::bind(other.join(RUN).join("vsock")).unwrap();
        std::os::unix::fs::symlink("../../other/run/vsock", one.join(RUN).join("vsock")).unwrap();
        assert!(socket(&one, "vsock").is_err());
        let missing = socket(&one, "nothing").unwrap_err();
        assert_eq!(
            format!("{missing:#}"),
            "the micro-VM does not answer: it is starting, or it ended"
        );
        let short = Duration::from_millis(200);
        assert!(ask(&one, &Request::Hello, short).await.is_err());
        assert!(timeout(short, listen.accept()).await.is_err());
        // Its own one works, by the path of the file that is open.
        let (_open, path) = socket(&other, "vsock").unwrap();
        let (gone, came) = tokio::join!(UnixStream::connect(path), listen.accept());
        assert!(gone.is_ok() && came.is_ok());
        std::fs::remove_dir_all(all).unwrap();
    }

    #[tokio::test]
    async fn a_slow_micro_vm_still_answers() {
        let folder = std::env::temp_dir().join(format!("norix-slow-{}", std::process::id()));
        std::fs::create_dir_all(folder.join(RUN)).unwrap();
        let listen = tokio::net::UnixListener::bind(folder.join(RUN).join("vsock")).unwrap();
        let guest = async {
            let (mut socket, _) = listen.accept().await.unwrap();
            tokio::time::sleep(Duration::from_secs(7)).await;
            socket.write_all(b"OK 1\n").await.unwrap();
            socket
        };
        let (call, _socket) = tokio::join!(Call::start(&folder, &Request::Hello), guest);
        assert!(call.is_ok());
        std::fs::remove_dir_all(folder).unwrap();
    }

    #[test]
    fn a_disk_goes_straight_when_its_file_system_can() {
        assert_eq!(straight(Path::new("/proc/self/status")), "");
        let disk = std::env::temp_dir().join(format!("norix-disk-{}", std::process::id()));
        std::fs::write(&disk, [0; 4096]).unwrap();
        assert!(["", ",direct=on"].contains(&straight(&disk)));
        std::fs::remove_file(&disk).unwrap();
    }

    #[test]
    fn why_a_micro_vm_ended() {
        let killed = clean("hello\nnorix-vm-a.service: Main process exited, code=killed\n");
        assert!(why_it_ended(&killed).contains("by itself"));
        let memory = clean("norix-vm-a.service: Failed with result 'oom-kill'.");
        assert!(why_it_ended(&memory).contains("memory"));
        assert!(why_it_ended(&clean("-- No entries --")).contains("the server"));
    }

    #[test]
    fn a_server_without_landlock_says_it() {
        assert_eq!(no_landlock(3), None);
        assert_eq!(no_landlock(7), None);
        assert!(no_landlock(0).is_some_and(|text| text.contains("does not have Landlock")));
        assert!(no_landlock(2).is_some_and(|text| text.contains("version 2")));
        let rules = landlock_rules(1);
        assert_eq!(rules.last(), Some(&("/volume0".to_string(), "rw")));
        assert!(!rules.iter().any(|(path, _)| path == "/"));
    }

    #[test]
    fn the_first_files_are_what_cpio_reads() {
        let archive = first_files(b"#!program");
        assert_eq!(archive.len() % 4, 0);
        let text = String::from_utf8_lossy(&archive);
        assert!(text.starts_with("070701"));
        assert!(text.contains("init\0") && text.contains("TRAILER!!!\0"));
        // The size of the first file is the seventh number.
        assert_eq!(&text[6 + 6 * 8..6 + 7 * 8], "00000009");
    }

    #[tokio::test]
    async fn an_answer_of_a_guest_is_only_data() {
        assert!(receive(&mut &[DATA, 0xff, 0xff, 0xff, 0xff][..])
            .await
            .is_err());
        assert!(receive(&mut &[DATA, 0, 0, 0, 9, 1][..]).await.is_err());
        assert!(answer(b"7").is_err());
        let long = Answer {
            error: format!("\x1b[31m{}", "x".repeat(9000)),
            ..Answer::default()
        };
        let error = answer(&serde_json::to_vec(&long).unwrap()).unwrap_err();
        let text = error.to_string();
        assert!(text.len() <= 300 && !text.contains('\x1b'));
    }
}
