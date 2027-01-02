//! `norix sandbox` (#414).

use std::collections::BTreeMap;
use std::fs::File;
use std::io::{self, IsTerminal, Read, Write};
use std::path::{Path, PathBuf};
use std::time::Duration;

use anyhow::{bail, ensure, Context, Result};
use base64::{engine::general_purpose::STANDARD as B64, Engine};
use clap::{Args, Subcommand};
use futures_util::{SinkExt, StreamExt};
use serde_json::{json, Value};
use tokio::io::AsyncReadExt;
use tokio_tungstenite::tungstenite::handshake::client::generate_key;
use tokio_tungstenite::tungstenite::protocol::Role;
use tokio_tungstenite::tungstenite::Message;
use tokio_tungstenite::WebSocketStream;

use crate::client::ApiClient;
use crate::output::{for_errors, for_screen, print_value, ready_for, OutputFormat};
use crate::sandbox_batches::BatchCmd;
use crate::sandbox_kits::KitCmd;
use crate::sandbox_models::{find_model, ModelCmd};
use crate::sandbox_triggers::TriggerCmd;

/// What a sandbox can live. A command can take as long.
const LONGEST: Duration = Duration::from_secs(7 * 86400);
/// Its first image has to be downloaded.
pub(crate) const START: Duration = Duration::from_secs(150);

#[derive(Debug, Args)]
pub struct Shape {
    #[arg(long)]
    project: String,
    /// What it starts with: blank, python, node, go, or a template of yours: its name, or name@version
    #[arg(long, default_value = "blank")]
    template: String,
    /// 0: one, or the ones of the copy
    #[arg(long, default_value_t = 0)]
    cpu: i32,
    /// 0: 512, or the one of the copy
    #[arg(long, default_value_t = 0)]
    memory_mb: i32,
    /// Internet: restricted (only what --allow says), open or deny
    #[arg(long, default_value = "restricted")]
    egress: String,
}

/// How a sandbox is, apart from its name and its life.
#[derive(Debug, Args)]
pub struct Kind {
    #[command(flatten)]
    shape: Shape,
    /// A coding agent that opens with `norix sandbox shell`: `norix sandbox agents` has them. Needs --model or
    /// --secret
    #[arg(long)]
    agent: Option<String>,
    /// A model that is connected, by its name or its id, without its key: `norix sandbox model ls`
    #[arg(long)]
    model: Option<String>,
    /// Start with the code of a repository: owner/name of an account of Repositories, or the address of a public one
    #[arg(long)]
    git: Option<String>,
    /// Its branch, tag or commit. Without it, the main branch
    #[arg(long, default_value = "", requires = "git")]
    git_ref: String,
    /// Where the code goes: /root/ and its name, if you do not say it
    #[arg(long, default_value = "", requires = "git")]
    git_path: String,
    /// Save what its commands and its terminals write, without its secrets: `norix sandbox recording ls`
    #[arg(long)]
    record: bool,
    /// Start from this copy, by its name or its id, and not from a template: `norix sandbox snapshot ls`
    #[arg(long)]
    snapshot: Option<String>,
    /// A key that the sandbox never has: api.example.com=VARIABLE sends "Bearer" and the variable of this
    /// terminal, and api.example.com=x-api-key:VARIABLE sends another header. Its programs ask
    /// http://api.example.com.norix:4180
    #[arg(long = "credential")]
    credentials: Vec<String>,
    /// What the credentials are for: "api.example.com POST /v1/chat/*". Without it, everything
    #[arg(long = "credential-allow")]
    credential_rules: Vec<String>,
    /// best-available, require-microvm, require-gvisor or allow-container
    #[arg(long)]
    isolation: Option<String>,
    #[arg(long)]
    disk_mb: Option<i32>,
    /// An address that it can reach, such as example.com or *.example.com:443. It can be repeated
    #[arg(long)]
    allow: Vec<String>,
    /// NAME=value. It can be repeated
    #[arg(long)]
    env: Vec<String>,
    /// The name of a variable of this terminal, whose value is a secret. It can be repeated
    #[arg(long)]
    secret: Vec<String>,
    /// Give it a token to enter a cloud, for this audience: sts.amazonaws.com for AWS
    #[arg(long)]
    identity: Option<String>,
}

#[derive(Debug, Subcommand)]
// There is one in each run: its size does not matter.
#[allow(clippy::large_enum_variant)]
pub enum SandboxCmd {
    /// List the sandboxes of a project
    #[command(visible_alias = "ls")]
    List {
        #[arg(long)]
        project: String,
    },
    /// List the coding agents that can open in a sandbox
    Agents,
    /// Create a sandbox that stays until its time ends
    Create {
        #[command(flatten)]
        kind: Kind,
        #[arg(long)]
        name: String,
        /// A session of this project, by its name or its id. The others find it as <name>.session
        #[arg(long = "in", value_name = "SESSION")]
        session: Option<String>,
        /// Seconds that it lives
        #[arg(long, default_value_t = 3600)]
        ttl: i32,
        /// A volume and its folder: data:/data. It stays when the sandbox ends: `norix sandbox volume ls`
        #[arg(long = "volume")]
        volumes: Vec<String>,
        /// Seconds without use until it stops
        #[arg(long)]
        idle: Option<i32>,
        /// What it does then: stop, or pause with its programs (only with require-microvm)
        #[arg(long)]
        idle_action: Option<String>,
    },
    /// Run a command in a sandbox and show its output while it runs
    Exec {
        /// Its id or its name
        #[arg(long)]
        id: String,
        /// Seconds, or 0 for no limit
        #[arg(long, default_value_t = 60)]
        timeout: i32,
        #[arg(long)]
        env: Vec<String>,
        #[arg(long, default_value = "")]
        cwd: String,
        /// Send what this command receives, up to 1 MiB
        #[arg(short = 'i', long)]
        stdin: bool,
        /// Leave it running, and print its id: `ps`, `logs` and `signal` are for these
        #[arg(long, conflicts_with_all = ["stdin", "timeout"])]
        background: bool,
        #[arg(trailing_var_arg = true, allow_hyphen_values = true, required = true)]
        command: Vec<String>,
    },
    /// Run Python or JavaScript that keeps its variables for the next time, as a notebook does
    Code {
        #[arg(long)]
        id: String,
        /// python or javascript. The sandbox needs the template python or node
        #[arg(long, default_value = "")]
        language: String,
        /// Each one has its own variables
        #[arg(long, default_value = "")]
        context: String,
        /// Seconds until it is interrupted: 300 if you do not say it
        #[arg(long, default_value_t = 0)]
        timeout: i32,
        /// Forget the variables before
        #[arg(long)]
        restart: bool,
        /// Save the images and the pages that it makes in this folder
        #[arg(long)]
        save: Option<std::path::PathBuf>,
        /// The code, and not a file
        #[arg(short = 'e', long = "eval", conflicts_with = "file")]
        code: Option<String>,
        /// Without it, or with "-", the code comes from the input
        file: Option<std::path::PathBuf>,
    },
    /// The programs that run in the background
    Ps {
        #[arg(long)]
        id: String,
    },
    /// What a program in the background wrote: the last 128 KiB
    Logs {
        #[arg(long)]
        id: String,
        /// Its id in `ps`, or how it starts
        #[arg(long)]
        process: String,
        /// Wait for more, until it ends
        #[arg(short = 'f', long)]
        follow: bool,
    },
    /// End a program in the background, or send it another signal
    Signal {
        #[arg(long)]
        id: String,
        #[arg(long)]
        process: String,
        /// TERM, INT, HUP, QUIT, USR1, USR2 or KILL
        #[arg(long, default_value = "TERM")]
        signal: String,
    },
    /// Open a terminal in a sandbox, or its coding agent
    Shell {
        #[arg(long)]
        id: String,
        /// A name for the terminal, to come back to it from here or from another computer. Its program runs
        /// for one hour more without anybody
        #[arg(long)]
        session: Option<String>,
        /// Instead of the shell
        #[arg(trailing_var_arg = true, allow_hyphen_values = true)]
        command: Vec<String>,
    },
    /// Copy a file, to or from a sandbox: `cp data.csv lab:/root/` or `cp lab:/root/out.csv .`
    Cp { from: String, to: String },
    /// List the files of a directory of a sandbox, or make and delete them
    Files {
        #[arg(long)]
        id: String,
        #[arg(default_value = "/root")]
        path: String,
        /// Only this file: its size, its permissions and where a link goes
        #[arg(long, group = "what", requires = "path")]
        stat: bool,
        /// Make this directory
        #[arg(long, group = "what", requires = "path")]
        make_dir: bool,
        /// Delete this file or this empty directory
        #[arg(long, group = "what", requires = "path")]
        rm: bool,
        /// With --rm: the directory with everything inside
        #[arg(long, requires = "rm")]
        recursive: bool,
    },
    /// Stop a sandbox. Its files stay
    Stop {
        #[arg(long)]
        id: String,
    },
    /// Pause a sandbox in a micro-VM: its programs stay where they are, and use no memory
    Pause {
        #[arg(long)]
        id: String,
    },
    /// More sandboxes like this one, that start where it is now
    Fork {
        #[arg(long)]
        id: String,
        #[arg(long, default_value_t = 1)]
        count: i32,
        /// The new ones are name-1, name-2...
        #[arg(long, default_value = "")]
        name: String,
        /// Only its files. The only way for one with secrets, or outside of a micro-VM
        #[arg(long)]
        files_only: bool,
        /// Start from this one, and not from where the sandbox is now: `norix sandbox checkpoint ls`
        #[arg(long, default_value = "")]
        checkpoint: String,
        /// Seconds that they live
        #[arg(long, default_value_t = 3600)]
        ttl: i32,
    },
    /// What happened to a sandbox: its states, its commands and what was strange
    Events {
        /// Without it, of all the sandboxes, and only with --follow
        #[arg(long, required_unless_present = "follow")]
        id: Option<String>,
        /// Stay, and show each one when it happens
        #[arg(long, short)]
        follow: bool,
    },
    /// Where a sandbox went on the internet, and where it could not go
    Destinations {
        #[arg(long)]
        id: String,
        /// Only where it could not go
        #[arg(long)]
        denied: bool,
    },
    /// What a sandbox uses now
    Stats {
        #[arg(long)]
        id: String,
    },
    /// What the sandboxes used in the last days
    Usage {
        #[arg(long, default_value = "")]
        project: String,
        #[arg(long, default_value_t = 30)]
        days: i64,
        /// project, sandbox or day
        #[arg(long, default_value = "sandbox")]
        by: String,
    },
    /// The limits of the network for all the sandboxes. Without options, it shows them
    Limits {
        /// watch: only say what goes over. limit: also refuse it. stop: also stop the sandbox
        #[arg(long)]
        mode: Option<String>,
        /// Connections at the same time of each sandbox. 0: no limit
        #[arg(long)]
        connections: Option<i32>,
        /// Megabits in a second, out. 0: no limit
        #[arg(long)]
        mbit: Option<i32>,
        /// Different destinations in a minute before it looks like a scan. 0: never
        #[arg(long)]
        destinations: Option<i32>,
    },
    /// Where a sandbox would start now, and why not in the other nodes
    Place {
        #[arg(long, default_value = "best-available")]
        isolation: String,
        #[arg(long, default_value_t = 0)]
        cpu: i32,
        #[arg(long, default_value_t = 0)]
        memory_mb: i32,
    },
    /// Change the keys that the node adds to its calls. The ones that are not here go away
    Credentials {
        #[arg(long)]
        id: String,
        /// api.example.com=VARIABLE, or api.example.com=x-api-key:VARIABLE. With only the host, it keeps its value
        #[arg(long = "credential")]
        credentials: Vec<String>,
        /// What they are for: "api.example.com POST /v1/chat/*". Without it, everything
        #[arg(long = "credential-allow")]
        credential_rules: Vec<String>,
    },
    /// Copies of a sandbox, to start others from them
    #[command(subcommand)]
    Snapshot(SnapshotCmd),
    /// What a sandbox can have ready: a browser, a desktop or a server of tools for assistants (MCP)
    #[command(subcommand)]
    Kit(KitCmd),
    /// Save what the screen of a browser or a desktop shows
    Screen {
        #[arg(long)]
        id: String,
        #[arg(long, default_value = "screen.png")]
        file: PathBuf,
    },
    /// Use the mouse and the keyboard of a browser or a desktop
    Input {
        #[arg(long)]
        id: String,
        /// Save the screen after them
        #[arg(long)]
        file: Option<PathBuf>,
        /// One after the other: "click 200 300", "double 20 30", "right 20 30", "move 1 2", "drag 1 2 3 4",
        /// "scroll 200 300 down 3", "type hello", "key ctrl+l", "wait 500"
        #[arg(required = true)]
        actions: Vec<String>,
    },
    /// The same work many times, each one in its own sandbox
    #[command(subcommand)]
    Batch(BatchCmd),
    /// Start a sandbox alone: with a signed webhook, at a time, or with each message of a queue
    #[command(subcommand)]
    Trigger(TriggerCmd),
    /// Sandboxes that work together, with a private network between them
    #[command(subcommand)]
    Session(SessionCmd),
    /// What a sandbox changed in the repository that it started with, and a pull request with it
    #[command(subcommand)]
    Git(GitCmd),
    /// Points where a sandbox can go back to
    #[command(subcommand)]
    Checkpoint(CheckpointCmd),
    /// What its commands and its terminals wrote, if it was made with --record
    #[command(subcommand)]
    Recording(RecordingCmd),
    /// What waits for a person while a sandbox works, and your answer
    #[command(subcommand)]
    Hold(HoldCmd),
    /// The models that the sandboxes use without their key, and how much they can use
    #[command(subcommand)]
    Model(ModelCmd),
    /// Files that stay when a sandbox ends
    #[command(subcommand)]
    Volume(VolumeCmd),
    /// What sandboxes start with, made once
    #[command(subcommand)]
    Template(TemplateCmd),
    /// Sandboxes that are started before you ask for them. They use memory
    #[command(subcommand)]
    Pool(PoolCmd),
    /// What the sandboxes can be: the rules of the organization
    #[command(subcommand)]
    Policy(PolicyCmd),
    /// Start a sandbox that is stopped, or go on with one that is paused
    #[command(visible_alias = "resume")]
    Start {
        #[arg(long)]
        id: String,
    },
    /// Give it that many seconds more, from now
    Extend {
        #[arg(long)]
        id: String,
        #[arg(long)]
        ttl: i32,
    },
    /// Change what it can reach
    Egress {
        #[arg(long)]
        id: String,
        #[arg(long, default_value = "restricted")]
        mode: String,
        #[arg(long)]
        allow: Vec<String>,
    },
    /// Show, open or close the addresses of its ports
    Ports {
        #[arg(long)]
        id: String,
        #[arg(long, conflicts_with = "close")]
        open: Option<i32>,
        /// token, public or private
        #[arg(long, default_value = "token")]
        access: String,
        /// A name of yours for it, with its DNS to the server of the panel: demo.example.com
        #[arg(long, default_value = "", requires = "open")]
        domain: String,
        #[arg(long)]
        close: Option<i32>,
        /// Look in the DNS for the code of its name. When it is there, the port opens
        #[arg(long, conflicts_with_all = ["open", "close"])]
        check: Option<i32>,
    },
    /// Destroy a sandbox, with its files
    #[command(visible_alias = "kill")]
    Destroy {
        #[arg(long)]
        id: String,
    },
    /// Create, run a command and destroy. The exit code is the one of the command
    Run {
        #[command(flatten)]
        shape: Shape,
        #[arg(long)]
        name: Option<String>,
        #[arg(long, default_value_t = 600)]
        ttl: i32,
        #[arg(long, default_value_t = 60)]
        timeout: i32,
        /// Not available yet (#342)
        #[arg(long, hide = true)]
        prefer_microvm: bool,
        #[arg(trailing_var_arg = true, allow_hyphen_values = true, required = true)]
        command: Vec<String>,
    },
}

pub(crate) fn call(
    client: &ApiClient,
    method: &str,
    body: &Value,
    timeout: Duration,
) -> Result<Value> {
    client.connect_json_timeout(&format!("/v1.SandboxService/{method}"), body, Some(timeout))
}

/// The id of a sandbox, from its id or its name.
pub(crate) fn find(client: &ApiClient, text: &str) -> Result<String> {
    if text.len() == 36 && text.chars().all(|c| c.is_ascii_hexdigit() || c == '-') {
        return Ok(text.into());
    }
    let list = call(client, "ListSandboxes", &json!({}), START)?;
    let all = list["sandboxes"].as_array().cloned().unwrap_or_default();
    // Another project can have the same name.
    let ids: Vec<&str> = all
        .iter()
        .filter(|item| item["name"] == text || item["id"] == text)
        .filter(|item| {
            !["destroyed", "expired"].contains(&item["status"].as_str().unwrap_or_default())
        })
        .filter_map(|item| item["id"].as_str())
        .collect();
    match ids[..] {
        [id] => Ok(id.into()),
        [] => bail!("there is no sandbox \"{text}\""),
        _ => bail!(
            "there are {} sandboxes \"{text}\": use the id of one of them",
            ids.len()
        ),
    }
}

pub(crate) fn variables(items: &[String]) -> Result<BTreeMap<&str, &str>> {
    items
        .iter()
        .map(|item| {
            item.split_once('=')
                .with_context(|| format!("\"{item}\" is not NAME=value"))
        })
        .collect()
}

#[derive(Debug, Subcommand)]
pub enum TemplateCmd {
    /// Build a new version, and wait until it is ready
    Build {
        #[arg(long)]
        project: String,
        #[arg(long)]
        name: String,
        /// blank, python, node, go, another template, or an image: image:debian:12-slim
        #[arg(long, default_value = "blank")]
        from: String,
        /// A command that prepares it. Many times: one after the other
        #[arg(long = "run")]
        steps: Vec<String>,
        /// A program that is already running in the sandboxes that start from it. Only in a micro-VM
        #[arg(long, default_value = "")]
        start: String,
        /// The program is ready when this command ends well
        #[arg(long, default_value = "")]
        ready: String,
        #[arg(long, default_value = "")]
        isolation: String,
        #[arg(long, default_value_t = 0)]
        cpu: i32,
        #[arg(long, default_value_t = 0)]
        memory_mb: i32,
        #[arg(long, default_value_t = 0)]
        disk_mb: i32,
        /// NAME=value, for the program and for the commands of its sandboxes. Not for a secret
        #[arg(long)]
        env: Vec<String>,
        /// An address that the build can reach. Without it, the whole internet
        #[arg(long)]
        allow: Vec<String>,
        /// Also encrypted in the place outside of the nodes that Backups has. Other nodes can start from it
        #[arg(long)]
        outside: bool,
    },
    #[command(visible_alias = "ls")]
    List {
        #[arg(long, default_value = "")]
        project: String,
    },
    /// What it was made with, and the end of the output of its build
    Show {
        #[arg(long)]
        project: String,
        /// Its name, or name@version for one version
        template: String,
    },
    /// Build the next version with what the last one was made with: for new packages, or after the hypervisor changed
    Rebuild {
        #[arg(long)]
        project: String,
        template: String,
        /// An address that the build can reach. Norix does not keep the ones of before. Without it, the whole internet
        #[arg(long)]
        allow: Vec<String>,
    },
    /// Delete a template. The sandboxes that started from it do not change
    Rm {
        #[arg(long)]
        project: String,
        /// Its name, or name@version for one version
        template: String,
    },
}

#[derive(Debug, Subcommand)]
pub enum HoldCmd {
    /// The ones that wait. With --all, also the last ones that had an answer
    #[command(visible_alias = "ls")]
    List {
        #[arg(long)]
        id: Option<String>,
        #[arg(long)]
        all: bool,
    },
    /// Say yes. A command cannot be accepted with an access token: sign in to the panel
    Approve {
        /// The id of the question
        hold: String,
        /// How long an address or a key is open: 60 if you do not say it, and at most 1440
        #[arg(long, default_value_t = 0)]
        minutes: i32,
    },
    /// Say no. The same question is a no for 10 minutes
    Deny { hold: String },
}

#[derive(Debug, Subcommand)]
pub enum GitCmd {
    /// The changes, for `git apply`. Without the files of .gitignore
    Diff {
        #[arg(long)]
        id: String,
        /// Only the names of the files, and how many lines
        #[arg(long)]
        stat: bool,
    },
    /// Open a pull request with the changes, in a new branch. Look at `git diff` before
    Propose {
        #[arg(long)]
        id: String,
        #[arg(long)]
        title: String,
        #[arg(long, default_value = "")]
        description: String,
        /// A new one: norix/ and the name of the sandbox, if you do not say it
        #[arg(long, default_value = "")]
        branch: String,
        /// Where it goes: the branch that the sandbox started from, if you do not say it
        #[arg(long, default_value = "")]
        into: String,
        /// Also with files that start something in the server of the repository, such as .github/workflows
        #[arg(long)]
        allow_work: bool,
    },
}

#[derive(Debug, Subcommand)]
pub enum SessionCmd {
    /// Then make its sandboxes with `norix sandbox create --in NAME`
    Create {
        #[arg(long)]
        project: String,
        #[arg(long)]
        name: String,
        /// Seconds that it lives, with all of its sandboxes
        #[arg(long, default_value_t = 3600)]
        ttl: i32,
        /// The most sandboxes: 10 if you do not say it, and at most 20
        #[arg(long, default_value_t = 0)]
        max: i32,
        /// The most processors of all of them together
        #[arg(long, default_value_t = 0)]
        max_cpu: i32,
        #[arg(long, default_value_t = 0)]
        max_memory_mb: i32,
    },
    #[command(visible_alias = "ls")]
    List {
        #[arg(long, default_value = "")]
        project: String,
    },
    /// Give it, and its sandboxes, that many seconds from now
    Extend {
        /// Its name or its id
        session: String,
        #[arg(long)]
        ttl: i32,
    },
    /// End it, with all of its sandboxes and their files. The volumes stay
    #[command(visible_alias = "rm")]
    Destroy { session: String },
}

#[derive(Debug, Subcommand)]
pub enum CheckpointCmd {
    /// Save it as it is now. In a micro-VM without secrets, with its programs too
    Create {
        #[arg(long)]
        id: String,
        /// What comes next
        #[arg(long, default_value = "")]
        label: String,
        /// NAME=value, to find it later. Not for a secret
        #[arg(long)]
        meta: Vec<String>,
        /// Without its programs
        #[arg(long)]
        files_only: bool,
        /// Delete the oldest ones after it, until this many are left
        #[arg(long, default_value_t = 0)]
        keep: i32,
    },
    /// The oldest first. `parentId` says after which one each one is
    #[command(visible_alias = "ls")]
    List {
        #[arg(long)]
        id: String,
    },
    /// Go back. What the sandbox has now is lost, and its volumes do not change
    #[command(visible_alias = "undo")]
    Restore {
        #[arg(long)]
        id: String,
        /// Without it, the one where the sandbox is
        #[arg(default_value = "")]
        checkpoint: String,
    },
    Rm {
        checkpoint: String,
    },
}

#[derive(Debug, Subcommand)]
pub enum RecordingCmd {
    /// The newest first, also of sandboxes that do not exist any more
    #[command(visible_alias = "ls")]
    List {
        /// Only of this sandbox. Of one that does not exist any more: its id
        #[arg(long)]
        id: Option<String>,
        #[arg(long, default_value = "")]
        project: String,
        #[arg(long, default_value_t = 50)]
        limit: i32,
        /// The last id of the page before
        #[arg(long, default_value = "")]
        after: String,
    },
    /// Download one, to see it with `asciinema play FILE`
    Get {
        recording: String,
        /// Without it, to the screen or to a pipe
        #[arg(long, short)]
        file: Option<std::path::PathBuf>,
    },
    /// Delete one before its time. Only an owner who signed in
    Rm { recording: String },
}

#[derive(Debug, Subcommand)]
pub enum PolicyCmd {
    /// Write the rules again. Without options, there are none. Only an owner
    Set {
        /// Only for this project, in addition to the ones of the organization
        #[arg(long, default_value = "")]
        project: String,
        /// The least: require-gvisor or require-microvm
        #[arg(long, default_value = "")]
        isolation: String,
        /// One that they can start with: python, a template of yours, image:ghcr.io/acme/*. Without it, any
        #[arg(long = "template")]
        templates: Vec<String>,
        /// The most of internet: open, restricted or deny
        #[arg(long, default_value = "open")]
        egress: String,
        /// The only addresses that they can open, also @python, @node or @github. With --egress restricted
        #[arg(long)]
        allow: Vec<String>,
        /// What is not permitted can be asked to an owner
        #[arg(long)]
        approvals: bool,
        /// A name that they cannot reach, and that waits for a person when a program looks for it: *.example.com:443
        #[arg(long)]
        hold_address: Vec<String>,
        /// The host of a --credential that waits for a person: api.example.com
        #[arg(long)]
        hold_credential: Vec<String>,
        /// Part of a command of the API that waits for a person: "git push", "rm -rf *"
        #[arg(long)]
        hold_command: Vec<String>,
        /// Record every new sandbox
        #[arg(long)]
        record: bool,
    },
    #[command(visible_alias = "ls")]
    List,
    /// What people asked for and the rules did not permit
    Requests,
    /// Accept a request, for a day. Only an owner
    Approve { id: String },
    /// Say no to a request. Only an owner
    Refuse { id: String },
}

#[derive(Debug, Subcommand)]
pub enum PoolCmd {
    /// Keep some ready for who asks for the same template, isolation and size. 0: none
    Set {
        #[arg(long)]
        project: String,
        #[arg(long, default_value = "blank")]
        template: String,
        #[arg(long)]
        size: i32,
        #[arg(long, default_value = "")]
        isolation: String,
        #[arg(long, default_value_t = 0)]
        cpu: i32,
        #[arg(long, default_value_t = 0)]
        memory_mb: i32,
        #[arg(long, default_value_t = 0)]
        disk_mb: i32,
    },
    #[command(visible_alias = "ls")]
    List {
        #[arg(long, default_value = "")]
        project: String,
    },
}

#[derive(Debug, Subcommand)]
pub enum VolumeCmd {
    /// Make a volume: files that stay when their sandbox ends
    Create {
        #[arg(long)]
        project: String,
        #[arg(long)]
        name: String,
        /// 0: 1024, or the one of --from
        #[arg(long, default_value_t = 0)]
        size_mb: i32,
        /// The isolation of the sandboxes that will have it
        #[arg(long, default_value = "")]
        isolation: String,
        /// With the files of this volume, that no sandbox has now. It is how you make a backup
        #[arg(long, default_value = "")]
        from: String,
    },
    #[command(visible_alias = "ls")]
    List {
        #[arg(long, default_value = "")]
        project: String,
    },
    /// Delete a volume and its files, for ever
    Rm {
        /// Its name or its id
        volume: String,
    },
}

#[derive(Debug, Subcommand)]
pub enum SnapshotCmd {
    /// Copy a sandbox. It goes on
    Create {
        #[arg(long)]
        id: String,
        #[arg(long)]
        name: String,
        /// With its programs where they are now. Only in a micro-VM without secrets
        #[arg(long)]
        memory: bool,
        /// When it is deleted
        #[arg(long, default_value_t = 30)]
        days: i32,
        /// Also encrypted in the place outside of the nodes that Backups has. Other nodes can start from it
        #[arg(long)]
        outside: bool,
    },
    #[command(visible_alias = "ls")]
    List {
        #[arg(long, default_value = "")]
        project: String,
    },
    /// Start a new sandbox from a copy, with its size
    Restore {
        /// Its name or its id
        snapshot: String,
        /// The name of the new sandbox
        #[arg(long)]
        name: String,
        /// How many seconds it lives
        #[arg(long, default_value_t = 3600)]
        ttl: i32,
    },
    /// Delete a copy. The sandboxes that started from it do not change
    Rm {
        /// Its name or its id
        snapshot: String,
    },
}

/// The last version, or the one of name@version.
fn one_template(client: &ApiClient, project: &str, text: &str) -> Result<Value> {
    let (name, version) = match text.split_once('@') {
        Some((name, version)) => (
            name,
            Some(version.parse::<i64>().context("a version is a number")?),
        ),
        None => (text, None),
    };
    let answer = call(
        client,
        "ListSandboxTemplates",
        &json!({ "projectId": project }),
        START,
    )?;
    let found = answer["templates"]
        .as_array()
        .into_iter()
        .flatten()
        .filter(|it| it["name"] == name && version.is_none_or(|wanted| it["version"] == wanted))
        .max_by_key(|it| it["version"].as_i64())
        .with_context(|| format!("there is no template \"{text}\" in the project"))?;
    call(
        client,
        "GetSandboxTemplate",
        &json!({ "id": found["id"] }),
        START,
    )
}

/// Waits until it is ready, and shows its output while it runs.
pub(crate) fn build_template(client: &ApiClient, output: OutputFormat, body: &Value) -> Result<()> {
    let answer = call(client, "BuildSandboxTemplate", body, START)?;
    let id = json!({ "id": answer["template"]["id"] });
    let mut shown = String::new();
    loop {
        let answer = call(client, "GetSandboxTemplate", &id, START)?;
        let template = &answer["template"];
        let log = template["log"].as_str().unwrap_or_default();
        // The panel keeps the end of it: when it is not what comes next, it is shown again.
        let new = log.strip_prefix(shown.as_str()).unwrap_or(log);
        eprint!("{}", for_errors(new));
        shown = log.into();
        match template["state"].as_str() {
            Some("building") => std::thread::sleep(Duration::from_secs(1)),
            Some("ready") => return print_value(output, &answer),
            _ => bail!(
                "the template was not built: {}",
                for_screen(template["message"].as_str().unwrap_or_default())
            ),
        }
    }
}

fn find_snapshot(client: &ApiClient, text: &str) -> Result<String> {
    let answer = call(client, "ListSandboxSnapshots", &json!({}), START)?;
    one_id(&answer["snapshots"], "copy", text)
}

/// By its name or its id.
pub(crate) fn one_id(all: &Value, what: &str, text: &str) -> Result<String> {
    let all = all.as_array().cloned().unwrap_or_default();
    let ids: Vec<&str> = all
        .iter()
        .filter(|it| it["id"] == text || it["name"] == text && it["state"] != "failed")
        .filter_map(|it| it["id"].as_str())
        .collect();
    match ids[..] {
        [id] => Ok(id.into()),
        [] => bail!("there is no {what} \"{text}\""),
        _ => bail!(
            "{} have the name \"{text}\": use the id of the {what}",
            ids.len()
        ),
    }
}

/// The values come from this terminal, and not from the command, that others can see.
fn read_credentials(texts: &[String], rules: &[String]) -> Result<Vec<Value>> {
    let mut out: Vec<Value> = Vec::new();
    for text in texts {
        let (host, from) = text.split_once('=').unwrap_or((text, ""));
        if from.is_empty() {
            out.push(json!({ "host": host }));
            continue;
        }
        let (header, name) = from.split_once(':').unwrap_or(("", from));
        let value = std::env::var(name);
        let value =
            value.with_context(|| format!("the variable {name} is not set in this terminal"))?;
        out.push(match header {
            "" => json!({"host": host, "value": format!("Bearer {value}")}),
            _ => json!({"host": host, "header": header, "value": value}),
        });
    }
    for rule in rules {
        let (host, rule) = rule.split_once(' ').unwrap_or((rule, ""));
        let one = out.iter_mut().find(|it| it["host"] == host);
        let one = one.with_context(|| format!("there is no --credential for {host}"))?;
        match one["allow"].as_array_mut() {
            Some(all) => all.push(rule.into()),
            None => one["allow"] = json!([rule]),
        }
    }
    Ok(out)
}

impl Kind {
    pub(crate) fn body(self, client: &ApiClient) -> Result<Value> {
        let Kind {
            shape,
            agent,
            model,
            git,
            git_ref,
            git_path,
            record,
            snapshot,
            credentials,
            credential_rules,
            isolation,
            disk_mb,
            allow,
            env,
            secret,
            identity,
        } = self;
        let secrets: BTreeMap<&String, String> = secret
            .iter()
            .map(|name| {
                let value = std::env::var(name);
                Ok((
                    name,
                    value.with_context(|| {
                        format!("the variable {name} is not set in this terminal")
                    })?,
                ))
            })
            .collect::<Result<_>>()?;
        let mut body = json!({
            "projectId": shape.project, "template": shape.template,
            "cpu": shape.cpu, "memoryMb": shape.memory_mb, "egressMode": shape.egress,
        });
        let snapshot = snapshot
            .map(|text| find_snapshot(client, &text))
            .transpose()?;
        let model = model.map(|text| find_model(client, &text)).transpose()?;
        // A panel of 1.0.0 does not know the rest.
        for (key, value) in [
            ("agent", json!(agent)),
            ("isolation", json!(isolation)),
            ("snapshotId", json!(snapshot)),
            ("modelId", json!(model)),
            ("record", json!(record)),
            (
                "git",
                json!(git.map(|it| json!({"repository": it, "ref": git_ref, "path": git_path}))),
            ),
            (
                "credentials",
                json!(read_credentials(&credentials, &credential_rules)?),
            ),
            ("diskMb", json!(disk_mb)),
            ("egressAllow", json!(allow)),
            ("env", json!(variables(&env)?)),
            ("secrets", json!(secrets)),
            ("identityAudience", json!(identity)),
        ] {
            if !matches!(&value, Value::Null) && value != json!([]) && value != json!({}) {
                body[key] = value;
            }
        }
        Ok(body)
    }
}

pub fn run(client: &ApiClient, output: OutputFormat, command: SandboxCmd) -> Result<()> {
    client.require_token()?;
    let simple = |method: &str, id: &str, mut body: Value| -> Result<()> {
        body["id"] = find(client, id)?.into();
        print_value(output, &call(client, method, &body, START)?)
    };
    match command {
        SandboxCmd::List { project } => {
            let body = json!({ "projectId": project });
            print_value(output, &call(client, "ListSandboxes", &body, START)?)
        }
        SandboxCmd::Agents => {
            let answer = call(client, "ListSandboxAgents", &json!({}), START)?;
            if output == OutputFormat::Json {
                return print_value(output, &answer);
            }
            for agent in answer["agents"].as_array().into_iter().flatten() {
                let text = |value: &Value| value.as_str().unwrap_or_default().to_string();
                let secrets: Vec<String> = agent["providers"]
                    .as_array()
                    .into_iter()
                    .flatten()
                    .map(|provider| text(&provider["secret"]))
                    .collect();
                println!(
                    "{}\t{} {}\t{}\t{}",
                    text(&agent["id"]),
                    text(&agent["name"]),
                    text(&agent["version"]),
                    secrets.join(" or "),
                    text(&agent["about"]["en"]),
                );
            }
            Ok(())
        }
        SandboxCmd::Create {
            kind,
            name,
            session,
            ttl,
            volumes,
            idle,
            idle_action,
        } => {
            let mut body = kind.body(client)?;
            body["name"] = json!(name);
            body["ttlSeconds"] = json!(ttl);
            let volumes: Vec<Value> = volumes
                .iter()
                .map(|text| {
                    let parts = text.split_once(':');
                    let (volume, path) = parts.context("a volume is written like data:/data")?;
                    Ok(json!({"volume": volume, "path": path}))
                })
                .collect::<Result<_>>()?;
            // A panel of 1.0.0 does not know the rest.
            for (key, value) in [
                ("idleAction", json!(idle_action)),
                ("sessionId", json!(session)),
                ("volumes", json!(volumes)),
                ("idleTimeoutSeconds", json!(idle)),
            ] {
                if !matches!(&value, Value::Null) && value != json!([]) {
                    body[key] = value;
                }
            }
            print_value(output, &call(client, "CreateSandbox", &body, START)?)
        }
        SandboxCmd::Exec {
            id,
            timeout,
            env,
            cwd,
            stdin,
            background,
            command,
        } => {
            if background {
                let body = json!({"id": find(client, &id)?, "command": command, "env": variables(&env)?, "cwd": cwd});
                let answer = call(client, "StartSandboxProcess", &body, START)?;
                if output == OutputFormat::Json {
                    return print_value(output, &answer);
                }
                println!("{}", answer["process"]["id"].as_str().unwrap_or_default());
                return Ok(());
            }
            let mut body =
                json!({"id": find(client, &id)?, "command": command, "timeoutSeconds": timeout});
            // On the server of the panel, and in 1.0.0, the output comes all together at the end.
            let here = json!({ "id": body["id"] });
            let on_node = call(client, "GetSandbox", &here, START).is_ok_and(|answer| {
                answer["sandbox"]["nodeId"]
                    .as_str()
                    .is_some_and(|id| !id.is_empty())
            });
            if output == OutputFormat::Json || !on_node {
                ensure!(
                    env.is_empty() && cwd.is_empty() && !stdin,
                    "--env, --cwd and --stdin need a sandbox on a node, and do not work with --output json"
                );
                let limit = Duration::from_secs(timeout.max(1) as u64 + 150);
                let answer = call(client, "ExecSandbox", &body, limit)?;
                if output == OutputFormat::Json {
                    print_value(output, &answer)?;
                } else {
                    print!(
                        "{}",
                        for_screen(answer["output"].as_str().unwrap_or_default())
                    );
                }
                leave_with(answer["exitCode"].as_i64().unwrap_or(0));
                return Ok(());
            }
            body["env"] = json!(variables(&env)?);
            body["cwd"] = cwd.into();
            if stdin {
                let mut data = Vec::new();
                io::stdin().take((1 << 20) + 1).read_to_end(&mut data)?;
                body["stdin"] = B64.encode(data).into();
            }
            leave_with(stream(
                client,
                &body,
                &mut Screen::new(io::stdout()),
                &mut Screen::new(io::stderr()),
            )?);
            Ok(())
        }
        SandboxCmd::Ps { id } => {
            let answer = processes(client, &find(client, &id)?)?;
            if output == OutputFormat::Json {
                return print_value(output, &json!({ "processes": answer }));
            }
            for it in answer {
                let words = it["command"].as_array().into_iter().flatten();
                let words: Vec<&str> = words.filter_map(Value::as_str).collect();
                let state = match it["running"] == true {
                    true => "running".into(),
                    false => format!("exit {}", it["exitCode"].as_i64().unwrap_or(0)),
                };
                println!(
                    "{}\t{state}\t{}",
                    it["id"].as_str().unwrap_or_default(),
                    for_screen(&words.join(" ").replace('\n', " "))
                );
            }
            Ok(())
        }
        SandboxCmd::Code {
            id,
            language,
            context,
            timeout,
            restart,
            save,
            code,
            file,
        } => {
            let code = match (code, file) {
                (Some(code), _) => code,
                (None, Some(path)) if path.as_os_str() != "-" => {
                    std::fs::read_to_string(&path).context("read the code")?
                }
                (None, None) if restart && io::stdin().is_terminal() => String::new(),
                _ => io::read_to_string(io::stdin())?,
            };
            let body = json!({"id": find(client, &id)?, "code": code, "language": language, "context": context, "timeoutSeconds": timeout, "restart": restart});
            let failed = run_code(client, output, &body, save.as_deref())?;
            leave_with(i64::from(failed));
            Ok(())
        }
        SandboxCmd::Logs {
            id,
            process,
            follow,
        } => {
            let id = find(client, &id)?;
            let process = one_process(client, &id, &process)?;
            let body = json!({"id": id, "processId": process, "noWait": !follow});
            let mut out = Screen::new(io::stdout());
            let mut code = 0;
            frames(client, "FollowSandboxProcess", &body, |message| {
                if let Some(data) = message["output"].as_str() {
                    out.write_all(&B64.decode(data)?)?;
                    out.flush()?;
                }
                if let Some(at) = message["at"].as_str().filter(|at| *at != "0") {
                    eprintln!("norix: the first {at} bytes are not there any more");
                }
                code = message["exit"]["code"].as_i64().unwrap_or(0);
                Ok(())
            })?;
            if follow {
                leave_with(code);
            }
            Ok(())
        }
        SandboxCmd::Signal {
            id,
            process,
            signal,
        } => {
            let found = one_process(client, &find(client, &id)?, &process)?;
            simple(
                "SignalSandboxProcess",
                &id,
                json!({"processId": found, "signal": signal}),
            )
        }
        SandboxCmd::Shell {
            id,
            session,
            command,
        } => {
            let id = find(client, &id)?;
            let runtime = tokio::runtime::Builder::new_current_thread()
                .enable_all()
                .build()?;
            let code = runtime.block_on(terminal(client, &id, session, &command));
            // A thread of it is still waiting for a key.
            runtime.shutdown_background();
            let code = code?;
            std::process::exit(code.clamp(0, 255) as i32)
        }
        SandboxCmd::Cp { from, to } => copy(client, &from, &to),
        SandboxCmd::Files {
            id,
            path,
            stat,
            make_dir,
            rm,
            recursive,
        } => {
            let mut body = json!({"id": find(client, &id)?, "path": path});
            if stat || make_dir || rm {
                let answer = if stat {
                    call(client, "StatSandboxFile", &body, START)?
                } else if make_dir {
                    call(client, "MakeSandboxDir", &body, START)?
                } else {
                    body["recursive"] = json!(recursive);
                    call(client, "DeleteSandboxFile", &body, START)?
                };
                return print_value(output, &answer);
            }
            let answer = call(client, "ListSandboxFiles", &body, START)?;
            if output == OutputFormat::Json {
                return print_value(output, &answer);
            }
            for file in answer["files"].as_array().into_iter().flatten() {
                let name = file["path"].as_str().unwrap_or_default().replace('\n', "?");
                let slash = if file["directory"] == true { "/" } else { "" };
                let size = file["sizeBytes"].as_str().unwrap_or("0");
                println!("{size:>12}  {}{slash}", for_screen(&name));
            }
            if answer["cut"] == true {
                eprintln!("norix: there are more files");
            }
            Ok(())
        }
        SandboxCmd::Stop { id } => simple("StopSandbox", &id, json!({})),
        SandboxCmd::Pause { id } => simple("PauseSandbox", &id, json!({})),
        SandboxCmd::Fork {
            id,
            count,
            name,
            files_only,
            checkpoint,
            ttl,
        } => simple(
            "ForkSandbox",
            &id,
            json!({"count": count, "name": name, "filesOnly": files_only, "checkpointId": checkpoint, "ttlSeconds": ttl}),
        ),
        SandboxCmd::Events { id, follow } => {
            // Also of one that ended: then only its id is good.
            let id = id.map_or(String::new(), |id| find(client, &id).unwrap_or(id));
            if follow {
                return watch_events(client, output, &id);
            }
            let answer = call(client, "ListSandboxEvents", &json!({ "id": id }), START)?;
            table(output, &answer, "events", &["createdAt", "kind", "detail"])
        }
        SandboxCmd::Destinations { id, denied } => {
            let id = find(client, &id).unwrap_or(id);
            let body = json!({"id": id, "denied": denied});
            let answer = call(client, "ListSandboxDestinations", &body, START)?;
            let columns = ["lastAt", "allowed", "attempts", "sentBytes", "to", "port"];
            table(output, &answer, "destinations", &columns)
        }
        SandboxCmd::Stats { id } => simple("GetSandboxMetrics", &id, json!({})),
        SandboxCmd::Usage { project, days, by } => {
            let now = std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH)?;
            let from = now.as_secs() as i64 - days.clamp(1, 400) * 86400;
            let body = json!({"projectId": project, "from": from, "by": by});
            let answer = call(client, "ListSandboxUsage", &body, START)?;
            let columns = [
                "day",
                "projectId",
                "sandboxName",
                "runningSeconds",
                "cpuSeconds",
                "memoryGbHours",
                "sentBytes",
                "receivedBytes",
            ];
            table(output, &answer, "usage", &columns)
        }
        SandboxCmd::Limits {
            mode,
            connections,
            mbit,
            destinations,
        } => {
            let now = call(client, "GetSandboxLimits", &json!({}), START)?;
            let mut limits = now["limits"].clone();
            for (key, value) in [
                ("mode", json!(mode)),
                ("connections", json!(connections)),
                ("mbit", json!(mbit)),
                ("destinations", json!(destinations)),
            ] {
                if !value.is_null() {
                    limits[key] = value;
                }
            }
            if limits == now["limits"] {
                return print_value(output, &now);
            }
            let body = json!({ "limits": limits });
            print_value(output, &call(client, "SetSandboxLimits", &body, START)?)
        }
        SandboxCmd::Place {
            isolation,
            cpu,
            memory_mb,
        } => {
            let body =
                json!({"isolation": isolation, "cpu": cpu, "memoryMb": memory_mb, "explain": true});
            let answer = call(client, "GetSandboxPlace", &body, START)?;
            table(
                output,
                &answer,
                "nodes",
                &["chosen", "nodeName", "tier", "reason"],
            )?;
            if let (OutputFormat::Text, Some(problem)) = (output, answer["problem"].as_str()) {
                bail!("{problem}");
            }
            Ok(())
        }
        SandboxCmd::Credentials {
            id,
            credentials,
            credential_rules,
        } => simple(
            "SetSandboxCredentials",
            &id,
            json!({ "credentials": read_credentials(&credentials, &credential_rules)? }),
        ),
        SandboxCmd::Template(TemplateCmd::Build {
            project,
            name,
            from,
            steps,
            start,
            ready,
            isolation,
            cpu,
            memory_mb,
            disk_mb,
            env,
            allow,
            outside,
        }) => {
            let body = json!({
                "projectId": project, "name": name, "base": from, "steps": steps, "startCommand": start, "readyCommand": ready,
                "isolation": isolation, "cpu": cpu, "memoryMb": memory_mb, "diskMb": disk_mb, "env": variables(&env)?, "egressAllow": allow, "outside": outside,
            });
            build_template(client, output, &body)
        }
        SandboxCmd::Template(TemplateCmd::Show { project, template }) => {
            let found = one_template(client, &project, &template)?;
            if output == OutputFormat::Json {
                return print_value(output, &found);
            }
            let it = &found["template"];
            for (name, value) in it.as_object().into_iter().flatten() {
                match value {
                    Value::String(text) if name != "log" => {
                        println!("{name}: {}", for_screen(text))
                    }
                    Value::String(_) => {}
                    other => println!("{name}: {}", for_screen(&other.to_string())),
                }
            }
            println!("\n{}", for_screen(it["log"].as_str().unwrap_or_default()));
            Ok(())
        }
        SandboxCmd::Template(TemplateCmd::Rebuild {
            project,
            template,
            allow,
        }) => {
            let found = one_template(client, &project, &template)?;
            let mut body = json!({"projectId": project, "egressAllow": allow});
            for key in [
                "name",
                "base",
                "steps",
                "startCommand",
                "readyCommand",
                "cpu",
                "memoryMb",
                "diskMb",
                "env",
                "outside",
            ] {
                body[key] = found["template"][key].clone();
            }
            if let Some(tier @ ("microvm" | "gvisor")) = found["template"]["tier"].as_str() {
                body["isolation"] = json!(format!("require-{tier}"));
            }
            build_template(client, output, &body)
        }
        SandboxCmd::Template(TemplateCmd::List { project }) => {
            let body = json!({ "projectId": project });
            let answer = call(client, "ListSandboxTemplates", &body, START)?;
            let columns = [
                "name", "version", "state", "base", "tier", "memoryMb", "nodeName", "message",
            ];
            table(output, &answer, "templates", &columns)
        }
        SandboxCmd::Template(TemplateCmd::Rm { project, template }) => {
            let (name, version) = template.split_once('@').unwrap_or((&template, "0"));
            let version: i32 = version.parse().context("a version is a number")?;
            let body = json!({"projectId": project, "name": name, "version": version});
            print_value(
                output,
                &call(client, "DeleteSandboxTemplate", &body, START)?,
            )
        }
        SandboxCmd::Policy(PolicyCmd::Set {
            project,
            isolation,
            templates,
            egress,
            allow,
            approvals,
            hold_address,
            hold_credential,
            hold_command,
            record,
        }) => {
            let body = json!({"policy": {
                "projectId": project, "isolation": isolation, "templates": templates, "egressMode": egress, "egressAllow": allow, "approvals": approvals,
                "holds": {"addresses": hold_address, "credentials": hold_credential, "commands": hold_command}, "record": record,
            }});
            print_value(output, &call(client, "SetSandboxPolicy", &body, START)?)
        }
        SandboxCmd::Git(GitCmd::Diff { id, stat }) => {
            let body = json!({"id": find(client, &id)?});
            let answer = call(client, "GetSandboxDiff", &body, Duration::from_secs(330))?;
            if output == OutputFormat::Json {
                return print_value(output, &answer);
            }
            if !stat {
                let patch = answer["patch"].as_str().unwrap_or_default();
                let mut out = Screen::new(io::stdout());
                out.write_all(&B64.decode(patch)?)?;
                return Ok(out.flush()?);
            }
            for it in answer["files"].as_array().into_iter().flatten() {
                let count = |name: &str| it[name].as_i64().unwrap_or(0);
                let name = for_screen(it["path"].as_str().unwrap_or_default()).to_string();
                let lines = match count("additions") {
                    -1 => "binary".to_string(),
                    added => format!("+{added} -{}", count("deletions")),
                };
                println!("{}\t{lines}\t{name}", it["state"].as_str().unwrap_or("-"));
            }
            Ok(())
        }
        SandboxCmd::Git(GitCmd::Propose {
            id,
            title,
            description,
            branch,
            into,
            allow_work,
        }) => {
            let body = json!({
                "id": find(client, &id)?, "title": title, "description": description, "branch": branch, "into": into, "allowWork": allow_work,
            });
            let limit = Duration::from_secs(330);
            let answer = call(client, "OpenSandboxPullRequest", &body, limit)?;
            if output == OutputFormat::Json {
                return print_value(output, &answer);
            }
            println!("{}", for_screen(answer["url"].as_str().unwrap_or("-")));
            Ok(())
        }
        SandboxCmd::Kit(command) => crate::sandbox_kits::run(client, output, command),
        SandboxCmd::Screen { id, file } => crate::sandbox_kits::screen(client, &id, &file),
        SandboxCmd::Input { id, file, actions } => {
            crate::sandbox_kits::input(client, &id, &actions, file.as_deref())
        }
        SandboxCmd::Trigger(command) => crate::sandbox_triggers::run(client, output, command),
        SandboxCmd::Batch(command) => crate::sandbox_batches::run(client, output, command),
        SandboxCmd::Session(SessionCmd::Create {
            project,
            name,
            ttl,
            max,
            max_cpu,
            max_memory_mb,
        }) => {
            let body = json!({"projectId": project, "name": name, "ttlSeconds": ttl, "maxSandboxes": max, "maxCpu": max_cpu, "maxMemoryMb": max_memory_mb});
            print_value(output, &call(client, "CreateSandboxSession", &body, START)?)
        }
        SandboxCmd::Session(SessionCmd::List { project }) => {
            let body = json!({"projectId": project});
            let answer = call(client, "ListSandboxSessions", &body, START)?;
            if output == OutputFormat::Json {
                return print_value(output, &answer);
            }
            for it in answer["sessions"].as_array().into_iter().flatten() {
                let text = |value: &Value| for_screen(value.as_str().unwrap_or("-")).to_string();
                println!("{}\t{}", text(&it["id"]), text(&it["name"]));
                for one in it["sandboxes"].as_array().into_iter().flatten() {
                    println!("  {}\t{}", text(&one["address"]), text(&one["id"]));
                }
            }
            Ok(())
        }
        SandboxCmd::Session(SessionCmd::Extend { session, ttl }) => {
            let body = json!({"id": one_session(client, &session)?, "ttlSeconds": ttl});
            print_value(output, &call(client, "ExtendSandboxSession", &body, START)?)
        }
        SandboxCmd::Session(SessionCmd::Destroy { session }) => {
            let body = json!({"id": one_session(client, &session)?});
            print_value(output, &call(client, "DeleteSandboxSession", &body, START)?)
        }
        SandboxCmd::Checkpoint(CheckpointCmd::Create {
            id,
            label,
            meta,
            files_only,
            keep,
        }) => {
            let id = find(client, &id)?;
            let body = json!({"id": id, "label": label, "metadata": variables(&meta)?, "filesOnly": files_only, "keep": keep});
            let answer = call(
                client,
                "CreateSandboxCheckpoint",
                &body,
                Duration::from_secs(16 * 60),
            )?;
            print_value(output, &answer)
        }
        SandboxCmd::Checkpoint(CheckpointCmd::List { id }) => {
            let body = json!({"id": find(client, &id)?});
            let answer = call(client, "ListSandboxCheckpoints", &body, START)?;
            let columns = [
                "id",
                "current",
                "state",
                "memory",
                "sizeBytes",
                "createdAt",
                "parentId",
                "label",
            ];
            table(output, &answer, "checkpoints", &columns)
        }
        SandboxCmd::Checkpoint(CheckpointCmd::Restore { id, checkpoint }) => simple(
            "RestoreSandboxCheckpoint",
            &id,
            json!({"checkpointId": checkpoint}),
        ),
        SandboxCmd::Checkpoint(CheckpointCmd::Rm { checkpoint }) => {
            let body = json!({"id": checkpoint});
            print_value(
                output,
                &call(client, "DeleteSandboxCheckpoint", &body, START)?,
            )
        }
        SandboxCmd::Recording(RecordingCmd::List {
            id,
            project,
            limit,
            after,
        }) => {
            // One that does not exist any more only has its id.
            let id = id.map(|text| find(client, &text).unwrap_or(text));
            let body = json!({"sandboxId": id.unwrap_or_default(), "projectId": project, "limit": limit, "after": after});
            let answer = call(client, "ListSandboxRecordings", &body, START)?;
            let columns = [
                "id",
                "state",
                "sandboxName",
                "startedAt",
                "bytes",
                "exitCode",
                "cut",
                "command",
            ];
            table(output, &answer, "recordings", &columns)
        }
        SandboxCmd::Recording(RecordingCmd::Get { recording, file }) => {
            let mut to: Box<dyn Write> = match &file {
                Some(path) => Box::new(std::fs::File::create(path).context("save the recording")?),
                None => Box::new(std::io::stdout()),
            };
            let mut part = 0;
            loop {
                let body = json!({"id": recording, "part": part});
                let answer = call(client, "GetSandboxRecording", &body, START)?;
                let data = answer["data"].as_str().unwrap_or_default();
                to.write_all(&B64.decode(data)?)?;
                part = answer["nextPart"].as_i64().unwrap_or(0);
                if part == 0 {
                    break;
                }
            }
            to.flush()?;
            Ok(())
        }
        SandboxCmd::Recording(RecordingCmd::Rm { recording }) => {
            let body = json!({"id": recording});
            print_value(
                output,
                &call(client, "DeleteSandboxRecording", &body, START)?,
            )
        }
        SandboxCmd::Hold(HoldCmd::List { id, all }) => {
            let id = id.map(|text| find(client, &text)).transpose()?;
            let body = json!({"sandboxId": id.unwrap_or_default(), "waiting": !all});
            let answer = call(client, "ListSandboxHolds", &body, START)?;
            let columns = [
                "id",
                "state",
                "sandboxName",
                "kind",
                "what",
                "detail",
                "askedBy",
                "answeredBy",
            ];
            table(output, &answer, "holds", &columns)
        }
        SandboxCmd::Hold(HoldCmd::Approve { hold, minutes }) => {
            let body = json!({"id": hold, "approve": true, "minutes": minutes});
            print_value(output, &call(client, "AnswerSandboxHold", &body, START)?)
        }
        SandboxCmd::Hold(HoldCmd::Deny { hold }) => {
            let body = json!({"id": hold, "approve": false});
            print_value(output, &call(client, "AnswerSandboxHold", &body, START)?)
        }
        SandboxCmd::Model(command) => crate::sandbox_models::run(client, output, command),
        SandboxCmd::Policy(PolicyCmd::List) => {
            let answer = call(client, "ListSandboxPolicies", &json!({}), START)?;
            print_value(output, &answer)
        }
        SandboxCmd::Policy(PolicyCmd::Requests) => {
            let answer = call(client, "ListSandboxApprovals", &json!({}), START)?;
            let columns = ["id", "state", "email", "wants", "answeredBy"];
            table(output, &answer, "approvals", &columns)
        }
        SandboxCmd::Policy(PolicyCmd::Approve { id }) => {
            let body = json!({"id": id, "approve": true});
            print_value(
                output,
                &call(client, "AnswerSandboxApproval", &body, START)?,
            )
        }
        SandboxCmd::Policy(PolicyCmd::Refuse { id }) => {
            let body = json!({"id": id, "approve": false});
            print_value(
                output,
                &call(client, "AnswerSandboxApproval", &body, START)?,
            )
        }
        SandboxCmd::Pool(PoolCmd::Set {
            project,
            template,
            size,
            isolation,
            cpu,
            memory_mb,
            disk_mb,
        }) => {
            let body = json!({"pool": {
                "projectId": project, "template": template, "size": size, "isolation": isolation, "cpu": cpu, "memoryMb": memory_mb, "diskMb": disk_mb,
            }});
            print_value(output, &call(client, "SetSandboxPool", &body, START)?)
        }
        SandboxCmd::Pool(PoolCmd::List { project }) => {
            let body = json!({ "projectId": project });
            let answer = call(client, "ListSandboxPools", &body, START)?;
            let columns = [
                "template",
                "isolation",
                "cpu",
                "memoryMb",
                "size",
                "ready",
                "hits",
                "misses",
                "message",
            ];
            table(output, &answer, "pools", &columns)
        }
        SandboxCmd::Volume(VolumeCmd::Create {
            project,
            name,
            size_mb,
            isolation,
            from,
        }) => {
            let body = json!({"projectId": project, "name": name, "sizeMb": size_mb, "isolation": isolation, "from": from});
            let limit = Duration::from_secs(16 * 60);
            print_value(output, &call(client, "CreateSandboxVolume", &body, limit)?)
        }
        SandboxCmd::Volume(VolumeCmd::List { project }) => {
            let body = json!({ "projectId": project });
            let answer = call(client, "ListSandboxVolumes", &body, START)?;
            table(
                output,
                &answer,
                "volumes",
                &[
                    "id", "name", "state", "sizeMb", "tier", "nodeName", "usedBy",
                ],
            )
        }
        SandboxCmd::Volume(VolumeCmd::Rm { volume }) => {
            let answer = call(client, "ListSandboxVolumes", &json!({}), START)?;
            let body = json!({ "id": one_id(&answer["volumes"], "volume", &volume)? });
            print_value(output, &call(client, "DeleteSandboxVolume", &body, START)?)
        }
        SandboxCmd::Snapshot(SnapshotCmd::Create {
            id,
            name,
            memory,
            days,
            outside,
        }) => {
            let seconds = days.saturating_mul(86400);
            let body = json!({"id": find(client, &id)?, "name": name, "memory": memory, "ttlSeconds": seconds, "outside": outside});
            let limit = Duration::from_secs(if outside { 135 } else { 16 } * 60);
            print_value(output, &call(client, "SnapshotSandbox", &body, limit)?)
        }
        SandboxCmd::Snapshot(SnapshotCmd::List { project }) => {
            let body = json!({ "projectId": project });
            let answer = call(client, "ListSandboxSnapshots", &body, START)?;
            if output == OutputFormat::Json {
                return print_value(output, &answer);
            }
            for it in answer["snapshots"].as_array().into_iter().flatten() {
                let text = |key: &str| it[key].as_str().unwrap_or_default().to_string();
                let size = text("sizeBytes").parse::<u64>().unwrap_or(0) >> 20;
                let what = if it["memory"] == true {
                    "memory"
                } else {
                    "files"
                };
                println!(
                    "{}\t{}\t{}\t{what}\t{size} MB\t{}{}",
                    text("id"),
                    for_screen(&text("name")),
                    text("state"),
                    text("nodeName"),
                    if it["outside"] == true {
                        " and outside"
                    } else {
                        ""
                    },
                );
            }
            Ok(())
        }
        SandboxCmd::Snapshot(SnapshotCmd::Restore {
            snapshot,
            name,
            ttl,
        }) => {
            let answer = call(client, "ListSandboxSnapshots", &json!({}), START)?;
            let id = one_id(&answer["snapshots"], "copy", &snapshot)?;
            let all = answer["snapshots"].as_array().into_iter().flatten();
            let project = all
                .clone()
                .find(|it| it["id"] == id.as_str())
                .map(|it| &it["projectId"]);
            let body =
                json!({"projectId": project, "name": name, "snapshotId": id, "ttlSeconds": ttl});
            print_value(output, &call(client, "CreateSandbox", &body, START)?)
        }
        SandboxCmd::Snapshot(SnapshotCmd::Rm { snapshot }) => {
            let body = json!({ "id": find_snapshot(client, &snapshot)? });
            print_value(
                output,
                &call(client, "DeleteSandboxSnapshot", &body, START)?,
            )
        }
        SandboxCmd::Start { id } => simple("StartSandbox", &id, json!({})),
        SandboxCmd::Extend { id, ttl } => {
            simple("ExtendSandbox", &id, json!({ "ttlSeconds": ttl }))
        }
        SandboxCmd::Egress { id, mode, allow } => simple(
            "SetSandboxEgress",
            &id,
            json!({"egressMode": mode, "egressAllow": allow}),
        ),
        SandboxCmd::Ports {
            id,
            open,
            access,
            domain,
            close,
            check,
        } => match (open, close.or(check)) {
            (_, Some(port)) if check.is_some() => {
                simple("CheckSandboxPort", &id, json!({ "port": port }))
            }
            (Some(port), _) => simple(
                "ExposeSandboxPort",
                &id,
                json!({"port": port, "access": access, "domain": domain}),
            ),
            (_, Some(port)) => simple("CloseSandboxPort", &id, json!({ "port": port })),
            _ => {
                let answer = call(
                    client,
                    "GetSandbox",
                    &json!({"id": find(client, &id)?}),
                    START,
                )?;
                let ports = answer["sandbox"]["ports"]
                    .as_array()
                    .cloned()
                    .unwrap_or_default();
                if output == OutputFormat::Json {
                    return print_value(output, &json!({ "ports": ports }));
                }
                for port in ports {
                    let text = |key: &str| port[key].as_str().unwrap_or_default().to_string();
                    println!("{}\t{}\t{}", port["port"], text("access"), text("url"));
                    if !text("proofName").is_empty() {
                        println!(
                            "\tit does not open yet: create the TXT record {} with {}, and then --check {}",
                            text("proofName"),
                            text("proofValue"),
                            port["port"]
                        );
                    }
                }
                Ok(())
            }
        },
        SandboxCmd::Destroy { id } => simple("DestroySandbox", &id, json!({})),
        SandboxCmd::Run {
            shape,
            name,
            ttl,
            timeout,
            prefer_microvm,
            command,
        } => {
            let mut body = json!({
                "projectId": shape.project, "template": shape.template, "ttlSeconds": ttl, "cpu": shape.cpu,
                "memoryMb": shape.memory_mb, "egressMode": shape.egress, "command": command,
                "timeoutSeconds": timeout, "preferMicrovm": prefer_microvm,
            });
            if let Some(name) = name {
                body["name"] = name.into();
            }
            let limit = Duration::from_secs(timeout.max(1) as u64) + START;
            let answer = call(client, "RunSandbox", &body, limit)?;
            let code = answer["exitCode"].as_i64().unwrap_or(0);
            if output == OutputFormat::Json {
                print_value(output, &answer)?;
            } else {
                print!(
                    "{}",
                    for_screen(answer["output"].as_str().unwrap_or_default())
                );
                if let Some(runtime) = answer["runtime"].as_str() {
                    eprintln!("norix: sandbox runtime={runtime} exit={code}");
                }
            }
            leave_with(code);
            Ok(())
        }
    }
}

/// The columns of a list, one line for each one. What a sandbox wrote cannot give orders to the terminal.
fn one_session(client: &ApiClient, text: &str) -> Result<String> {
    let answer = call(client, "ListSandboxSessions", &json!({}), START)?;
    one_id(&answer["sessions"], "session", text)
}

/// Shows the answer while it comes, and says if the code failed.
fn run_code(
    client: &ApiClient,
    output: OutputFormat,
    body: &Value,
    save: Option<&std::path::Path>,
) -> Result<bool> {
    if let Some(folder) = save {
        std::fs::create_dir_all(folder).context("the folder of --save")?;
    }
    let mut files = 0;
    let mut keep = |data: &Value| -> Result<()> {
        for (kind, content) in data.as_object().into_iter().flatten() {
            let (Some(folder), Some(content)) = (save, content.as_str()) else {
                continue;
            };
            let (end, bytes) = match kind.as_str() {
                "image/png" => ("png", B64.decode(content)?),
                "image/jpeg" => ("jpg", B64.decode(content)?),
                "image/svg+xml" => ("svg", content.as_bytes().to_vec()),
                "text/html" => ("html", content.as_bytes().to_vec()),
                _ => continue,
            };
            files += 1;
            let path = folder.join(format!("{files}.{end}"));
            std::fs::write(&path, bytes).context("save an output")?;
            eprintln!("norix: saved {}", path.display());
        }
        Ok(())
    };
    if output == OutputFormat::Json {
        let seconds = body["timeoutSeconds"].as_u64().filter(|it| *it > 0);
        let limit = Duration::from_secs(seconds.unwrap_or(300)) + START;
        let answer = call(client, "RunSandboxCode", body, limit)?;
        for it in answer["outputs"].as_array().into_iter().flatten() {
            keep(&it["data"])?;
        }
        print_value(output, &answer)?;
        let end = &answer["end"];
        return Ok(!answer["error"].is_null() || end["timedOut"] == true || end["lost"] == true);
    }
    let mut failed = false;
    let (mut out, mut err) = (Screen::new(io::stdout()), Screen::new(io::stderr()));
    frames(client, "StreamSandboxCode", body, |message| {
        if !message["error"].is_null() || message["end"]["timedOut"] == true {
            failed = true;
        }
        let data = &message["output"]["data"];
        keep(data)?;
        if let Some(part) = message["stdout"].as_str() {
            out.write_all(&B64.decode(part)?)?;
        }
        if let Some(part) = message["stderr"].as_str() {
            err.write_all(&B64.decode(part)?)?;
        }
        if let Some(text) = data["text/plain"].as_str() {
            writeln!(out, "{text}")?;
        }
        if let Some(error) = message["error"].as_object() {
            let text = |name: &str| error.get(name).and_then(Value::as_str).unwrap_or_default();
            match text("traceback") {
                "" => writeln!(err, "{}: {}", text("name"), text("value"))?,
                all => writeln!(err, "{}", all.trim_end())?,
            }
        }
        if message["end"]["timedOut"] == true {
            eprintln!("norix: it reached its limit of time. Its variables are still there");
        } else if message["end"]["lost"] == true {
            failed = true;
            eprintln!("norix: the program ended, and its variables are lost");
        }
        out.flush()?;
        err.flush()?;
        Ok(())
    })?;
    Ok(failed)
}

/// Until the sandbox ends, or somebody stops it. The panel closes the connection from time to time.
fn watch_events(client: &ApiClient, output: OutputFormat, id: &str) -> Result<()> {
    let mut after = json!(0);
    loop {
        let mut ended = false;
        let body = json!({"id": id, "after": after});
        frames(client, "WatchSandboxEvents", &body, |message| {
            if !message["after"].is_null() {
                after = message["after"].clone();
            }
            let event = &message["event"];
            if event.is_null() {
                return Ok(());
            }
            if output == OutputFormat::Json {
                println!("{message}");
            } else {
                let text = |value: &Value| {
                    for_screen(
                        &value
                            .as_str()
                            .unwrap_or_default()
                            .replace(['\n', '\t'], " "),
                    )
                    .to_string()
                };
                let (name, kind, detail) = (
                    text(&message["sandboxName"]),
                    text(&event["kind"]),
                    text(&event["detail"]),
                );
                println!("{}\t{name}\t{kind}\t{detail}", text(&event["createdAt"]));
            }
            ended = !id.is_empty() && (event["kind"] == "deleted" || event["kind"] == "expired");
            Ok(())
        })?;
        if ended {
            return Ok(());
        }
    }
}

pub(crate) fn table(
    output: OutputFormat,
    answer: &Value,
    key: &str,
    columns: &[&str],
) -> Result<()> {
    if output == OutputFormat::Json {
        return print_value(output, answer);
    }
    println!("{}", columns.join("\t"));
    for item in answer[key].as_array().into_iter().flatten() {
        let cells: Vec<String> = columns
            .iter()
            .map(|column| match &item[*column] {
                Value::String(text) => for_screen(&text.replace(['\n', '\t'], " ")).to_string(),
                // The API leaves out what is zero or false.
                Value::Null => "-".into(),
                Value::Number(number) if number.is_f64() => {
                    format!("{:.2}", number.as_f64().unwrap_or(0.0))
                }
                other => other.to_string(),
            })
            .collect();
        println!("{}", cells.join("\t"));
    }
    Ok(())
}

fn processes(client: &ApiClient, id: &str) -> Result<Vec<Value>> {
    let answer = call(client, "ListSandboxProcesses", &json!({ "id": id }), START)?;
    Ok(answer["processes"].as_array().cloned().unwrap_or_default())
}

fn one_process(client: &ApiClient, id: &str, text: &str) -> Result<String> {
    let all = processes(client, id)?;
    let ids: Vec<&str> = all
        .iter()
        .filter_map(|it| it["id"].as_str())
        .filter(|it| !text.is_empty() && it.starts_with(text))
        .collect();
    match ids[..] {
        [id] => Ok(id.into()),
        [] => bail!("there is no program \"{text}\" in the background"),
        _ => bail!("{} programs start with \"{text}\"", ids.len()),
    }
}

pub(crate) fn leave_with(code: i64) {
    let _ = io::stdout().flush();
    if code != 0 {
        std::process::exit(code.clamp(1, 255) as i32);
    }
}

/// The output of a program, without orders for this terminal. A file gets it as it is.
/// It keeps the first bytes of a letter whose other ones have not come.
struct Screen<W> {
    to: W,
    terminal: bool,
    rest: Vec<u8>,
}

impl<W: Write + IsTerminal> Screen<W> {
    fn new(to: W) -> Self {
        let terminal = to.is_terminal();
        Self {
            to,
            terminal,
            rest: Vec::new(),
        }
    }
}

impl<W: Write> Write for Screen<W> {
    fn write(&mut self, data: &[u8]) -> io::Result<usize> {
        if self.terminal {
            self.rest.extend(data);
            let whole = match std::str::from_utf8(&self.rest) {
                Err(error) if error.error_len().is_none() => error.valid_up_to(),
                _ => self.rest.len(),
            };
            let rest = self.rest.split_off(whole);
            let text = String::from_utf8_lossy(&self.rest);
            self.to.write_all(ready_for(true, &text).as_bytes())?;
            self.rest = rest;
        } else {
            self.to.write_all(data)?;
        }
        Ok(data.len())
    }

    fn flush(&mut self) -> io::Result<()> {
        self.to.flush()
    }
}

/// Each message of an answer that comes little by little.
fn frames(
    client: &ApiClient,
    method: &str,
    body: &Value,
    mut each: impl FnMut(&Value) -> Result<()>,
) -> Result<()> {
    let text = serde_json::to_vec(body)?;
    let mut frame = vec![0];
    frame.extend((text.len() as u32).to_be_bytes());
    frame.extend(text);
    let request = client
        .request(
            reqwest::Method::POST,
            &format!("/api/v1.SandboxService/{method}"),
        )
        .header("Content-Type", "application/connect+json")
        .timeout(LONGEST)
        .body(frame);
    let mut answer = client.send(request)?;
    loop {
        // One byte says if it is the end, and four the size.
        let mut head = [0; 5];
        answer
            .read_exact(&mut head)
            .context("the panel closed the connection before the command ended")?;
        let mut message =
            vec![0; u32::from_be_bytes([head[1], head[2], head[3], head[4]]) as usize];
        answer.read_exact(&mut message)?;
        let message: Value = serde_json::from_slice(&message).context("decode the output")?;
        if head[0] & 2 != 0 {
            if let Some(problem) = message["error"]["message"].as_str() {
                bail!("{problem}");
            }
            return Ok(());
        }
        each(&message)?;
    }
}

/// Runs a command and writes its output as it comes. Returns its exit code.
fn stream(
    client: &ApiClient,
    body: &Value,
    out: &mut impl Write,
    err: &mut impl Write,
) -> Result<i64> {
    let mut code = None;
    frames(client, "StreamExecSandbox", body, |message| {
        for (key, to) in [
            ("stdout", &mut *out as &mut dyn Write),
            ("stderr", &mut *err),
        ] {
            if let Some(data) = message[key].as_str() {
                to.write_all(&B64.decode(data)?)?;
                to.flush()?;
            }
        }
        if message["exit"].is_object() {
            code = Some(message["exit"]["code"].as_i64().unwrap_or(0));
            if message["exit"]["timedOut"] == true {
                writeln!(
                    err,
                    "norix: the command reached its limit of time (--timeout)"
                )?;
            }
        }
        Ok(())
    })?;
    code.context("the command has no exit code")
}

/// `lab:/root/file` is in the sandbox "lab". On Windows, `C:\file` is not.
fn remote(text: &str) -> Option<(&str, &str)> {
    text.split_once(':')
        .filter(|(_, path)| path.starts_with('/'))
}

/// The file of before stays if this one does not arrive complete.
pub(crate) fn save(mut answer: reqwest::blocking::Response, target: &Path) -> Result<()> {
    let part = part_of(target);
    let done = File::create(&part)
        .with_context(|| format!("write {}", part.display()))
        .and_then(|mut file| {
            answer
                .copy_to(&mut file)
                .context("the file did not arrive complete")
        })
        .and_then(|_| std::fs::rename(&part, target).context("save the file"));
    if done.is_err() {
        let _ = std::fs::remove_file(&part);
    }
    done
}

fn copy(client: &ApiClient, from: &str, to: &str) -> Result<()> {
    let name = |path: &str| {
        path.rsplit(['/', '\\'])
            .next()
            .unwrap_or_default()
            .to_string()
    };
    let request = |method, id: &str, path: &str| -> Result<_> {
        let url = format!("/api/sandboxes/{}/files", find(client, id)?);
        Ok(client
            .request(method, &url)
            .query(&[("path", path)])
            .timeout(LONGEST))
    };
    match (remote(from), remote(to)) {
        (None, Some((id, path))) => {
            let file = File::open(from).with_context(|| format!("open {from}"))?;
            ensure!(
                !file.metadata()?.is_dir(),
                "{from} is a directory: copy a file, such as a .tar"
            );
            let path = if path.ends_with('/') {
                format!("{path}{}", name(from))
            } else {
                path.into()
            };
            client.send(request(reqwest::Method::PUT, id, &path)?.body(file))?;
        }
        (Some((id, path)), None) => {
            let mut target = PathBuf::from(to);
            if target.is_dir() {
                target.push(name(path));
            }
            ensure!(!name(path).is_empty(), "{path} has no name of a file");
            save(
                client.send(request(reqwest::Method::GET, id, path)?)?,
                &target,
            )?;
        }
        _ => bail!("one of the two must be in a sandbox, such as lab:/root/file"),
    }
    Ok(())
}

fn part_of(target: &Path) -> PathBuf {
    let mut name = target.as_os_str().to_owned();
    name.push(".norix-part");
    name.into()
}

/// Gives the terminal back as it was, also after an error.
struct RawTerminal;

impl Drop for RawTerminal {
    fn drop(&mut self) {
        let _ = crossterm::terminal::disable_raw_mode();
    }
}

/// The panel sends a ping every 30 seconds.
const SILENCE: Duration = Duration::from_secs(75);
/// How long it tries to come back.
const BACK: Duration = Duration::from_secs(600);

enum Visit {
    Exit(i64),
    /// The connection ended and the program did not.
    Cut,
}

fn terminal_size() -> (u16, u16) {
    crossterm::terminal::size().unwrap_or((80, 24))
}

async fn terminal(
    client: &ApiClient,
    id: &str,
    session: Option<String>,
    command: &[String],
) -> Result<i64> {
    let session = session.unwrap_or_else(|| {
        let random = generate_key();
        random.chars().filter(char::is_ascii_alphanumeric).collect()
    });
    let mut socket = open_terminal(client, id).await?;
    let raw = crossterm::terminal::enable_raw_mode()
        .ok()
        .map(|()| RawTerminal);
    let mut input = tokio::io::stdin();
    let mut open = true;
    // How much of the output is here, when the panel says it.
    let mut seen = None;
    loop {
        let size = terminal_size();
        let first = json!({"columns": size.0, "rows": size.1, "command": command, "session": session, "seen": seen});
        let visit = visit(
            socket,
            first,
            size,
            &mut seen,
            &mut input,
            &mut open,
            raw.is_some(),
        );
        if let Visit::Exit(code) = visit.await? {
            return Ok(code);
        }
        ensure!(seen.is_some(), "the panel closed the terminal");
        eprint!("\r\n[norix] The connection was lost. Trying again; Ctrl+C to leave.\r\n");
        let back = tokio::select! {
            back = tokio::time::timeout(BACK, come_back(client, id)) => back.ok().transpose()?,
            () = asked_to_leave(&mut input), if raw.is_some() && open => None,
        };
        socket = back.with_context(|| {
            format!("the program is still running for one hour: norix sandbox shell --id {id} --session {session}")
        })?;
        eprint!("[norix] Connected again.\r\n");
    }
}

async fn asked_to_leave(input: &mut tokio::io::Stdin) {
    let mut buffer = [0; 256];
    loop {
        match input.read(&mut buffer).await {
            Ok(count @ 1..) if !buffer[..count].contains(&3) => {}
            _ => return,
        }
    }
}

type Socket = WebSocketStream<reqwest::Upgraded>;

async fn come_back(client: &ApiClient, id: &str) -> Result<Socket> {
    loop {
        match open_terminal(client, id).await {
            // No answer, or the panel or the node are starting.
            Err(error) if error.is::<reqwest::Error>() || error.is::<io::Error>() => {
                tokio::time::sleep(Duration::from_secs(2)).await;
            }
            other => return other,
        }
    }
}

async fn open_terminal(client: &ApiClient, id: &str) -> Result<Socket> {
    let answer = reqwest::Client::new()
        .get(client.url(&format!("/api/sandboxes/{id}/terminal")))
        .bearer_auth(client.require_token()?)
        .header("Connection", "Upgrade")
        .header("Upgrade", "websocket")
        .header("Sec-WebSocket-Version", "13")
        .header("Sec-WebSocket-Key", generate_key())
        .send()
        .await
        .context("connect with the panel")?;
    let status = answer.status();
    if status.as_u16() != 101 {
        let body: Value = answer.json().await.unwrap_or_default();
        let message = body["message"]
            .as_str()
            .unwrap_or("the panel did not open the terminal");
        let message = format!("{message} ({status})");
        if matches!(status.as_u16(), 502..=504) {
            return Err(io::Error::other(message).into());
        }
        bail!(message);
    }
    let stream = answer.upgrade().await?;
    Ok(WebSocketStream::from_raw_socket(stream, Role::Client, None).await)
}

async fn visit(
    socket: Socket,
    first: Value,
    mut last: (u16, u16),
    seen: &mut Option<u64>,
    input: &mut tokio::io::Stdin,
    open: &mut bool,
    raw: bool,
) -> Result<Visit> {
    let (mut keys, mut screen) = socket.split();
    let mut buffer = [0; 4096];
    let mut look = tokio::time::interval(Duration::from_millis(300));
    let mut send = Some(Message::Text(first.to_string().into()));
    let silence = tokio::time::sleep(SILENCE);
    tokio::pin!(silence);
    loop {
        if let Some(message) = send.take() {
            if keys.send(message).await.is_err() {
                return Ok(Visit::Cut);
            }
        }
        tokio::select! {
            count = input.read(&mut buffer), if *open => match count? {
                0 => {
                    *open = false;
                    // The end of a file is Ctrl+D for the shell.
                    send = (!raw).then(|| Message::Binary(vec![4].into()));
                }
                count => send = Some(Message::Binary(buffer[..count].to_vec().into())),
            },
            _ = look.tick() => if terminal_size() != last {
                last = terminal_size();
                let text = json!({"columns": last.0, "rows": last.1}).to_string();
                send = Some(Message::Text(text.into()));
            },
            () = &mut silence => return Ok(Visit::Cut),
            message = screen.next() => {
                silence.as_mut().reset(tokio::time::Instant::now() + SILENCE);
                match message {
                    Some(Ok(Message::Binary(data))) => {
                        let mut out = io::stdout();
                        out.write_all(&data)?;
                        out.flush()?;
                        if let Some(seen) = seen {
                            *seen += data.len() as u64;
                        }
                    }
                    Some(Ok(Message::Text(text))) => {
                        let said: Value = serde_json::from_str(&text)?;
                        if let Some(at) = said["at"].as_u64() {
                            *seen = Some(at);
                        } else if let Some(problem) = said["error"].as_str() {
                            if said["code"] == "unavailable" && seen.is_some() {
                                return Ok(Visit::Cut);
                            }
                            bail!("{problem}");
                        } else {
                            return Ok(Visit::Exit(said["exit"].as_i64().unwrap_or(0)));
                        }
                    }
                    Some(Ok(Message::Ping(_))) => if keys.flush().await.is_err() {
                        return Ok(Visit::Cut);
                    },
                    Some(Ok(Message::Close(_)) | Err(_)) | None => return Ok(Visit::Cut),
                    Some(Ok(_)) => {}
                }
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use httpmock::prelude::*;

    const ID: &str = "11111111-2222-3333-4444-555555555555";

    fn frame(end: bool, text: &str) -> Vec<u8> {
        let mut out = vec![if end { 2 } else { 0 }];
        out.extend((text.len() as u32).to_be_bytes());
        out.extend(text.as_bytes());
        out
    }

    fn api(server: &MockServer) -> ApiClient {
        ApiClient::new(&server.base_url(), Some("t".into())).unwrap()
    }

    #[test]
    fn a_name_is_as_good_as_an_id() {
        let server = MockServer::start();
        server.mock(|when, then| {
            when.method(POST).path("/api/v1.SandboxService/ListSandboxes");
            then.status(200).body(
                r#"{"sandboxes":[{"id":"1","name":"lab","status":"destroyed"},{"id":"2","name":"lab","status":"ready"},
                    {"id":"3","name":"two","status":"ready"},{"id":"4","name":"two","status":"stopped"}]}"#,
            );
        });
        let client = api(&server);
        assert_eq!(find(&client, ID).unwrap(), ID);
        assert_eq!(find(&client, "lab").unwrap(), "2");
        assert!(find(&client, "two")
            .unwrap_err()
            .to_string()
            .contains("2 sandboxes"));
        assert!(find(&client, "none").is_err());
    }

    #[test]
    fn shows_the_output_while_it_comes() {
        let server = MockServer::start();
        let ok = [
            frame(false, r#"{"stdout":"aGkK"}"#),
            frame(false, r#"{"stderr":"YmFkCg=="}"#),
            frame(false, r#"{"exit":{"code":7}}"#),
            frame(true, "{}"),
        ];
        let mut mock = server.mock(|when, then| {
            when.method(POST)
                .path("/api/v1.SandboxService/StreamExecSandbox")
                .header("content-type", "application/connect+json");
            then.status(200).body(ok.concat());
        });
        let client = api(&server);
        let (mut out, mut err) = (Vec::new(), Vec::new());
        assert_eq!(stream(&client, &json!({}), &mut out, &mut err).unwrap(), 7);
        assert_eq!((out, err), (b"hi\n".to_vec(), b"bad\n".to_vec()));
        mock.delete();
        // An error, and a connection that ends in the middle.
        let bodies = [
            frame(true, r#"{"error":{"code":"x","message":"it is stopped"}}"#),
            ok[..2].concat(),
        ];
        for (body, want) in bodies
            .iter()
            .zip(["it is stopped", "before the command ended"])
        {
            let mut mock = server.mock(|when, then| {
                when.method(POST);
                then.status(200).body(body);
            });
            let problem =
                stream(&client, &json!({}), &mut io::sink(), &mut io::sink()).unwrap_err();
            assert!(problem.to_string().contains(want), "{problem}");
            mock.delete();
        }
    }

    #[test]
    fn each_output_is_filtered_for_its_own_terminal() {
        let text = "\x1b]52;c;eA==\x07ñ".as_bytes();
        let (first, last) = text.split_at(text.len() - 1);
        for (terminal, want) in [(true, "]52;c;eA==ñ".as_bytes()), (false, text)] {
            let mut screen = Screen {
                to: Vec::new(),
                terminal,
                rest: Vec::new(),
            };
            screen.write_all(first).unwrap();
            screen.write_all(last).unwrap();
            assert_eq!(screen.to, want);
        }
    }

    #[test]
    fn copies_files() {
        let server = MockServer::start();
        let folder = std::env::temp_dir().join(format!("norix-cp-{}", std::process::id()));
        std::fs::create_dir_all(&folder).unwrap();
        let local = folder.join("a.txt");
        std::fs::write(&local, "hello").unwrap();
        let url = format!("/api/sandboxes/{ID}/files");
        let put = server.mock(|when, then| {
            when.method(PUT)
                .path(&url)
                .query_param("path", "/root/a.txt")
                .body("hello");
            then.status(204);
        });
        server.mock(|when, then| {
            when.method(GET)
                .path(&url)
                .query_param("path", "/root/b.txt");
            then.status(200).body("back");
        });
        server.mock(|when, then| {
            when.method(GET).path(&url).query_param("path", "/no");
            then.status(409).body(
                r#"{"code":"failed_precondition","message":"/no does not exist in the sandbox"}"#,
            );
        });
        let client = api(&server);
        let (here, there) = (folder.to_str().unwrap(), format!("{ID}:/root/"));
        copy(&client, local.to_str().unwrap(), &there).unwrap();
        put.assert();
        copy(&client, &format!("{there}b.txt"), here).unwrap();
        assert_eq!(
            std::fs::read_to_string(folder.join("b.txt")).unwrap(),
            "back"
        );
        let problem = copy(&client, &format!("{ID}:/no"), here)
            .unwrap_err()
            .to_string();
        assert!(problem.contains("does not exist"), "{problem}");
        assert!(copy(&client, here, &there)
            .unwrap_err()
            .to_string()
            .contains("is a directory"));
        assert!(copy(&client, "a", "b").is_err());
        assert_eq!(std::fs::read_dir(&folder).unwrap().count(), 2);
        std::fs::remove_dir_all(&folder).unwrap();
    }

    #[test]
    fn what_is_in_a_sandbox() {
        assert_eq!(remote("lab:/root/a"), Some(("lab", "/root/a")));
        for local in ["a.txt", "./a:b", r"C:\a", "/tmp/a"] {
            assert_eq!(remote(local), None, "{local}");
        }
        assert!(variables(&["A".into()]).is_err());
        assert_eq!(variables(&["A=b=c".into()]).unwrap()["A"], "b=c");
    }

    #[test]
    fn credentials_from_the_terminal() {
        std::env::set_var("NORIX_TEST_KEY", "k1");
        let read = |all: &[&str], rules: &[&str]| {
            let own = |all: &[&str]| all.iter().map(|text| text.to_string()).collect::<Vec<_>>();
            read_credentials(&own(all), &own(rules))
        };
        let all = read(
            &[
                "a.test=NORIX_TEST_KEY",
                "b.test=x-api-key:NORIX_TEST_KEY",
                "c.test",
            ],
            &["b.test GET /v1/*", "b.test POST /v2"],
        );
        assert_eq!(
            json!(all.unwrap()),
            json!([
                {"host": "a.test", "value": "Bearer k1"},
                {"host": "b.test", "header": "x-api-key", "value": "k1", "allow": ["GET /v1/*", "POST /v2"]},
                {"host": "c.test"},
            ])
        );
        assert!(read(&["a.test=NORIX_NO_KEY"], &[]).is_err());
        assert!(read(&[], &["a.test GET /"]).is_err());
    }
}
