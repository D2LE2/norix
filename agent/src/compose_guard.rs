//! What a compose file from a repository may not do: take control of the server or read files that
//! are not in the repository (#540). Bind mounts have their own allowlist (#147).
//!
//! Two steps, because each one sees what the other cannot:
//! 1. `check_files`, before Docker Compose reads anything: `include`, `extends` and `env_file` can
//!    load files of the server, and their values are already mixed in the resolved model.
//! 2. `check_model`, with the resolved model (`docker compose config`): variables, anchors and merges
//!    are already applied, so nothing can hide.
//!
//! The operator of a server can turn it off there with `NORIX_COMPOSE_ALLOW_HOST_ACCESS=1`.

use std::collections::{BTreeSet, HashMap};
use std::fs;
use std::path::{Path, PathBuf};

use anyhow::{bail, Context, Result};
use serde_json::Value;
use yaml_rust2::parser::{Event, EventReceiver, Parser};

use crate::compose_model::bind_rejected;

pub const ALLOW_ENV: &str = "NORIX_COMPOSE_ALLOW_HOST_ACCESS";

/// Capabilities that do not give control of the server: the ones of Docker by default, and common ones
/// that only reach the namespaces of the container.
const SAFE_CAPS: &[&str] = &[
    "AUDIT_WRITE",
    "CHOWN",
    "DAC_OVERRIDE",
    "FOWNER",
    "FSETID",
    "KILL",
    "MKNOD",
    "NET_BIND_SERVICE",
    "NET_RAW",
    "SETFCAP",
    "SETGID",
    "SETPCAP",
    "SETUID",
    "SYS_CHROOT",
    "IPC_LOCK",
    "NET_ADMIN",
    "NET_BROADCAST",
    "SYS_NICE",
    "SYS_PTRACE",
    "SYS_RESOURCE",
];

const MAX_FILES: usize = 64;
const MAX_FILE_BYTES: u64 = 1024 * 1024;

pub fn host_access_allowed() -> bool {
    std::env::var(ALLOW_ENV).is_ok_and(|v| matches!(v.trim(), "1" | "true" | "yes" | "on"))
}

fn refuse(what: impl std::fmt::Display) -> anyhow::Error {
    anyhow::anyhow!("{what} is not allowed in a repository (agent {ALLOW_ENV})")
}

/// Step 1. Follows `include` and `extends`, and refuses what is outside `root`, the checkout. Returns the
/// files that Compose reads.
pub fn check_files(root: &Path, compose_file: &Path, project_dir: &Path) -> Result<Vec<PathBuf>> {
    let root = root.canonicalize().context("resolve checkout")?;
    let mut files = vec![inside(&root, compose_file)?.context("compose file not found")?];
    let mut seen = BTreeSet::new();
    let (mut paths, mut env_files) = (BTreeSet::new(), Vec::new());
    // Compose resolves a path from the folder of its file or of its project. Every candidate is checked,
    // so it does not matter which one it uses.
    let mut bases = BTreeSet::from([project_dir
        .canonicalize()
        .context("resolve project folder")?]);
    while !files.is_empty() {
        for file in std::mem::take(&mut files) {
            if !seen.insert(file.clone()) {
                continue;
            }
            if seen.len() > MAX_FILES {
                bail!("the compose file includes more than {MAX_FILES} files");
            }
            bases.insert(file.parent().unwrap_or(&root).to_path_buf());
            if fs::metadata(&file)?.len() > MAX_FILE_BYTES {
                bail!("{} is too big for a compose file", file.display());
            }
            let text =
                fs::read_to_string(&file).with_context(|| format!("read {}", file.display()))?;
            let doc = Doc::parse(&text).with_context(|| format!("parse {}", file.display()))?;
            for (key, value) in doc.pairs() {
                match key {
                    "include" => {
                        for item in doc.items(value) {
                            if !matches!(doc.resolve(item), Node::Map(_)) {
                                paths.extend(doc.paths(item)?);
                                continue;
                            }
                            paths.extend(doc.field_paths(item, "path")?);
                            env_files.extend(doc.field_paths(item, "env_file")?);
                            for path in doc.field_paths(item, "project_directory")? {
                                bases.extend(existing(&root, &bases, &path)?);
                            }
                        }
                    }
                    // `extends: name` uses the same file.
                    "extends" => paths.extend(doc.field_paths(value, "file")?),
                    "env_file" | "label_file" => {
                        for item in doc.items(value) {
                            env_files.extend(match doc.resolve(item) {
                                Node::Map(_) => doc.field_paths(item, "path")?,
                                _ => doc.paths(item)?,
                            });
                        }
                    }
                    _ => {}
                }
            }
        }
        // All of them again: a file can add a folder from which an earlier path means another file.
        for path in &paths {
            let found = existing(&root, &bases, path)?;
            if found.is_empty() {
                bail!("{path} not found in repository");
            }
            // `include: folder` is the compose file of that folder.
            files.extend(
                found
                    .into_iter()
                    .map(|p| if p.is_dir() { default_file(&p) } else { p })
                    .filter(|p| !seen.contains(p)),
            );
        }
    }
    // An `include` reads the .env of its folder, which can be a link to another place.
    env_files.push(".env".into());
    let mut read: Vec<PathBuf> = seen.into_iter().collect();
    for path in env_files {
        read.extend(existing(&root, &bases, &path)?);
    }
    Ok(read)
}

fn default_file(dir: &Path) -> PathBuf {
    [
        "compose.yaml",
        "compose.yml",
        "docker-compose.yaml",
        "docker-compose.yml",
    ]
    .iter()
    .map(|name| dir.join(name))
    .find(|path| path.exists())
    .unwrap_or_else(|| dir.join("compose.yaml"))
}

/// The real path when `path` exists. An error when it is outside `root`.
fn inside(root: &Path, path: &Path) -> Result<Option<PathBuf>> {
    match path.canonicalize() {
        Ok(real) if real.starts_with(root) => Ok(Some(real)),
        Ok(_) => Err(refuse(format!(
            "{}, outside the repository,",
            path.display()
        ))),
        Err(_) => Ok(None),
    }
}

fn existing(root: &Path, bases: &BTreeSet<PathBuf>, path: &str) -> Result<Vec<PathBuf>> {
    let mut found = Vec::new();
    for base in bases {
        found.extend(inside(root, &base.join(path))?);
    }
    Ok(found)
}

/// A YAML file without expanding its anchors, so a small file cannot fill the memory.
#[derive(Debug, Clone)]
enum Node {
    Scalar(String),
    Seq(Vec<Node>),
    Map(Vec<(Node, Node)>),
    Alias(usize),
}

#[derive(Default)]
struct Doc {
    roots: Vec<Node>,
    anchors: HashMap<usize, Node>,
    stack: Vec<(usize, Vec<Node>)>,
}

impl EventReceiver for Doc {
    fn on_event(&mut self, event: Event) {
        match event {
            Event::Scalar(text, _, anchor, _) => self.add(anchor, Node::Scalar(text)),
            Event::Alias(id) => self.add(0, Node::Alias(id)),
            Event::SequenceStart(anchor, _) | Event::MappingStart(anchor, _) => {
                self.stack.push((anchor, Vec::new()));
            }
            Event::SequenceEnd => {
                if let Some((anchor, items)) = self.stack.pop() {
                    self.add(anchor, Node::Seq(items));
                }
            }
            Event::MappingEnd => {
                if let Some((anchor, items)) = self.stack.pop() {
                    let mut items = items.into_iter();
                    let mut pairs = Vec::new();
                    while let (Some(key), Some(value)) = (items.next(), items.next()) {
                        pairs.push((key, value));
                    }
                    self.add(anchor, Node::Map(pairs));
                }
            }
            _ => {}
        }
    }
}

impl Doc {
    fn parse(text: &str) -> Result<Self> {
        let mut doc = Doc::default();
        Parser::new_from_str(text).load(&mut doc, true)?;
        Ok(doc)
    }

    fn add(&mut self, anchor: usize, node: Node) {
        if anchor > 0 {
            self.anchors.insert(anchor, node.clone());
        }
        match self.stack.last_mut() {
            Some((_, items)) => items.push(node),
            None => self.roots.push(node),
        }
    }

    fn resolve<'a>(&'a self, node: &'a Node) -> &'a Node {
        match node {
            Node::Alias(id) => self.anchors.get(id).unwrap_or(node),
            _ => node,
        }
    }

    /// Every key of the file at any depth: a merge (`<<`) can move a key to another place.
    fn pairs(&self) -> Vec<(&str, &Node)> {
        let mut out = Vec::new();
        let mut pending: Vec<&Node> = self.roots.iter().collect();
        while let Some(node) = pending.pop() {
            match node {
                Node::Seq(items) => pending.extend(items),
                Node::Map(pairs) => {
                    for (key, value) in pairs {
                        if let Node::Scalar(key) = self.resolve(key) {
                            out.push((key.as_str(), value));
                        }
                        pending.push(key);
                        pending.push(value);
                    }
                }
                _ => {}
            }
        }
        out
    }

    fn items<'a>(&'a self, node: &'a Node) -> Vec<&'a Node> {
        match self.resolve(node) {
            Node::Seq(items) => items.iter().collect(),
            other => vec![other],
        }
    }

    fn field_paths(&self, node: &Node, field: &str) -> Result<Vec<String>> {
        let mut out = Vec::new();
        if let Node::Map(pairs) = self.resolve(node) {
            for (key, value) in pairs {
                match self.resolve(key) {
                    Node::Scalar(key) if key == field => out.extend(self.paths(value)?),
                    Node::Scalar(key) if key == "<<" => {
                        bail!("a merge (<<) next to {field} is not supported")
                    }
                    _ => {}
                }
            }
        }
        Ok(out)
    }

    fn paths(&self, node: &Node) -> Result<Vec<String>> {
        let mut out = Vec::new();
        for item in self.items(node) {
            match self.resolve(item) {
                // A variable is only known later, and `:` is a remote file.
                Node::Scalar(path) if path.contains(['$', ':']) => {
                    return Err(refuse(format!(
                        "the path {path}, with a variable or an address,"
                    )));
                }
                Node::Scalar(path) => out.push(path.clone()),
                _ => bail!("a path of the compose file is not a text"),
            }
        }
        Ok(out)
    }
}

/// Step 2. `raw` is the output of `docker compose config --format json`.
pub fn check_model(
    model: &Value,
    root: &Path,
    allowlist: &[String],
    own_project: &str,
    own_network: &str,
) -> Result<()> {
    let outside = |path: &str| bind_rejected(path, root, allowlist);
    for (name, service) in entries(model, "services") {
        let no = |what: String| Err(refuse(format!("service {name}: {what}")));
        for key in ["privileged", "use_api_socket"] {
            if service.get(key).and_then(Value::as_bool) == Some(true) {
                return no(key.into());
            }
        }
        for key in [
            "provider",
            "credential_spec",
            "devices",
            "device_cgroup_rules",
            "cgroup_parent",
        ] {
            if service.get(key).is_some_and(|v| !is_empty(v)) {
                return no(key.into());
            }
        }
        for key in ["pid", "ipc", "uts", "userns_mode", "cgroup", "network_mode"] {
            let value = text(service, key);
            if value == "host" || value.starts_with("container:") {
                return no(format!("{key}: {value}"));
            }
        }
        for cap in strings(service.get("cap_add")) {
            let cap = cap.to_ascii_uppercase();
            if !SAFE_CAPS.contains(&cap.strip_prefix("CAP_").unwrap_or(&cap)) {
                return no(format!("cap_add {cap}"));
            }
        }
        for option in strings(service.get("security_opt")) {
            if !option.starts_with("no-new-privileges") {
                return no(format!("security_opt {option}"));
            }
        }
        for from in strings(service.get("volumes_from")) {
            if from.starts_with("container:") {
                return no(format!("volumes_from {from}"));
            }
        }
        for key in ["post_start", "pre_stop"] {
            let hooks = service.get(key).and_then(Value::as_array);
            if hooks
                .into_iter()
                .flatten()
                .any(|hook| hook.get("privileged").and_then(Value::as_bool) == Some(true))
            {
                return no(format!("{key} with privileged"));
            }
        }
        let container = text(service, "container_name");
        if container.starts_with("norix-") && !container.starts_with(&format!("{own_project}-")) {
            return no(format!("container_name {container}"));
        }
        if let Some(labels) = service.get("labels").and_then(Value::as_object) {
            // Norix finds its containers by these labels.
            if let Some(label) = labels.keys().find(|label| label.starts_with("norix.")) {
                return no(format!("label {label}"));
            }
        }
        if let Some(build) = service.get("build") {
            check_build(build, &outside)
                .map_err(|what| refuse(format!("service {name}: {what}")))?;
        }
    }
    check_writers(model)?;
    for kind in ["secrets", "configs"] {
        for (name, item) in entries(model, kind) {
            let file = text(item, "file");
            if !file.is_empty() && outside(file) {
                return Err(refuse(format!(
                    "{kind} {name}: {file}, outside the repository,"
                )));
            }
        }
    }
    for (name, volume) in entries(model, "volumes") {
        if let Some(options) = volume.get("driver_opts") {
            let (kind, device) = (text(options, "type"), text(options, "device"));
            // With `bind`, the kernel ignores the type.
            let bind = text(options, "o")
                .split(',')
                .any(|o| o.trim().ends_with("bind"));
            let remote = !bind && matches!(kind, "nfs" | "nfs4" | "cifs" | "tmpfs");
            if !device.is_empty() && !remote && (!device.starts_with('/') || outside(device)) {
                return Err(refuse(format!(
                    "volume {name}: {device}, outside the repository,"
                )));
            }
        }
        check_name("volume", name, volume, own_project)?;
    }
    for (name, network) in entries(model, "networks") {
        if text(network, "name") == "host" || text(network, "driver") == "host" {
            return Err(refuse(format!("network {name}: host")));
        }
        if text(network, "name") != own_network {
            check_name("network", name, network, own_project)?;
        }
    }
    Ok(())
}

/// Every path of the server that a container or a build gets.
pub fn mounted_paths(model: &Value) -> Vec<PathBuf> {
    let binds = entries(model, "services")
        .flat_map(|(_, service)| binds(service))
        .map(|(source, _)| source);
    let files = ["secrets", "configs"]
        .into_iter()
        .flat_map(|kind| entries(model, kind))
        .map(|(_, item)| text(item, "file"));
    let contexts = entries(model, "services")
        .filter_map(|(_, service)| service.get("build"))
        .map(|build| text(build, "context"));
    binds
        .chain(files)
        .chain(contexts)
        .filter(|path| path.starts_with('/'))
        .map(PathBuf::from)
        .collect()
}

/// The folders of a service, and if it can write in them.
fn binds(service: &Value) -> impl Iterator<Item = (&str, bool)> {
    let items = service.get("volumes").and_then(Value::as_array);
    items.into_iter().flatten().filter_map(|item| {
        let writes = item.get("read_only").and_then(Value::as_bool) != Some(true);
        (text(item, "type") == "bind").then(|| (text(item, "source"), writes))
    })
}

/// Docker looks for the path of a mount each time that a container starts. Who can write in a folder above
/// it could put there a link to any place of the server, after Norix looked (#678).
fn check_writers(model: &Value) -> Result<()> {
    let real = |path: &Path| path.canonicalize().unwrap_or_else(|_| path.to_path_buf());
    let mounted: Vec<PathBuf> = mounted_paths(model).iter().map(|path| real(path)).collect();
    for (name, service) in entries(model, "services") {
        for (source, _) in binds(service).filter(|(_, writes)| *writes) {
            let source = real(Path::new(source));
            let inside = |path: &&PathBuf| **path != source && path.starts_with(&source);
            if let Some(path) = mounted.iter().find(inside) {
                return Err(refuse(format!(
                    "service {name}: it can write in {}, and {} is mounted from there. Make the first one \
                     read_only, or use a volume. Another way",
                    source.display(),
                    path.display()
                )));
            }
        }
    }
    Ok(())
}

/// The image of a build gets the name of its project. With the one of the repository, it could take the
/// place of an image that the server uses for other things.
pub fn own_image_names(model: &mut Value, project: &str) {
    let Some(services) = model.get_mut("services").and_then(Value::as_object_mut) else {
        return;
    };
    let mut renamed = HashMap::new();
    for (name, service) in services.iter_mut() {
        if service.get("build").is_none_or(Value::is_null) {
            continue;
        }
        let own = format!("{project}-{name}");
        let before = text(service, "image").to_string();
        if !before.is_empty() {
            renamed.insert(before, own.clone());
        }
        service["image"] = Value::String(own);
        if let Some(build) = service["build"].as_object_mut() {
            build.remove("tags");
        }
    }
    for service in services.values_mut() {
        // Another service can use the image that this file builds.
        if let Some(own) = renamed.get(text(service, "image")) {
            service["image"] = Value::String(own.clone());
        }
    }
}

/// Compose replaces `${NAME}` with the environment of the agent too, which has its own keys.
pub fn hide_own_settings(command: &mut tokio::process::Command) {
    for (name, _) in std::env::vars_os() {
        if name.to_string_lossy().starts_with("NORIX_") {
            command.env_remove(name);
        }
    }
}

/// Volumes and networks of Norix belong to other applications, databases or projects.
fn check_name(kind: &str, key: &str, item: &Value, own_project: &str) -> Result<()> {
    let name = match text(item, "name") {
        "" => key,
        name => name,
    };
    if (name.starts_with("norix-") || name.starts_with("norix_"))
        && !name.starts_with(&format!("{own_project}_"))
    {
        return Err(refuse(format!("{kind} {name}, which belongs to Norix,")));
    }
    Ok(())
}

pub fn check_build(
    build: &Value,
    outside: &dyn Fn(&str) -> bool,
) -> std::result::Result<(), String> {
    let remote = |path: &str| path.contains("://") || path.starts_with("git@");
    let context = text(build, "context");
    if !context.is_empty() && !remote(context) {
        if outside(context) {
            return Err(format!("build context {context}, outside the repository,"));
        }
        let dockerfile = Path::new(context).join(text(build, "dockerfile"));
        if outside(&dockerfile.to_string_lossy()) {
            return Err(format!("{}, outside the repository,", dockerfile.display()));
        }
    }
    if let Some(contexts) = build.get("additional_contexts").and_then(Value::as_object) {
        for value in contexts.values().filter_map(Value::as_str) {
            let path = value.strip_prefix("oci-layout://").unwrap_or(value);
            if !remote(path) && !path.starts_with("service:") && outside(path) {
                return Err(format!("build context {value}, outside the repository,"));
            }
        }
    }
    if build.get("privileged").and_then(Value::as_bool) == Some(true) {
        return Err("a privileged build".into());
    }
    for key in ["entitlements", "ssh"] {
        if build.get(key).is_some_and(|v| !is_empty(v)) {
            return Err(format!("build {key}"));
        }
    }
    if text(build, "network") == "host" {
        return Err("build network: host".into());
    }
    Ok(())
}

fn entries<'a>(value: &'a Value, key: &str) -> impl Iterator<Item = (&'a String, &'a Value)> {
    value
        .get(key)
        .and_then(Value::as_object)
        .into_iter()
        .flatten()
}

fn text<'a>(value: &'a Value, key: &str) -> &'a str {
    value.get(key).and_then(Value::as_str).unwrap_or("")
}

fn strings(value: Option<&Value>) -> Vec<&str> {
    value
        .and_then(Value::as_array)
        .map(|items| items.iter().filter_map(Value::as_str).collect())
        .unwrap_or_default()
}

fn is_empty(value: &Value) -> bool {
    match value {
        Value::Null => true,
        Value::Array(items) => items.is_empty(),
        Value::Object(items) => items.is_empty(),
        Value::String(text) => text.is_empty(),
        _ => false,
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    struct Repo(PathBuf);

    impl Repo {
        fn new(name: &str) -> Self {
            let dir =
                std::env::temp_dir().join(format!("norix-guard-{name}-{}", std::process::id()));
            let _ = fs::remove_dir_all(&dir);
            fs::create_dir_all(dir.join("src/sub")).unwrap();
            fs::write(dir.join("host.env"), "KEY=x").unwrap();
            fs::write(dir.join("host.yml"), "services: {}").unwrap();
            Repo(dir)
        }
        fn write(&self, name: &str, text: &str) {
            fs::write(self.0.join("src").join(name), text).unwrap();
        }
        fn check(&self, text: &str) -> Result<Vec<PathBuf>> {
            self.write("compose.yml", text);
            let src = self.0.join("src");
            check_files(&src, &src.join("compose.yml"), &src)
        }
    }

    impl Drop for Repo {
        fn drop(&mut self) {
            let _ = fs::remove_dir_all(&self.0);
        }
    }

    #[test]
    fn files_of_the_repository_are_accepted() {
        let repo = Repo::new("ok");
        repo.write(
            "sub/more.yml",
            "services: {b: {image: x, env_file: ../.env}}",
        );
        repo.write(".env", "A=1");
        repo.check(
            "include:\n  - sub/more.yml\n  - {path: ./sub/more.yml, env_file: .env}\n\
             services:\n  a:\n    extends: {file: sub/more.yml, service: b}\n    env_file: [.env, missing.env]\n\
             \x20 c: {extends: a, env_file: [{path: .env, required: false}], environment: {URL: 'http://x:$PORT'}}\n",
        )
        .unwrap();
    }

    #[test]
    fn the_example_of_the_repository_is_accepted() {
        let dir = Path::new(env!("CARGO_MANIFEST_DIR")).join("../examples/compose-multi-service");
        check_files(&dir, &dir.join("docker-compose.yml"), &dir).unwrap();
    }

    #[test]
    fn files_of_the_server_are_refused() {
        let repo = Repo::new("bad");
        std::os::unix::fs::symlink("../host.env", repo.0.join("src/link.env")).unwrap();
        std::os::unix::fs::symlink("../../host.env", repo.0.join("src/sub/.env")).unwrap();
        repo.write("sub/more.yml", "services: {}");
        repo.write("nested.yml", "services: {b: {env_file: ../host.env}}");
        for text in [
            "services: {a: {env_file: ../host.env}}",
            "services: {a: {env_file: [{path: /etc/passwd}]}}",
            "services: {a: {env_file: link.env}}",
            "services: {a: {env_file: '${FILE}'}}",
            "services: {a: {label_file: ../host.env}}",
            "services: {a: {extends: {file: ../host.yml, service: x}}}",
            "include: [../host.yml]",
            "include: ../host.yml",
            "include: [nested.yml]",
            "include: [{path: nested.yml, env_file: ../host.env}]",
            "include: [{path: nested.yml, project_directory: ..}]",
            "include: ['https://example.com/x.git']",
            "include: [{path: nested2.yml}, {path: sub/more.yml, project_directory: sub}]",
            "include: [sub/more.yml]", // reads sub/.env, a link
            "\"\\u0069nclude\": [../host.yml]",
            "x: &i {include: [../host.yml]}\n<<: *i",
            "x: &p ../host.yml\ninclude: [*p]",
            "x: &k include\n*k : [../host.yml]",
            "services: {}\n---\ninclude: [../host.yml]",
        ] {
            assert!(repo.check(text).is_err(), "accepted: {text}");
        }
    }

    #[test]
    fn a_small_file_does_not_fill_the_memory() {
        let mut text = String::from("a0: &a0 [x, x]\n");
        for i in 1..60 {
            text.push_str(&format!("a{i}: &a{i} [*a{0}, *a{0}]\n", i - 1));
        }
        Repo::new("bomb").check(&text).unwrap();
    }

    fn model(service: Value) -> Result<()> {
        check_model(
            &json!({"services": {"a": service}}),
            Path::new("/repo"),
            &[],
            "norix-abc",
            "norix-p-own",
        )
    }

    #[test]
    fn normal_services_are_accepted() {
        model(json!({
            "image": "x", "privileged": false, "devices": null, "network_mode": "service:b",
            "cap_add": ["NET_ADMIN", "CAP_SYS_NICE"], "security_opt": ["no-new-privileges:true"],
            "build": {"context": "/repo/app", "dockerfile": "Dockerfile", "additional_contexts": {"b": "docker-image://x"}},
            "labels": {"com.example": "x"}
        }))
        .unwrap();
        check_model(
            &json!({
                "services": {},
                "secrets": {"s": {"file": "/repo/s"}, "e": {"environment": "X"}},
                "volumes": {"d": {"name": "norix-abc_d"}, "nfs": {"driver_opts": {"type": "nfs", "device": ":/x"}}, "smb": {"driver_opts": {"type": "cifs", "device": "//host/x"}}, "e": {"external": true, "name": "shared"}},
                "networks": {"default": {"name": "norix-abc_default"}}
            }),
            Path::new("/repo"), &[], "norix-abc", "norix-p-own"
        )
        .unwrap();
    }

    #[test]
    fn control_of_the_server_is_refused() {
        for service in [
            json!({"privileged": true}),
            json!({"use_api_socket": true}),
            json!({"provider": {"type": "x"}}),
            json!({"devices": [{"source": "/dev/sda"}]}),
            json!({"pid": "host"}),
            json!({"ipc": "host"}),
            json!({"network_mode": "host"}),
            json!({"network_mode": "container:norix-1"}),
            json!({"userns_mode": "host"}),
            json!({"cap_add": ["SYS_ADMIN"]}),
            json!({"cap_add": ["cap_sys_module"]}),
            json!({"cap_add": ["ALL"]}),
            json!({"security_opt": ["seccomp=unconfined"]}),
            json!({"volumes_from": ["container:x"]}),
            json!({"labels": {"norix.workload_id": "x"}}),
            json!({"container_name": "norix-job-1-1"}),
            json!({"post_start": [{"command": ["x"], "privileged": true}]}),
            json!({"build": {"context": "/etc"}}),
            json!({"build": {"context": "/repo", "dockerfile": "../etc/passwd"}}),
            json!({"build": {"context": "/repo", "additional_contexts": {"h": "/root"}}}),
            json!({"build": {"context": "/repo", "privileged": true}}),
            json!({"build": {"context": "/repo", "ssh": ["k=/root/.ssh/id"]}}),
            json!({"build": {"context": "/repo", "network": "host"}}),
        ] {
            assert!(model(service.clone()).is_err(), "accepted: {service}");
        }
        for value in [
            json!({"secrets": {"s": {"file": "/etc/shadow"}}}),
            json!({"configs": {"s": {"file": "/etc/shadow"}}}),
            json!({"volumes": {"v": {"driver_opts": {"type": "none", "o": "bind", "device": "/"}}}}),
            json!({"volumes": {"v": {"driver_opts": {"type": "nfs", "o": "ro,bind", "device": "/"}}}}),
            json!({"volumes": {"v": {"driver_opts": {"type": "none", "o": "rbind", "device": "etc"}}}}),
            json!({"networks": {"n": {"external": true, "name": "host"}}}),
            json!({"volumes": {"v": {"name": "norix-mdb-1-data"}}}),
            json!({"networks": {"n": {"external": true, "name": "norix-p-other"}}}),
        ] {
            assert!(
                check_model(&value, Path::new("/repo"), &[], "norix-abc", "norix-p-own").is_err(),
                "accepted: {value}"
            );
        }
    }

    #[test]
    fn nobody_can_write_above_what_another_one_mounts() {
        let check = |writer: Value, other: Value| {
            let volumes = |item| json!({"volumes": [item]});
            check_model(
                &json!({"services": {"a": volumes(writer), "b": volumes(other)}}),
                Path::new("/repo"),
                &[],
                "norix-abc",
                "norix-p-own",
            )
        };
        let bind = |source: &str, read_only: bool| json!({"type": "bind", "source": source, "read_only": read_only});
        assert!(check(bind("/repo/data", false), bind("/repo/data/a", true)).is_err());
        assert!(check(bind("/repo", false), bind("/repo/a", false)).is_err());
        check(bind("/repo/data", true), bind("/repo/data/a", false)).unwrap();
        check(bind("/repo/data", false), bind("/repo/data", false)).unwrap();
        check(bind("/repo/data", false), bind("/repo/data2", false)).unwrap();
        check(
            json!({"type": "volume", "source": "v"}),
            bind("/repo/a", false),
        )
        .unwrap();
    }

    #[test]
    fn a_build_does_not_choose_the_name_of_its_image() {
        let mut model = json!({"services": {
            "web": {"image": "nginx:alpine", "build": {"context": "/repo", "tags": ["postgres:17"]}},
            "worker": {"image": "nginx:alpine"},
            "db": {"image": "postgres:17"},
            "job": {"build": {"context": "/repo"}}
        }});
        own_image_names(&mut model, "norix-abc");
        let image = |name: &str| model["services"][name]["image"].as_str().unwrap();
        assert_eq!(image("web"), "norix-abc-web");
        assert_eq!(image("worker"), "norix-abc-web");
        assert_eq!(image("db"), "postgres:17");
        assert_eq!(image("job"), "norix-abc-job");
        assert!(model["services"]["web"]["build"].get("tags").is_none());
    }
}
