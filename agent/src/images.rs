//! The disk where Docker keeps its data, and the images that nobody needs any more (#732).
//!
//! The rules: only an image that Norix built or downloaded; never one that a container has, stopped or not,
//! nor one that the panel wants to keep; never by force; never a volume; and nothing without an answer of
//! the panel. In doubt, the image stays.

use std::collections::{BTreeMap, BTreeSet, HashSet};
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::time::{Duration, SystemTime, UNIX_EPOCH};

use anyhow::{bail, Context, Result};
use serde::{Deserialize, Serialize};
use tokio::process::Command;
use tokio::sync::{Mutex, OnceCell};
use tracing::{info, warn};

use crate::client::{
    AgentClient, DesiredImageCleanup, ImagesToKeep, NodeImage, NodeState, ObservedImageCleanup,
};
use crate::fsutil::write_private;

const DAY: u64 = 24 * 3600;
/// An image that was built, downloaded or used a moment ago can belong to a deployment that has not ended.
const RECENT: u64 = 3600;
/// Docker reads every volume to know its size.
const MEASURE_EVERY: Duration = Duration::from_secs(6 * 3600);
const LOOK_EVERY: Duration = Duration::from_secs(600);
/// A command of the engine can hang. Removing a large image takes some time.
const COMMAND_TIME: Duration = Duration::from_secs(300);

/// Free and total space.
#[derive(Debug, Clone, Copy, Default, PartialEq)]
pub(crate) struct Disk {
    pub free_mb: i64,
    pub total_mb: i64,
}

/// What fills the disk, more or less: images share parts. The rest is of the server.
#[derive(Debug, Clone, Copy, Default, PartialEq, Serialize)]
#[serde(rename_all = "camelCase")]
pub(crate) struct DiskUse {
    data_mb: i64,
    images_mb: i64,
    removable_mb: i64,
}

static USE: Mutex<Option<DiskUse>> = Mutex::const_new(None);

/// The last measure. `None`: there is none yet.
pub(crate) async fn disk_use() -> Option<DiskUse> {
    *USE.lock().await
}

/// The images that Norix built or downloaded on this node, and when it last used each one.
#[derive(Default, Serialize, Deserialize)]
#[serde(default)]
struct Book {
    #[serde(skip)]
    file: PathBuf,
    images: BTreeMap<String, u64>,
    cleaned_at: u64,
    built: bool,
}

/// `None` in the tests, and when Docker is not the engine: nothing is written down, so nothing is removed.
static BOOK: OnceCell<Mutex<Book>> = OnceCell::const_new();
static CLEANING: Mutex<()> = Mutex::const_new(());

fn now() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map_or(0, |time| time.as_secs())
}

impl Book {
    fn open(file: PathBuf) -> Self {
        let read = std::fs::read(&file).ok();
        let mut book: Self = read
            .and_then(|text| serde_json::from_slice(&text).ok())
            .unwrap_or_default();
        book.file = file;
        book
    }

    fn save(&self) {
        // Complete or not at all: a half-written book would forget images.
        let temporary = self.file.with_extension("tmp");
        let saved = serde_json::to_vec(self)
            .map_err(std::io::Error::other)
            .and_then(|text| write_private(&temporary, text))
            .and_then(|()| std::fs::rename(&temporary, &self.file));
        if let Err(error) = saved {
            warn!(%error, "could not write down the images of Norix");
        }
    }
}

/// `nginx`, `library/nginx:latest` and `docker.io/library/nginx` are the same image.
fn full_name(image: &str) -> String {
    let image = image.strip_prefix("docker.io/").unwrap_or(image);
    let image = image.strip_prefix("library/").unwrap_or(image);
    let last = image.rsplit('/').next().unwrap_or(image);
    if image.contains('@') || last.contains(':') {
        image.to_string()
    } else {
        format!("{image}:latest")
    }
}

/// Norix has this image from now on, because it built it or downloaded it.
pub(crate) async fn own(image: &str, built: bool) {
    if let Some(book) = BOOK.get() {
        let mut book = book.lock().await;
        book.images.insert(full_name(image), now());
        book.built |= built;
        book.save();
    }
}

/// An app is about to use this image. It waits while one is being removed.
pub(crate) async fn uses(image: &str) {
    if let Some(book) = BOOK.get() {
        let mut book = book.lock().await;
        if let Some(at) = book.images.get_mut(&full_name(image)) {
            *at = now();
            book.save();
        }
    }
}

/// Is this download going to leave an image of Norix without its name? Then it returns the old one.
pub(crate) async fn id_if_own(image: &str) -> Option<String> {
    let book = BOOK.get()?;
    if !book.lock().await.images.contains_key(&full_name(image)) {
        return None;
    }
    Some(inspect(image).await?.id)
}

/// After `latest` moved, the image that it was has no name.
pub(crate) async fn lost_its_name(before: Option<String>, image: &str) {
    if let Some(before) = before {
        if inspect(image).await.is_some_and(|now| now.id != before) {
            own(&before, false).await;
        }
    }
}

async fn docker(args: &[&str]) -> Result<String> {
    let mut command = Command::new("docker");
    command.args(args).kill_on_drop(true);
    let output = tokio::time::timeout(COMMAND_TIME, command.output())
        .await
        .with_context(|| format!("docker {} does not end", args[0]))??;
    if !output.status.success() {
        let text = String::from_utf8_lossy(&output.stderr);
        bail!("{}", text.trim().lines().last().unwrap_or("docker failed"));
    }
    Ok(String::from_utf8_lossy(&output.stdout).into_owned())
}

struct Image {
    id: String,
    size: i64,
    has_name: bool,
}

async fn inspect(image: &str) -> Option<Image> {
    let format = "{{.Id}} {{.Size}} {{len .RepoTags}}";
    let text = docker(&["image", "inspect", "--format", format, "--", image]).await;
    let text = text.ok()?;
    let mut parts = text.split_whitespace();
    Some(Image {
        id: parts.next()?.into(),
        size: parts.next()?.parse().ok()?,
        has_name: parts.next()? != "0",
    })
}

/// Measures the disk of Docker. With its new store, the images can be on another one: the one with less
/// free space counts. `None`: unknown, which is not the same as full.
pub(crate) async fn disk() -> Option<Disk> {
    static LAST: Mutex<Option<(std::time::Instant, Option<Disk>)>> = Mutex::const_new(None);
    let mut last = LAST.lock().await;
    if let Some((at, disk)) = *last {
        if at.elapsed() < Duration::from_secs(60) {
            return disk;
        }
    }
    let disk = measure().await;
    *last = Some((std::time::Instant::now(), disk));
    disk
}

async fn measure() -> Option<Disk> {
    let format = "{{.DockerRootDir}}\n{{json .DriverStatus}}";
    // Without Docker, nerdctl keeps its data where containerd does.
    let text = docker(&["info", "--format", format]).await;
    let text = text.unwrap_or_else(|_| "\ncontainerd".into());
    let (root, driver) = text.split_once('\n')?;
    let mut places = vec![root.trim()];
    if driver.contains("containerd") {
        places.push("/var/lib/containerd");
    }
    let mut found: Vec<&str> = places
        .into_iter()
        .filter(|p| Path::new(p).is_dir())
        .collect();
    if found.is_empty() && Path::new("/.dockerenv").exists() {
        // Inside a container of that Docker, whose own files are on the same disk.
        found.push("/");
    }
    let mut worst: Option<Disk> = None;
    for place in found {
        let Some(disk) = space(place).await else {
            continue;
        };
        let part = |disk: &Disk| disk.free_mb as f64 / disk.total_mb as f64;
        if worst.is_none_or(|other| part(&disk) < part(&other)) {
            worst = Some(disk);
        }
    }
    worst
}

pub(crate) async fn space(place: &str) -> Option<Disk> {
    let mut command = Command::new("df");
    command.args(["-Pk", place]).kill_on_drop(true);
    let output = tokio::time::timeout(Duration::from_secs(10), command.output()).await;
    let output = output.ok()?.ok()?;
    parse_df(&String::from_utf8_lossy(&output.stdout))
}

fn parse_df(text: &str) -> Option<Disk> {
    let fields: Vec<&str> = text.lines().nth(1)?.split_whitespace().collect();
    let disk = Disk {
        total_mb: fields.get(1)?.parse::<i64>().ok()? / 1024,
        free_mb: fields.get(3)?.parse::<i64>().ok()? / 1024,
    };
    (disk.total_mb > 0).then_some(disk)
}

/// What the containers of this node have, running or not. An error stops everything.
async fn in_use() -> Result<(HashSet<String>, HashSet<String>)> {
    let ids = docker(&["ps", "-aq", "--no-trunc"]).await?;
    let (mut images, mut names) = (HashSet::new(), HashSet::new());
    for id in ids.split_whitespace() {
        let format = "{{.Image}} {{.Config.Image}}";
        let found = docker(&["inspect", "--type", "container", "--format", format, id]).await;
        let text = match found {
            Ok(text) => text,
            // It ended a moment ago.
            Err(error) if error.to_string().to_lowercase().contains("no such") => continue,
            Err(error) => return Err(error.context("look at the containers")),
        };
        let (image, name) = text.trim().split_once(' ').context("read a container")?;
        images.insert(image.to_string());
        names.insert(full_name(name));
    }
    Ok((images, names))
}

/// The images that can go, with the size of each one.
async fn removable(plan: &ImagesToKeep) -> Result<Vec<NodeImage>> {
    let own: BTreeSet<String> = {
        let Some(book) = BOOK.get() else {
            return Ok(Vec::new());
        };
        let book = book.lock().await;
        let old = |at: &u64| now().saturating_sub(*at) > RECENT;
        let built = plan.built.iter().map(|image| full_name(image));
        built
            .filter(|image| book.images.get(image).is_none_or(old))
            .chain(
                book.images
                    .iter()
                    .filter(|(_, at)| old(at))
                    .map(|(image, _)| image.clone()),
            )
            .collect()
    };
    let keep: HashSet<String> = plan.keep.iter().map(|image| full_name(image)).collect();
    let (mut used, names) = in_use().await?;
    // The same image can have two names.
    for image in &keep {
        if let Some(found) = inspect(image).await {
            used.insert(found.id);
        }
    }
    let mut out = Vec::new();
    for name in own {
        if keep.contains(&name) || names.contains(&name) {
            continue;
        }
        let Some(image) = inspect(&name).await else {
            forget(&name).await;
            continue;
        };
        // An image without a name that has one again belongs to who gave it.
        if used.contains(&image.id) || name.starts_with("sha256:") && image.has_name {
            continue;
        }
        out.push(NodeImage {
            name,
            size_bytes: image.size,
            ..Default::default()
        });
    }
    Ok(out)
}

/// The part of `docker system df -v` that matters here.
#[derive(Default, Deserialize)]
#[serde(rename_all = "PascalCase", default)]
struct Usage {
    images: Vec<UsedImage>,
    volumes: Vec<UsedVolume>,
    build_cache: Vec<UsedCache>,
}

#[derive(Default, Deserialize)]
#[serde(rename_all = "PascalCase", default)]
struct UsedImage {
    #[serde(rename = "ID")]
    id: String,
    repository: String,
    tag: String,
    shared_size: String,
    unique_size: String,
}

#[derive(Default, Deserialize)]
#[serde(rename_all = "PascalCase", default)]
struct UsedVolume {
    name: String,
    labels: String,
    size: String,
}

#[derive(Default, Deserialize)]
#[serde(rename_all = "PascalCase", default)]
struct UsedCache {
    size: String,
    shared: String,
}

/// `1.5GB` as Docker writes it, in thousands.
fn bytes(size: &str) -> i64 {
    let number = size.trim_end_matches(|c: char| c.is_ascii_alphabetic());
    let unit = match &size[number.len()..] {
        "kB" => 1e3,
        "MB" => 1e6,
        "GB" => 1e9,
        "TB" => 1e12,
        _ => 1.0,
    };
    (number.parse::<f64>().unwrap_or(0.0) * unit) as i64
}

/// `own`: the images of Norix. It also says how much each image of `going` frees.
fn parts(
    usage: &Usage,
    own: &HashSet<String>,
    going: &mut [NodeImage],
    cache_limit: Option<i64>,
) -> DiskUse {
    let of_norix = |volume: &&UsedVolume| {
        ["norix-wv-", "norix-mdb-"]
            .iter()
            .any(|start| volume.name.starts_with(start))
            || volume.labels.contains("com.docker.compose.project=norix-")
    };
    let volumes = usage.volumes.iter().filter(of_norix);
    let data: i64 = volumes.map(|volume| bytes(&volume.size)).sum();
    // One image can have several names, and is there once.
    let mut seen = HashSet::new();
    let (mut kept, mut shared, mut frees) = (0, 0, 0);
    for image in &usage.images {
        let name = full_name(&format!("{}:{}", image.repository, image.tag));
        let going = going
            .iter_mut()
            .find(|other| other.name == name || other.name == image.id);
        if going.is_none() && !own.contains(&name) && !own.contains(&image.id)
            || !seen.insert(&image.id)
        {
            continue;
        }
        let size = bytes(&image.unique_size);
        shared = shared.max(bytes(&image.shared_size));
        match going {
            Some(other) => {
                other.frees_bytes = size;
                frees += size;
            }
            None => kept += size,
        }
    }
    let cache = usage
        .build_cache
        .iter()
        .filter(|part| part.shared != "true");
    let cache: i64 = cache.map(|part| bytes(&part.size)).sum();
    if let Some(limit) = cache_limit {
        frees += (cache - limit).max(0);
    }
    DiskUse {
        data_mb: data >> 20,
        images_mb: (kept + shared) >> 20,
        removable_mb: frees >> 20,
    }
}

/// Without an answer of Docker, the last measure stays.
async fn measure_parts(plan: &ImagesToKeep, going: &mut [NodeImage]) {
    let text = docker(&["system", "df", "-v", "--format", "{{json .}}"]).await;
    let usage = text.and_then(|text| Ok(serde_json::from_str::<Usage>(&text)?));
    let (usage, Some(book)) = (usage, BOOK.get()) else {
        return;
    };
    match usage {
        Ok(usage) => {
            let book = book.lock().await;
            let own = plan.keep.iter().chain(&plan.built).map(|i| full_name(i));
            let own = own.chain(book.images.keys().cloned()).collect();
            let limit =
                (book.built && plan.build_cache_mb > 0).then_some(plan.build_cache_mb * 1_000_000);
            *USE.lock().await = Some(parts(&usage, &own, going, limit));
        }
        Err(error) => warn!(%error, "could not measure what fills the disk"),
    }
}

async fn forget(name: &str) {
    if let Some(book) = BOOK.get() {
        let mut book = book.lock().await;
        if book.images.remove(name).is_some() {
            book.save();
        }
    }
}

/// Removes one image if nobody started to use it since. Docker refuses one that a container has.
async fn remove(image: &mut NodeImage) {
    let Some(book) = BOOK.get() else { return };
    let mut book = book.lock().await;
    if let Some(at) = book.images.get(&image.name) {
        if now().saturating_sub(*at) <= RECENT {
            image.error = "an app has just used it".into();
            return;
        }
    }
    match docker(&["image", "rm", "--", &image.name]).await {
        Ok(_) => {
            image.removed = true;
            book.images.remove(&image.name);
            book.save();
        }
        Err(error) => image.error = error.to_string(),
    }
}

/// The cache is of all who build with this Docker, so Norix only limits it where it builds.
async fn limit_cache(limit_mb: i64) {
    let built = match BOOK.get() {
        Some(book) => book.lock().await.built,
        None => false,
    };
    if !built || limit_mb <= 0 {
        return;
    }
    let limit = format!("{limit_mb}MB");
    let new = [
        "builder",
        "prune",
        "--all",
        "--force",
        "--max-used-space",
        &limit,
    ];
    let old = [
        "builder",
        "prune",
        "--all",
        "--force",
        "--keep-storage",
        &limit,
    ];
    if docker(&new).await.is_err() {
        if let Err(error) = docker(&old).await {
            warn!(%error, "could not limit the cache of the builds");
        }
    }
}

/// `request` is what a person asked for. Without it, this is the daily one.
async fn clean(
    client: &AgentClient,
    state: &NodeState,
    request: Option<&DesiredImageCleanup>,
) -> Result<Option<ObservedImageCleanup>> {
    let plan = client.images_to_keep(state).await?;
    if request.is_none() && !plan.automatic {
        return Ok(None);
    }
    let mut report = ObservedImageCleanup {
        id: request.map(|r| r.id.clone()).unwrap_or_default(),
        images: removable(&plan).await?,
        ..Default::default()
    };
    if let Some(request) = request {
        if request.list_only {
            measure_parts(&plan, &mut report.images).await;
            return Ok(Some(report));
        }
        report
            .images
            .retain(|image| request.images.contains(&image.name));
    }
    let before = measure().await;
    for image in &mut report.images {
        remove(image).await;
    }
    limit_cache(plan.build_cache_mb).await;
    // Docker gives the space back a moment later.
    tokio::time::sleep(Duration::from_secs(3)).await;
    if let (Some(before), Some(after)) = (before, measure().await) {
        report.freed_bytes = (after.free_mb - before.free_mb).max(0) << 20;
    }
    if let Ok(mut left) = removable(&plan).await {
        measure_parts(&plan, &mut left).await;
    }
    let removed = report.images.iter().filter(|image| image.removed).count();
    info!(
        removed,
        freed_mb = report.freed_bytes >> 20,
        "images cleaned"
    );
    Ok(Some(report))
}

/// Does what a person asked for, in its own task. The panel repeats the order until it has the report.
pub(crate) fn asked(client: &AgentClient, state: &NodeState, request: &DesiredImageCleanup) {
    let (client, state, request) = (client.clone(), state.clone(), request.clone());
    tokio::spawn(async move {
        // Another one is running: the order comes again.
        let Ok(_alone) = CLEANING.try_lock() else {
            return;
        };
        let report = match clean(&client, &state, Some(&request)).await {
            Ok(Some(report)) => report,
            Ok(None) => return,
            Err(error) => ObservedImageCleanup {
                id: request.id,
                error: format!("{error:#}"),
                ..Default::default()
            },
        };
        if let Err(error) = client.report_image_cleanup(&state, &report).await {
            warn!(%error, "the report of the images did not arrive");
        }
    });
}

fn due(now: u64, cleaned_at: u64, disk: Option<Disk>, low_percent: i64) -> bool {
    let low = disk.is_some_and(|disk| disk.free_mb * 100 < disk.total_mb * low_percent);
    now.saturating_sub(cleaned_at) >= if low { RECENT } else { DAY }
}

/// Once a day, and before that when the disk is almost full.
pub(crate) fn start(workdir: &Path, client: AgentClient, state: Arc<Mutex<NodeState>>) {
    let book = Mutex::new(Book::open(workdir.join("images.json")));
    let _ = BOOK.set(book);
    let (measures, whose) = (client.clone(), Arc::clone(&state));
    tokio::spawn(async move {
        tokio::time::sleep(Duration::from_secs(20)).await;
        loop {
            let state = whose.lock().await.clone();
            // Without the panel it does not know which images are needed.
            let next = match measures.images_to_keep(&state).await {
                Ok(plan) => {
                    if let Ok(mut going) = removable(&plan).await {
                        measure_parts(&plan, &mut going).await;
                    }
                    MEASURE_EVERY
                }
                Err(_) => LOOK_EVERY,
            };
            tokio::time::sleep(next).await;
        }
    });
    tokio::spawn(async move {
        loop {
            tokio::time::sleep(LOOK_EVERY).await;
            let state = state.lock().await.clone();
            let Some(book) = BOOK.get() else { return };
            let cleaned_at = book.lock().await.cleaned_at;
            if !due(now(), cleaned_at, disk().await, 100) {
                continue; // not even an hour ago
            }
            let low = match client.images_to_keep(&state).await {
                Ok(plan) if plan.automatic => plan.low_percent,
                _ => continue,
            };
            if !due(now(), cleaned_at, disk().await, low) {
                continue;
            }
            let _alone = CLEANING.lock().await;
            match clean(&client, &state, None).await {
                Ok(None) => continue,
                Ok(Some(report)) => {
                    if let Err(error) = client.report_image_cleanup(&state, &report).await {
                        warn!(%error, "the report of the images did not arrive");
                    }
                }
                Err(error) => {
                    warn!(%error, "the images were not cleaned");
                    continue;
                }
            }
            let mut book = book.lock().await;
            book.cleaned_at = now();
            book.save();
        }
    });
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn reads_the_disk() {
        let text = "Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/vda 103809024 51904512 10380902 84% /\n";
        let disk = parse_df(text).unwrap();
        assert_eq!((disk.total_mb, disk.free_mb), (101376, 10137));
        for nothing in ["", "Filesystem\n", "h\nnone 0 0 0 - /\n"] {
            assert_eq!(parse_df(nothing), None);
        }
    }

    #[test]
    fn one_image_has_one_name() {
        for name in ["nginx", "library/nginx:latest", "docker.io/library/nginx"] {
            assert_eq!(full_name(name), "nginx:latest");
        }
        assert_eq!(
            full_name("localhost:5000/norix/web"),
            "localhost:5000/norix/web:latest"
        );
        assert_eq!(full_name("nginx@sha256:ab"), "nginx@sha256:ab");
    }

    #[test]
    fn what_fills_the_disk() {
        let usage: Usage = serde_json::from_str(
            r#"{"Images":[
                {"ID":"sha256:1","Repository":"norix/web","Tag":"a","SharedSize":"200MB","UniqueSize":"52.43MB"},
                {"ID":"sha256:1","Repository":"norix/web","Tag":"same","SharedSize":"200MB","UniqueSize":"52.43MB"},
                {"ID":"sha256:2","Repository":"norix/web","Tag":"b","SharedSize":"209.8MB","UniqueSize":"104.9MB"},
                {"ID":"sha256:3","Repository":"<none>","Tag":"<none>","SharedSize":"0B","UniqueSize":"10.49MB"},
                {"ID":"sha256:4","Repository":"other","Tag":"1","SharedSize":"5GB","UniqueSize":"5GB"}],
              "Containers":[],
              "Volumes":[
                {"Name":"norix-wv-1-files","Labels":"","Size":"1.074GB"},
                {"Name":"norix-mdb-1-data","Labels":"","Size":"0B"},
                {"Name":"todo_db","Labels":"a=b,com.docker.compose.project=norix-1","Size":"1.05MB"},
                {"Name":"foreign","Labels":"","Size":"9GB"}],
              "BuildCache":[{"Size":"30MB","Shared":"false"},{"Size":"9GB","Shared":"true"}]}"#,
        )
        .unwrap();
        let own = ["norix/web:a", "norix/web:b", "norix/web:same"].map(String::from);
        let own = HashSet::from(own);
        let image = |name: &str| NodeImage {
            name: name.into(),
            ..Default::default()
        };
        let mut going = [image("norix/web:b"), image("sha256:3"), image("gone:1")];
        let found = parts(&usage, &own, &mut going, Some(9_000_000));
        let want = DiskUse {
            data_mb: 1025,
            images_mb: 250,
            removable_mb: 130,
        };
        assert_eq!(found, want);
        assert_eq!(
            going.map(|image| image.frees_bytes),
            [104_900_000, 10_490_000, 0]
        );
        assert_eq!(parts(&usage, &own, &mut [], None).removable_mb, 0);
    }

    #[test]
    fn once_a_day_or_with_a_full_disk() {
        let disk = |free_mb| {
            Some(Disk {
                free_mb,
                total_mb: 1000,
            })
        };
        assert!(!due(DAY - 1, 0, disk(500), 15));
        assert!(due(DAY, 0, disk(500), 15));
        assert!(due(RECENT, 0, disk(149), 15));
        assert!(!due(RECENT - 1, 0, disk(10), 15));
        assert!(
            !due(RECENT, 0, None, 15),
            "an unknown disk is not a full one"
        );
    }

    /// With Docker: what goes and what stays (#732).
    #[tokio::test]
    #[ignore = "needs Docker"]
    async fn real_containers_keep_their_images() {
        let id = std::process::id();
        let dir = std::env::temp_dir().join(format!("norix-732-{id}"));
        std::fs::create_dir_all(&dir).unwrap();
        let name = |kind: &str| format!("norix-732-{id}/{kind}:1");
        let kinds = [
            "old", "kept", "stopped", "foreign", "alias", "recent", "listed", "volume",
        ];
        for kind in kinds {
            // Each one is another image.
            std::fs::write(
                dir.join("Dockerfile"),
                format!("FROM scratch\nLABEL a={kind}\nCMD [\"x\"]\n"),
            )
            .unwrap();
            docker(&["build", "-q", "-t", &name(kind), &dir.to_string_lossy()])
                .await
                .unwrap();
        }
        docker(&["tag", &name("kept"), &name("alias-of-kept")])
            .await
            .unwrap();
        docker(&[
            "create",
            "--name",
            &format!("norix-732-{id}"),
            &name("stopped"),
        ])
        .await
        .unwrap();
        let volume = format!("norix-732-{id}");
        docker(&["volume", "create", &volume]).await.unwrap();

        let _ = BOOK.set(Mutex::new(Book::open(dir.join("images.json"))));
        for kind in ["old", "kept", "alias-of-kept", "stopped", "alias", "recent"] {
            own(&name(kind), false).await;
        }
        let gone = format!("norix-732-{id}/gone:1");
        own(&gone, false).await;
        for (image, at) in BOOK.get().unwrap().lock().await.images.iter_mut() {
            *at = if *image == name("recent") { now() } else { 1 };
        }
        // The panel knows this one from before the book.
        let plan = ImagesToKeep {
            keep: vec![name("kept")],
            built: vec![name("listed")],
            ..Default::default()
        };
        let mut found = removable(&plan).await.unwrap();
        let mut names: Vec<_> = found.iter().map(|image| image.name.clone()).collect();
        names.sort();
        let list_is_right = names == [name("alias"), name("listed"), name("old")];
        // An app starts with one of them after the person saw the list.
        uses(&name("alias")).await;
        // And somebody makes a container with another one.
        let late = format!("norix-732-late-{id}");
        docker(&["create", "--name", &late, &name("listed")])
            .await
            .unwrap();
        for image in &mut found {
            remove(image).await;
        }
        let mut left = Vec::new();
        for kind in [
            "old",
            "kept",
            "alias-of-kept",
            "stopped",
            "foreign",
            "alias",
            "recent",
            "listed",
            "volume",
        ] {
            if inspect(&name(kind)).await.is_some() {
                left.push(kind);
            }
        }
        let volume_left = docker(&["volume", "inspect", &volume]).await.is_ok();
        let book = Book::open(dir.join("images.json"));

        for container in [format!("norix-732-{id}"), late] {
            let _ = docker(&["rm", &container]).await;
        }
        let _ = docker(&["volume", "rm", &volume]).await;
        for kind in kinds.iter().chain(&["alias-of-kept"]) {
            let _ = docker(&["image", "rm", &name(kind)]).await;
        }
        std::fs::remove_dir_all(&dir).unwrap();
        assert!(list_is_right, "{names:?}");
        assert_eq!(
            left,
            [
                "kept",
                "alias-of-kept",
                "stopped",
                "foreign",
                "alias",
                "recent",
                "listed",
                "volume"
            ]
        );
        assert!(volume_left);
        assert!(!book.images.contains_key(&name("old")) && !book.images.contains_key(&gone));
        assert!(measure()
            .await
            .is_some_and(|disk| disk.total_mb > disk.free_mb));
    }
}
