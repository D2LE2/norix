//! How the agent talks with a micro-VM (#391, ADR-011). The guest listens on a port of vsock, and each
//! connection is one request: a frame with JSON, and then the frames of that request in both directions.
//!
//! A frame is one byte with its kind, four with its size, and its bytes. What comes from a guest is of a
//! program that nobody trusts, so the size is checked before there is memory for it.

use std::collections::BTreeMap;
use std::io::{self, Read, Write};

use serde::{Deserialize, Serialize};

/// Where the guest listens. It answers only to the host.
pub const PORT: u32 = 1024;

/// The version that this code speaks, and the oldest one that it still understands (#472). A guest that comes
/// back from a copy of its memory is the program of the day of the copy. A change that an old side does not
/// notice, such as a new field, keeps the number.
pub const VERSION: u32 = 1;
pub const OLDEST: u32 = 1;

/// JSON: the request, a new size of the terminal, or the answer, which is the last frame.
pub const JSON: u8 = 0;
/// To the guest, the input of the program. From the guest, its output.
pub const DATA: u8 = 1;
/// The errors of the program.
pub const ERRORS: u8 = 2;
/// The input has no more.
pub const END: u8 = 3;

/// A command with its variables is at most 1 MiB in the channel of the agent, and JSON can make it longer.
pub const MOST: usize = 2 << 20;
pub const PART: usize = 32 << 10;

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(tag = "op", rename_all = "snake_case")]
pub enum Request {
    /// Who answers, and which versions it speaks.
    Hello,
    /// Who this guest is. Also after each restore: nothing of the one before may stay (#426).
    Configure(Identity),
    Run(Program),
    /// The output of a program that is running, from this byte.
    Attach {
        id: String,
        seen: u64,
    },
    Signal {
        id: String,
        signal: i32,
    },
    /// The token that says who the sandbox is (#491). It is only in memory, and empty takes it away.
    Token {
        text: String,
    },
    List,
    /// Everything that was written is on the disk, and nothing more is written until `Thaw`.
    Freeze,
    Thaw,
    PowerOff,
}

#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Identity {
    pub hostname: String,
    /// Empty: no network.
    pub address: String,
    pub prefix: u8,
    pub gateway: String,
    /// Nanoseconds since 1970. 0: do not touch the clock.
    pub time: u64,
    /// In base 16. It goes into the random numbers of the kernel.
    pub entropy: String,
    /// Of its network card. Empty: the one that it has.
    pub mac: String,
    /// It is a copy of another sandbox, that may be running: nothing of that one can stay.
    pub copy: bool,
    /// Where the disks after the first two go, in their order. Only when it starts: after a pause they are there.
    pub volumes: Vec<String>,
}

#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Program {
    pub id: String,
    pub command: Vec<String>,
    pub env: BTreeMap<String, String>,
    pub cwd: String,
    /// As in an image: a name or a number, and a group after ":". Empty: root.
    pub user: String,
    pub terminal: bool,
    pub rows: u16,
    pub columns: u16,
    /// It stays when the connection ends.
    pub keep: bool,
}

#[derive(Debug, Clone, Copy, PartialEq, Serialize, Deserialize)]
pub struct Size {
    pub rows: u16,
    pub columns: u16,
}

/// The last frame of the guest.
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Answer {
    /// Empty when it was done.
    pub error: String,
    /// Of a program: 128 and the signal when one ended it.
    pub code: i32,
    /// Of Hello.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub hello: Option<Hello>,
    /// Of List.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub programs: Vec<Status>,
}

#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
pub struct Hello {
    pub version: u32,
    pub oldest: u32,
    pub build: String,
}

#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Status {
    pub id: String,
    pub pid: i32,
    pub keep: bool,
    /// None while it runs.
    pub code: Option<i32>,
    /// Bytes of output since its start.
    pub end: u64,
    pub command: Vec<String>,
    /// Seconds since 1970.
    pub started: u64,
}

/// The version for two sides, or why they do not understand each other.
pub fn agree(hello: &Hello) -> Result<u32, String> {
    let version = VERSION.min(hello.version);
    if version < OLDEST || version < hello.oldest {
        return Err(format!(
            "this micro-VM speaks the versions {} to {} of the protocol, and this agent {OLDEST} to {VERSION}: {}",
            hello.oldest,
            hello.version,
            if hello.version < OLDEST {
                "create it again"
            } else {
                "update the agent"
            }
        ));
    }
    Ok(version)
}

pub fn frame(kind: u8, body: &[u8]) -> Vec<u8> {
    let mut out = Vec::with_capacity(5 + body.len());
    out.push(kind);
    out.extend((body.len() as u32).to_be_bytes());
    out.extend(body);
    out
}

/// The kind and the size of a frame, or an error when nobody should read it.
pub fn head(bytes: [u8; 5]) -> io::Result<(u8, usize)> {
    let size = u32::from_be_bytes([bytes[1], bytes[2], bytes[3], bytes[4]]) as usize;
    if bytes[0] > END || size > MOST {
        return Err(io::Error::new(
            io::ErrorKind::InvalidData,
            "this is not a frame",
        ));
    }
    Ok((bytes[0], size))
}

pub fn send(to: &mut impl Write, kind: u8, body: &[u8]) -> io::Result<()> {
    to.write_all(&frame(kind, body))
}

pub fn receive(from: &mut impl Read) -> io::Result<(u8, Vec<u8>)> {
    let mut start = [0; 5];
    from.read_exact(&mut start)?;
    let (kind, size) = head(start)?;
    let mut body = Vec::new();
    // The memory comes with the bytes, and not with the promise of them.
    if from.take(size as u64).read_to_end(&mut body)? < size {
        return Err(io::ErrorKind::UnexpectedEof.into());
    }
    Ok((kind, body))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn frames_come_back_as_they_were() {
        for size in [0, 1, 64 << 10] {
            let body = vec![7; size];
            let bytes = frame(DATA, &body);
            assert_eq!(receive(&mut bytes.as_slice()).unwrap(), (DATA, body));
        }
    }

    #[test]
    fn a_frame_that_is_cut_or_too_large_is_an_error() {
        let bytes = frame(DATA, b"hello");
        for cut in 0..bytes.len() {
            assert!(receive(&mut &bytes[..cut]).is_err());
        }
        assert!(head([DATA, 0xff, 0xff, 0xff, 0xff]).is_err());
        assert!(head([9, 0, 0, 0, 0]).is_err());
    }

    /// Any bytes: an error or a frame, and never a panic or more memory than the bytes.
    #[test]
    fn random_bytes_do_no_harm() {
        let mut state = 0x2545_f491_4f6c_dd1d_u64;
        let mut next = || {
            state ^= state << 13;
            state ^= state >> 7;
            state ^= state << 17;
            state
        };
        for _ in 0..200_000 {
            let mut bytes: Vec<u8> = (0..next() % 40).map(|_| next() as u8).collect();
            if next() % 2 == 0 && bytes.len() > 5 {
                // As a real frame, so that some of them reach the JSON.
                bytes[0] = JSON;
                let size = bytes.len() as u32 - 5;
                bytes[1..5].copy_from_slice(&size.to_be_bytes());
            }
            if let Ok((_, body)) = receive(&mut bytes.as_slice()) {
                assert!(body.len() <= bytes.len());
                let _ = serde_json::from_slice::<Request>(&body);
                let _ = serde_json::from_slice::<Answer>(&body);
            }
        }
        // A request with one byte changed.
        let good = serde_json::to_vec(&Request::Run(Program {
            command: vec!["sh".into()],
            ..Program::default()
        }))
        .unwrap();
        for at in 0..good.len() {
            for _ in 0..50 {
                let mut bad = good.clone();
                bad[at] = next() as u8;
                let _ = serde_json::from_slice::<Request>(&bad);
            }
        }
    }

    #[test]
    fn versions_agree_or_say_what_to_do() {
        let hello = |oldest, version| Hello {
            version,
            oldest,
            build: String::new(),
        };
        assert_eq!(agree(&hello(OLDEST, VERSION)), Ok(VERSION));
        assert_eq!(agree(&hello(1, VERSION + 3)), Ok(VERSION));
        assert!(agree(&hello(VERSION + 1, VERSION + 3))
            .unwrap_err()
            .contains("update the agent"));
        assert!(agree(&hello(0, OLDEST - 1))
            .unwrap_err()
            .contains("create it again"));
    }

    #[test]
    fn a_newer_side_can_add_fields() {
        let text = r#"{"op":"run","command":["true"],"color":"red"}"#;
        assert!(matches!(
            serde_json::from_str(text),
            Ok(Request::Run(program)) if program.command == ["true"]
        ));
        assert!(serde_json::from_str::<Request>(r#"{"op":"dance"}"#).is_err());
    }
}
