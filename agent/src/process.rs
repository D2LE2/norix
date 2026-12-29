//! What the kernel says about a process. A PID alone proves nothing: after a restart of the agent it may
//! belong to another program (#371).

use std::fs;
use std::path::PathBuf;

/// The program of a process that runs. `None` when it ended, also while it is a zombie.
pub fn running_program(pid: u32) -> Option<PathBuf> {
    let stat = fs::read_to_string(format!("/proc/{pid}/stat")).ok()?;
    // "pid (name) state …": the name can have spaces and parentheses.
    let state = stat.rsplit(')').next()?.trim().chars().next()?;
    if matches!(state, 'Z' | 'X') {
        return None;
    }
    let exe = fs::read_link(format!("/proc/{pid}/exe")).ok()?;
    // When an update replaced the file, the kernel adds " (deleted)".
    let text = exe.to_string_lossy();
    Some(text.strip_suffix(" (deleted)").unwrap_or(&text).into())
}

/// True when the command line of the process has this text.
pub fn mentions(pid: u32, text: &[u8]) -> bool {
    let arguments = fs::read(format!("/proc/{pid}/cmdline")).unwrap_or_default();
    arguments.windows(text.len()).any(|part| part == text)
}
