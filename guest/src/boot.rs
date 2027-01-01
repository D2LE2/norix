//! The system around the programs: its files, its network and its clock.
//!
//! The hypervisor gives two disks. The first one is the image, only to read, and many micro-VMs use the same
//! file. The second one has what this sandbox changed. This program and its first file system come from the
//! agent and are not in the image, so an image cannot replace them.

use std::fs::{self, File, OpenOptions};
use std::io::{self, Read, Write};
use std::net::Ipv4Addr;
use std::os::fd::{AsRawFd, FromRawFd, OwnedFd};
use std::os::unix::fs::{symlink, FileExt, OpenOptionsExt, PermissionsExt};
use std::os::unix::net::UnixStream;
use std::path::Path;
use std::sync::OnceLock;
use std::time::Duration;

use norix_guest::{Identity, PORT};

use crate::programs::{c_string, Confine, CONFINE};

/// The disk of the sandbox, to freeze it.
static DISK: OnceLock<File> = OnceLock::new();
/// What the programs read as the id of this start of the kernel. A copy of the memory has the same kernel.
static BOOT_ID: OnceLock<File> = OnceLock::new();
/// All the devices. The programs have a /dev with a few.
static DEVICES: OnceLock<File> = OnceLock::new();
/// The random numbers of the kernel. The programs have another /dev.
static RANDOM: OnceLock<File> = OnceLock::new();

const MOST_PROGRAMS: &str = "512";

fn check(result: libc::c_int) -> io::Result<libc::c_int> {
    match result {
        -1 => Err(io::Error::last_os_error()),
        other => Ok(other),
    }
}

fn mount(what: &str, at: &str, kind: &str, flags: libc::c_ulong, data: &str) -> io::Result<()> {
    let (from, to, kind, data) = (
        c_string(what)?,
        c_string(at)?,
        c_string(kind)?,
        c_string(data)?,
    );
    let done = unsafe {
        libc::mount(
            from.as_ptr(),
            to.as_ptr(),
            kind.as_ptr(),
            flags,
            data.as_ptr().cast(),
        )
    };
    check(done)
        .map(drop)
        .map_err(|error| io::Error::new(error.kind(), format!("mount {what} at {at}: {error}")))
}

/// The same files in another place, only to read.
fn read_only(path: &str) -> io::Result<()> {
    if !Path::new(path).exists() {
        return Ok(());
    }
    mount(path, path, "", libc::MS_BIND, "")?;
    read_only_here(path)
}

fn read_only_here(path: &str) -> io::Result<()> {
    let flags = libc::MS_BIND | libc::MS_REMOUNT | libc::MS_RDONLY;
    mount(
        path,
        path,
        "",
        flags | libc::MS_NOSUID | libc::MS_NOEXEC,
        "",
    )
}

const SAFE: libc::c_ulong = libc::MS_NOSUID | libc::MS_NOEXEC | libc::MS_NODEV;

/// What a disk needs until the kernel has it.
fn wait_for(path: &str) -> io::Result<()> {
    for _ in 0..2000 {
        // Its name is there a moment before the disk is.
        if File::open(path).is_ok() {
            return Ok(());
        }
        std::thread::sleep(Duration::from_millis(1));
    }
    Err(io::Error::new(
        io::ErrorKind::NotFound,
        format!("{path} is not there"),
    ))
}

pub fn start() -> io::Result<Listener> {
    for dir in ["/dev", "/proc", "/sys", "/image", "/disk", "/new"] {
        fs::create_dir_all(dir)?;
    }
    mount("dev", "/dev", "devtmpfs", libc::MS_NOSUID, "")?;
    mount("proc", "/proc", "proc", SAFE, "")?;
    wait_for("/dev/vda")?;
    wait_for("/dev/vdb")?;
    mount("/dev/vda", "/image", "ext4", libc::MS_RDONLY, "")?;
    // `discard`: what it deletes is free again on the server.
    mount("/dev/vdb", "/disk", "ext4", libc::MS_NOATIME, "discard")?;
    for dir in ["/disk/changes", "/disk/work"] {
        fs::create_dir_all(dir)?;
    }
    let layers = "lowerdir=/image,upperdir=/disk/changes,workdir=/disk/work";
    mount("overlay", "/new", "overlay", libc::MS_NOATIME, layers)?;
    let _ = DISK.set(File::open("/disk")?);
    let _ = DEVICES.set(File::open("/dev")?);
    let _ = RANDOM.set(OpenOptions::new().write(true).open("/dev/random")?);

    mount("cgroup", "/sys", "cgroup2", SAFE, "")?;
    fs::write("/sys/cgroup.subtree_control", "+pids")?;
    fs::create_dir_all("/sys/programs")?;
    fs::write("/sys/programs/pids.max", MOST_PROGRAMS)?;
    let write = |name| OpenOptions::new().write(true).open(name);
    let _ = CONFINE.set(Confine {
        cgroup: write("/sys/programs/cgroup.procs")?,
        events: File::open("/sys/programs/cgroup.events")?,
        kill: write("/sys/programs/cgroup.kill")?,
    });

    for (name, value) in [
        // With one of its own, a program is root of a part of the kernel that it does not need.
        ("user/max_user_namespaces", "0"),
        ("kernel/dmesg_restrict", "1"),
        ("kernel/kptr_restrict", "2"),
        ("kernel/unprivileged_bpf_disabled", "1"),
        ("vm/panic_on_oom", "0"),
        // Without them, what a program wrote waits 30 seconds, and is lost if the server stops.
        ("vm/dirty_expire_centisecs", "300"),
        ("vm/dirty_writeback_centisecs", "100"),
    ] {
        let _ = fs::write(format!("/proc/sys/{name}"), value);
    }

    fs::create_dir_all("/own")?;
    mount("own", "/own", "tmpfs", SAFE, "mode=755,size=1m")?;
    fs::create_dir("/own/shown")?;
    let _ = OWN.set(File::open("/own/shown")?);

    for dir in ["/new/dev", "/new/proc", "/new/sys", "/new/tmp", "/new/etc"] {
        fs::create_dir_all(dir)?;
    }
    mount("proc", "/new/proc", "proc", SAFE, "")?;
    mount("sys", "/new/sys", "sysfs", SAFE | libc::MS_RDONLY, "")?;
    mount(
        "dev",
        "/new/dev",
        "tmpfs",
        libc::MS_NOSUID,
        "mode=755,size=64k",
    )?;
    for name in ["null", "zero", "full", "random", "urandom", "tty"] {
        let path = format!("/new/dev/{name}");
        File::create(&path)?;
        mount(&format!("/dev/{name}"), &path, "", libc::MS_BIND, "")?;
    }
    fs::create_dir_all("/new/dev/pts")?;
    fs::create_dir_all("/new/dev/shm")?;
    let terminals = "newinstance,ptmxmode=0666,mode=0620,gid=5";
    let flags = libc::MS_NOSUID | libc::MS_NOEXEC;
    mount("devpts", "/new/dev/pts", "devpts", flags, terminals)?;
    mount("shm", "/new/dev/shm", "tmpfs", SAFE, "mode=1777")?;
    for (to, name) in [
        ("pts/ptmx", "ptmx"),
        ("/proc/self/fd", "fd"),
        ("/proc/self/fd/0", "stdin"),
        ("/proc/self/fd/1", "stdout"),
        ("/proc/self/fd/2", "stderr"),
    ] {
        symlink(to, format!("/new/dev/{name}"))?;
    }
    // Not `kcore`: it asks for a power that no program has, and that is a clear answer.
    for name in ["keys", "timer_list"] {
        let path = format!("/new/proc/{name}");
        if Path::new(&path).exists() {
            mount("/dev/null", &path, "", libc::MS_BIND, "")?;
        }
    }
    fs::write("/own/boot-id", fs::read(BOOT_ID_FILE)?)?;
    let _ = BOOT_ID.set(OpenOptions::new().write(true).open("/own/boot-id")?);
    for name in ["sys", "sysrq-trigger", "irq", "bus", "fs"] {
        read_only(&format!("/new/proc/{name}"))?;
    }

    let shown = format!("/new{BOOT_ID_FILE}");
    mount("/own/boot-id", &shown, "", libc::MS_BIND, "")?;
    read_only_here(&shown)?;

    std::env::set_current_dir("/new")?;
    mount(".", "/", "", libc::MS_MOVE, "")?;
    unsafe { check(libc::chroot(c".".as_ptr()))? };
    std::env::set_current_dir("/")?;
    // The programs can only read it.
    let _ = fs::create_dir_all(SHOWN);
    mount(&own("")?, SHOWN, "", libc::MS_BIND, "")?;
    read_only_here(SHOWN)?;
    bring_up("lo")?;
    Listener::new()
}

const BOOT_ID_FILE: &str = "/proc/sys/kernel/random/boot_id";
/// Where the programs see the files that Norix gives them.
const SHOWN: &str = "/var/run/norix";
/// The same files, where this program can write. They are in memory and never on the disk: a copy of the disk
/// must not have them.
static OWN: OnceLock<File> = OnceLock::new();

fn own(path: &str) -> io::Result<String> {
    let file = OWN.get().ok_or(io::ErrorKind::NotFound)?;
    Ok(format!("/proc/self/fd/{}/{path}", file.as_raw_fd()))
}

pub fn write_token(token: &str) -> io::Result<()> {
    let dir = own("identity")?;
    fs::create_dir_all(&dir)?;
    if token.is_empty() {
        let _ = fs::remove_file(format!("{dir}/token"));
        return Ok(());
    }
    // A program that reads it sees the old one or the new one.
    write_new(&format!("{dir}/new"), token)?;
    fs::rename(format!("{dir}/new"), format!("{dir}/token"))
}

/// Also when it is another one already: a restored micro-VM has the identity of the one that was saved.
pub fn configure(identity: &Identity) -> io::Result<()> {
    if identity.time > 0 {
        let time = libc::timespec {
            tv_sec: (identity.time / 1_000_000_000) as _,
            tv_nsec: (identity.time % 1_000_000_000) as _,
        };
        unsafe { check(libc::clock_settime(libc::CLOCK_REALTIME, &time))? };
    }
    if !identity.entropy.is_empty() {
        stir(&identity.entropy)?;
    }
    if identity.copy {
        forget_the_other_one()?;
    }
    if !identity.hostname.is_empty() {
        let name = &identity.hostname;
        unsafe { check(libc::sethostname(name.as_ptr().cast(), name.len()))? };
        write_new("/etc/hostname", &format!("{name}\n"))?;
        let own = match identity.address.as_str() {
            "" => "127.0.0.1",
            address => address,
        };
        write_new(
            "/etc/hosts",
            &format!("127.0.0.1\tlocalhost\n{own}\t{name}\n"),
        )?;
    }
    if !identity.address.is_empty() {
        let wrong = |_| io::Error::new(io::ErrorKind::InvalidInput, "a wrong address");
        let address: Ipv4Addr = identity.address.parse().map_err(wrong)?;
        let gateway: Ipv4Addr = identity.gateway.parse().map_err(wrong)?;
        set_address(address, identity.prefix.min(32), gateway, &identity.mac)?;
        write_new("/etc/resolv.conf", &format!("nameserver {gateway}\n"))?;
    }
    for (letter, path) in ('c'..='z').zip(&identity.volumes) {
        attach(letter, path)?;
    }
    Ok(())
}

fn attach(letter: char, path: &str) -> io::Result<()> {
    let devices = DEVICES.get().ok_or(io::ErrorKind::NotFound)?.as_raw_fd();
    let device = format!("/proc/self/fd/{devices}/vd{letter}");
    wait_for(&device)?;
    fs::create_dir_all(path)?;
    let flags = libc::MS_NOSUID | libc::MS_NODEV | libc::MS_NOATIME;
    mount(&device, path, "ext4", flags, "discard")?;
    // The programs of an image can be of any user.
    fs::set_permissions(path, fs::Permissions::from_mode(0o777))
}

/// After `stir`, so the new numbers are not the ones of another copy.
fn forget_the_other_one() -> io::Result<()> {
    let mut bytes = [0u8; 32];
    File::open("/dev/urandom")?.read_exact(&mut bytes)?;
    let hex = |bytes: &[u8]| -> String { bytes.iter().map(|b| format!("{b:02x}")).collect() };
    if Path::new("/etc/machine-id").exists() {
        write_new("/etc/machine-id", &format!("{}\n", hex(&bytes[..16])))?;
    }
    if let Some(file) = BOOT_ID.get() {
        let id = hex(&bytes[16..]);
        let parts = [&id[..8], &id[8..12], &id[12..16], &id[16..20], &id[20..]];
        file.write_at(format!("{}\n", parts.join("-")).as_bytes(), 0)?;
    }
    // A server of SSH makes new ones.
    for entry in fs::read_dir("/etc/ssh").into_iter().flatten().flatten() {
        if entry.file_name().to_string_lossy().starts_with("ssh_host_") {
            let _ = fs::remove_file(entry.path());
        }
    }
    write_token("")
}

/// The image can have a link there, to a place that does not exist.
fn write_new(path: &str, text: &str) -> io::Result<()> {
    let _ = fs::remove_file(path);
    OpenOptions::new()
        .write(true)
        .create_new(true)
        .mode(0o644)
        .open(path)?
        .write_all(text.as_bytes())
}

/// The kernel mixes it with what it has, and forgets what it had prepared: a copy of this micro-VM gives other
/// numbers.
fn stir(entropy: &str) -> io::Result<()> {
    const RNDADDENTROPY: u32 = 0x4008_5203;
    const RNDRESEEDCRNG: u32 = 0x5207;
    #[repr(C)]
    struct Pool {
        bits: libc::c_int,
        size: libc::c_int,
        bytes: [u8; 64],
    }
    let mut pool = Pool {
        bits: 0,
        size: 0,
        bytes: [0; 64],
    };
    let (digits, _) = entropy.as_bytes().as_chunks::<2>();
    for (byte, digits) in pool.bytes.iter_mut().zip(digits) {
        let digits = std::str::from_utf8(digits).unwrap_or("x");
        *byte = u8::from_str_radix(digits, 16)
            .map_err(|_| io::Error::new(io::ErrorKind::InvalidInput, "wrong random numbers"))?;
        pool.size += 1;
        pool.bits += 8;
    }
    let random = RANDOM.get().ok_or(io::ErrorKind::NotFound)?.as_raw_fd();
    unsafe {
        check(libc::ioctl(random, RNDADDENTROPY as _, &pool))?;
        check(libc::ioctl(random, RNDRESEEDCRNG as _))?;
    }
    Ok(())
}

fn control() -> io::Result<OwnedFd> {
    let kind = libc::SOCK_DGRAM | libc::SOCK_CLOEXEC;
    let socket = unsafe { check(libc::socket(libc::AF_INET, kind, 0))? };
    Ok(unsafe { OwnedFd::from_raw_fd(socket) })
}

fn request(name: &str) -> libc::ifreq {
    let mut request: libc::ifreq = unsafe { std::mem::zeroed() };
    for (to, from) in request.ifr_name.iter_mut().zip(name.bytes().take(15)) {
        *to = from as _;
    }
    request
}

fn internet(address: Ipv4Addr) -> libc::sockaddr {
    let address = libc::sockaddr_in {
        sin_family: libc::AF_INET as _,
        sin_port: 0,
        sin_addr: libc::in_addr {
            s_addr: u32::from(address).to_be(),
        },
        sin_zero: [0; 8],
    };
    unsafe { std::mem::transmute(address) }
}

fn bring_up(name: &str) -> io::Result<()> {
    let (socket, mut request) = (control()?, request(name));
    request.ifr_ifru.ifru_flags = (libc::IFF_UP | libc::IFF_RUNNING) as _;
    unsafe {
        check(libc::ioctl(
            socket.as_raw_fd(),
            libc::SIOCSIFFLAGS as _,
            &request,
        ))?
    };
    Ok(())
}

/// The only network card that is not `lo`. After a restore it can be a new one, with another name.
fn card() -> io::Result<String> {
    for _ in 0..1000 {
        for entry in fs::read_dir("/sys/class/net")?.flatten() {
            let name = entry.file_name().to_string_lossy().into_owned();
            if name.starts_with("eth") || name.starts_with("en") {
                return Ok(name);
            }
        }
        std::thread::sleep(Duration::from_millis(2));
    }
    Err(io::Error::new(
        io::ErrorKind::NotFound,
        "the network card is not there",
    ))
}

/// The card only knows the one that it had when the memory was copied. The kernel uses this one, and the node
/// takes nothing with another.
fn set_mac(name: &str, mac: &str) -> io::Result<()> {
    let wrong = || io::Error::new(io::ErrorKind::InvalidInput, "a wrong address of a card");
    let mut bytes = [0u8; 6];
    let mut parts = mac.split(':');
    for byte in &mut bytes {
        let part = parts.next().ok_or_else(wrong)?;
        *byte = u8::from_str_radix(part, 16).map_err(|_| wrong())?;
    }
    let socket = control()?;
    let mut request = request(name);
    unsafe {
        // Its flags without IFF_UP: it cannot change while it is up. Its address and its routes go too.
        request.ifr_ifru.ifru_flags = 0;
        check(libc::ioctl(
            socket.as_raw_fd(),
            libc::SIOCSIFFLAGS as _,
            &request,
        ))?;
        let mut address: libc::sockaddr = std::mem::zeroed();
        address.sa_family = libc::ARPHRD_ETHER;
        for (to, from) in address.sa_data.iter_mut().zip(bytes) {
            *to = from as _;
        }
        request.ifr_ifru.ifru_hwaddr = address;
        check(libc::ioctl(
            socket.as_raw_fd(),
            libc::SIOCSIFHWADDR as _,
            &request,
        ))?;
    }
    Ok(())
}

fn set_address(address: Ipv4Addr, prefix: u8, gateway: Ipv4Addr, mac: &str) -> io::Result<()> {
    let name = card()?;
    let socket = control()?;
    let set = |what, value| -> io::Result<()> {
        let mut request = request(&name);
        request.ifr_ifru.ifru_addr = internet(value);
        unsafe { check(libc::ioctl(socket.as_raw_fd(), what, &request))? };
        Ok(())
    };
    if !mac.is_empty() {
        set_mac(&name, mac)?;
    }
    let mask = u32::MAX.checked_shl(32 - prefix as u32).unwrap_or(0);
    set(libc::SIOCSIFADDR as _, address)?;
    set(libc::SIOCSIFNETMASK as _, Ipv4Addr::from(mask))?;
    bring_up(&name)?;
    let mut route: libc::rtentry = unsafe { std::mem::zeroed() };
    route.rt_dst = internet(Ipv4Addr::UNSPECIFIED);
    route.rt_genmask = internet(Ipv4Addr::UNSPECIFIED);
    route.rt_gateway = internet(gateway);
    route.rt_flags = libc::RTF_UP | libc::RTF_GATEWAY;
    match unsafe {
        check(libc::ioctl(
            socket.as_raw_fd(),
            libc::SIOCADDRT as _,
            &route,
        ))
    } {
        Err(error) if error.kind() != io::ErrorKind::AlreadyExists => Err(error),
        _ => Ok(()),
    }
}

pub fn freeze(on: bool) -> io::Result<()> {
    // A thaw waits for a freeze that is slow. If not, the disk would freeze after it, for ever.
    static ONE: std::sync::Mutex<()> = std::sync::Mutex::new(());
    let _one = ONE.lock().unwrap_or_else(|broken| broken.into_inner());
    const FIFREEZE: u32 = 0xc004_5877;
    const FITHAW: u32 = 0xc004_5878;
    let disk = DISK.get().ok_or(io::ErrorKind::NotFound)?.as_raw_fd();
    let what = if on { FIFREEZE } else { FITHAW };
    if on {
        unsafe { libc::sync() }; // Also the volumes, which do not freeze.
    }
    match unsafe { check(libc::ioctl(disk, what as _, 0)) } {
        // It was like that already.
        Err(error) if matches!(error.raw_os_error(), Some(libc::EBUSY | libc::EINVAL)) => Ok(()),
        other => other.map(drop),
    }
}

/// They have a moment to end well, as in a container that stops.
pub fn end_programs() {
    unsafe { libc::kill(-1, libc::SIGTERM) };
    let Some(confine) = CONFINE.get() else { return };
    for _ in 0..200 {
        let mut text = [0; 64];
        let size = confine.events.read_at(&mut text, 0).unwrap_or(0);
        if String::from_utf8_lossy(&text[..size]).contains("populated 0") {
            return;
        }
        std::thread::sleep(Duration::from_millis(10));
    }
    let _ = (&confine.kill).write_all(b"1");
}

pub fn power_off() -> ! {
    unsafe {
        libc::sync();
        libc::reboot(libc::RB_POWER_OFF);
    }
    loop {
        std::thread::sleep(Duration::from_secs(1));
    }
}

/// `std` does not know vsock.
pub struct Listener(OwnedFd);

const HOST: u32 = 2;

impl Listener {
    fn new() -> io::Result<Self> {
        let mut address: libc::sockaddr_vm = unsafe { std::mem::zeroed() };
        address.svm_family = libc::AF_VSOCK as _;
        address.svm_cid = libc::VMADDR_CID_ANY;
        address.svm_port = PORT;
        let size = size_of_val(&address) as libc::socklen_t;
        unsafe {
            let kind = libc::SOCK_STREAM | libc::SOCK_CLOEXEC;
            let socket = OwnedFd::from_raw_fd(check(libc::socket(libc::AF_VSOCK, kind, 0))?);
            let to = (&raw const address).cast();
            check(libc::bind(socket.as_raw_fd(), to, size))?;
            check(libc::listen(socket.as_raw_fd(), 128))?;
            Ok(Self(socket))
        }
    }

    /// Only the host. A program of the sandbox could ask for the powers that it does not have.
    pub fn accept(&self) -> io::Result<UnixStream> {
        loop {
            let mut address: libc::sockaddr_vm = unsafe { std::mem::zeroed() };
            let mut size = size_of_val(&address) as libc::socklen_t;
            let connection = unsafe {
                let to = (&raw mut address).cast();
                let flags = libc::SOCK_CLOEXEC;
                OwnedFd::from_raw_fd(check(libc::accept4(
                    self.0.as_raw_fd(),
                    to,
                    &mut size,
                    flags,
                ))?)
            };
            if address.svm_cid == HOST {
                return Ok(connection.into());
            }
        }
    }
}
