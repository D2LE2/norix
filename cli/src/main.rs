mod client;
mod config;
mod doctor;
mod output;

use std::io::{self, Write};
use std::thread;
use std::time::Duration;

use anyhow::{bail, Context, Result};
use clap::{CommandFactory, Parser, Subcommand};
use clap_complete::{generate, Shell};
use serde_json::{json, Value};

use client::ApiClient;
use output::{for_screen, print_value, OutputFormat};

#[derive(Debug, Parser)]
#[command(
    name = "norix",
    version,
    about = "Norix control-plane CLI (Rust) — deploy, logs, nodes, and more"
)]
struct Cli {
    /// Control plane base URL (no /api suffix)
    #[arg(
        long,
        global = true,
        env = "NORIX_API",
        default_value = "http://127.0.0.1:8080"
    )]
    api: String,

    /// Session bearer token (falls back to ~/.norix/token)
    #[arg(long, global = true, env = "NORIX_TOKEN", hide_env_values = true)]
    token: Option<String>,

    #[arg(long, global = true, value_enum, default_value_t = OutputFormat::Text)]
    output: OutputFormat,

    #[command(subcommand)]
    command: Commands,
}

#[derive(Debug, Subcommand)]
enum Commands {
    /// GET /healthz
    Health,
    /// Store API token in ~/.norix/token
    Login {
        #[arg(long)]
        token: Option<String>,
    },
    /// Project commands
    Projects {
        #[command(subcommand)]
        command: ProjectsCmd,
    },
    /// List or inspect workloads
    Workloads {
        #[command(subcommand)]
        command: WorkloadsCmd,
    },
    /// Ask the agent to remove the container; the workload row stays
    Stop {
        #[arg(long)]
        workload_id: String,
    },
    /// Create (optional) and deploy a workload image
    Deploy {
        #[arg(long)]
        project: String,
        #[arg(long)]
        name: String,
        /// Image to run; with --workload-id it replaces the current one
        #[arg(long)]
        image: Option<String>,
        /// Deploy this workload instead of creating one
        #[arg(long)]
        workload_id: Option<String>,
        /// Container port [default: 80 for a new workload, the current one with --workload-id]
        #[arg(long)]
        port: Option<i32>,
    },
    /// Stream or tail workload runtime logs
    Logs {
        #[arg(long)]
        workload_id: String,
        #[arg(long, default_value_t = 100)]
        tail: i32,
        /// Follow new lines (poll)
        #[arg(short = 'f', long)]
        follow: bool,
        #[arg(long, default_value_t = 2)]
        interval: u64,
    },
    /// Reveal plaintext env (owner/admin; audited)
    Env {
        #[arg(long)]
        workload_id: String,
    },
    /// List domains for a project
    Domains {
        #[arg(long)]
        project: String,
    },
    /// List the nodes, stop new apps on one, empty it or remove it
    Nodes {
        #[command(subcommand)]
        command: Option<NodesCmd>,
    },
    /// Back up the volumes of an app, automatically too, and restore them
    Volume {
        #[command(subcommand)]
        command: VolumeCmd,
    },
    /// See and run the scheduled jobs
    Cron {
        #[command(subcommand)]
        command: CronCmd,
    },
    /// Roll back a workload to a release
    Rollback {
        #[arg(long)]
        workload_id: String,
        #[arg(long)]
        release_id: Option<String>,
        /// Use the previous release (index 1) when --release-id is omitted
        #[arg(long, default_value_t = 1)]
        previous: usize,
    },
    /// List release history for a workload
    Releases {
        #[arg(long)]
        workload_id: String,
        #[arg(long, default_value_t = 20)]
        limit: i32,
    },
    /// Experimental: temporary containers for commands. Not safe for code you do not trust (#50)
    Sandbox {
        #[command(subcommand)]
        command: SandboxCmd,
    },
    /// Check this host for Norix prerequisites (read-only; #34)
    Doctor {
        /// Ports Norix must bind (comma-separated)
        #[arg(long, value_delimiter = ',', default_value = "80,443,8080")]
        ports: Vec<u16>,
        /// Also check that this hostname resolves
        #[arg(long)]
        domain: Option<String>,
        /// Path used for the free-disk check
        #[arg(long, default_value = "/")]
        disk_path: String,
    },
    /// Print shell completions
    Completions {
        #[arg(value_enum)]
        shell: Shell,
    },
}

#[derive(Debug, Subcommand)]
enum SandboxCmd {
    /// List sandboxes for a project
    List {
        #[arg(long)]
        project: String,
    },
    /// Create a sandbox (TTL + quotas apply)
    Create {
        #[arg(long)]
        project: String,
        #[arg(long)]
        name: String,
        #[arg(long, default_value = "blank")]
        template: String,
        #[arg(long, default_value_t = 3600)]
        ttl: i32,
        #[arg(long, default_value_t = 1)]
        cpu: i32,
        #[arg(long, default_value_t = 512)]
        memory_mb: i32,
        #[arg(long, default_value = "restricted")]
        egress: String,
    },
    /// Run a command inside an existing sandbox
    Exec {
        #[arg(long)]
        id: String,
        #[arg(long, default_value_t = 60)]
        timeout: i32,
        #[arg(trailing_var_arg = true, allow_hyphen_values = true, required = true)]
        command: Vec<String>,
    },
    /// Destroy a sandbox
    Destroy {
        #[arg(long)]
        id: String,
    },
    /// Create → run command → destroy (prints output; exits with remote exit code)
    Run {
        #[arg(long)]
        project: String,
        #[arg(long)]
        name: Option<String>,
        #[arg(long, default_value = "blank")]
        template: String,
        #[arg(long, default_value_t = 600)]
        ttl: i32,
        #[arg(long, default_value_t = 1)]
        cpu: i32,
        #[arg(long, default_value_t = 512)]
        memory_mb: i32,
        #[arg(long, default_value = "restricted")]
        egress: String,
        #[arg(long, default_value_t = 60)]
        timeout: i32,
        /// Not available yet: commands always run in a container (#342)
        #[arg(long, hide = true)]
        prefer_microvm: bool,
        #[arg(trailing_var_arg = true, allow_hyphen_values = true, required = true)]
        command: Vec<String>,
    },
}

#[derive(Debug, Subcommand)]
enum VolumeCmd {
    /// List the backups and restores of an app, and its schedules
    Ls {
        #[arg(long)]
        workload_id: String,
    },
    /// Back up a volume now
    Backup {
        #[arg(long)]
        workload_id: String,
        #[arg(long)]
        volume: String,
    },
    /// Put a backup in a volume of an app, or in a new volume
    Restore {
        #[arg(long)]
        workload_id: String,
        /// The volume that receives the data
        #[arg(long)]
        volume: String,
        /// Id of the backup, also of another app: see `norix volume ls`
        #[arg(long)]
        backup: String,
        /// Create a volume with this name, and do not touch the current ones
        #[arg(long)]
        new: bool,
        /// Norix stops the app, backs up what the volume has now, and starts the app at the end
        #[arg(long, conflicts_with = "new")]
        stop_app: bool,
        /// Confirm it: the current data of the volume is replaced
        #[arg(long)]
        yes: bool,
    },
    /// Back up a volume automatically
    Schedule {
        #[arg(long)]
        workload_id: String,
        #[arg(long)]
        volume: String,
        /// Five fields as in crontab, in UTC: "0 3 * * *" is every day at 3:00
        #[arg(long, required_unless_present = "off")]
        cron: Option<String>,
        /// How many automatic backups stay, 1 to 100 [default: 7, or the current number]
        #[arg(long, default_value_t = 0, hide_default_value = true)]
        keep: i32,
        /// Stop the automatic backups. It deletes nothing
        #[arg(long, conflicts_with = "cron")]
        off: bool,
    },
    /// Delete a backup from the node or from S3
    DeleteBackup {
        #[arg(long)]
        workload_id: String,
        #[arg(long)]
        backup: String,
        #[arg(long)]
        yes: bool,
    },
}

#[derive(Debug, Subcommand)]
enum CronCmd {
    /// List the jobs: when each one runs, and how the last run ended
    Ls {
        #[arg(long)]
        project_id: Option<String>,
    },
    /// Run a job now
    Run {
        /// Id of the job: see `norix cron ls`
        job: String,
    },
    /// List the last runs of a job
    History { job: String },
    /// Print what a run wrote
    Logs {
        /// Id of the run: see `norix cron history`
        run: String,
    },
}

#[derive(Debug, Subcommand)]
enum NodesCmd {
    /// List the nodes (same as `norix nodes`)
    List,
    /// Pause the node: no new apps, the current ones stay
    Cordon {
        /// Name or id of the node
        node: String,
    },
    /// Use the node again for new apps
    Uncordon {
        /// Name or id of the node
        node: String,
    },
    /// Empty the node: its apps move to other nodes
    Drain {
        /// Name or id of the node
        node: String,
    },
    /// Stop the drain and accept new apps again
    Undrain {
        /// Name or id of the node
        node: String,
    },
    /// Remove the images that nobody needs. Without --yes it only shows them
    Clean {
        /// Name or id
        node: String,
        /// Only show the list
        #[arg(long, conflicts_with = "yes")]
        dry_run: bool,
        #[arg(long)]
        yes: bool,
        /// Let the node do it on its own once a day, or stop it. It removes nothing now
        #[arg(long, value_parser = ["on", "off"], conflicts_with_all = ["yes", "dry_run"])]
        automatic: Option<String>,
    },
    /// Remove an empty node from Norix
    Delete {
        /// Name or id of the node
        node: String,
        /// Confirm it: the server needs a new join token to come back
        #[arg(long)]
        yes: bool,
    },
}

#[derive(Debug, Subcommand)]
enum ProjectsCmd {
    List,
}

#[derive(Debug, Subcommand)]
enum WorkloadsCmd {
    List {
        #[arg(long)]
        project: String,
    },
}

fn main() {
    if let Err(error) = run() {
        eprintln!("error: {error:#}");
        std::process::exit(1);
    }
}

fn run() -> Result<()> {
    let cli = Cli::parse();
    if let Commands::Completions { shell } = cli.command {
        let mut cmd = Cli::command();
        generate(shell, &mut cmd, "norix", &mut io::stdout());
        return Ok(());
    }
    // Doctor runs on the host only, so it works before a token or control plane exists.
    if let Commands::Doctor {
        ports,
        domain,
        disk_path,
    } = &cli.command
    {
        return doctor::run(
            cli.output,
            &doctor::Options {
                ports: ports.clone(),
                domain: domain.clone(),
                disk_path: disk_path.clone(),
            },
        );
    }

    let token = cli
        .token
        .clone()
        .filter(|t| !t.trim().is_empty())
        .or_else(config::read_token);
    let client = ApiClient::new(&cli.api, token)?;

    match cli.command {
        Commands::Health => {
            let (status, body) = client.healthz()?;
            match cli.output {
                OutputFormat::Json => {
                    print_value(cli.output, &json!({"status": status, "body": body}))?
                }
                OutputFormat::Text => println!("{status} {body}"),
            }
            if status >= 300 {
                bail!("unhealthy");
            }
        }
        Commands::Login { token } => {
            let token = token
                .or(cli.token.clone())
                .or_else(|| std::env::var("NORIX_TOKEN").ok())
                .context("pass --token or set NORIX_TOKEN")?;
            let path = config::write_token(&token)?;
            println!("Saved token to {}", path.display());
        }
        Commands::Projects {
            command: ProjectsCmd::List,
        } => {
            client.require_token()?;
            let body = client.connect_json("/v1.ProjectService/ListProjects", &json!({}))?;
            print_value(cli.output, &body)?;
        }
        Commands::Workloads {
            command: WorkloadsCmd::List { project },
        } => {
            client.require_token()?;
            let body = client.connect_json(
                "/v1.WorkloadService/ListWorkloads",
                &json!({ "projectId": project }),
            )?;
            print_value(cli.output, &body)?;
        }
        Commands::Stop { workload_id } => {
            client.require_token()?;
            let body = client.connect_json(
                "/v1.WorkloadService/StopWorkload",
                &json!({ "workloadId": workload_id }),
            )?;
            print_value(cli.output, &body)?;
        }
        Commands::Deploy {
            project,
            name,
            image,
            workload_id,
            port,
        } => {
            client.require_token()?;
            let id = if let Some(id) = workload_id {
                if let Some(image) = image {
                    set_image(&client, &project, &id, &image)?;
                }
                id
            } else {
                let image = image.context("--image is required when creating a new workload")?;
                let created = client.connect_json(
                    "/v1.WorkloadService/CreateWorkload",
                    &json!({
                        "workload": {
                            "projectId": project,
                            "name": name,
                            "imageOrSource": image,
                            "containerPort": port.unwrap_or(80),
                            "sourceKind": "image",
                            "replicaCount": 1,
                            "memoryLimitMb": "512",
                            "cpuShares": 1024
                        }
                    }),
                )?;
                created
                    .pointer("/workload/id")
                    .and_then(Value::as_str)
                    .context("create workload: missing id")?
                    .to_string()
            };
            let deployed = client.connect_json(
                "/v1.WorkloadService/Deploy",
                &json!({
                    "workload": { "id": id },
                    "containerPort": port.unwrap_or(0)
                }),
            )?;
            print_value(cli.output, &deployed)?;
        }
        Commands::Logs {
            workload_id,
            tail,
            follow,
            interval,
        } => {
            client.require_token()?;
            let mut printed: Vec<String> = Vec::new();
            loop {
                let body = client.connect_json(
                    "/v1.WorkloadService/GetWorkloadLogs",
                    &json!({ "workloadId": workload_id, "tailLines": tail }),
                )?;
                let lines = body
                    .get("lines")
                    .and_then(Value::as_array)
                    .cloned()
                    .unwrap_or_default();
                if cli.output == OutputFormat::Json && !follow {
                    print_value(cli.output, &body)?;
                    break;
                }
                let window: Vec<String> = lines
                    .iter()
                    .filter_map(|line| line.as_str().map(str::to_owned))
                    .collect();
                for text in &window[new_log_lines_start(&printed, &window)..] {
                    println!("{}", for_screen(text));
                }
                printed = window;
                let _ = io::stdout().flush();
                if !follow {
                    break;
                }
                thread::sleep(Duration::from_secs(interval.max(1)));
            }
        }
        Commands::Env { workload_id } => {
            client.require_token()?;
            let body = client.connect_json(
                "/v1.WorkloadService/RevealWorkloadEnv",
                &json!({ "workloadId": workload_id }),
            )?;
            print_value(cli.output, &body)?;
        }
        Commands::Domains { project } => {
            client.require_token()?;
            let body = client.connect_json(
                "/v1.WorkloadService/ListDomains",
                &json!({ "projectId": project }),
            )?;
            print_value(cli.output, &body)?;
        }
        Commands::Nodes { command } => {
            client.require_token()?;
            run_nodes(&client, cli.output, command.unwrap_or(NodesCmd::List))?;
        }
        Commands::Volume { command } => {
            client.require_token()?;
            run_volume(&client, cli.output, command)?;
        }
        Commands::Cron { command } => {
            client.require_token()?;
            run_cron(&client, cli.output, command)?;
        }
        Commands::Releases { workload_id, limit } => {
            client.require_token()?;
            let body = client.connect_json(
                "/v1.WorkloadService/ListWorkloadReleases",
                &json!({ "workloadId": workload_id, "limit": limit }),
            )?;
            print_value(cli.output, &body)?;
        }
        Commands::Rollback {
            workload_id,
            release_id,
            previous,
        } => {
            client.require_token()?;
            let release_id = if let Some(id) = release_id {
                id
            } else {
                let body = client.connect_json(
                    "/v1.WorkloadService/ListWorkloadReleases",
                    &json!({ "workloadId": workload_id, "limit": 20 }),
                )?;
                let releases = body
                    .get("releases")
                    .and_then(Value::as_array)
                    .context("no releases")?;
                releases
                    .get(previous)
                    .and_then(|r| r.get("id"))
                    .and_then(Value::as_str)
                    .with_context(|| format!("release index {previous} not found (0 = latest)"))?
                    .to_string()
            };
            let body = client.connect_json(
                "/v1.WorkloadService/RollbackWorkload",
                &json!({ "workloadId": workload_id, "releaseId": release_id }),
            )?;
            print_value(cli.output, &body)?;
        }
        Commands::Sandbox { command } => match command {
            SandboxCmd::List { project } => {
                client.require_token()?;
                let body = client.connect_json(
                    "/v1.SandboxService/ListSandboxes",
                    &json!({ "projectId": project }),
                )?;
                print_value(cli.output, &body)?;
            }
            SandboxCmd::Create {
                project,
                name,
                template,
                ttl,
                cpu,
                memory_mb,
                egress,
            } => {
                client.require_token()?;
                let body = client.connect_json(
                    "/v1.SandboxService/CreateSandbox",
                    &json!({
                        "projectId": project,
                        "name": name,
                        "template": template,
                        "ttlSeconds": ttl,
                        "cpu": cpu,
                        "memoryMb": memory_mb,
                        "egressMode": egress,
                    }),
                )?;
                print_value(cli.output, &body)?;
            }
            SandboxCmd::Exec {
                id,
                timeout,
                command,
            } => {
                client.require_token()?;
                let http_timeout = Duration::from_secs((timeout.max(1) as u64) + 30);
                let body = client.connect_json_timeout(
                    "/v1.SandboxService/ExecSandbox",
                    &json!({
                        "id": id,
                        "command": command,
                        "timeoutSeconds": timeout,
                    }),
                    Some(http_timeout),
                )?;
                let output = body.get("output").and_then(Value::as_str).unwrap_or("");
                let exit_code = body.get("exitCode").and_then(Value::as_i64).unwrap_or(0) as i32;
                if cli.output == OutputFormat::Json {
                    print_value(cli.output, &body)?;
                } else {
                    print!("{}", for_screen(output));
                    let _ = io::stdout().flush();
                }
                if exit_code != 0 {
                    std::process::exit(exit_code.clamp(1, 255));
                }
            }
            SandboxCmd::Destroy { id } => {
                client.require_token()?;
                let body = client
                    .connect_json("/v1.SandboxService/DestroySandbox", &json!({ "id": id }))?;
                print_value(cli.output, &body)?;
            }
            SandboxCmd::Run {
                project,
                name,
                template,
                ttl,
                cpu,
                memory_mb,
                egress,
                timeout,
                prefer_microvm,
                command,
            } => {
                client.require_token()?;
                let http_timeout = Duration::from_secs((timeout.max(1) as u64) + 60);
                let mut payload = json!({
                    "projectId": project,
                    "template": template,
                    "ttlSeconds": ttl,
                    "cpu": cpu,
                    "memoryMb": memory_mb,
                    "egressMode": egress,
                    "command": command,
                    "timeoutSeconds": timeout,
                    "preferMicrovm": prefer_microvm,
                });
                if let Some(name) = name {
                    payload["name"] = json!(name);
                }
                let body = client.connect_json_timeout(
                    "/v1.SandboxService/RunSandbox",
                    &payload,
                    Some(http_timeout),
                )?;
                let output = body.get("output").and_then(Value::as_str).unwrap_or("");
                let exit_code = body.get("exitCode").and_then(Value::as_i64).unwrap_or(0) as i32;
                if cli.output == OutputFormat::Json {
                    print_value(cli.output, &body)?;
                } else {
                    print!("{}", for_screen(output));
                    let _ = io::stdout().flush();
                    if let Some(runtime) = body.get("runtime").and_then(Value::as_str) {
                        eprintln!("norix: sandbox runtime={runtime} exit={exit_code}");
                    }
                }
                if exit_code != 0 {
                    std::process::exit(exit_code.clamp(1, 255));
                }
            }
        },
        Commands::Completions { .. } | Commands::Doctor { .. } => unreachable!(),
    }
    Ok(())
}

/// Index of the first line in `window` that was not part of the previous poll.
///
/// The server returns a sliding window of the last N lines, so the previous
/// window's suffix overlaps the new window's prefix. Returns the length of the
/// longest such overlap (0 when there is none, e.g. after a log reset).
fn new_log_lines_start(previous: &[String], window: &[String]) -> usize {
    let max = previous.len().min(window.len());
    (0..=max)
        .rev()
        .find(|&overlap| previous[previous.len() - overlap..] == window[..overlap])
        .unwrap_or(0)
}

fn run_volume(client: &ApiClient, output: OutputFormat, command: VolumeCmd) -> Result<()> {
    let (procedure, request) = match command {
        VolumeCmd::Ls { workload_id } => {
            let body = client.connect_json(
                "/v1.WorkloadService/ListWorkloadVolumeBackups",
                &json!({ "workloadId": workload_id }),
            )?;
            if output == OutputFormat::Json {
                return print_value(output, &body);
            }
            for line in volume_lines(&body) {
                println!("{}", for_screen(&line));
            }
            return Ok(());
        }
        VolumeCmd::Backup {
            workload_id,
            volume,
        } => (
            "/v1.WorkloadService/BackupWorkloadVolume",
            json!({ "workloadId": workload_id, "volumeName": volume }),
        ),
        VolumeCmd::Restore {
            workload_id,
            volume,
            backup,
            new,
            stop_app,
            yes,
        } => {
            anyhow::ensure!(
                yes || new,
                "this replaces the data that {volume} has now: add --yes, or --new to use another volume"
            );
            (
                "/v1.WorkloadService/RestoreWorkloadVolume",
                json!({ "workloadId": workload_id, "volumeName": volume, "backupId": backup, "newVolume": new, "stopApp": stop_app, "confirm": yes }),
            )
        }
        VolumeCmd::Schedule {
            workload_id,
            volume,
            cron,
            keep,
            ..
        } => (
            "/v1.WorkloadService/SetWorkloadVolumeBackups",
            json!({ "workloadId": workload_id, "volumeName": volume, "schedule": cron.unwrap_or_default(), "keep": keep }),
        ),
        VolumeCmd::DeleteBackup {
            workload_id,
            backup,
            yes,
        } => {
            anyhow::ensure!(yes, "this deletes the backup {backup}: add --yes");
            (
                "/v1.WorkloadService/DeleteWorkloadVolumeBackup",
                json!({ "workloadId": workload_id, "backupId": backup }),
            )
        }
    };
    let body = client.connect_json(procedure, &request)?;
    if output == OutputFormat::Json {
        return print_value(output, &body);
    }
    match (body.get("plan"), body["opId"].as_str()) {
        (Some(plan), _) => println!("{}", for_screen(&plan_line(plan))),
        (_, Some(id)) => println!("{id}\tpending\tsee `norix volume ls`"),
        _ => println!("deleting"),
    }
    Ok(())
}

fn run_cron(client: &ApiClient, output: OutputFormat, command: CronCmd) -> Result<()> {
    let (procedure, request) = match &command {
        CronCmd::Ls { project_id } => (
            "/v1.JobService/ListJobs",
            json!({ "projectId": project_id.clone().unwrap_or_default() }),
        ),
        CronCmd::Run { job } => ("/v1.JobService/RunJob", json!({ "id": job })),
        CronCmd::History { job } => ("/v1.JobService/ListJobRuns", json!({ "jobId": job })),
        CronCmd::Logs { run } => ("/v1.JobService/GetJobRun", json!({ "id": run })),
    };
    let body = client.connect_json(procedure, &request)?;
    if output == OutputFormat::Json {
        return print_value(output, &body);
    }
    let lines = |name: &str, line: fn(&Value) -> String| {
        for item in body[name].as_array().into_iter().flatten() {
            println!("{}", for_screen(&line(item)));
        }
    };
    match command {
        CronCmd::Ls { .. } => lines("jobs", job_line),
        CronCmd::History { .. } => lines("runs", run_line),
        CronCmd::Run { .. } => println!("{}", for_screen(&run_line(&body["run"]))),
        CronCmd::Logs { .. } => print!("{}", for_screen(body["log"].as_str().unwrap_or_default())),
    }
    Ok(())
}

fn joined(fields: &[String]) -> String {
    let fields: Vec<&str> = fields
        .iter()
        .map(String::as_str)
        .filter(|field| !field.is_empty())
        .collect();
    fields.join("\t")
}

fn job_line(job: &Value) -> String {
    let text = |name: &str| job[name].as_str().unwrap_or_default().to_string();
    let next = match (job["paused"] == true, text("nextAt")) {
        (true, _) => "paused".into(),
        (_, next) if next.is_empty() => "never".into(),
        (_, next) => format!("next: {next}"),
    };
    let last = job["lastRun"]["status"].as_str();
    joined(&[
        text("id"),
        text("name"),
        format!("{} ({})", text("schedule"), text("timeZone")),
        next,
        last.map_or("no runs yet".into(), |status| format!("last: {status}")),
    ])
}

fn run_line(run: &Value) -> String {
    let text = |name: &str| run[name].as_str().unwrap_or_default().to_string();
    let attempt = run["attempt"].as_i64().unwrap_or(1);
    joined(&[
        text("id"),
        text("status"),
        if run["manual"] == true {
            "by hand"
        } else {
            "schedule"
        }
        .into(),
        text("createdAt"),
        text("finishedAt"),
        if attempt > 1 {
            format!("attempt {attempt}")
        } else {
            String::new()
        },
        text("error"),
    ])
}

fn volume_lines(body: &Value) -> Vec<String> {
    let items = |name: &str| body[name].as_array().cloned().unwrap_or_default();
    let mut lines: Vec<String> = items("plans").iter().map(plan_line).collect();
    for op in items("operations") {
        let text = |name: &str| op[name].as_str().unwrap_or_default().to_string();
        let place = match (text("kind") == "backup", op["remote"] == true) {
            (false, _) => format!("from {}", text("backupId")),
            (true, true) => "S3".into(),
            (true, false) => format!("only on {}", text("nodeName")),
        };
        // The API writes 64-bit numbers as text.
        let size = format!("{} bytes", text("sizeBytes"));
        let fields = [
            text("id"),
            text("kind"),
            text("volumeName"),
            text("status"),
            text("createdAt"),
            place,
            if text("sizeBytes").is_empty() {
                String::new()
            } else {
                size
            },
            text("error"),
        ];
        let fields: Vec<String> = fields
            .into_iter()
            .filter(|field| !field.is_empty())
            .collect();
        lines.push(fields.join("\t"));
    }
    lines
}

fn plan_line(plan: &Value) -> String {
    let volume = plan["volumeName"].as_str().unwrap_or_default();
    match plan["schedule"].as_str().unwrap_or_default() {
        "" => format!("{volume}\tno automatic backups"),
        schedule => format!(
            "{volume}\tautomatic: {schedule}\tkeeps {}\tnext: {}",
            plan["keep"],
            plan["nextAt"].as_str().unwrap_or("never")
        ),
    }
}

fn run_nodes(client: &ApiClient, output: OutputFormat, command: NodesCmd) -> Result<()> {
    let (procedure, node, flag) = match command {
        NodesCmd::List => {
            let body = client.connect_json("/v1.AgentService/ListNodes", &json!({}))?;
            return print_value(output, &body);
        }
        NodesCmd::Cordon { node } => (
            "/v1.AgentService/CordonNode",
            node,
            json!({"cordoned": true}),
        ),
        NodesCmd::Uncordon { node } => (
            "/v1.AgentService/CordonNode",
            node,
            json!({"cordoned": false}),
        ),
        NodesCmd::Drain { node } => (
            "/v1.AgentService/DrainNode",
            node,
            json!({"draining": true}),
        ),
        NodesCmd::Undrain { node } => (
            "/v1.AgentService/DrainNode",
            node,
            json!({"draining": false}),
        ),
        NodesCmd::Clean {
            node,
            automatic: Some(value),
            ..
        } => (
            "/v1.AgentService/SetNodeImageCleanup",
            node,
            json!({"automatic": value == "on"}),
        ),
        NodesCmd::Clean {
            node, dry_run, yes, ..
        } => {
            return clean_node(client, output, &node, dry_run, yes);
        }
        NodesCmd::Delete { node, yes } => {
            let (id, name) = find_node(client, &node)?;
            anyhow::ensure!(yes, "this removes {name} ({id}) from Norix: add --yes");
            let body =
                client.connect_json("/v1.AgentService/DeleteNode", &json!({ "nodeId": id }))?;
            if output == OutputFormat::Json {
                return print_value(output, &body);
            }
            println!("Removed {name}");
            return Ok(());
        }
    };
    let (id, _) = find_node(client, &node)?;
    let mut request = flag;
    request["nodeId"] = json!(id);
    let body = client.connect_json(procedure, &request)?;
    if output == OutputFormat::Json {
        return print_value(output, &body);
    }
    print_value(output, &json!({ "nodes": [body["node"]] }))?;
    for warning in body["warnings"].as_array().into_iter().flatten() {
        eprintln!("note: {}", for_screen(warning.as_str().unwrap_or_default()));
    }
    Ok(())
}

/// Shows the images that nobody needs, and with `yes` removes exactly those (#732).
fn clean_node(
    client: &ApiClient,
    output: OutputFormat,
    node: &str,
    dry_run: bool,
    yes: bool,
) -> Result<()> {
    let (id, name) = find_node(client, node)?;
    let list = wait_cleanup(client, json!({ "nodeId": id, "listOnly": true }))?;
    let images = list["images"].as_array().map_or(0, Vec::len);
    if dry_run || !yes || images == 0 {
        if output == OutputFormat::Json {
            return print_value(output, &json!({ "cleanup": list }));
        }
        for line in image_lines(&list) {
            println!("{}", for_screen(&line));
        }
        if images > 0 && !dry_run {
            eprintln!("note: nothing was removed from {name}: add --yes");
        }
        return Ok(());
    }
    let done = wait_cleanup(client, json!({ "nodeId": id, "listId": list["id"] }))?;
    if output == OutputFormat::Json {
        return print_value(output, &json!({ "cleanup": done }));
    }
    for line in image_lines(&done) {
        println!("{}", for_screen(&line));
    }
    Ok(())
}

/// Starts it and waits for the node, which answers with its next check-in.
fn wait_cleanup(client: &ApiClient, request: Value) -> Result<Value> {
    let body = client.connect_json("/v1.AgentService/CleanNodeImages", &request)?;
    let mut item = body["cleanup"].clone();
    while item["status"] == "pending" {
        thread::sleep(Duration::from_secs(1));
        let body = client.connect_json(
            "/v1.AgentService/GetNodeImageCleanup",
            &json!({ "id": item["id"] }),
        )?;
        item = body["cleanup"].clone();
    }
    match item["error"].as_str() {
        Some(error) if !error.is_empty() => bail!("the node could not do it: {error}"),
        _ => Ok(item),
    }
}

fn image_lines(cleanup: &Value) -> Vec<String> {
    // The JSON of an int64 is a text, and a zero has no field.
    let number = |value: &Value| value.as_str().and_then(|v| v.parse::<f64>().ok());
    let size = |value: &Value| format!("{:.1} MB", number(value).unwrap_or(0.0) / 1e6);
    let list_only = cleanup["listOnly"] == true;
    let images = cleanup["images"].as_array().cloned().unwrap_or_default();
    let mut lines: Vec<String> = images
        .iter()
        .map(|image| {
            let state = match image["error"].as_str().unwrap_or_default() {
                _ if image["removed"] == true => "removed".to_string(),
                "" => "can be removed".to_string(),
                error => format!("stays: {error}"),
            };
            let name = image["name"].as_str().unwrap_or_default();
            joined(&[name.into(), size(&image["sizeBytes"]), state])
        })
        .collect();
    let total: f64 = images.iter().filter_map(|i| number(&i["sizeBytes"])).sum();
    lines.push(match (images.len(), list_only) {
        (0, _) => "Every image is needed: there is nothing to remove".into(),
        (count, true) => format!("{count} images, at most {:.1} MB", total / 1e6),
        _ => format!("Freed {}", size(&cleanup["freedBytes"])),
    });
    lines
}

/// The id and the name of the node that the user means. A name can be repeated, an id cannot.
fn find_node(client: &ApiClient, wanted: &str) -> Result<(String, String)> {
    let body = client.connect_json("/v1.AgentService/ListNodes", &json!({}))?;
    let nodes: Vec<(&str, &str)> = body["nodes"]
        .as_array()
        .into_iter()
        .flatten()
        .filter_map(|node| Some((node["id"].as_str()?, node["name"].as_str()?)))
        .collect();
    let mut found: Vec<_> = nodes.iter().filter(|(id, _)| *id == wanted).collect();
    if found.is_empty() {
        found = nodes.iter().filter(|(_, name)| *name == wanted).collect();
    }
    match found[..] {
        [(id, name)] => Ok((id.to_string(), name.to_string())),
        [] => bail!("there is no node {wanted:?}: see `norix nodes`"),
        _ => bail!("{} nodes have the name {wanted:?}: use the id", found.len()),
    }
}

/// Changes the image of a workload and keeps the rest of its settings.
fn set_image(client: &ApiClient, project: &str, id: &str, image: &str) -> Result<()> {
    let body = client.connect_json(
        "/v1.WorkloadService/ListWorkloads",
        &json!({ "projectId": project }),
    )?;
    let mut workload = body
        .get("workloads")
        .and_then(Value::as_array)
        .and_then(|list| list.iter().find(|w| w["id"] == id))
        .cloned()
        .with_context(|| format!("workload {id} not found in project {project}"))?;
    anyhow::ensure!(
        workload["sourceKind"] != "git",
        "workload {id} deploys from Git: --image cannot replace it"
    );
    workload["imageOrSource"] = json!(image);
    client.connect_json(
        "/v1.WorkloadService/UpdateWorkload",
        &json!({ "workload": workload }),
    )?;
    Ok(())
}

#[cfg(test)]
mod tests {
    fn strings(items: &[&str]) -> Vec<String> {
        items.iter().map(|s| s.to_string()).collect()
    }

    #[test]
    fn follow_prints_new_lines_when_window_is_full() {
        // Window of 3 lines that slides by two: only d, e are new.
        let prev = strings(&["a", "b", "c"]);
        let next = strings(&["c", "d", "e"]);
        assert_eq!(super::new_log_lines_start(&prev, &next), 1);
    }

    #[test]
    fn follow_handles_growth_reset_and_first_poll() {
        assert_eq!(super::new_log_lines_start(&[], &strings(&["a"])), 0);
        assert_eq!(
            super::new_log_lines_start(&strings(&["a"]), &strings(&["a", "b"])),
            1
        );
        assert_eq!(
            super::new_log_lines_start(&strings(&["a", "b"]), &strings(&["a", "b"])),
            2
        );
        assert_eq!(
            super::new_log_lines_start(&strings(&["x", "y"]), &strings(&["p", "q"])),
            0
        );
    }

    use super::*;
    use httpmock::prelude::*;

    #[test]
    fn health_ok() {
        let server = MockServer::start();
        let mock = server.mock(|when, then| {
            when.method(GET).path("/healthz");
            then.status(200).body("ok");
        });
        let client = ApiClient::new(&server.base_url(), None).unwrap();
        let (status, body) = client.healthz().unwrap();
        assert_eq!(status, 200);
        assert_eq!(body, "ok");
        mock.assert();
    }

    #[test]
    fn list_projects_connect_path() {
        let server = MockServer::start();
        let mock = server.mock(|when, then| {
            when.method(POST)
                .path("/api/v1.ProjectService/ListProjects")
                .header("Connect-Protocol-Version", "1")
                .header("Authorization", "Bearer test-token");
            then.status(200)
                .header("content-type", "application/json")
                .body(r#"{"projects":[{"id":"p1","name":"demo"}]}"#);
        });
        let client = ApiClient::new(&server.base_url(), Some("test-token".into())).unwrap();
        let body = client
            .connect_json("/v1.ProjectService/ListProjects", &json!({}))
            .unwrap();
        assert_eq!(body["projects"][0]["name"], "demo");
        mock.assert();
    }

    #[test]
    fn set_image_keeps_the_other_settings() {
        let server = MockServer::start();
        server.mock(|when, then| {
            when.method(POST)
                .path("/api/v1.WorkloadService/ListWorkloads");
            then.status(200).body(
                r#"{"workloads":[{"id":"w1","imageOrSource":"app:1","containerPort":3000,"replicaCount":2},{"id":"w2","sourceKind":"git"}]}"#,
            );
        });
        let update = server.mock(|when, then| {
            when.method(POST)
                .path("/api/v1.WorkloadService/UpdateWorkload")
                .json_body(json!({"workload": {"id": "w1", "imageOrSource": "app:2", "containerPort": 3000, "replicaCount": 2}}));
            then.status(200).body("{}");
        });
        let client = ApiClient::new(&server.base_url(), Some("t".into())).unwrap();
        set_image(&client, "p1", "w1", "app:2").unwrap();
        update.assert();
        assert!(set_image(&client, "p1", "w2", "app:2").is_err());
        assert!(set_image(&client, "p1", "missing", "app:2").is_err());
    }

    #[test]
    fn sandbox_run_posts_command() {
        let server = MockServer::start();
        let mock = server.mock(|when, then| {
            when.method(POST)
                .path("/api/v1.SandboxService/RunSandbox")
                .json_body(json!({
                    "projectId": "p1",
                    "template": "blank",
                    "ttlSeconds": 600,
                    "cpu": 1,
                    "memoryMb": 512,
                    "egressMode": "restricted",
                    "command": ["echo", "hi"],
                    "timeoutSeconds": 60,
                    "preferMicrovm": true
                }));
            then.status(200).body(
                r#"{"sandbox":{"id":"s1","name":"run-1","status":"destroyed"},"output":"hi\n","exitCode":0,"runtime":"container"}"#,
            );
        });
        let client = ApiClient::new(&server.base_url(), Some("t".into())).unwrap();
        let body = client
            .connect_json(
                "/v1.SandboxService/RunSandbox",
                &json!({
                    "projectId": "p1",
                    "template": "blank",
                    "ttlSeconds": 600,
                    "cpu": 1,
                    "memoryMb": 512,
                    "egressMode": "restricted",
                    "command": ["echo", "hi"],
                    "timeoutSeconds": 60,
                    "preferMicrovm": true
                }),
            )
            .unwrap();
        assert_eq!(body["exitCode"], 0);
        assert_eq!(body["runtime"], "container");
        mock.assert();
    }

    #[test]
    fn deploy_posts_workload_id() {
        let server = MockServer::start();
        let mock = server.mock(|when, then| {
            when.method(POST)
                .path("/api/v1.WorkloadService/Deploy")
                .json_body(json!({"workload":{"id":"w1"},"containerPort":80}));
            then.status(200)
                .body(r#"{"deploymentId":"d1","status":"deploying","hostPort":20000}"#);
        });
        let client = ApiClient::new(&server.base_url(), Some("t".into())).unwrap();
        let body = client
            .connect_json(
                "/v1.WorkloadService/Deploy",
                &json!({"workload":{"id":"w1"},"containerPort":80}),
            )
            .unwrap();
        assert_eq!(body["hostPort"], 20000);
        mock.assert();
    }

    #[test]
    fn normalize_strips_slash() {
        assert_eq!(
            config::normalize_api_base("http://127.0.0.1:8080/"),
            "http://127.0.0.1:8080"
        );
    }

    #[test]
    fn output_text_lists_rows() {
        let value = json!({"projects":[{"id":"1","name":"a","status":"ok"}]});
        print_value(OutputFormat::Text, &value).unwrap();
    }

    #[test]
    fn output_json_pretty() {
        let value = json!({"ok": true});
        print_value(OutputFormat::Json, &value).unwrap();
    }
}
