//! Compose stacks applied as a unit with `docker compose` (#143).
//!
//! Each stack lives in `<workdir>/stacks/<id>/`: `src/` is the git checkout
//! (kept between deploys so relative bind mounts keep their data),
//! `norix.override.yml` joins the project network, drops host ports of internal
//! services and labels everything, `stack.env` is the `.env` for interpolation
//! (written 0600 and removed after each apply), `generated.json` keeps generated
//! secrets, `model.json` keeps ports and volumes, `generation` is the last applied
//! generation and `last_error` the last failed apply.

use std::collections::{BTreeMap, BTreeSet, HashMap, HashSet};
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use anyhow::{bail, Context, Result};
use serde::{Deserialize, Serialize};
use serde_json::Value;
use tokio::fs;
use tokio::process::Command;
use tracing::{info, warn};

use crate::client::{
    AgentClient, ComposeVolume, DesiredComposeStack, NodeState, ObservedComposeLogLine,
    ObservedComposeService, ObservedComposeStack,
};
use crate::compose_guard;
use crate::compose_model::{
    self, bind_allowlist_from_env, bind_rejected, build_override_yaml, format_env,
    generated_secret_names, parse_compose_config, project_network_name, redact_secrets,
    required_var_names,
};
use crate::gitssrf;
use crate::ssh_key::GitAccess;

const DEPLOY_LOG_SERVICE: &str = "_deploy";
const DEFAULT_UP_TIMEOUT_SECS: u64 = 3600;
const OBSERVE_TIMEOUT: Duration = Duration::from_secs(30);
const MAX_LOG_LINES: usize = 200;

#[derive(Clone)]
pub struct ComposeStacks {
    bin: &'static str,
    root: PathBuf,
    inflight: Arc<Mutex<HashSet<String>>>,
    log_cursor: Arc<Mutex<HashMap<String, String>>>,
}

/// What Norix read of a repository while nobody could change it.
struct Checkout {
    project_dir: PathBuf,
    files: Vec<PathBuf>,
    config: String,
    secrets: Vec<String>,
    generated: BTreeMap<String, String>,
}

impl ComposeStacks {
    pub fn new(bin: &'static str, workdir: &Path) -> Self {
        // Compose runs with cwd inside the checkout, so every path we pass must be absolute.
        let workdir = if workdir.is_absolute() {
            workdir.to_path_buf()
        } else {
            std::env::current_dir()
                .map(|cwd| cwd.join(workdir))
                .unwrap_or_else(|_| workdir.to_path_buf())
        };
        Self {
            bin,
            root: workdir.join("stacks"),
            inflight: Arc::new(Mutex::new(HashSet::new())),
            log_cursor: Arc::new(Mutex::new(HashMap::new())),
        }
    }

    /// Starts one background task per stack that is not already being handled,
    /// so a long `up --build` never blocks heartbeats.
    pub fn reconcile(
        &self,
        client: &AgentClient,
        state: &NodeState,
        desired: &[DesiredComposeStack],
    ) {
        for stack in desired {
            if let Err(error) = validate_stack_identity(stack) {
                warn!(%error, stack_id = %stack.id, "skip invalid compose stack");
                continue;
            }
            {
                let mut inflight = self.inflight.lock().expect("compose inflight lock");
                if !inflight.insert(stack.id.clone()) {
                    continue;
                }
            }
            let this = self.clone();
            let client = client.clone();
            let state = state.clone();
            let stack = stack.clone();
            tokio::spawn(async move {
                let observed = this.handle(&client, &state, &stack).await;
                if let Err(error) = client.report_compose_stack(&state, &observed).await {
                    warn!(%error, stack_id = %stack.id, "report compose stack failed");
                }
                this.inflight
                    .lock()
                    .expect("compose inflight lock")
                    .remove(&stack.id);
            });
        }
    }

    async fn handle(
        &self,
        client: &AgentClient,
        state: &NodeState,
        stack: &DesiredComposeStack,
    ) -> ObservedComposeStack {
        let dir = self.root.join(&stack.id);
        let applied = read_generation(&dir).await;
        if stack.generation > applied {
            let _ = client
                .report_compose_stack(
                    state,
                    &ObservedComposeStack {
                        id: stack.id.clone(),
                        status: "deploying".into(),
                        observed_generation: applied,
                        message: format!("applying {} ({})", stack.action, stack.compose_path),
                        services: vec![],
                        log_lines: vec![],
                        ..Default::default()
                    },
                )
                .await;
            let mut logs = Vec::new();
            let outcome = self.apply(stack, &dir, &mut logs).await;
            let generated: HashMap<String, String> = outcome
                .as_ref()
                .map(|values| values.iter().map(|(k, v)| (k.clone(), v.clone())).collect())
                .unwrap_or_default();
            let result: Result<()> = outcome.map(|_| ());
            let log_lines = logs
                .into_iter()
                .rev()
                .take(MAX_LOG_LINES)
                .collect::<Vec<_>>()
                .into_iter()
                .rev()
                .map(|line| ObservedComposeLogLine {
                    service: DEPLOY_LOG_SERVICE.into(),
                    line,
                })
                .collect::<Vec<_>>();
            if stack.action == "down" {
                return match result {
                    Ok(()) => ObservedComposeStack {
                        id: stack.id.clone(),
                        status: "removed".into(),
                        observed_generation: stack.generation,
                        message: String::new(),
                        services: vec![],
                        log_lines,
                        ..Default::default()
                    },
                    Err(error) => ObservedComposeStack {
                        id: stack.id.clone(),
                        status: "failed".into(),
                        observed_generation: applied,
                        message: format!("{error:#}"),
                        services: vec![],
                        log_lines,
                        ..Default::default()
                    },
                };
            }
            let _ = crate::fsutil::private_dir(&dir);
            match &result {
                Ok(()) => {
                    let _ = fs::remove_file(dir.join("last_error")).await;
                }
                Err(error) => {
                    let _ = fs::write(dir.join("last_error"), format!("{error:#}")).await;
                }
            }
            // A failed apply still counts as handled; the user retries with Redeploy.
            let _ = fs::write(dir.join("generation"), stack.generation.to_string()).await;
            info!(stack_id = %stack.id, action = %stack.action, ok = result.is_ok(), "compose stack applied");
            let mut observed = self.observe(stack, &dir).await;
            observed.generated_env = generated;
            observed.log_lines.splice(0..0, log_lines);
            return observed;
        }
        if stack.action == "down" {
            return ObservedComposeStack {
                id: stack.id.clone(),
                status: "removed".into(),
                observed_generation: stack.generation,
                ..Default::default()
            };
        }
        self.observe(stack, &dir).await
    }

    async fn apply(
        &self,
        stack: &DesiredComposeStack,
        dir: &Path,
        logs: &mut Vec<String>,
    ) -> Result<BTreeMap<String, String>> {
        match stack.action.as_str() {
            "up" => self.up(stack, dir, logs).await,
            "stop" => {
                let (ok, out) = self
                    .compose(
                        &stack.compose_project,
                        None,
                        &["stop"],
                        None,
                        OBSERVE_TIMEOUT * 4,
                    )
                    .await?;
                logs.extend(tail_lines(&out, MAX_LOG_LINES));
                if !ok {
                    bail!("docker compose stop failed");
                }
                Ok(BTreeMap::new())
            }
            "down" => {
                // Without its file, which may be one that Norix refused: Compose finds what it has to
                // remove by the labels of the project (#678).
                let mut args = vec!["down", "--remove-orphans"];
                if stack.purge_volumes {
                    args.push("--volumes");
                }
                let (ok, out) = self
                    .compose(
                        &stack.compose_project,
                        None,
                        &args,
                        None,
                        OBSERVE_TIMEOUT * 4,
                    )
                    .await?;
                logs.extend(tail_lines(&out, MAX_LOG_LINES));
                if !ok {
                    bail!("docker compose down failed");
                }
                self.remove_labelled("network", &stack.compose_project)
                    .await?;
                if stack.purge_volumes {
                    self.remove_labelled("volume", &stack.compose_project)
                        .await?;
                }
                // Without purge, named volumes and the checkout (bind data) stay (#147).
                if stack.purge_volumes {
                    let _ = fs::remove_dir_all(dir).await;
                }
                self.log_cursor
                    .lock()
                    .expect("compose log cursor lock")
                    .remove(&stack.id);
                Ok(BTreeMap::new())
            }
            other => bail!("unsupported compose action {other}"),
        }
    }

    /// Applies a stack: writes the `.env`, runs `up`, and always removes the `.env` after.
    async fn up(
        &self,
        stack: &DesiredComposeStack,
        dir: &Path,
        logs: &mut Vec<String>,
    ) -> Result<BTreeMap<String, String>> {
        gitssrf::validate_git_url(&stack.git_url)?;
        crate::fsutil::private_dir(dir).context("create stack dir")?;
        let src = dir.join("src");
        let git_dir = dir.join("git");
        let ssh = GitAccess::ssh(&stack.ssh_private_key, "")?;
        fetch_remote(&stack.git_url, &stack.git_ref, &git_dir, ssh.as_ref(), logs).await?;
        drop(ssh);
        let result = self.deploy(stack, dir, &git_dir, &src, logs).await;
        let _ = fs::remove_file(dir.join("stack.env")).await;
        result
    }

    /// Puts the new files in the checkout and starts what was checked. The containers of the last
    /// deployment can write in some folders of the checkout, so they wait while Norix reads it (#678).
    async fn deploy(
        &self,
        stack: &DesiredComposeStack,
        dir: &Path,
        git_dir: &Path,
        src: &Path,
        logs: &mut Vec<String>,
    ) -> Result<BTreeMap<String, String>> {
        let writers = self.writers(&stack.compose_project, src).await?;
        let ids: BTreeSet<&str> = writers.iter().map(|(id, _)| id.as_str()).collect();
        let engine = async |action: &str| {
            for id in &ids {
                self.run_bin(&[action, id], OBSERVE_TIMEOUT).await?;
            }
            anyhow::Ok(())
        };
        let paused = engine("pause").await;
        let read = match paused {
            Ok(()) => self.read_checkout(stack, dir, git_dir, src, logs).await,
            Err(error) => Err(error),
        };
        engine("unpause").await?;
        let read = read?;
        let mut paths = compose_guard::mounted_paths(&compose_model::config_json(&read.config)?);
        paths.extend(read.files.iter().cloned());
        let above = |(_, source): &(String, PathBuf)| {
            paths
                .iter()
                .any(|path| path != source && path.starts_with(source))
        };
        if writers.iter().any(above) {
            logs.push(
                "stopping the stack: one of its containers can change the files of the repository"
                    .into(),
            );
            let (ok, out) = self
                .compose(
                    &stack.compose_project,
                    None,
                    &["stop"],
                    None,
                    OBSERVE_TIMEOUT * 4,
                )
                .await?;
            if !ok {
                bail!("docker compose stop failed: {}", last_line(&out));
            }
        }
        self.start(stack, dir, src, &read, logs).await?;
        Ok(read.generated)
    }

    async fn read_checkout(
        &self,
        stack: &DesiredComposeStack,
        dir: &Path,
        git_dir: &Path,
        src: &Path,
        logs: &mut Vec<String>,
    ) -> Result<Checkout> {
        reset_checkout(git_dir, src, logs).await?;
        let compose_file = safe_compose_file(src, &stack.compose_path)?;
        let project_dir = compose_file.parent().unwrap_or(src).to_path_buf();
        let files = match compose_guard::host_access_allowed() {
            true => Vec::new(),
            false => compose_guard::check_files(src, &compose_file, &project_dir)?,
        };

        // #145: values come from Norix. A secret generated once is reused from disk, so a
        // lost report never rotates a password that already initialised a database.
        let text = fs::read_to_string(&compose_file).await.unwrap_or_default();
        let saved = read_generated_env(dir).await;
        let mut env: BTreeMap<String, String> = stack.env.clone().into_iter().collect();
        for name in generated_secret_names(&text) {
            if env.contains_key(&name) {
                continue;
            }
            let value = match saved.get(&name) {
                Some(value) => value.clone(),
                None if name.starts_with("SERVICE_BASE64_") => {
                    compose_model::generate_base64_secret()?
                }
                None => compose_model::generate_password()?,
            };
            env.insert(name, value);
        }
        let missing: Vec<String> = required_var_names(&text)
            .into_iter()
            .filter(|name| !env.contains_key(name))
            .collect();
        if !missing.is_empty() {
            bail!("missing required stack variables: {}", missing.join(", "));
        }
        // Only names Norix does not already store go back to the control plane.
        let generated: BTreeMap<String, String> = generated_secret_names(&text)
            .into_iter()
            .filter(|name| !stack.env.contains_key(name))
            .filter_map(|name| env.get(&name).map(|value| (name.clone(), value.clone())))
            .collect();
        write_generated_env(dir, &generated).await?;

        let env_path = dir.join("stack.env");
        write_private_file(&env_path, format_env(&env).as_bytes()).await?;
        let secrets = secret_values(&env);
        let (ok, config) = self
            .compose_with_env(
                &stack.compose_project,
                Some(&[compose_file.as_path()]),
                Some(&env_path),
                &["config", "--format", "json"],
                Some(&project_dir),
                OBSERVE_TIMEOUT,
            )
            .await?;
        if !ok {
            let out = redact_secrets(&config, &secrets);
            logs.extend(tail_lines(&out, 40));
            bail!("docker compose config failed: {}", last_line(&out));
        }
        Ok(Checkout {
            project_dir,
            files,
            config,
            secrets,
            generated,
        })
    }

    async fn start(
        &self,
        stack: &DesiredComposeStack,
        dir: &Path,
        src: &Path,
        read: &Checkout,
        logs: &mut Vec<String>,
    ) -> Result<()> {
        let model = parse_compose_config(&read.config)?;
        let mut resolved = compose_model::config_json(&read.config)?;

        // #147: a bind mount must stay inside the checkout or an explicitly allowed path.
        let allowlist = bind_allowlist_from_env(
            &std::env::var("NORIX_COMPOSE_BIND_ALLOWLIST").unwrap_or_default(),
        );
        for volume in model.volumes.iter().filter(|v| v.kind == "bind") {
            if bind_rejected(&volume.source, src, &allowlist) {
                bail!(
                    "bind mount {} is outside the repository (agent NORIX_COMPOSE_BIND_ALLOWLIST)",
                    volume.source
                );
            }
        }
        // #144, #658: one network per environment.
        let project_network = match stack.network_name.as_str() {
            "" => project_network_name(&stack.project_id)?,
            name => name.to_string(),
        };
        if !compose_guard::host_access_allowed() {
            compose_guard::check_model(
                &resolved,
                src,
                &allowlist,
                &stack.compose_project,
                &project_network,
            )?;
        }

        // The external networks that the file declares must exist.
        self.ensure_network(
            &project_network,
            &[("norix.project_id", stack.project_id.as_str())],
        )
        .await?;
        for name in &model.external_networks {
            self.ensure_network(name, &[]).await?;
        }

        let override_yaml = build_override_yaml(
            &model,
            &stack.id,
            &stack.project_id,
            &project_network,
            &stack.compose_project,
            &stack.public_services,
        )?;
        let override_path = dir.join("norix.override.yml");
        fs::write(&override_path, override_yaml)
            .await
            .context("write compose override")?;
        let stored = StoredModel {
            ports: model
                .services
                .iter()
                .filter(|svc| svc.container_port > 0)
                .map(|svc| (svc.name.clone(), svc.container_port))
                .collect(),
            volumes: model.volumes.clone(),
        };
        fs::write(dir.join("model.json"), serde_json::to_vec(&stored)?)
            .await
            .context("write stack model")?;

        logs.push(format!(
            "docker compose -p {} up -d --build --remove-orphans ({} services, network {})",
            stack.compose_project,
            model.services.len(),
            project_network
        ));
        // What was checked, and not the file again. It has the values of the variables.
        compose_guard::own_image_names(&mut resolved, &stack.compose_project);
        let resolved_path = dir.join("resolved.json");
        write_private_file(&resolved_path, &serde_json::to_vec(&resolved)?).await?;
        let result = self
            .compose_with_env(
                &stack.compose_project,
                Some(&[resolved_path.as_path(), override_path.as_path()]),
                Some(&dir.join("stack.env")),
                &["up", "-d", "--build", "--remove-orphans"],
                Some(&read.project_dir),
                Duration::from_secs(up_timeout_secs()),
            )
            .await;
        let _ = fs::remove_file(&resolved_path).await;
        let (ok, out) = result?;
        logs.extend(tail_lines(
            &redact_secrets(&out, &read.secrets),
            MAX_LOG_LINES,
        ));
        if !ok {
            bail!(
                "docker compose up failed: {}",
                last_line(&redact_secrets(&out, &read.secrets))
            );
        }
        if !stack.domains.is_empty() {
            self.connect_edge(&project_network, logs).await;
        }
        Ok(())
    }

    /// Removes what Compose made for a project, also what its file no longer names.
    async fn remove_labelled(&self, kind: &str, project: &str) -> Result<()> {
        let filter = format!("label=com.docker.compose.project={project}");
        let (ok, out) = self
            .run_bin(&[kind, "ls", "-q", "--filter", &filter], OBSERVE_TIMEOUT)
            .await?;
        if !ok {
            bail!("list each {kind} of the stack: {}", last_line(&out));
        }
        for name in out.lines().map(str::trim).filter(|name| !name.is_empty()) {
            let (ok, out) = self
                .run_bin(&[kind, "rm", name], OBSERVE_TIMEOUT * 4)
                .await?;
            if !ok {
                bail!("remove the {kind} {name}: {}", last_line(&out));
            }
        }
        Ok(())
    }

    /// The running containers that can write in the checkout, each with the folder.
    async fn writers(&self, project: &str, src: &Path) -> Result<Vec<(String, PathBuf)>> {
        let filter = format!("label=com.docker.compose.project={project}");
        let (ok, ids) = self
            .run_bin(
                &["ps", "-q", "--no-trunc", "--filter", &filter],
                OBSERVE_TIMEOUT,
            )
            .await?;
        if !ok {
            bail!("list the containers of the stack: {}", last_line(&ids));
        }
        let ids: Vec<&str> = ids.split_whitespace().collect();
        if ids.is_empty() {
            return Ok(Vec::new());
        }
        let format = r#"{{$id := .Id}}{{range .Mounts}}{{if and (eq .Type "bind") .RW}}{{$id}} {{println .Source}}{{end}}{{end}}"#;
        let mut args = vec!["inspect", "--format", format];
        args.extend(&ids);
        // Not all of them: one can be gone since then.
        let (_, out) = self.run_bin(&args, OBSERVE_TIMEOUT).await?;
        let real = |path: &Path| path.canonicalize().unwrap_or_else(|_| path.to_path_buf());
        let src = real(src);
        Ok(out
            .lines()
            .filter_map(|line| line.trim().split_once(' '))
            .map(|(id, source)| (id.to_string(), real(Path::new(source))))
            .filter(|(_, source)| source.starts_with(&src) || src.starts_with(source))
            .collect())
    }

    /// Creates a Docker network if it is missing. A concurrent create is not an error.
    async fn ensure_network(&self, name: &str, labels: &[(&str, &str)]) -> Result<()> {
        let (ok, _) = self
            .run_bin(&["network", "inspect", name], OBSERVE_TIMEOUT)
            .await?;
        if ok {
            return Ok(());
        }
        let label_args: Vec<String> = labels.iter().map(|(k, v)| format!("{k}={v}")).collect();
        let mut args: Vec<&str> = vec!["network", "create"];
        for label in &label_args {
            args.push("--label");
            args.push(label);
        }
        args.push(name);
        let (ok, out) = self.run_bin(&args, OBSERVE_TIMEOUT).await?;
        if ok {
            return Ok(());
        }
        let (exists, _) = self
            .run_bin(&["network", "inspect", name], OBSERVE_TIMEOUT)
            .await?;
        if exists {
            return Ok(());
        }
        bail!("create network {name}: {}", last_line(&out))
    }

    /// Connects the local Caddy container to the project network so it can dial
    /// `<project>-<service>:<port>` (#146). Best effort: the route is retried on the next edge plan.
    async fn connect_edge(&self, network: &str, logs: &mut Vec<String>) {
        let ids = match self
            .run_bin(
                &[
                    "ps",
                    "--filter",
                    "label=com.docker.compose.service=caddy",
                    // Not a service of a stack that is called the same.
                    "--format",
                    "{{if not (.Label \"norix.stack_id\")}}{{.ID}}{{end}}",
                ],
                OBSERVE_TIMEOUT,
            )
            .await
        {
            Ok((true, out)) => out
                .lines()
                .map(str::trim)
                .filter(|line| !line.is_empty())
                .map(String::from)
                .collect::<Vec<_>>(),
            _ => Vec::new(),
        };
        if ids.is_empty() {
            logs.push("no local caddy container found; domains need an edge on this node".into());
            return;
        }
        for id in ids {
            match self
                .run_bin(&["network", "connect", network, &id], OBSERVE_TIMEOUT)
                .await
            {
                Ok((true, _)) => logs.push(format!("edge {id} joined {network}")),
                Ok((false, out)) if out.contains("already exists") => {}
                Ok((false, out)) => logs.push(format!("edge join failed: {}", last_line(&out))),
                Err(error) => logs.push(format!("edge join failed: {error:#}")),
            }
        }
    }

    async fn observe(&self, stack: &DesiredComposeStack, dir: &Path) -> ObservedComposeStack {
        let applied = read_generation(dir).await;
        let mut observed = ObservedComposeStack {
            id: stack.id.clone(),
            observed_generation: applied,
            ..Default::default()
        };
        match self
            .compose(
                &stack.compose_project,
                None,
                &["ps", "-a", "--format", "json"],
                None,
                OBSERVE_TIMEOUT,
            )
            .await
        {
            Ok((true, out)) => observed.services = parse_ps_output(&out),
            Ok((false, out)) => observed.message = last_line(&out),
            Err(error) => observed.message = format!("{error:#}"),
        }
        let stored = read_stored_model(dir).await;
        for svc in observed.services.iter_mut() {
            svc.container_port = stored.ports.get(&svc.name).copied().unwrap_or(0);
        }
        observed.volumes = stored.volumes;
        observed.status = derive_status(&stack.action, &observed.services).into();
        if let Ok(error) = fs::read_to_string(dir.join("last_error")).await {
            if !error.trim().is_empty() {
                observed.status = "failed".into();
                observed.message = error.trim().to_string();
            }
        }
        observed.log_lines = self.collect_logs(stack).await;
        observed
    }

    async fn run_bin(&self, args: &[&str], timeout: Duration) -> Result<(bool, String)> {
        let mut command = Command::new(self.bin);
        command.args(args).kill_on_drop(true);
        let output = tokio::time::timeout(timeout, command.output())
            .await
            .with_context(|| format!("{} {} timed out", self.bin, args.join(" ")))?
            .with_context(|| format!("{} {}", self.bin, args.join(" ")))?;
        let mut text = String::from_utf8_lossy(&output.stdout).to_string();
        text.push_str(&String::from_utf8_lossy(&output.stderr));
        Ok((output.status.success(), text))
    }

    async fn collect_logs(&self, stack: &DesiredComposeStack) -> Vec<ObservedComposeLogLine> {
        let cursor = self
            .log_cursor
            .lock()
            .expect("compose log cursor lock")
            .get(&stack.id)
            .cloned();
        let tail = MAX_LOG_LINES.to_string();
        let mut args = vec![
            "logs",
            "--no-color",
            "--timestamps",
            "--tail",
            tail.as_str(),
        ];
        if let Some(since) = cursor.as_deref() {
            args.push("--since");
            args.push(since);
        }
        let Ok((true, out)) = self
            .compose(&stack.compose_project, None, &args, None, OBSERVE_TIMEOUT)
            .await
        else {
            return vec![];
        };
        let mut lines = Vec::new();
        let mut newest = cursor.clone();
        for raw in out.lines() {
            let Some(parsed) = parse_log_line(raw, &stack.compose_project) else {
                continue;
            };
            if let (Some(ts), Some(prev)) = (parsed.timestamp.as_deref(), cursor.as_deref()) {
                if ts <= prev {
                    continue;
                }
            }
            if let Some(ts) = parsed.timestamp.clone() {
                if newest.as_deref().map(|n| ts.as_str() > n).unwrap_or(true) {
                    newest = Some(ts);
                }
            }
            lines.push(ObservedComposeLogLine {
                service: parsed.service,
                line: parsed.message,
            });
        }
        if let Some(ts) = newest {
            self.log_cursor
                .lock()
                .expect("compose log cursor lock")
                .insert(stack.id.clone(), ts);
        }
        if lines.len() > MAX_LOG_LINES {
            lines.drain(0..lines.len() - MAX_LOG_LINES);
        }
        lines
    }

    async fn compose(
        &self,
        project: &str,
        files: Option<&[&Path]>,
        args: &[&str],
        cwd: Option<&Path>,
        timeout: Duration,
    ) -> Result<(bool, String)> {
        self.compose_with_env(project, files, None, args, cwd, timeout)
            .await
    }

    /// Runs `docker compose`. `env_file` feeds `${VAR}` interpolation and build args (#145).
    async fn compose_with_env(
        &self,
        project: &str,
        files: Option<&[&Path]>,
        env_file: Option<&Path>,
        args: &[&str],
        cwd: Option<&Path>,
        timeout: Duration,
    ) -> Result<(bool, String)> {
        let mut command = Command::new(self.bin);
        compose_guard::hide_own_settings(&mut command);
        // The same deploy again must not restart anything. With bake, Compose 2.38 forgets which image it
        // built; and the attestation has the time of the build, so the image would never be the same.
        command.env("COMPOSE_BAKE", "false");
        command.env("BUILDX_NO_DEFAULT_ATTESTATIONS", "1");
        command.arg("compose").arg("-p").arg(project);
        if let Some(env_file) = env_file {
            command.arg("--env-file").arg(env_file);
        }
        if let Some(files) = files {
            for file in files {
                command.arg("-f").arg(file);
            }
        }
        command.args(args);
        if let Some(dir) = cwd {
            command.current_dir(dir);
        }
        command.kill_on_drop(true);
        let output = tokio::time::timeout(timeout, command.output())
            .await
            .with_context(|| {
                format!(
                    "{} compose {} timed out after {:?}",
                    self.bin,
                    args.join(" "),
                    timeout
                )
            })?
            .with_context(|| format!("{} compose {}", self.bin, args.join(" ")))?;
        let mut text = String::from_utf8_lossy(&output.stdout).to_string();
        let stderr = String::from_utf8_lossy(&output.stderr);
        if !stderr.trim().is_empty() {
            if !text.is_empty() && !text.ends_with('\n') {
                text.push('\n');
            }
            text.push_str(&stderr);
        }
        Ok((output.status.success(), text))
    }
}

/// What the agent learned from the last apply: host-independent container ports and volumes.
#[derive(Debug, Default, Serialize, Deserialize)]
struct StoredModel {
    #[serde(default)]
    ports: BTreeMap<String, i32>,
    #[serde(default)]
    volumes: Vec<ComposeVolume>,
}

async fn read_stored_model(dir: &Path) -> StoredModel {
    fs::read(dir.join("model.json"))
        .await
        .ok()
        .and_then(|raw| serde_json::from_slice(&raw).ok())
        .unwrap_or_default()
}

/// Generated secrets are kept on disk too (0600), so a lost report does not rotate them.
async fn read_generated_env(dir: &Path) -> BTreeMap<String, String> {
    fs::read(dir.join("generated.json"))
        .await
        .ok()
        .and_then(|raw| serde_json::from_slice(&raw).ok())
        .unwrap_or_default()
}

async fn write_generated_env(dir: &Path, values: &BTreeMap<String, String>) -> Result<()> {
    if values.is_empty() {
        return Ok(());
    }
    let mut merged = read_generated_env(dir).await;
    merged.extend(values.iter().map(|(k, v)| (k.clone(), v.clone())));
    let raw = serde_json::to_vec(&merged)?;
    write_private_file(&dir.join("generated.json"), &raw).await
}

/// Writes a file readable only by the agent user. Used for `.env` and generated secrets.
async fn write_private_file(path: &Path, contents: &[u8]) -> Result<()> {
    let path = path.to_path_buf();
    let contents = contents.to_vec();
    tokio::task::spawn_blocking(move || {
        crate::fsutil::write_private(&path, contents)
            .with_context(|| format!("write {}", path.display()))
    })
    .await
    .context("write private file task")?
}

/// Values that must never reach logs (length filter matches `redact_secrets`).
fn secret_values(env: &BTreeMap<String, String>) -> Vec<String> {
    env.values().filter(|v| v.len() >= 6).cloned().collect()
}

fn up_timeout_secs() -> u64 {
    std::env::var("NORIX_COMPOSE_UP_TIMEOUT_SECS")
        .ok()
        .and_then(|v| v.trim().parse::<u64>().ok())
        .filter(|v| (60..=6 * 3600).contains(v))
        .unwrap_or(DEFAULT_UP_TIMEOUT_SECS)
}

async fn read_generation(dir: &Path) -> i64 {
    fs::read_to_string(dir.join("generation"))
        .await
        .ok()
        .and_then(|v| v.trim().parse().ok())
        .unwrap_or(0)
}

/// Only the protocols that `gitssrf` accepts, also after a redirect or in a submodule.
const GIT_PROTOCOLS: [&str; 6] = [
    "-c",
    "protocol.allow=never",
    "-c",
    "protocol.https.allow=always",
    "-c",
    "protocol.ssh.allow=always",
];

/// Leaves in `src` the files of a branch, a tag or a commit, without its history. It also updates a
/// checkout of before, and never deletes it: relative bind mounts keep their data inside (#147).
/// `git_dir` must be out of the reach of the containers when they can write in `src`: git runs what its
/// settings and hooks say (#678).
pub(crate) async fn sync_checkout(
    git_url: &str,
    git_ref: &str,
    git_dir: &Path,
    src: &Path,
    access: Option<&GitAccess>,
    logs: &mut Vec<String>,
) -> Result<()> {
    fetch_remote(git_url, git_ref, git_dir, access, logs).await?;
    reset_checkout(git_dir, src, logs).await
}

async fn fetch_remote(
    git_url: &str,
    git_ref: &str,
    git_dir: &Path,
    access: Option<&GitAccess>,
    logs: &mut Vec<String>,
) -> Result<()> {
    let auth = access.and_then(GitAccess::authorization);
    let (url, options) = gitssrf::git_remote(git_url, auth).await?;
    let mut config = GIT_PROTOCOLS.to_vec();
    config.extend(options.iter().map(String::as_str));
    fetch_checkout(&config, &url, git_ref, git_dir, access, logs).await
}

async fn fetch_checkout(
    config: &[&str],
    git_url: &str,
    git_ref: &str,
    git_dir: &Path,
    access: Option<&GitAccess>,
    logs: &mut Vec<String>,
) -> Result<()> {
    let git_ref = match git_ref.trim() {
        "" => "main",
        other => other,
    };
    if git_ref.starts_with('-') {
        bail!("invalid git ref {git_ref}");
    }
    let git = format!("--git-dir={}", git_dir.display());
    // `--` keeps a URL from being read as an option.
    let remote = if git_dir.join("HEAD").is_file() {
        [&git, "remote", "set-url", "--", "origin", git_url]
    } else {
        // `git init` does not make the folder of the files, and new versions of git need it.
        if let Some(parent) = git_dir.parent() {
            fs::create_dir_all(parent)
                .await
                .context("create checkout")?;
        }
        let (ok, out) = run_git(config, access, &[&git, "init", "--quiet"]).await;
        if !ok {
            bail!("git init failed: {}", last_line(&out));
        }
        [&git, "remote", "add", "--", "origin", git_url]
    };
    let (ok, out) = run_git(config, access, &remote).await;
    if !ok {
        bail!("git remote failed: {}", last_line(&out));
    }
    let fetch = |git_ref| {
        [
            git.as_str(),
            "fetch",
            "--depth",
            "1",
            "--",
            "origin",
            git_ref,
        ]
    };
    let (mut ok, mut out) = run_git(config, access, &fetch(git_ref)).await;
    logs.extend(tail_lines(&out, 20));
    // "main" is what Norix writes when nobody chooses. Any other name is never replaced: the app
    // would run a version that nobody asked for (#350).
    if !ok && git_ref == "main" {
        logs.push("could not get the branch main: trying the default branch".into());
        (ok, out) = run_git(config, access, &fetch("HEAD")).await;
        logs.extend(tail_lines(&out, 20));
    }
    if !ok {
        bail!(
            "git could not get {git_ref} from the repository: {}",
            last_line(&out)
        );
    }
    Ok(())
}

async fn reset_checkout(git_dir: &Path, src: &Path, logs: &mut Vec<String>) -> Result<()> {
    fs::create_dir_all(src).await.context("create checkout")?;
    let old = src.join(".git");
    if git_dir != old {
        // Of an older version, and the containers could write there.
        if fs::symlink_metadata(&old).await.is_ok_and(|m| m.is_dir()) {
            fs::remove_dir_all(&old)
                .await
                .context("remove the old git data")?;
        } else {
            let _ = fs::remove_file(&old).await;
        }
    }
    let git = format!("--git-dir={}", git_dir.display());
    let tree = format!("--work-tree={}", src.display());
    let reset = [git.as_str(), &tree, "reset", "--hard", "FETCH_HEAD"];
    let (ok, out) = run_git(&[], None, &reset).await;
    logs.extend(tail_lines(&out, 10));
    if !ok {
        bail!("git reset failed: {}", last_line(&out));
    }
    Ok(())
}

async fn run_git(config: &[&str], access: Option<&GitAccess>, args: &[&str]) -> (bool, String) {
    let mut command = Command::new("git");
    if let Some(access) = access {
        access.set(&mut command);
    }
    let output = command
        .args(config)
        .args(args)
        .env("GIT_TERMINAL_PROMPT", "0")
        .kill_on_drop(true)
        .output();
    match tokio::time::timeout(Duration::from_secs(600), output).await {
        Ok(Ok(output)) => {
            let mut text = String::from_utf8_lossy(&output.stdout).to_string();
            text.push_str(&String::from_utf8_lossy(&output.stderr));
            (output.status.success(), redact_userinfo(&text))
        }
        Ok(Err(error)) => (false, error.to_string()),
        Err(_) => (false, "git timed out after 600s".into()),
    }
}

/// Hides `user:token@` in URLs that git echoes back in errors.
fn redact_userinfo(text: &str) -> String {
    let mut out = String::with_capacity(text.len());
    let mut rest = text;
    while let Some(pos) = rest.find("://") {
        let (head, tail) = rest.split_at(pos + 3);
        out.push_str(head);
        let end = tail
            .find(|c: char| c.is_whitespace() || c == '/' || c == '\'' || c == '"')
            .unwrap_or(tail.len());
        let authority = &tail[..end];
        if let Some(at) = authority.rfind('@') {
            out.push_str("***@");
            out.push_str(&authority[at + 1..]);
        } else {
            out.push_str(authority);
        }
        rest = &tail[end..];
    }
    out.push_str(rest);
    out
}

/// Stack ids become directory names and compose projects become docker labels.
pub fn validate_stack_identity(stack: &DesiredComposeStack) -> Result<()> {
    let id_ok = !stack.id.is_empty()
        && stack.id.len() <= 64
        && stack.id.chars().all(|c| c.is_ascii_hexdigit() || c == '-');
    if !id_ok {
        bail!("invalid stack id");
    }
    let project_ok = stack
        .compose_project
        .strip_prefix("norix-")
        .map(|rest| {
            !rest.is_empty()
                && rest
                    .chars()
                    .all(|c| c.is_ascii_lowercase() || c.is_ascii_digit())
        })
        .unwrap_or(false);
    if !project_ok {
        bail!("invalid compose project {:?}", stack.compose_project);
    }
    Ok(())
}

/// Resolves the compose file and refuses anything outside the checkout.
pub fn safe_compose_file(src: &Path, compose_path: &str) -> Result<PathBuf> {
    let rel = compose_path.trim();
    let rel = if rel.is_empty() {
        "docker-compose.yml"
    } else {
        rel
    };
    crate::fsutil::confine_to(src, rel)
}

/// Parses `docker compose ps --format json` (NDJSON in recent releases, a JSON array in older ones).
pub fn parse_ps_output(raw: &str) -> Vec<ObservedComposeService> {
    let trimmed = raw.trim();
    let mut items: Vec<Value> = Vec::new();
    if trimmed.starts_with('[') {
        if let Ok(Value::Array(values)) = serde_json::from_str::<Value>(trimmed) {
            items = values;
        }
    } else {
        for line in trimmed.lines() {
            if let Ok(value) = serde_json::from_str::<Value>(line.trim()) {
                items.push(value);
            }
        }
    }
    let mut out: Vec<ObservedComposeService> = items
        .iter()
        .filter_map(|item| {
            let name = item.get("Service")?.as_str()?.to_string();
            let state = item
                .get("State")
                .and_then(Value::as_str)
                .unwrap_or("")
                .to_ascii_lowercase();
            let health = item
                .get("Health")
                .and_then(Value::as_str)
                .unwrap_or("")
                .to_ascii_lowercase();
            let exit_code = item.get("ExitCode").and_then(Value::as_i64).unwrap_or(0) as i32;
            let image = item
                .get("Image")
                .and_then(Value::as_str)
                .unwrap_or("")
                .to_string();
            let ports = publishers_to_string(item.get("Publishers"))
                .or_else(|| item.get("Ports").and_then(Value::as_str).map(String::from))
                .unwrap_or_default();
            Some(ObservedComposeService {
                name,
                state,
                health,
                exit_code,
                image,
                ports,
                container_port: 0,
            })
        })
        .collect();
    out.sort_by(|a, b| a.name.cmp(&b.name));
    out
}

fn publishers_to_string(value: Option<&Value>) -> Option<String> {
    let items = value?.as_array()?;
    let mut parts: Vec<String> = items
        .iter()
        .filter_map(|p| {
            let published = p.get("PublishedPort").and_then(Value::as_i64).unwrap_or(0);
            let target = p.get("TargetPort").and_then(Value::as_i64).unwrap_or(0);
            let proto = p.get("Protocol").and_then(Value::as_str).unwrap_or("tcp");
            if target == 0 {
                return None;
            }
            Some(if published > 0 {
                format!("{published}->{target}/{proto}")
            } else {
                format!("{target}/{proto}")
            })
        })
        .collect();
    parts.sort();
    parts.dedup();
    Some(parts.join(", "))
}

/// Aggregates service states. Init jobs that exited 0 count as healthy.
pub fn derive_status(action: &str, services: &[ObservedComposeService]) -> &'static str {
    if action == "stop" {
        return if services
            .iter()
            .any(|s| s.state == "running" || s.state == "restarting")
        {
            "deploying"
        } else {
            "stopped"
        };
    }
    if services.is_empty() {
        return "stopped";
    }
    let mut starting = false;
    let mut bad = false;
    for svc in services {
        match svc.state.as_str() {
            "running" => match svc.health.as_str() {
                "unhealthy" => bad = true,
                "starting" => starting = true,
                _ => {}
            },
            "exited" => {
                if svc.exit_code != 0 {
                    bad = true;
                }
            }
            "created" => starting = true,
            _ => bad = true,
        }
    }
    if bad {
        "degraded"
    } else if starting {
        "deploying"
    } else {
        "running"
    }
}

pub struct ParsedLogLine {
    pub service: String,
    pub timestamp: Option<String>,
    pub message: String,
}

/// Parses `<container>  | <RFC3339 ts> <message>` from `docker compose logs --timestamps`.
pub fn parse_log_line(raw: &str, project: &str) -> Option<ParsedLogLine> {
    let (prefix, rest) = raw.split_once(" | ").or_else(|| raw.split_once("| "))?;
    let service = service_from_prefix(prefix.trim(), project);
    let rest = rest.trim_end();
    let (timestamp, message) = match rest.split_once(' ') {
        Some((first, msg)) if looks_like_timestamp(first) => {
            (Some(first.to_string()), msg.to_string())
        }
        _ if looks_like_timestamp(rest) => (Some(rest.to_string()), String::new()),
        _ => (None, rest.to_string()),
    };
    if message.trim().is_empty() {
        return None;
    }
    Some(ParsedLogLine {
        service,
        timestamp,
        message,
    })
}

fn looks_like_timestamp(value: &str) -> bool {
    value.len() >= 20 && value.as_bytes()[4] == b'-' && value.contains('T')
}

/// `norix-abc-api-1` or `api-1` → `api`.
pub fn service_from_prefix(prefix: &str, project: &str) -> String {
    let mut name = prefix
        .strip_prefix(&format!("{project}-"))
        .unwrap_or(prefix)
        .to_string();
    if let Some((base, index)) = name.rsplit_once('-') {
        if !base.is_empty() && !index.is_empty() && index.chars().all(|c| c.is_ascii_digit()) {
            name = base.to_string();
        }
    }
    name
}

fn tail_lines(text: &str, max: usize) -> Vec<String> {
    let lines: Vec<&str> = text.lines().filter(|l| !l.trim().is_empty()).collect();
    let start = lines.len().saturating_sub(max);
    lines[start..].iter().map(|l| l.to_string()).collect()
}

fn last_line(text: &str) -> String {
    text.lines()
        .rev()
        .find(|l| !l.trim().is_empty())
        .unwrap_or("")
        .trim()
        .chars()
        .take(500)
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    fn svc(name: &str, state: &str, health: &str, exit_code: i32) -> ObservedComposeService {
        ObservedComposeService {
            name: name.into(),
            state: state.into(),
            health: health.into(),
            exit_code,
            image: String::new(),
            ports: String::new(),
            container_port: 0,
        }
    }

    /// A version of the repository, as `git fetch` leaves it.
    fn commit(dir: &Path, files: &[(&str, &str)]) {
        let work = dir.join("work");
        let _ = std::fs::remove_dir_all(&work);
        for (name, text) in files {
            let path = work.join(name);
            std::fs::create_dir_all(path.parent().unwrap()).unwrap();
            std::fs::write(path, text).unwrap();
        }
        let script = r#"export GIT_DIR="$PWD/git"; [ -d git ] || git init -q --bare git
            export GIT_WORK_TREE="$PWD/work"; git config user.name t; git config user.email t@example.com
            git add -A; git commit -qm version; git rev-parse HEAD > git/FETCH_HEAD"#;
        let made = std::process::Command::new("sh")
            .args(["-ec", script])
            .current_dir(dir)
            .output()
            .unwrap();
        assert!(made.status.success(), "{made:?}");
    }

    /// What a repository and its containers can do between two deployments (#678).
    #[tokio::test]
    #[ignore = "needs Docker"]
    async fn real_containers_do_not_change_what_was_checked() {
        let id = format!("{:032x}", 0x678_0000_u128 + u128::from(std::process::id()));
        let project = format!("norix-678-{}", std::process::id());
        let dir = std::env::temp_dir().join(&project);
        let _ = std::fs::remove_dir_all(&dir);
        let (src, git_dir) = (dir.join("src"), dir.join("git"));
        std::fs::create_dir_all(&src).unwrap();
        let stacks = ComposeStacks::new("docker", &dir);
        let docker = |args: &str| {
            let out = std::process::Command::new("docker")
                .args(args.split(' '))
                .output()
                .unwrap();
            String::from_utf8_lossy(&out.stdout).trim().to_string()
        };
        let mut stack = DesiredComposeStack {
            id: "s678".into(),
            project_id: id.clone(),
            compose_path: "compose.yml".into(),
            compose_project: project.clone(),
            env: [("GREETING".to_string(), "a$b".to_string())].into(),
            ..Default::default()
        };
        let deploy = async |stack: &DesiredComposeStack| {
            let mut logs = Vec::new();
            let result = stacks.deploy(stack, &dir, &git_dir, &src, &mut logs).await;
            (
                result.map_err(|error| format!("{error:#}")),
                logs.join("\n"),
            )
        };

        // Everything that a normal file uses still arrives: a build, `$`, an env file, a secret, a volume.
        let first = r#"services:
  web:
    build: .
    image: nginx:alpine
    command: ["sh", "-c", "echo $$HOME '${GREETING}' > /data/seen; exec sleep 600"]
    env_file: app.env
    secrets: [key]
    stop_grace_period: 0s
    volumes: ["./data:/data", "named:/named"]
  other:
    image: nginx:alpine
    command: sleep 600
    stop_grace_period: 0s
secrets: {key: {file: ./key.txt}}
volumes: {named: {}}
"#;
        let dockerfile = "FROM nginx:alpine\nENV BUILT=yes\n";
        let files = [
            ("compose.yml", first),
            ("Dockerfile", dockerfile),
            ("app.env", "FROM_FILE=c\n"),
            ("key.txt", "of-the-app"),
        ];
        commit(&dir, &files);
        let before = docker("image inspect -f {{.Id}} nginx:alpine");
        let done = deploy(&stack).await;
        assert!(done.0.is_ok(), "{done:?}");
        let web = format!("{project}-web-1");
        let seen = docker(&format!(
            "exec {web} sh -c echo;echo$IFS$BUILT$IFS$FROM_FILE;cat$IFS/run/secrets/key$IFS/data/seen"
        ));
        for want in ["yes", "c", "of-the-app", "/root a$b"] {
            assert!(seen.contains(want), "{want}: {seen}");
        }
        let after = docker("image inspect -f {{.Id}} nginx:alpine");
        assert_eq!(before, after, "the build took the name of a shared image");
        assert!(!dir.join("resolved.json").exists());

        // The same again: a folder of data does not stop the stack.
        let started = docker(&format!("inspect -f {{{{.State.StartedAt}}}} {web}"));
        let done = deploy(&stack).await;
        assert!(done.0.is_ok() && !done.1.contains("stopping"), "{done:?}");
        let again = docker(&format!("inspect -f {{{{.State.StartedAt}}}} {web}"));
        assert_eq!(started, again);
        assert_eq!(
            docker(&format!("inspect -f {{{{.State.Paused}}}} {web}")),
            "false"
        );

        // The next version mounts a folder of that one, where the container left a link to the server.
        docker(&format!("exec {web} ln -s /etc /data/inner"));
        let second = "services:\n  web:\n    image: nginx:alpine\n    command: sleep 600\n    volumes: [\"./data/inner:/inner\"]\n";
        commit(&dir, &[("compose.yml", second)]);
        let done = deploy(&stack).await;
        assert!(done.0.is_err() && done.1.contains("stopping"), "{done:?}");
        assert_eq!(docker(&format!("ps -q --filter name={web}")), "");

        // Deleting does not need the file, and leaves nothing.
        std::fs::write(src.join("compose.yml"), "services: {}\ninclude: [/etc/x]").unwrap();
        stack.action = "down".into();
        stack.purge_volumes = true;
        let mut logs = Vec::new();
        let down = stacks.apply(&stack, &dir, &mut logs).await;
        let label = format!("--filter label=com.docker.compose.project={project}");
        let left = [
            docker(&format!("ps -aq {label}")),
            docker(&format!("volume ls -q {label}")),
            docker(&format!("network ls -q {label}")),
        ];
        docker(&format!(
            "network rm {}",
            project_network_name(&id).unwrap()
        ));
        docker(&format!("image rm {project}-web"));
        let _ = std::fs::remove_dir_all(&dir);
        assert!(down.is_ok(), "{down:?} {logs:?}");
        assert_eq!(left, ["", "", ""]);
    }

    /// The same file in two environments: each one only reaches its own services (#658).
    #[tokio::test]
    #[ignore = "needs Docker"]
    async fn real_containers_of_two_environments_do_not_meet() {
        let id = format!("{:032x}", 0x658_0000_u128 + u128::from(std::process::id()));
        let root = std::env::temp_dir().join(format!("norix-658-{}", std::process::id()));
        let stacks = ComposeStacks::new("docker", &root);
        let docker = |args: Vec<String>| async move {
            let out = Command::new("docker").args(&args).output().await.unwrap();
            (
                out.status.success(),
                String::from_utf8_lossy(&out.stdout).trim().to_string(),
            )
        };
        let args = |text: &str| -> Vec<String> { text.split(' ').map(String::from).collect() };
        let production = project_network_name(&id).unwrap();
        let staging = format!("{production}-staging");
        let mut names = Vec::new();
        for (name, network) in [("prod", ""), ("stag", staging.as_str())] {
            let dir = root.join(name);
            let src = dir.join("src");
            fs::create_dir_all(&src).await.unwrap();
            let text = "services:\n  web:\n    image: nginx:alpine\n    expose: [80]\n";
            commit(&dir, &[("compose.yml", text)]);
            let stack = DesiredComposeStack {
                id: name.into(),
                compose_path: "compose.yml".into(),
                project_id: id.clone(),
                network_name: network.into(),
                compose_project: format!("norix-658-{name}-{}", std::process::id()),
                ..Default::default()
            };
            let mut logs = Vec::new();
            stacks
                .deploy(&stack, &dir, &dir.join("git"), &src, &mut logs)
                .await
                .unwrap_or_else(|error| panic!("{name}: {error:#} {logs:?}"));
            names.push(stack.compose_project);
        }
        let ask = |from: &str, to: &str| {
            docker(args(&format!(
                "exec {from}-web-1 wget -qO- -T 3 http://{to}-web"
            )))
        };
        // nginx needs a moment after its container starts.
        let mut own = Vec::new();
        for name in &names {
            let mut answer = ask(name, name).await;
            for _ in 0..30 {
                if answer.0 {
                    break;
                }
                tokio::time::sleep(Duration::from_millis(500)).await;
                answer = ask(name, name).await;
            }
            own.push(answer);
        }
        let other = ask(&names[1], &names[0]).await;
        let mut networks = Vec::new();
        for name in &names {
            let format = "{{range $name, $_ := .NetworkSettings.Networks}}{{$name}} {{end}}";
            networks.push(
                docker(vec![
                    "inspect".into(),
                    "-f".into(),
                    format.into(),
                    format!("{name}-web-1"),
                ])
                .await
                .1,
            );
        }
        for name in &names {
            docker(args(&format!("compose -p {name} down"))).await;
        }
        docker(args(&format!("network rm {production} {staging}"))).await;
        let _ = fs::remove_dir_all(&root).await;
        for answer in &own {
            assert!(answer.0 && answer.1.contains("nginx"), "own: {own:?}");
        }
        assert!(!other.0, "Staging reached Production: {other:?}");
        assert!(networks[0].split(' ').any(|name| name == production));
        assert!(!networks[1].split(' ').any(|name| name == production));
        assert!(networks[1].split(' ').any(|name| name == staging));
    }

    #[test]
    fn parses_ndjson_and_array_ps_output() {
        let ndjson = r#"{"Service":"web","State":"running","Health":"healthy","ExitCode":0,"Image":"nginx","Publishers":[{"PublishedPort":8080,"TargetPort":80,"Protocol":"tcp"}]}
{"Service":"init","State":"exited","Health":"","ExitCode":0,"Image":"aws-cli","Publishers":[]}"#;
        let parsed = parse_ps_output(ndjson);
        assert_eq!(parsed.len(), 2);
        assert_eq!(parsed[0].name, "init");
        assert_eq!(parsed[1].ports, "8080->80/tcp");
        let array = r#"[{"Service":"db","State":"running","Health":"starting","ExitCode":0}]"#;
        let parsed = parse_ps_output(array);
        assert_eq!(parsed[0].health, "starting");
    }

    #[test]
    fn init_job_exit_zero_is_running_but_crash_is_degraded() {
        let ok = vec![
            svc("api", "running", "healthy", 0),
            svc("init", "exited", "", 0),
        ];
        assert_eq!(derive_status("up", &ok), "running");
        let crash = vec![svc("api", "running", "", 0), svc("init", "exited", "", 1)];
        assert_eq!(derive_status("up", &crash), "degraded");
        let unhealthy = vec![svc("api", "running", "unhealthy", 0)];
        assert_eq!(derive_status("up", &unhealthy), "degraded");
        let starting = vec![svc("db", "running", "starting", 0)];
        assert_eq!(derive_status("up", &starting), "deploying");
        assert_eq!(derive_status("up", &[]), "stopped");
        assert_eq!(
            derive_status("stop", &[svc("api", "exited", "", 0)]),
            "stopped"
        );
    }

    #[test]
    fn parses_log_lines_with_project_prefix_and_timestamp() {
        let line = "norix-abc123-api-1  | 2026-11-18T10:00:00.123456789Z listening on :8080";
        let parsed = parse_log_line(line, "norix-abc123").expect("parsed");
        assert_eq!(parsed.service, "api");
        assert_eq!(
            parsed.timestamp.as_deref(),
            Some("2026-11-18T10:00:00.123456789Z")
        );
        assert_eq!(parsed.message, "listening on :8080");
        let short = parse_log_line(
            "minio-init-1  | 2026-11-18T10:00:01Z bucket created",
            "norix-x",
        )
        .unwrap();
        assert_eq!(short.service, "minio-init");
        assert!(parse_log_line("no separator here", "norix-x").is_none());
    }

    #[test]
    fn override_labels_every_service_and_resets_internal_ports() {
        let model = parse_compose_config(
            r#"{"services":{"api":{"ports":[{"target":8080}]},"db":{"ports":[{"target":5432,"published":"5432"}]}}}"#,
        )
        .unwrap();
        let yaml = build_override_yaml(
            &model,
            "s1",
            "3f2504e0-4f89-11d3-9a0c-0305e82c3301",
            "norix-p-3f2504e04f8911d39a0c0305e82c3301",
            "norix-3f2504e04f89",
            &["api".into()],
        )
        .unwrap();
        assert!(yaml.contains("norix.stack_id: \"s1\""));
        assert!(yaml.contains("norix-3f2504e04f89-db"));
        assert_eq!(yaml.matches("ports: !reset []").count(), 1);
    }

    #[test]
    fn rejects_compose_paths_outside_checkout() {
        let dir = std::env::temp_dir().join(format!("norix-compose-test-{}", std::process::id()));
        std::fs::create_dir_all(dir.join("deploy")).unwrap();
        std::fs::write(dir.join("deploy/compose.yml"), "services: {}").unwrap();
        assert!(safe_compose_file(&dir, "deploy/compose.yml").is_ok());
        assert!(safe_compose_file(&dir, "../etc/passwd").is_err());
        assert!(safe_compose_file(&dir, "/etc/passwd").is_err());
        assert!(safe_compose_file(&dir, "missing.yml").is_err());
        let _ = std::fs::remove_dir_all(&dir);
    }

    #[test]
    fn validates_stack_identity() {
        let mut stack = DesiredComposeStack {
            id: "3f2504e0-4f89-11d3-9a0c-0305e82c3301".into(),
            compose_project: "norix-3f2504e04f89".into(),
            ..Default::default()
        };
        assert!(validate_stack_identity(&stack).is_ok());
        stack.id = "../etc".into();
        assert!(validate_stack_identity(&stack).is_err());
        stack.id = "3f2504e0".into();
        stack.compose_project = "evil project".into();
        assert!(validate_stack_identity(&stack).is_err());
    }

    #[test]
    fn redacts_tokens_in_git_output() {
        let out = redact_userinfo(
            "fatal: could not read from https://user:gho_secret@github.com/o/r.git",
        );
        assert!(!out.contains("gho_secret"));
        assert!(out.contains("https://***@github.com/o/r.git"));
    }

    #[tokio::test]
    async fn the_source_is_the_one_that_was_asked() {
        let dir = std::env::temp_dir().join(format!("norix-checkout-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&dir);
        std::fs::create_dir_all(&dir).unwrap();
        let repo = dir.join("repo");
        // Hosts such as GitHub give any commit, also the one of a pull request.
        let script = r#"git init -q -b trunk repo && cd repo && git config user.name t && git config user.email t@example.com
            git config uploadpack.allowAnySHA1InWant true
            save() { echo "$1" > version && git add . && git commit -qm "$1"; }
            save default && git tag v1 && git checkout -qb feature/x && save pull-request && git rev-parse HEAD
            save newer && git checkout -q trunk"#;
        let made = std::process::Command::new("sh")
            .args(["-ec", script])
            .current_dir(&dir)
            .output()
            .unwrap();
        assert!(made.status.success(), "{made:?}");
        let commit = String::from_utf8(made.stdout).unwrap().trim().to_string();
        let url = format!("file://{}", repo.display());
        let (src, git_dir) = (dir.join("src"), dir.join("git"));
        // A container that writes in the checkout can leave there what git runs (#678).
        let planted = src.join(".git/hooks/post-checkout");
        std::fs::create_dir_all(planted.parent().unwrap()).unwrap();
        std::fs::write(&planted, "#!/bin/sh\ntouch \"$PWD/ran\"\n").unwrap();
        std::fs::write(src.join(".git/HEAD"), "ref: refs/heads/x\n").unwrap();
        std::fs::write(
            src.join(".git/config"),
            "[core]\n\tfsmonitor = \"touch ran\"\n",
        )
        .unwrap();
        let local = ["-c", "protocol.file.allow=always"];
        let get = async |git_ref: &str| {
            let mut logs = Vec::new();
            fetch_checkout(&local, &url, git_ref, &git_dir, None, &mut logs).await?;
            reset_checkout(&git_dir, &src, &mut logs).await?;
            anyhow::Ok(std::fs::read_to_string(src.join("version")).unwrap())
        };
        // One after the other in the same folder, as Compose does.
        for (git_ref, want) in [
            (commit.as_str(), "pull-request"),
            ("feature/x", "newer"),
            ("refs/heads/feature/x", "newer"),
            ("v1", "default"),
            ("main", "default"), // There is no main: the default branch is trunk.
            ("", "default"),
        ] {
            assert_eq!(get(git_ref).await.unwrap().trim(), want, "{git_ref}");
        }
        std::fs::write(src.join("data"), "of a volume").unwrap();
        for wrong in ["mian", &"0".repeat(40), "--upload-pack=x"] {
            assert!(get(wrong).await.is_err(), "{wrong}");
        }
        assert!(src.join("data").exists() && src.join("version").exists());
        assert!(!src.join(".git").exists() && !src.join("ran").exists());

        let mut logs = Vec::new();
        let refused = sync_checkout(
            &url,
            "v1",
            &dir.join("other-git"),
            &dir.join("other"),
            None,
            &mut logs,
        )
        .await;
        assert!(refused.unwrap_err().to_string().contains("not allowed"));
        let option = sync_checkout(
            "--upload-pack=x",
            "v1",
            &dir.join("option-git"),
            &dir.join("option"),
            None,
            &mut logs,
        )
        .await;
        assert!(option.is_err() && !dir.join("x").exists());
        std::fs::remove_dir_all(&dir).unwrap();
    }
}
