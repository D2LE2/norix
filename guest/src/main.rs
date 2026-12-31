//! The first program of a micro-VM (#391). It puts the file system together, and then does what the agent asks:
//! `norix_guest` has the protocol, `boot` the system and `programs` what it runs.

mod boot;
mod programs;

use std::io::{self, Write};
use std::net::Shutdown;
use std::os::fd::AsRawFd;
use std::os::unix::net::UnixStream;
use std::sync::{Arc, Mutex, PoisonError};

use norix_guest::{receive, send, Answer, Hello, Request, Size, DATA, END, JSON, OLDEST, VERSION};
use programs::{end_marked, Event, Running, Table};

pub fn thread(work: impl FnOnce() + Send + 'static) {
    // Without memory for one more, the request ends and the rest goes on.
    let _ = std::thread::Builder::new()
        .stack_size(128 << 10)
        .spawn(work);
}

fn main() {
    if std::process::id() != 1 {
        // On the server: the same file starts the hypervisor without the powers of root.
        let args: Vec<String> = std::env::args().skip(1).collect();
        let error = programs::run_as(&args);
        eprintln!("norix-guest: {error}");
        std::process::exit(1);
    }
    let listener = match boot::start() {
        Ok(listener) => listener,
        Err(error) => {
            eprintln!("norix-guest: {error}");
            boot::power_off()
        }
    };
    let table = Arc::new(Table::default());
    let programs = Arc::clone(&table);
    thread(move || programs.collect());
    println!("norix micro-VM guest ready");
    loop {
        match listener.accept() {
            Ok(connection) => {
                let table = Arc::clone(&table);
                thread(move || serve(connection, &table));
            }
            Err(error) => {
                eprintln!("norix-guest: {error}");
                std::thread::sleep(std::time::Duration::from_millis(100));
            }
        }
    }
}

/// `UnixStream` is only the way to read and write a socket: it works the same with the one of vsock.
fn serve(mut connection: UnixStream, table: &Table) {
    let request = match receive(&mut connection) {
        Ok((JSON, body)) => serde_json::from_slice(&body).map_err(|error| error.to_string()),
        Ok(_) => Err("this is not a request".into()),
        Err(_) => return,
    };
    let answer = request.and_then(|request| answer(request, &connection, table));
    let answer = answer.unwrap_or_else(|error| {
        Some(Answer {
            error,
            code: -1,
            ..Answer::default()
        })
    });
    if let Some(answer) = answer {
        let body = serde_json::to_vec(&answer).unwrap_or_default();
        let _ = send(&mut connection, JSON, &body);
    }
}

/// None: nobody waits for an answer.
fn answer(
    request: Request,
    connection: &UnixStream,
    table: &Table,
) -> Result<Option<Answer>, String> {
    let mut answer = Answer::default();
    let text = |error: io::Error| error.to_string();
    match request {
        Request::Hello => {
            answer.hello = Some(Hello {
                version: VERSION,
                oldest: OLDEST,
                build: env!("CARGO_PKG_VERSION").into(),
            });
        }
        Request::Configure(identity) => boot::configure(&identity).map_err(text)?,
        Request::Run(program) => {
            let id = program.id.clone();
            let running = table.start(program)?;
            return Ok(show(connection, table, &id, &running, 0));
        }
        Request::Attach { id, seen } => {
            let running = table.find(&id)?;
            return Ok(show(connection, table, &id, &running, seen));
        }
        Request::Signal { id, signal } => {
            table.find(&id)?;
            end_marked(&id, signal);
        }
        Request::Token { text: token } => boot::write_token(&token).map_err(text)?,
        Request::List => answer.programs = table.list(),
        Request::Freeze => boot::freeze(true).map_err(text)?,
        Request::Thaw => boot::freeze(false).map_err(text)?,
        Request::PowerOff => {
            boot::end_programs();
            // The agent looks at the end of the hypervisor, and not at an answer.
            boot::power_off()
        }
    }
    Ok(Some(answer))
}

/// The program and the connection, until one of them ends.
fn show(
    connection: &UnixStream,
    table: &Table,
    id: &str,
    running: &Arc<Running>,
    seen: u64,
) -> Option<Answer> {
    let viewer = running.look(seen);
    let output = connection.try_clone().ok()?;
    let result = Arc::new(Mutex::new(None));
    let (its, to) = (Arc::clone(running), Arc::clone(&result));
    let sender = std::thread::Builder::new()
        .stack_size(128 << 10)
        .spawn(move || {
            let mut output = output;
            loop {
                match its.next(viewer) {
                    Event::Output(kind, part) => {
                        if send(&mut output, kind, &part).is_err() {
                            break;
                        }
                    }
                    Event::Ended(code) => {
                        *to.lock().unwrap_or_else(PoisonError::into_inner) = Some(Answer {
                            code,
                            ..Answer::default()
                        });
                        break;
                    }
                    Event::Taken => break,
                }
            }
            // `read` below ends too. The other direction stays open for the answer.
            let _ = output.flush();
            let _ = output.shutdown(Shutdown::Read);
        });
    if sender.is_ok() {
        let mut input = connection;
        while let Ok((kind, body)) = receive(&mut input) {
            match kind {
                DATA => {
                    if !running.write(&body, connection.as_raw_fd()) {
                        break;
                    }
                }
                END => running.end_input(),
                JSON => {
                    if let Ok(Size { rows, columns }) = serde_json::from_slice(&body) {
                        running.resize(rows, columns);
                    }
                }
                _ => {}
            }
        }
    }
    running.leave(viewer);
    if let Ok(sender) = sender {
        let _ = sender.join();
    }
    let answer = result.lock().unwrap_or_else(PoisonError::into_inner).take();
    table.done(id, running);
    answer
}

#[cfg(test)]
mod tests {
    use super::*;
    use norix_guest::{Program, ERRORS};
    use std::sync::LazyLock;
    use std::time::{Duration, Instant};

    static TABLE: LazyLock<Arc<Table>> = LazyLock::new(|| {
        let table = Arc::new(Table::default());
        let programs = Arc::clone(&table);
        thread(move || programs.collect());
        table
    });

    fn ask(request: &Request) -> UnixStream {
        let (mut here, there) = UnixStream::pair().unwrap();
        thread(move || serve(there, &TABLE));
        send(&mut here, JSON, &serde_json::to_vec(request).unwrap()).unwrap();
        here
    }

    fn program(id: &str, command: &[&str]) -> Program {
        Program {
            id: id.into(),
            command: command.iter().map(|text| text.to_string()).collect(),
            env: [("PATH".into(), std::env::var("PATH").unwrap())].into(),
            ..Program::default()
        }
    }

    /// Its output, its errors and its answer.
    fn rest(mut from: UnixStream) -> (Vec<u8>, Vec<u8>, Answer) {
        let (mut output, mut errors) = (Vec::new(), Vec::new());
        loop {
            let (kind, body) = receive(&mut from).unwrap();
            match kind {
                DATA => output.extend(body),
                ERRORS => errors.extend(body),
                _ => return (output, errors, serde_json::from_slice(&body).unwrap()),
            }
        }
    }

    fn sh(id: &str, script: &str) -> (Vec<u8>, Vec<u8>, Answer) {
        rest(ask(&Request::Run(program(id, &["sh", "-c", script]))))
    }

    #[test]
    fn output_errors_and_code_come_apart() {
        let (output, errors, answer) = sh("plain", "echo out; echo bad >&2; exit 7");
        assert_eq!(
            (output.as_slice(), errors.as_slice()),
            (&b"out\n"[..], &b"bad\n"[..])
        );
        assert_eq!((answer.code, answer.error.as_str()), (7, ""));
        assert_eq!(sh("signal", "kill -9 $$").2.code, 137);
        // One that it leaves behind does not hold the answer.
        let start = Instant::now();
        assert_eq!(sh("behind", "sleep 30 & echo x").0, b"x\n");
        assert!(start.elapsed() < Duration::from_secs(5));
    }

    #[test]
    fn what_cannot_start_says_why() {
        let missing = rest(ask(&Request::Run(program("missing", &["no-such-program"]))));
        assert_eq!(missing.1, b"no-such-program: not found\n");
        assert_eq!((missing.2.code, missing.2.error.as_str()), (127, ""));
        let mut lost = program("lost", &["true"]);
        lost.cwd = "/no/such/folder".into();
        assert!(rest(ask(&Request::Run(lost))).2.error.contains("folder"));
        assert!(rest(ask(&Request::Run(program("empty", &[]))))
            .2
            .error
            .contains("missing"));
    }

    #[test]
    fn a_lot_of_input_and_output() {
        let mut connection = ask(&Request::Run(program("cat", &["cat"])));
        let reader = connection.try_clone().unwrap();
        let reader = std::thread::spawn(move || rest(reader));
        let sent: Vec<u8> = (0..3_000_000u32).map(|n| (n % 251) as u8).collect();
        for part in sent.chunks(norix_guest::PART) {
            send(&mut connection, DATA, part).unwrap();
        }
        send(&mut connection, END, b"").unwrap();
        let (output, _, answer) = reader.join().unwrap();
        assert!(output == sent);
        assert_eq!(answer.code, 0);
    }

    fn there(id: &str) -> bool {
        TABLE.list().iter().any(|it| it.id == id)
    }

    fn until(what: impl Fn() -> bool) {
        let start = Instant::now();
        while !what() {
            assert!(start.elapsed() < Duration::from_secs(10), "it did not come");
            std::thread::sleep(Duration::from_millis(10));
        }
    }

    #[test]
    fn a_program_ends_with_its_connection() {
        let file = std::env::temp_dir().join(format!("norix-guest-{}", std::process::id()));
        let script = format!("(sleep 1; touch {}) & sleep 60", file.display());
        let connection = ask(&Request::Run(program("gone", &["sh", "-c", &script])));
        until(|| there("gone"));
        drop(connection);
        until(|| !there("gone"));
        std::thread::sleep(Duration::from_millis(1300));
        assert!(!file.exists(), "what it started ends too");
    }

    #[test]
    fn one_that_stays_can_be_found_again() {
        let mut stays = program(
            "stays",
            &["sh", "-c", "echo one; read line; echo got $line"],
        );
        stays.keep = true;
        let mut first = ask(&Request::Run(stays));
        assert_eq!(receive(&mut first).unwrap(), (DATA, b"one\n".to_vec()));
        drop(first);
        std::thread::sleep(Duration::from_millis(50));
        assert!(there("stays"));
        let mut again = ask(&Request::Attach {
            id: "stays".into(),
            seen: 2,
        });
        assert_eq!(receive(&mut again).unwrap(), (DATA, b"e\n".to_vec()));
        send(&mut again, DATA, b"two\n").unwrap();
        let (output, _, answer) = rest(again);
        assert_eq!((output.as_slice(), answer.code), (&b"got two\n"[..], 0));
        // Its result is there for whoever comes later.
        let status = TABLE.list().into_iter().find(|it| it.id == "stays");
        assert_eq!(status.unwrap().code, Some(0));
        let again = ask(&Request::Attach {
            id: "stays".into(),
            seen: 0,
        });
        assert_eq!(rest(again).0, b"one\ngot two\n");
    }

    #[test]
    fn a_terminal_has_a_size_and_a_signal() {
        let mut shell = program("tty", &["sh", "-c", "stty size; read x; stty size; read y"]);
        (shell.terminal, shell.rows, shell.columns) = (true, 24, 80);
        let mut connection = ask(&Request::Run(shell));
        assert_eq!(receive(&mut connection).unwrap().1, b"24 80\r\n");
        let size = Size {
            rows: 50,
            columns: 132,
        };
        send(&mut connection, JSON, &serde_json::to_vec(&size).unwrap()).unwrap();
        send(&mut connection, DATA, b"\n").unwrap();
        let mut seen = Vec::new();
        while !String::from_utf8_lossy(&seen).contains("50 132") {
            seen.extend(receive(&mut connection).unwrap().1);
        }
        send(&mut connection, DATA, &[3]).unwrap(); // Ctrl+C
        assert_eq!(rest(connection).2.code, 130);
    }

    #[test]
    fn a_slow_reader_stops_the_program_and_not_the_memory() {
        let connection = ask(&Request::Run(program("yes", &["yes"])));
        until(|| there("yes"));
        std::thread::sleep(Duration::from_millis(300));
        let end = |id| TABLE.list().iter().find(|it| it.id == id).unwrap().end;
        let before = end("yes");
        std::thread::sleep(Duration::from_millis(200));
        assert_eq!(end("yes"), before);
        assert!(before < 4 << 20);
        drop(connection);
        until(|| !there("yes"));
    }

    #[test]
    fn a_signal_reaches_all_of_it() {
        let connection = ask(&Request::Run(program(
            "loop",
            &[
                "sh",
                "-c",
                "trap 'exit 3' TERM; while :; do sleep 0.1; done",
            ],
        )));
        until(|| there("loop"));
        std::thread::sleep(Duration::from_millis(100));
        let done = rest(ask(&Request::Signal {
            id: "loop".into(),
            signal: 15,
        }));
        assert_eq!(done.2, Answer::default());
        assert_eq!(rest(connection).2.code, 3);
    }
}
