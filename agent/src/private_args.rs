//! Any local user can read the arguments of a process (`ps`, `/proc/*/cmdline`), so the values of
//! `-e` and `--build-arg` reach the engine CLI another way (#370).

use std::process::{Output, Stdio};

use tokio::io::AsyncWriteExt;
use tokio::process::Command;

/// Longest line that the `--env-file` parser accepts is 64 KiB.
const MAX_ENV_LINE: usize = 60_000;

#[derive(Debug, Default, PartialEq)]
pub(crate) struct PrivateArgs {
    pub args: Vec<String>,
    /// Content of `--env-file /dev/stdin`: nothing is written to disk.
    pub stdin: String,
    /// Values the CLI takes from its own environment, which only its user can read.
    pub env: Vec<(String, String)>,
}

/// Moves the values out of a `run` or `build` argv. The rest of the argv does not change.
pub(crate) fn hide_values(args: &[String]) -> PrivateArgs {
    let mut out = PrivateArgs::default();
    let is_run = args.first().is_some_and(|verb| verb == "run");
    let mut rest = args.iter();
    while let Some(arg) = rest.next() {
        // After the image, everything belongs to the container.
        if is_run && out.args.len() > 1 && !arg.starts_with('-') {
            out.args.push(arg.clone());
            out.args.extend(rest.cloned());
            break;
        }
        out.args.push(arg.clone());
        if !arg.starts_with('-') || arg == "-d" || arg == "--init" {
            continue;
        }
        let Some(value) = rest.next() else { break };
        let pair = match arg.as_str() {
            "-e" if is_run => value.split_once('='),
            "--build-arg" => value.split_once('='),
            _ => None,
        };
        match pair {
            Some((key, text)) if is_run && fits_env_file(key, text) => {
                out.args.pop();
                if out.stdin.is_empty() {
                    out.args.push("--env-file".into());
                    out.args.push("/dev/stdin".into());
                }
                out.stdin.push_str(value);
                out.stdin.push('\n');
            }
            Some((key, text)) if !configures_the_cli(key) => {
                out.args.push(key.into());
                out.env.push((key.into(), text.into()));
            }
            _ => out.args.push(value.clone()),
        }
    }
    out
}

fn fits_env_file(key: &str, value: &str) -> bool {
    !key.is_empty()
        && !key.starts_with('#')
        && !key.contains(char::is_whitespace)
        && !value.contains('\n')
        && !value.ends_with('\r')
        && key.len() + value.len() < MAX_ENV_LINE
}

/// An app must not change how the engine CLI runs on the node, so these names stay in the argv.
fn configures_the_cli(key: &str) -> bool {
    key.is_empty()
        || ["PATH", "HOME", "TMPDIR", "GODEBUG"].contains(&key)
        || [
            "LD_",
            "DOCKER_",
            "NERDCTL_",
            "CONTAINERD_",
            "BUILDX_",
            "SSL_CERT_",
        ]
        .iter()
        .any(|prefix| key.starts_with(prefix))
}

/// The engine command without values in its argv, and what [`output`] must write to its stdin.
pub(crate) fn command(bin: &str, args: &[String]) -> (Command, String) {
    let private = hide_values(args);
    let mut command = Command::new(bin);
    command.args(&private.args).envs(private.env);
    (command, private.stdin)
}

pub(crate) async fn output(mut command: Command, stdin: String) -> std::io::Result<Output> {
    if stdin.is_empty() {
        return command.output().await;
    }
    let mut child = command
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()?;
    if let Some(mut pipe) = child.stdin.take() {
        // If the CLI ended early, its own error says more than a broken pipe.
        let _ = pipe.write_all(stdin.as_bytes()).await;
    }
    child.wait_with_output().await
}

#[cfg(test)]
mod tests {
    use super::*;

    fn argv(args: &[&str]) -> Vec<String> {
        args.iter().map(|arg| arg.to_string()).collect()
    }

    #[test]
    fn run_takes_values_from_stdin() {
        let got = hide_values(&argv(&[
            "run",
            "-d",
            "--name",
            "web",
            "-e",
            "TOKEN=s3cret=1",
            "-e",
            "EMPTY=",
            "-v",
            "a:/b",
            "-e",
            "PEM=line1\nline2",
            "nginx",
            "-e",
            "X=belongs to the container",
        ]));
        assert_eq!(
            got.args,
            argv(&[
                "run",
                "-d",
                "--name",
                "web",
                "--env-file",
                "/dev/stdin",
                "-v",
                "a:/b",
                "-e",
                "PEM",
                "nginx",
                "-e",
                "X=belongs to the container",
            ])
        );
        assert_eq!(got.stdin, "TOKEN=s3cret=1\nEMPTY=\n");
        assert_eq!(got.env, [("PEM".into(), "line1\nline2".into())]);
    }

    #[test]
    fn build_takes_values_from_the_environment() {
        let got = hide_values(&argv(&[
            "build",
            "-t",
            "app",
            "--build-arg",
            "NPM_TOKEN=s3cret",
            "--build-arg",
            "LD_PRELOAD=/x.so",
            ".",
        ]));
        assert_eq!(
            got.args,
            argv(&[
                "build",
                "-t",
                "app",
                "--build-arg",
                "NPM_TOKEN",
                "--build-arg",
                "LD_PRELOAD=/x.so",
                ".",
            ])
        );
        assert_eq!(got.env, [("NPM_TOKEN".into(), "s3cret".into())]);
        assert!(got.stdin.is_empty());
    }

    #[test]
    fn other_commands_do_not_change() {
        for args in [
            argv(&["exec", "web", "sh", "-e", "A=b"]),
            argv(&["compose", "-p", "x", "-f", "c.yml", "config", "--services"]),
            argv(&["rm", "-f", "web"]),
            argv(&["ps", "-a"]),
        ] {
            let got = hide_values(&args);
            assert_eq!((got.args, got.stdin.as_str()), (args, ""));
        }
    }

    #[tokio::test]
    async fn the_process_receives_the_values() {
        let (mut command, _) = command("sh", &[]);
        command.args(["-c", "cat /dev/stdin; exit 3"]);
        let out = output(command, "A=1\n".into()).await.unwrap();
        assert_eq!(
            (out.stdout.as_slice(), out.status.code()),
            (&b"A=1\n"[..], Some(3))
        );
    }
}
