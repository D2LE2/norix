//! Runs of the scheduled jobs (#482): a container that starts once and ends. The container keeps the state,
//! so an agent that starts again continues with the runs that it finds.

use std::collections::HashMap;
use std::process::Stdio;
use std::sync::{Arc, Mutex};
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use anyhow::{bail, Context, Result};
use tokio::io::AsyncReadExt;
use tokio::process::Command;
use tokio::sync::Notify;
use tokio::time::timeout;
use tracing::{info, warn};

use crate::client::{AgentClient, DesiredJobRun, DesiredJobRuns, NodeState, ObservedJobRun};
use crate::compose_model::project_network_name;
use crate::managed_db_ops::{is_plain_name, last_lines};
use crate::runtime::Runtime;

const LOG_MAX: usize = 64 * 1024;
const REPORT_EVERY: Duration = Duration::from_secs(10);
const PULL_TIME: Duration = Duration::from_secs(15 * 60);
/// A command of the engine can hang.
const COMMAND_TIME: Duration = Duration::from_secs(60);
const RUN_LABEL: &str = "norix.job_run_id";
const DEADLINE_LABEL: &str = "norix.job_deadline";

/// The runs that a task of this process is watching, by container.
static WATCHED: Mutex<Option<HashMap<String, Arc<Notify>>>> = Mutex::new(None);

fn watched<T>(use_it: impl FnOnce(&mut HashMap<String, Arc<Notify>>) -> T) -> T {
    let mut watched = WATCHED.lock().unwrap_or_else(|error| error.into_inner());
    use_it(watched.get_or_insert_default())
}

/// Only the agent gives this name, so it says that a container is a run of a job.
pub(crate) const NAME_PREFIX: &str = "norix-job-";

fn container_name(id: &str, attempt: i32) -> String {
    format!("{NAME_PREFIX}{id}-{attempt}")
}

/// `limited`: apps with a limit of internet access.
pub(crate) fn reconcile(
    runtime: &Runtime,
    client: &AgentClient,
    state: &NodeState,
    desired: Option<&DesiredJobRuns>,
    limited: &[String],
) {
    let Some(desired) = desired else { return };
    let names: Vec<String> = desired
        .runs
        .iter()
        .map(|run| container_name(&run.id, run.attempt))
        .collect();
    for (run, name) in desired.runs.iter().zip(&names) {
        if !is_plain_name(&run.id) {
            warn!(run = %run.id, "invalid name of a run");
            continue;
        }
        let wake = Arc::new(Notify::new());
        let new = watched(|map| match map.contains_key(name) {
            true => false,
            false => map.insert(name.clone(), Arc::clone(&wake)).is_none(),
        });
        if !new {
            continue;
        }
        let job = Job {
            runtime: runtime.clone(),
            client: client.clone(),
            state: state.clone(),
            limited: limited.contains(&run.workload_id),
            run: run.clone(),
            name: name.clone(),
            wake,
        };
        tokio::spawn(async move {
            if let Err(error) = job.follow().await {
                warn!(run = %job.run.id, error = %format!("{error:#}"), "a run of a job goes again");
            }
            watched(|map| map.remove(&job.name));
        });
    }
    // The list can be older than what happened since then, so the panel has the last word: these ask now.
    watched(|map| {
        for (name, wake) in map.iter() {
            if !names.contains(name) {
                wake.notify_one();
            }
        }
    });
    let (runtime, client, state) = (runtime.clone(), client.clone(), state.clone());
    tokio::spawn(async move {
        if let Err(error) = remove_ended(&runtime, &client, &state, &names).await {
            warn!(error = %format!("{error:#}"), "could not look for old runs of jobs");
        }
    });
}

/// Containers of runs that ended for the panel while this agent was not there.
async fn remove_ended(
    runtime: &Runtime,
    client: &AgentClient,
    state: &NodeState,
    desired: &[String],
) -> Result<()> {
    let label = format!("label={RUN_LABEL}");
    let list = engine(
        runtime,
        &["ps", "-a", "--filter", &label, "--format", "{{.Names}}"],
    )
    .await?;
    for name in list.lines() {
        if desired.iter().any(|item| item == name) || watched(|map| map.contains_key(name)) {
            continue;
        }
        let Some((id, attempt)) = name
            .strip_prefix("norix-job-")
            .and_then(|rest| rest.rsplit_once('-'))
            .and_then(|(id, attempt)| Some((id, attempt.parse().ok()?)))
        else {
            continue;
        };
        let report = ObservedJobRun {
            run_id: id.into(),
            attempt,
            status: "running",
            ..Default::default()
        };
        if !client.report_job_run(state, &report).await? {
            info!(container = %name, "removing a run that ended");
            engine(runtime, &["rm", "-f", name]).await?;
        }
    }
    Ok(())
}

async fn engine(runtime: &Runtime, args: &[&str]) -> Result<String> {
    let output = timeout(COMMAND_TIME, runtime.exec_args(args))
        .await
        .with_context(|| format!("{} {} does not answer", runtime.bin(), args[0]))??;
    if !output.success {
        bail!("{}", last_lines(&output.stderr));
    }
    Ok(output.stdout)
}

struct Job {
    runtime: Runtime,
    client: AgentClient,
    state: NodeState,
    limited: bool,
    run: DesiredJobRun,
    name: String,
    wake: Arc<Notify>,
}

/// What the engine knows about the container.
struct Found {
    running: bool,
    exit_code: i32,
    out_of_memory: bool,
    deadline: u64,
}

impl Job {
    /// Until the panel knows how it ended. After an error, the next plan starts here again.
    async fn follow(&self) -> Result<()> {
        if self.find().await?.is_none() {
            if self.run.started {
                return self
                    .end(
                        "lost",
                        "its container is gone: its node or its agent started again in the middle"
                            .into(),
                    )
                    .await;
            }
            // Before the container: a run that the panel counts as started is never started again.
            if !self.report("running", "", String::new(), 0).await? {
                return Ok(());
            }
            if let Err(error) = self.start().await {
                self.remove().await;
                return self.end("start", format!("{error:#}")).await;
            }
        }
        loop {
            let Some(found) = self.find().await? else {
                return self
                    .end("lost", "somebody removed its container".into())
                    .await;
            };
            let left = found.deadline.saturating_sub(now());
            if !found.running {
                return self
                    .finish(&found, left == 0 && matches!(found.exit_code, 137 | 143))
                    .await;
            }
            if left == 0 {
                engine(&self.runtime, &["stop", "-t", "10", &self.name]).await?;
                let found = self.find().await?.context("the container is gone")?;
                return self.finish(&found, true).await;
            }
            let mut wait = Command::new(self.runtime.bin());
            wait.args(["wait", &self.name])
                .stdout(Stdio::null())
                .stderr(Stdio::null())
                .kill_on_drop(true);
            tokio::select! {
                _ = wait.status() => continue,
                () = tokio::time::sleep(REPORT_EVERY.min(Duration::from_secs(left))) => {}
                () = self.wake.notified() => {}
            }
            match self.report("running", "", String::new(), 0).await {
                Ok(true) => {}
                Ok(false) => {
                    info!(run = %self.run.id, "the panel ended this run; stopping it");
                    self.remove().await;
                    return Ok(());
                }
                // The panel can be starting again: the run goes on.
                Err(error) => warn!(run = %self.run.id, %error, "could not report a run"),
            }
        }
    }

    async fn start(&self) -> Result<()> {
        let network = match self.run.network_name.as_str() {
            "" => project_network_name(&self.run.project_id)?,
            name => name.into(),
        };
        self.runtime.ensure_network(&network).await?;
        timeout(PULL_TIME, self.runtime.pull(&self.run.image))
            .await
            .context("the image takes too long to download")??;
        let args = run_args(&self.run, &self.name, &network, self.limited);
        let output = self.runtime.run_args(&args).await?;
        if !output.success {
            bail!("{}", last_lines(&output.stderr));
        }
        info!(run = %self.run.id, attempt = self.run.attempt, "a job started");
        Ok(())
    }

    async fn find(&self) -> Result<Option<Found>> {
        let Some(info) = self.runtime.inspect_any(&self.name).await? else {
            return Ok(None);
        };
        let state = &info["State"];
        let deadline = info["Config"]["Labels"][DEADLINE_LABEL].as_str();
        Ok(Some(Found {
            running: state["Running"] == true,
            exit_code: state["ExitCode"].as_i64().unwrap_or(-1) as i32,
            out_of_memory: state["OOMKilled"] == true,
            deadline: deadline.and_then(|text| text.parse().ok()).unwrap_or(0),
        }))
    }

    async fn finish(&self, found: &Found, late: bool) -> Result<()> {
        let (reason, error) = match (late, found.out_of_memory, found.exit_code) {
            (true, ..) => (
                "timeout",
                format!("it took more than {} seconds", self.run.timeout_seconds),
            ),
            (_, true, _) => (
                "exit",
                format!(
                    "it needed more than {} MB of memory",
                    self.run.memory_limit_mb
                ),
            ),
            (_, _, 0) => ("", String::new()),
            (_, _, code) => ("exit", format!("it ended with code {code}")),
        };
        let status = if reason.is_empty() {
            "succeeded"
        } else {
            "failed"
        };
        self.report(status, reason, error, found.exit_code).await?;
        self.remove().await;
        Ok(())
    }

    async fn end(&self, reason: &'static str, error: String) -> Result<()> {
        self.report("failed", reason, error, 0).await?;
        Ok(())
    }

    async fn report(
        &self,
        status: &'static str,
        reason: &'static str,
        error: String,
        exit_code: i32,
    ) -> Result<bool> {
        let report = ObservedJobRun {
            run_id: self.run.id.clone(),
            attempt: self.run.attempt,
            status,
            reason,
            error,
            exit_code,
            log: self.log().await.unwrap_or_default(),
        };
        self.client.report_job_run(&self.state, &report).await
    }

    async fn remove(&self) {
        if let Err(error) = engine(&self.runtime, &["rm", "-f", &self.name]).await {
            warn!(container = %self.name, %error, "could not remove the container of a job");
        }
    }

    /// The end of what it wrote. Both outputs share a pipe, to keep the order that the engine saw.
    async fn log(&self) -> Result<String> {
        let (reader, writer) = std::io::pipe()?;
        let mut child = Command::new(self.runtime.bin())
            .args(["logs", "--tail", "2000", &self.name])
            .stdin(Stdio::null())
            .stdout(writer.try_clone()?)
            .stderr(writer)
            .kill_on_drop(true)
            .spawn()?;
        let mut reader =
            tokio::fs::File::from_std(std::fs::File::from(std::os::fd::OwnedFd::from(reader)));
        let read = async {
            let mut tail = Vec::new();
            let mut chunk = vec![0; 16 * 1024];
            loop {
                let count = reader.read(&mut chunk).await?;
                if count == 0 {
                    return anyhow::Ok(tail);
                }
                tail.extend_from_slice(&chunk[..count]);
                let extra = tail.len().saturating_sub(LOG_MAX);
                tail.drain(..extra);
            }
        };
        let tail = timeout(COMMAND_TIME, read).await??;
        if !child.wait().await?.success() {
            return Ok(String::new()); // there is no container yet
        }
        Ok(String::from_utf8_lossy(&tail).into_owned())
    }
}

fn now() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .unwrap_or_default()
        .as_secs()
}

fn run_args(run: &DesiredJobRun, name: &str, network: &str, limited: bool) -> Vec<String> {
    let mut args: Vec<String> = [
        "run",
        "-d",
        "--init",
        "--name",
        name,
        "--restart",
        "no",
        "--cap-drop",
        "NET_RAW",
    ]
    .map(String::from)
    .into();
    let mut option = |name: &str, value: String| args.extend([name.into(), value]);
    option("--label", format!("{RUN_LABEL}={}", run.id));
    option(
        "--label",
        format!("norix.job_workload_id={}", run.workload_id),
    );
    option(
        "--label",
        format!(
            "{DEADLINE_LABEL}={}",
            now() + u64::from(run.timeout_seconds)
        ),
    );
    option("--memory", format!("{}m", run.memory_limit_mb.max(64)));
    if run.cpu_shares > 0 {
        option("--cpu-shares", run.cpu_shares.to_string());
    }
    option("--network", network.into());
    for (key, value) in &run.env_vars {
        option("-e", format!("{key}={value}"));
    }
    if run.command.is_empty() {
        args.push(run.image.clone());
        return args;
    }
    option("--entrypoint", "/bin/sh".into());
    args.extend([run.image.clone(), "-c".into()]);
    if limited {
        // A new container of a limited app has no internet until the rules know it, some tenths of a second later.
        args.push(r#"sleep 1; exec /bin/sh -c "$0""#.into());
    }
    args.push(run.command.clone());
    args
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::private_args::hide_values;

    #[test]
    fn the_command_goes_as_one_piece_and_the_values_stay_private() {
        let run = DesiredJobRun {
            id: "r1".into(),
            workload_id: "app".into(),
            image: "shop:1".into(),
            command: "bin/report --all && echo \"$TOKEN\"".into(),
            env_vars: [("TOKEN".to_string(), "secret".to_string())].into(),
            memory_limit_mb: 256,
            timeout_seconds: 60,
            ..Default::default()
        };
        let hidden = hide_values(&run_args(&run, "norix-job-r1-1", "net", false));
        assert!(
            !hidden.args.iter().any(|arg| arg.contains("secret")),
            "{:?}",
            hidden.args
        );
        assert_eq!(hidden.stdin, "TOKEN=secret\n");
        assert_eq!(
            &hidden.args[..5],
            ["run", "-d", "--init", "--name", "norix-job-r1-1"]
        );
        assert!(hidden.args.ends_with(&[
            "--entrypoint".into(),
            "/bin/sh".into(),
            "shop:1".into(),
            "-c".into(),
            run.command.clone()
        ]));

        let only_image = DesiredJobRun {
            command: String::new(),
            ..run
        };
        let args = run_args(&only_image, "x", "net", true);
        assert_eq!(args.last().unwrap(), "shop:1");
        assert!(!args.contains(&"--entrypoint".into()));
    }
}
