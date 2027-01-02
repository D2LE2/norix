//! The programs of the sandbox. Each one has the last part of its output here, so that whoever asked can come
//! back for it: the network, the agent or the whole micro-VM can stop in the middle (#394).

use std::collections::{HashMap, VecDeque};
use std::ffi::CString;
use std::fs::File;
use std::io::{self, Read, Write};
use std::os::fd::{AsRawFd, FromRawFd, OwnedFd, RawFd};
use std::os::unix::process::CommandExt;
use std::path::Path;
use std::process::{Command, Stdio};
use std::sync::{Arc, Condvar, Mutex, MutexGuard, OnceLock, PoisonError};
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use norix_guest::{Program, Status, PART};

/// In the variables of each program, to find the ones that it started.
pub const MARK: &str = "NORIX_OPERATION";
/// What stays of the output of each one.
const KEPT: usize = 256 << 10;
const MOST_ENDED: usize = 64;
/// Docker gives these to a container of Norix too. The rest would only help to attack the kernel.
const CAPABILITIES: u64 =
    1 << 0 /* CHOWN */ | 1 << 1 /* DAC_OVERRIDE */ | 1 << 3 /* FOWNER */ | 1 << 5 /* KILL */ | 1 << 6 /* SETGID */ | 1 << 7 /* SETUID */;

/// How the programs run inside a micro-VM. In a test they run as they are.
pub struct Confine {
    /// Opened before the programs lose sight of it.
    pub cgroup: File,
    /// Says if some program is left, and ends all of them.
    pub events: File,
    pub kill: File,
}

pub static CONFINE: OnceLock<Confine> = OnceLock::new();

#[derive(Default)]
struct State {
    /// Which output it is, and its bytes.
    kept: VecDeque<(u8, Vec<u8>)>,
    size: usize,
    /// Bytes since the start.
    end: u64,
    /// What the one who looks has.
    sent: u64,
    /// Who looks. 0: nobody.
    viewer: u64,
    viewers: u64,
    /// What is still read, to ask whether something is left in it.
    readers: Vec<RawFd>,
    /// The ones that have a part in the hand.
    busy: usize,
    wrote: Option<Instant>,
    code: Option<i32>,
    ended: Option<Instant>,
}

pub struct Running {
    id: String,
    pid: i32,
    keep: bool,
    terminal: bool,
    command: Vec<String>,
    started: u64,
    input: Mutex<Option<File>>,
    state: Mutex<State>,
    changed: Condvar,
}

fn lock<T>(mutex: &Mutex<T>) -> MutexGuard<'_, T> {
    mutex.lock().unwrap_or_else(PoisonError::into_inner)
}

/// The programs, and a notice when one starts.
#[derive(Default)]
pub struct Table(Mutex<HashMap<String, Arc<Running>>>, Condvar);

pub enum Event {
    Output(u8, Vec<u8>),
    Ended(i32),
    /// Somebody else looks now.
    Taken,
}

impl Running {
    fn ended(program: Program, what: &str, code: i32) -> Self {
        let text = format!("{}: {what}\n", program.command[0]).into_bytes();
        Self {
            state: Mutex::new(State {
                size: text.len(),
                end: text.len() as u64,
                kept: [(norix_guest::ERRORS, text)].into(),
                code: Some(code),
                ended: Some(Instant::now()),
                ..State::default()
            }),
            ..Self::new(program, 0, None, Vec::new())
        }
    }

    fn new(program: Program, pid: i32, input: Option<File>, readers: Vec<RawFd>) -> Self {
        Self {
            pid,
            keep: program.keep,
            terminal: program.terminal,
            started: SystemTime::now()
                .duration_since(UNIX_EPOCH)
                .map_or(0, |time| time.as_secs()),
            command: program.command,
            id: program.id,
            input: Mutex::new(input),
            state: Mutex::new(State {
                readers,
                ..State::default()
            }),
            changed: Condvar::new(),
        }
    }

    fn wrote(&self, kind: u8, data: &[u8]) {
        let mut state = lock(&self.state);
        // With somebody there, the program waits for them.
        while state.viewer != 0 && state.end + data.len() as u64 - state.sent > KEPT as u64 {
            state = self
                .changed
                .wait(state)
                .unwrap_or_else(PoisonError::into_inner);
        }
        state.kept.push_back((kind, data.to_vec()));
        state.size += data.len();
        state.end += data.len() as u64;
        state.wrote = Some(Instant::now());
        while state.size > KEPT {
            let Some((_, old)) = state.kept.pop_front() else {
                break;
            };
            state.size -= old.len();
        }
        self.changed.notify_all();
    }

    /// The number of the viewer. The output comes from `seen`, or from the oldest byte that is left.
    pub fn look(&self, seen: u64) -> u64 {
        let mut state = lock(&self.state);
        state.viewers += 1;
        state.viewer = state.viewers;
        state.sent = seen.clamp(state.end - state.size as u64, state.end);
        self.changed.notify_all();
        state.viewer
    }

    pub fn leave(&self, viewer: u64) {
        let mut state = lock(&self.state);
        if state.viewer == viewer {
            state.viewer = 0;
            self.changed.notify_all();
        }
    }

    /// Waits for the next part of the output, or for the end. A program that it left behind can have the same
    /// output open for ever, so after its end only what comes at once counts, and what is already there: with a
    /// busy processor, nobody had time to read it yet.
    pub fn next(&self, viewer: u64) -> Event {
        const QUIET: Duration = Duration::from_millis(100);
        let mut state = lock(&self.state);
        loop {
            if state.viewer != viewer {
                return Event::Taken;
            }
            if state.sent < state.end {
                let mut at = state.end - state.size as u64;
                let mut found = None;
                for (kind, data) in &state.kept {
                    if at + data.len() as u64 > state.sent {
                        let part = &data[(state.sent - at) as usize..];
                        found = Some((*kind, part.to_vec()));
                        break;
                    }
                    at += data.len() as u64;
                }
                if let Some((kind, part)) = found {
                    state.sent += part.len() as u64;
                    self.changed.notify_all();
                    return Event::Output(kind, part);
                }
            }
            let mut wait = Duration::from_secs(3600);
            if let (Some(code), Some(ended)) = (state.code, state.ended) {
                let last = state.wrote.map_or(ended, |wrote| wrote.max(ended));
                let left = || state.busy > 0 || state.readers.iter().any(|fd| has_data(*fd));
                if state.readers.is_empty() || last.elapsed() >= QUIET && !left() {
                    return Event::Ended(code);
                }
                wait = QUIET.saturating_sub(last.elapsed()).max(QUIET / 10);
            }
            state = self
                .changed
                .wait_timeout(state, wait)
                .unwrap_or_else(PoisonError::into_inner)
                .0;
        }
    }

    /// Waits until the program takes the bytes. False: whoever sends them went away.
    pub fn write(&self, data: &[u8], sender: RawFd) -> bool {
        let mut input = lock(&self.input);
        let Some(file) = input.as_mut() else {
            return true;
        };
        let mut rest = data;
        while !rest.is_empty() {
            match file.write(rest) {
                Ok(count) => rest = &rest[count..],
                Err(error) if error.kind() == io::ErrorKind::Interrupted => {}
                Err(error) if error.kind() == io::ErrorKind::WouldBlock => {
                    let mut both = [
                        entry(file.as_raw_fd(), libc::POLLOUT),
                        entry(sender, libc::POLLRDHUP),
                    ];
                    unsafe { libc::poll(both.as_mut_ptr(), 2, 1000) };
                    if both[1].revents != 0 {
                        return false;
                    }
                }
                // It does not read any more, and it can still write.
                Err(_) => {
                    *input = None;
                    return true;
                }
            }
        }
        true
    }

    pub fn end_input(&self) {
        let mut input = lock(&self.input);
        if !self.terminal {
            *input = None;
        } else if let Some(file) = input.as_mut() {
            let _ = file.write_all(&[4]); // Ctrl+D.
        }
    }

    pub fn resize(&self, rows: u16, columns: u16) {
        if let (true, Some(file)) = (self.terminal, lock(&self.input).as_ref()) {
            set_size(file.as_raw_fd(), rows, columns);
        }
    }
}

fn entry(fd: RawFd, events: libc::c_short) -> libc::pollfd {
    libc::pollfd {
        fd,
        events,
        revents: 0,
    }
}

fn has_data(fd: RawFd) -> bool {
    let mut one = entry(fd, libc::POLLIN);
    unsafe { libc::poll(&mut one, 1, 0) > 0 && one.revents & libc::POLLIN != 0 }
}

fn set_size(fd: RawFd, rows: u16, columns: u16) {
    let size = libc::winsize {
        ws_row: rows.max(1),
        ws_col: columns.max(1),
        ws_xpixel: 0,
        ws_ypixel: 0,
    };
    unsafe { libc::ioctl(fd, libc::TIOCSWINSZ, &size) };
}

fn check(result: libc::c_int) -> io::Result<libc::c_int> {
    match result {
        -1 => Err(io::Error::last_os_error()),
        other => Ok(other),
    }
}

struct User {
    uid: u32,
    gid: u32,
    groups: Vec<u32>,
    home: String,
}

/// As Docker does with the USER of an image.
fn find_user(text: &str, passwd: &str, group: &str) -> Result<User, String> {
    let (name, group_name) = match text.split_once(':') {
        Some((name, group)) => (name, Some(group)),
        None => (text, None),
    };
    let name = if name.is_empty() { "0" } else { name };
    let line = passwd
        .lines()
        .map(|line| line.split(':').collect::<Vec<_>>())
        .find(|parts| parts.len() > 5 && (parts[0] == name || parts[2] == name));
    let mut user = match &line {
        Some(parts) => User {
            uid: parts[2].parse().map_err(|_| "a wrong /etc/passwd")?,
            gid: parts[3].parse().map_err(|_| "a wrong /etc/passwd")?,
            groups: Vec::new(),
            home: parts[5].into(),
        },
        None => User {
            uid: name
                .parse()
                .map_err(|_| format!("the image has no user \"{name}\""))?,
            gid: 0,
            groups: Vec::new(),
            home: "/".into(),
        },
    };
    let login = line.as_ref().map(|parts| parts[0]);
    let groups = group
        .lines()
        .map(|line| line.split(':').collect::<Vec<_>>());
    if let Some(wanted) = group_name {
        let mut groups = groups;
        user.gid = match groups.find(|parts| parts.len() > 2 && parts[0] == wanted) {
            Some(parts) => parts[2].parse().map_err(|_| "a wrong /etc/group")?,
            None => wanted
                .parse()
                .map_err(|_| format!("the image has no group \"{wanted}\""))?,
        };
    } else if let Some(login) = login {
        user.groups = groups
            .filter(|parts| parts.len() > 3 && parts[3].split(',').any(|one| one == login))
            .filter_map(|parts| parts[2].parse().ok())
            .collect();
    }
    Ok(user)
}

/// After the fork: nothing here can ask for memory.
fn confine(cgroup: RawFd, user: (u32, u32), groups: &[u32]) -> io::Result<()> {
    unsafe {
        check(libc::write(cgroup, c"0".as_ptr().cast(), 1) as libc::c_int)?;
        // The kernel never ends the first program for lack of memory, and that is inherited.
        let score = check(libc::open(
            c"/proc/self/oom_score_adj".as_ptr(),
            libc::O_WRONLY | libc::O_CLOEXEC,
        ))?;
        check(libc::write(score, c"0".as_ptr().cast(), 1) as libc::c_int)?;
        libc::close(score);
        for (what, limit) in [(libc::RLIMIT_CORE, 0), (libc::RLIMIT_NOFILE, 1 << 20)] {
            let limit = libc::rlimit {
                rlim_cur: limit,
                rlim_max: limit,
            };
            check(libc::setrlimit(what as _, &limit))?;
        }
        for capability in 0..64 {
            if CAPABILITIES & (1 << capability) == 0 {
                // The ones that this kernel does not know are an error, and do not matter.
                libc::prctl(libc::PR_CAPBSET_DROP, capability, 0, 0, 0);
            }
        }
        check(libc::setgroups(groups.len(), groups.as_ptr()))?;
        check(libc::setresgid(user.1, user.1, user.1))?;
        check(libc::setresuid(user.0, user.0, user.0))?;
        let powers = if user.0 == 0 { CAPABILITIES as u32 } else { 0 };
        #[repr(C)]
        struct Head(u32, i32);
        let head = Head(0x2008_0522, 0);
        let sets: [u32; 6] = [powers, powers, 0, 0, 0, 0];
        check(libc::syscall(libc::SYS_capset, &head, sets.as_ptr()) as libc::c_int)?;
        check(libc::prctl(libc::PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0))?;
    }
    Ok(())
}

/// `norix-guest <uid> <gid of the group that can use KVM> <program> …`: it does not come back when it works.
pub fn run_as(args: &[String]) -> io::Error {
    let (Some(Ok(uid)), Some(Ok(group)), Some(program)) = (
        args.first().map(|text| text.parse::<u32>()),
        args.get(1).map(|text| text.parse::<u32>()),
        args.get(2),
    ) else {
        return io::Error::new(io::ErrorKind::InvalidInput, "it is not for a person");
    };
    let done = unsafe {
        check(libc::setgroups(1, &group))
            .and_then(|_| check(libc::setresgid(uid, uid, uid)))
            .and_then(|_| check(libc::setresuid(uid, uid, uid)))
            .and_then(|_| check(libc::prctl(libc::PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0)))
    };
    match done {
        Err(error) => error,
        Ok(_) => Command::new(program).args(&args[3..]).exec(),
    }
}

fn open_terminal(rows: u16, columns: u16) -> io::Result<(File, OwnedFd)> {
    unsafe {
        let flags = libc::O_RDWR | libc::O_NOCTTY | libc::O_CLOEXEC;
        let main = File::from_raw_fd(check(libc::open(c"/dev/ptmx".as_ptr(), flags))?);
        check(libc::grantpt(main.as_raw_fd()))?;
        check(libc::unlockpt(main.as_raw_fd()))?;
        let other = check(libc::ioctl(main.as_raw_fd(), libc::TIOCGPTPEER, flags))?;
        set_size(main.as_raw_fd(), rows, columns);
        Ok((main, OwnedFd::from_raw_fd(other)))
    }
}

impl Table {
    pub fn start(&self, program: Program) -> Result<Arc<Running>, String> {
        if program.command.is_empty() || program.command[0].is_empty() {
            return Err("the command is missing".into());
        }
        let read = |path| std::fs::read_to_string(path).unwrap_or_default();
        let user = find_user(&program.user, &read("/etc/passwd"), &read("/etc/group"))?;
        let mut command = Command::new(&program.command[0]);
        command.args(&program.command[1..]).env_clear();
        command.env("HOME", &user.home).envs(&program.env);
        command.env(MARK, &program.id);
        let cwd = if program.cwd.is_empty() {
            "/"
        } else {
            &program.cwd
        };
        if !Path::new(cwd).is_dir() {
            return Err(format!("the folder {cwd} does not exist"));
        }
        command.current_dir(cwd);

        let failed = |error: io::Error| format!("start the program: {error}");
        let mut terminal = None;
        if program.terminal {
            let (main, other) = open_terminal(program.rows, program.columns).map_err(failed)?;
            command.stdin(other.try_clone().map_err(failed)?);
            command.stdout(other.try_clone().map_err(failed)?);
            command.stderr(other);
            terminal = Some(main);
        } else {
            command.stdin(Stdio::piped());
            command.stdout(Stdio::piped()).stderr(Stdio::piped());
        }
        let cgroup = CONFINE.get().map(|confine| confine.cgroup.as_raw_fd());
        let (ids, groups, tty) = ((user.uid, user.gid), user.groups, program.terminal);
        unsafe {
            command.pre_exec(move || {
                check(libc::setsid())?;
                if tty {
                    check(libc::ioctl(0, libc::TIOCSCTTY as _, 0))?;
                }
                libc::umask(0o022);
                cgroup.map_or(Ok(()), |cgroup| confine(cgroup, ids, &groups))
            });
        }

        // `collect` waits for this lock: it never sees the end of a program that is not in the table yet.
        let mut all = lock(&self.0);
        if all.contains_key(&program.id) {
            return Err("this program already runs".into());
        }
        let mut child = match command.spawn() {
            Ok(child) => child,
            Err(error) => {
                let (what, code) = match error.kind() {
                    io::ErrorKind::NotFound => ("not found", 127),
                    io::ErrorKind::PermissionDenied => ("permission denied", 126),
                    _ => return Err(failed(error)),
                };
                // As a shell says it: it is a result, and not a problem of the sandbox.
                let one = Arc::new(Running::ended(program, what, code));
                all.insert(one.id.clone(), Arc::clone(&one));
                return Ok(one);
            }
        };
        self.1.notify_all();
        drop(command); // It has the other side of the terminal open.
        let mut readers: Vec<(u8, File)> = Vec::new();
        let input = match terminal {
            Some(main) => {
                readers.push((norix_guest::DATA, main.try_clone().map_err(failed)?));
                Some(main)
            }
            None => {
                let file = |fd: OwnedFd| File::from(fd);
                if let Some(output) = child.stdout.take() {
                    readers.push((norix_guest::DATA, file(output.into())));
                }
                if let Some(errors) = child.stderr.take() {
                    readers.push((norix_guest::ERRORS, file(errors.into())));
                }
                child.stdin.take().map(|input| file(input.into()))
            }
        };
        if let Some(input) = &input {
            unsafe { libc::fcntl(input.as_raw_fd(), libc::F_SETFL, libc::O_NONBLOCK) };
        }
        let open = readers.iter().map(|(_, from)| from.as_raw_fd()).collect();
        let running = Arc::new(Running::new(program, child.id() as i32, input, open));
        for (kind, mut from) in readers {
            let running = Arc::clone(&running);
            crate::thread(move || {
                let mut buffer = vec![0; PART];
                loop {
                    let mut one = entry(from.as_raw_fd(), libc::POLLIN);
                    if unsafe { libc::poll(&mut one, 1, -1) } < 0 {
                        continue;
                    }
                    lock(&running.state).busy += 1;
                    let read = from.read(&mut buffer);
                    if let Ok(count @ 1..) = read {
                        running.wrote(kind, &buffer[..count]);
                    }
                    lock(&running.state).busy -= 1;
                    match read {
                        Ok(1..) => {}
                        Err(error)
                            if matches!(
                                error.kind(),
                                io::ErrorKind::Interrupted | io::ErrorKind::WouldBlock
                            ) => {}
                        // A terminal ends with an error when nobody has it open.
                        _ => break,
                    }
                }
                let fd = from.as_raw_fd();
                lock(&running.state).readers.retain(|one| *one != fd);
                running.changed.notify_all();
            });
        }
        all.insert(running.id.clone(), Arc::clone(&running));
        Ok(running)
    }

    pub fn find(&self, id: &str) -> Result<Arc<Running>, String> {
        let all = lock(&self.0);
        all.get(id)
            .cloned()
            .ok_or_else(|| "this program is not there any more".into())
    }

    pub fn list(&self) -> Vec<Status> {
        let all = lock(&self.0);
        all.iter()
            .map(|(id, running)| {
                let state = lock(&running.state);
                Status {
                    id: id.clone(),
                    pid: running.pid,
                    keep: running.keep,
                    code: state.code,
                    end: state.end,
                    command: running.command.clone(),
                    started: running.started,
                }
            })
            .collect()
    }

    /// Whoever asked went away, or has the result.
    pub fn done(&self, id: &str, running: &Running) {
        if running.keep {
            return; // Also its result: whoever asked can be gone before it arrives. `forget_old` ends with it.
        }
        if lock(&running.state).code.is_none() {
            end_marked(id, libc::SIGKILL);
        }
        lock(&self.0).remove(id);
    }

    /// Takes the results of the programs that ended, for ever. The first program of a system also gets the
    /// ones whose parent died.
    pub fn collect(&self) -> ! {
        loop {
            let mut info: libc::siginfo_t = unsafe { std::mem::zeroed() };
            let flags = libc::WEXITED | libc::WNOWAIT;
            let mut wait = |more| unsafe { libc::waitid(libc::P_ALL, 0, &mut info, flags | more) };
            if wait(0) != 0 {
                // No program runs. Looking again and again keeps the processor of the server awake (#834).
                let all = lock(&self.0);
                if wait(libc::WNOHANG) != 0 {
                    drop(self.1.wait(all));
                }
                continue;
            }
            let mut all = lock(&self.0);
            let mut status = 0;
            let pid = unsafe { libc::waitpid(info.si_pid(), &mut status, libc::WNOHANG) };
            if pid <= 0 {
                continue; // It could not start, and `spawn` took it.
            }
            let code = if libc::WIFSIGNALED(status) {
                128 + libc::WTERMSIG(status)
            } else {
                libc::WEXITSTATUS(status)
            };
            if let Some(running) = all.values().find(|it| it.pid == pid) {
                let mut state = lock(&running.state);
                if state.code.is_none() {
                    state.code = Some(code);
                    state.ended = Some(Instant::now());
                }
                running.changed.notify_all();
            }
            forget_old(&mut all);
        }
    }
}

/// The results that nobody came for do not stay for ever.
fn forget_old(all: &mut HashMap<String, Arc<Running>>) {
    let mut ended: Vec<(Instant, String)> = all
        .iter()
        .filter_map(|(id, it)| Some((lock(&it.state).ended?, id.clone())))
        .collect();
    ended.sort();
    for (_, id) in ended.iter().rev().skip(MOST_ENDED) {
        all.remove(id);
    }
}

/// A signal for a program and all the ones that it started.
pub fn end_marked(id: &str, signal: i32) {
    let mark = format!("{MARK}={id}");
    // One that is making others can be faster than one look.
    for _ in 0..if signal == libc::SIGKILL { 20 } else { 1 } {
        let mut found = false;
        for entry in std::fs::read_dir("/proc").into_iter().flatten().flatten() {
            let Some(pid) = entry.file_name().to_str().and_then(|n| n.parse().ok()) else {
                continue;
            };
            let variables = std::fs::read(entry.path().join("environ")).unwrap_or_default();
            if variables.split(|b| *b == 0).any(|v| v == mark.as_bytes()) {
                found = true;
                unsafe { libc::kill(pid, signal) };
            }
        }
        if !found {
            break;
        }
    }
}

pub fn c_string(text: &str) -> io::Result<CString> {
    CString::new(text).map_err(|_| io::ErrorKind::InvalidInput.into())
}

#[cfg(test)]
mod tests {
    use super::*;

    /// The program ended, and the processor had no time yet for who reads its output.
    #[test]
    fn the_last_output_is_not_lost_with_a_busy_processor() {
        let (from, mut to) = io::pipe().unwrap();
        to.write_all(b"late").unwrap();
        let open = vec![from.as_raw_fd()];
        let one = Arc::new(Running::new(Program::default(), 1, None, open));
        {
            let mut state = lock(&one.state);
            (state.code, state.ended) = (Some(0), Some(Instant::now()));
        }
        let viewer = one.look(0);
        let reader = Arc::clone(&one);
        let late = std::thread::spawn(move || {
            std::thread::sleep(Duration::from_millis(400));
            lock(&reader.state).busy += 1;
            let mut buffer = [0; 4];
            (&from).read_exact(&mut buffer).unwrap();
            std::thread::sleep(Duration::from_millis(300));
            reader.wrote(norix_guest::DATA, &buffer);
            lock(&reader.state).busy -= 1;
            from
        });
        assert!(matches!(one.next(viewer), Event::Output(_, data) if data == b"late"));
        // `to` is still open, as by a program that the first one left behind.
        assert!(matches!(one.next(viewer), Event::Ended(0)));
        drop((late.join(), to));
    }

    #[test]
    fn the_user_of_an_image() {
        let passwd = "root:x:0:0:root:/root:/bin/sh\nweb:x:101:102::/srv:/bin/false\n";
        let group = "root:x:0:\nweb:x:102:\nlogs:x:7:web,other\n";
        let find = |text| {
            find_user(text, passwd, group).map(|user| (user.uid, user.gid, user.groups, user.home))
        };
        let root = Ok((0, 0, vec![], "/root".to_string()));
        assert_eq!(find(""), root);
        assert_eq!(find("root"), root);
        assert_eq!(find("web"), Ok((101, 102, vec![7], "/srv".into())));
        assert_eq!(find("101"), Ok((101, 102, vec![7], "/srv".into())));
        assert_eq!(find("web:logs"), Ok((101, 7, vec![], "/srv".into())));
        assert_eq!(find("1000:1000"), Ok((1000, 1000, vec![], "/".into())));
        assert!(find("nobody").is_err() && find("web:none").is_err());
    }
}
