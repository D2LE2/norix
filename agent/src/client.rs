use anyhow::{anyhow, bail, Context, Result};
use reqwest::Client;
use serde::de::DeserializeOwned;
use serde::{Deserialize, Serialize};
use serde_json::Value;
use std::collections::HashMap;

use crate::capabilities::Capabilities;
use crate::proto_num::{deserialize_i32, deserialize_i64};
use crate::ssh_key::PrivateKey;

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct NodeState {
    pub node_id: String,
    pub node_token: String,
    pub organization_id: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct DesiredWorkload {
    pub id: String,
    #[serde(default)]
    pub project_id: String,
    #[serde(default)]
    pub name: String,
    #[serde(default)]
    pub image: String,
    #[serde(default)]
    pub env_vars: HashMap<String, String>,
    #[serde(default, deserialize_with = "deserialize_i32")]
    pub cpu_shares: i32,
    #[serde(default, deserialize_with = "deserialize_i64")]
    pub memory_limit_mb: i64,
    #[serde(default, deserialize_with = "deserialize_i32")]
    pub host_port: i32,
    #[serde(default, deserialize_with = "deserialize_i32")]
    pub container_port: i32,
    #[serde(default, deserialize_with = "deserialize_i64")]
    pub desired_generation: i64,
    #[serde(default)]
    pub action: String,
    /// container | docker-compose | microvm | wasm | static-site
    #[serde(default)]
    pub runtime: String,
    #[serde(default)]
    pub network_name: String,
    #[serde(default)]
    pub network_alias: String,
    /// rolling | recreate (#15)
    #[serde(default)]
    pub update_strategy: String,
    #[serde(default, deserialize_with = "deserialize_i32")]
    pub surge_host_port: i32,
    #[serde(default)]
    pub readiness_path: String,
    #[serde(default)]
    pub probe_spec_json: String,
    /// JSON array of {name,mount_path,read_only} (#16).
    #[serde(default)]
    pub volume_mounts_json: String,
    /// Pending backup|delete JSON (#16).
    #[serde(default)]
    pub volume_pending_op_json: String,
    /// Parent workload id for stable Docker volume names.
    #[serde(default)]
    pub workload_id: String,
    /// With action=stop: keep the stopped container. Absent (older control plane) = remove (#315).
    #[serde(default)]
    pub keep_container: bool,
    /// It has a token of its own (#491).
    #[serde(default)]
    pub identity: bool,
    /// It stops after this time without visits (#357). 0: always on.
    #[serde(default, deserialize_with = "deserialize_i32")]
    pub idle_seconds: i32,
    /// Grows each time that somebody asks to wake it.
    #[serde(default, deserialize_with = "deserialize_i64")]
    pub wake: i64,
}

/// What an app that stops without visits does now (#357).
#[derive(Debug, Clone, Serialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct ObservedIdle {
    /// awake | asleep | waking | failed
    pub state: String,
    pub since: i64,
    pub last_visit_at: i64,
    pub wakes_today: i32,
    pub last_wake_ms: i64,
    pub error: String,
}

/// One replica found on the node by label scan (#315).
#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct ObservedReplica {
    pub workload_id: String,
    pub replica_id: String,
    /// running | stopped | unhealthy
    pub state: String,
    pub container_id: String,
    pub image: String,
    pub spec_hash: String,
    pub generation: i64,
    pub host_port: i32,
    pub restart_count: i32,
    /// Extra containers of the same replica (0 = healthy).
    pub duplicates: i32,
}

/// Versioned node inventory: the control plane drops the ones that arrive out of order (I3).
#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct NodeInventory {
    pub boot_id: String,
    pub sequence: i64,
    pub replicas: Vec<ObservedReplica>,
}

#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct ObservedWorkload {
    pub id: String,
    pub status: String,
    pub container_id: String,
    pub observed_generation: i64,
    pub message: String,
    pub host_port: i32,
    pub log_lines: Vec<String>,
    #[serde(default)]
    pub ready: bool,
    #[serde(default)]
    pub probe_status_json: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub idle: Option<ObservedIdle>,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct EnrollRequest<'a> {
    join_token: &'a str,
    node_name: &'a str,
    capabilities: &'a Capabilities,
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct EnrollResponse {
    node_id: String,
    node_token: String,
    organization_id: String,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct HeartbeatRequest<'a> {
    node_id: &'a str,
    cpu_usage_percent: f64,
    memory_free_mb: i64,
    /// A total of 0: unknown.
    disk_free_mb: i64,
    disk_total_mb: i64,
    #[serde(skip_serializing_if = "Option::is_none")]
    disk_use: Option<crate::images::DiskUse>,
    status: &'a str,
    capabilities: &'a Capabilities,
    #[serde(default)]
    running_workload_ids: Vec<String>,
    #[serde(default, skip_serializing_if = "slice_is_empty")]
    observed_managed_databases: &'a [ObservedManagedDatabase],
    /// None = the scan failed: unknown, not empty.
    #[serde(skip_serializing_if = "Option::is_none")]
    inventory: Option<&'a NodeInventory>,
    #[serde(skip_serializing_if = "slice_is_empty")]
    app_usage: &'a [crate::usage::AppUsage],
}

fn slice_is_empty<T>(value: &&[T]) -> bool {
    value.is_empty()
}

#[derive(Debug, Clone, Deserialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct DesiredManagedDatabase {
    pub id: String,
    #[serde(default)]
    pub project_id: String,
    /// Empty: the network of the project.
    #[serde(default)]
    pub network_name: String,
    #[allow(dead_code)]
    #[serde(default)]
    pub name: String,
    #[serde(default)]
    pub engine: String,
    #[serde(default)]
    pub image: String,
    #[serde(default)]
    pub env_vars: HashMap<String, String>,
    #[serde(default)]
    pub command: Vec<String>,
    #[serde(default, deserialize_with = "deserialize_i32")]
    pub host_port: i32,
    #[serde(default, deserialize_with = "deserialize_i32")]
    pub container_port: i32,
    #[serde(default)]
    pub volume_name: String,
    #[serde(default)]
    pub volume_mount_path: String,
    #[serde(default)]
    pub action: String,
    /// Backup or restore to run once (#511).
    #[serde(default)]
    pub operation: String,
    #[serde(default)]
    pub operation_id: String,
    #[serde(default)]
    pub backup_file: String,
    #[serde(default)]
    pub transfer_url: String,
    #[serde(default)]
    pub transfer_error: String,
    /// Files of old backups (#522).
    #[serde(default)]
    pub delete_backup_files: Vec<String>,
    /// Only for a database that has, had or is a replica (#738).
    #[serde(default)]
    pub replication: Option<DesiredReplication>,
    /// 0: without a limit (#832).
    #[serde(default, deserialize_with = "deserialize_i64")]
    pub memory_limit_mb: i64,
}

/// It has the key of the replica: never write it to the log.
#[derive(Clone, Default, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct DesiredReplication {
    /// primary | stop_primary | replica | promote | remove. Empty: it has no replica now.
    pub role: String,
    #[serde(deserialize_with = "deserialize_i64")]
    pub generation: i64,
    pub host: String,
    pub port: i32,
    pub password: String,
    pub certificate: String,
    pub private_key: String,
    pub slot: String,
    pub image: String,
    #[serde(deserialize_with = "deserialize_i64")]
    pub required_lsn: i64,
}

impl std::fmt::Debug for DesiredReplication {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "{}@{}", self.role, self.generation)
    }
}

#[derive(Debug, Clone, Serialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct ObservedReplication {
    pub generation: i64,
    pub state: String,
    pub lsn: i64,
    pub confirmed_lsn: i64,
    pub connected: bool,
    pub too_late: bool,
    pub error: String,
    pub taken_at: i64,
}

#[derive(Debug, Clone, Serialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct ObservedManagedDatabase {
    pub id: String,
    pub status: String,
    pub container_id: String,
    pub message: String,
    pub host_port: i32,
    pub operation_id: String,
    pub operation_status: String,
    pub operation_error: String,
    pub operation_size_bytes: i64,
    pub deleted_backup_files: Vec<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub replication: Option<ObservedReplication>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct DesiredBuild {
    pub id: String,
    #[allow(dead_code)]
    #[serde(default)]
    pub workload_id: String,
    #[serde(default)]
    pub git_url: String,
    #[serde(default)]
    pub git_ref: String,
    #[serde(default)]
    pub dockerfile_path: String,
    #[serde(default)]
    pub image_tag: String,
    #[serde(default)]
    pub build_args: HashMap<String, String>,
    #[serde(default)]
    pub registry: String,
    #[serde(default)]
    pub ssh_private_key: PrivateKey,
    /// A line of known_hosts, for a server that this agent does not know.
    #[serde(default)]
    pub ssh_known_host: String,
    #[serde(default)]
    pub asks_git_token: bool,
    /// The answer to `asks_git_token` (#327).
    #[serde(skip)]
    pub git_token: PrivateKey,
}

#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct ObservedBuild {
    pub id: String,
    pub status: String,
    pub image: String,
    pub message: String,
    pub log_lines: Vec<String>,
}

#[derive(Debug, Clone, Deserialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct DesiredEdgeRoute {
    #[serde(default)]
    pub domain_id: String,
    #[serde(default)]
    pub hostname: String,
    #[serde(default)]
    pub upstream: String,
    /// Empty from control planes older than #517.
    #[serde(default)]
    pub upstreams: Vec<String>,
    #[serde(default)]
    pub tls_mode: String,
    #[allow(dead_code)]
    #[serde(default, deserialize_with = "deserialize_i64")]
    pub edge_generation: i64,
    #[serde(default)]
    pub action: String,
}

#[derive(Debug, Clone, Deserialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct DesiredEdgePlan {
    #[serde(default, deserialize_with = "deserialize_i64")]
    pub generation: i64,
    #[serde(default)]
    pub routes: Vec<DesiredEdgeRoute>,
    #[serde(default)]
    pub acme_ca: String,
    #[serde(default)]
    pub caddy_admin_url: String,
}

#[derive(Debug, Clone, Serialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct ObservedEdge {
    pub generation: i64,
    pub status: String,
    pub message: String,
    pub log_lines: Vec<String>,
    pub route_statuses: HashMap<String, String>,
}

#[derive(Debug, Clone, Deserialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct DesiredNetworkPeer {
    #[allow(dead_code)]
    #[serde(default)]
    pub node_id: String,
    #[allow(dead_code)]
    #[serde(default)]
    pub node_name: String,
    #[allow(dead_code)]
    #[serde(default)]
    pub public_key: String,
    #[allow(dead_code)]
    #[serde(default)]
    pub address: String,
    #[allow(dead_code)]
    #[serde(default)]
    pub endpoint: String,
    #[allow(dead_code)]
    #[serde(default)]
    pub allowed_ips: String,
}

#[derive(Debug, Clone, Deserialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct DesiredNetworkDNSRecord {
    #[serde(default)]
    pub name: String,
    #[serde(default, rename = "type")]
    pub r#type: String,
    #[serde(default)]
    pub value: String,
    #[allow(dead_code)]
    #[serde(default, deserialize_with = "deserialize_i32")]
    pub ttl_seconds: i32,
}

#[derive(Debug, Clone, Deserialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct DesiredNetworkCertificate {
    #[serde(default)]
    pub hostname: String,
    #[serde(default)]
    pub cert_pem: String,
    #[serde(default)]
    pub key_pem: String,
    #[allow(dead_code)]
    #[serde(default)]
    pub not_after: String,
    #[allow(dead_code)]
    #[serde(default)]
    pub issuer: String,
}

#[derive(Debug, Clone, Deserialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct DesiredNetworkPlan {
    #[serde(default, deserialize_with = "deserialize_i64")]
    pub generation: i64,
    #[allow(dead_code)]
    #[serde(default)]
    pub interface: String,
    #[serde(default)]
    pub address: String,
    #[allow(dead_code)]
    #[serde(default, deserialize_with = "deserialize_i32")]
    pub listen_port: i32,
    #[allow(dead_code)]
    #[serde(default)]
    pub private_key: String,
    #[allow(dead_code)]
    #[serde(default)]
    pub public_key: String,
    #[serde(default)]
    pub peers: Vec<DesiredNetworkPeer>,
    #[serde(default)]
    pub dns_records: Vec<DesiredNetworkDNSRecord>,
    #[serde(default)]
    pub nftables: String,
    #[serde(default)]
    pub wg_config: String,
    #[serde(default)]
    pub certificates: Vec<DesiredNetworkCertificate>,
    #[serde(default)]
    pub apply: bool,
    /// Absent from an older control plane: no app has a limit (#645).
    #[serde(default)]
    pub egress_limits: Vec<DesiredEgressLimit>,
}

/// An app that only reaches `allowed` outside of its project. The agent also saves it (#645).
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct DesiredEgressLimit {
    #[serde(default)]
    pub workload_id: String,
    #[serde(default)]
    pub network_name: String,
    #[serde(default)]
    pub project_id: String,
    #[serde(default)]
    pub allowed: Vec<String>,
}

#[derive(Debug, Clone, Serialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct ObservedNetwork {
    pub generation: i64,
    pub status: String,
    pub message: String,
    pub log_lines: Vec<String>,
    /// active | failed (#645)
    pub egress_status: String,
    pub egress_message: String,
}

#[derive(Debug, Clone, Deserialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct DesiredWasmFunction {
    #[serde(default)]
    pub id: String,
    #[serde(default)]
    #[allow(dead_code)]
    pub project_id: String,
    #[serde(default)]
    pub name: String,
    #[serde(default)]
    pub image_ref: String,
    #[serde(default, deserialize_with = "deserialize_i64")]
    pub fuel_limit: i64,
    #[serde(default, deserialize_with = "deserialize_i32")]
    pub memory_limit_mb: i32,
    #[serde(default, deserialize_with = "deserialize_i32")]
    pub listen_port: i32,
    #[serde(default)]
    pub hostname: String,
}

#[derive(Debug, Clone, Deserialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct DesiredWasmPlan {
    #[serde(default, deserialize_with = "deserialize_i64")]
    pub generation: i64,
    #[serde(default)]
    pub functions: Vec<DesiredWasmFunction>,
}

#[derive(Debug, Clone, Serialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct ObservedWasmFunction {
    pub id: String,
    pub status: String,
    pub message: String,
    pub artifact_path: String,
}

#[derive(Debug, Clone, Serialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct ObservedWasm {
    pub generation: i64,
    pub status: String,
    pub message: String,
    pub log_lines: Vec<String>,
    pub functions: Vec<ObservedWasmFunction>,
}

/// Compose stack applied as a unit (#143).
#[derive(Debug, Clone, Deserialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct DesiredComposeStack {
    pub id: String,
    #[serde(default)]
    pub project_id: String,
    /// The network of its environment (#658). Empty: the one of the project.
    #[serde(default)]
    pub network_name: String,
    #[allow(dead_code)]
    #[serde(default)]
    pub name: String,
    #[serde(default)]
    pub git_url: String,
    #[serde(default)]
    pub git_ref: String,
    #[serde(default)]
    pub compose_path: String,
    #[serde(default)]
    pub compose_project: String,
    /// up | stop | down
    #[serde(default)]
    pub action: String,
    #[serde(default, deserialize_with = "deserialize_i64")]
    pub generation: i64,
    #[serde(default)]
    pub public_services: Vec<String>,
    /// Decrypted by the control plane for this node only. Never log the values.
    #[serde(default)]
    pub env: HashMap<String, String>,
    #[serde(default)]
    pub domains: HashMap<String, String>,
    #[serde(default)]
    pub purge_volumes: bool,
    #[serde(default)]
    pub ssh_private_key: PrivateKey,
}

#[derive(Debug, Clone, Serialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct ObservedComposeService {
    pub name: String,
    pub state: String,
    pub health: String,
    pub exit_code: i32,
    pub image: String,
    pub ports: String,
    #[serde(default)]
    pub container_port: i32,
}

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct ComposeVolume {
    pub name: String,
    pub kind: String,
    pub source: String,
}

#[derive(Debug, Clone, Serialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct ObservedComposeLogLine {
    pub service: String,
    pub line: String,
}

#[derive(Debug, Clone, Serialize, Default)]
#[serde(rename_all = "camelCase")]
pub struct ObservedComposeStack {
    pub id: String,
    pub status: String,
    pub observed_generation: i64,
    pub message: String,
    pub services: Vec<ObservedComposeService>,
    pub log_lines: Vec<ObservedComposeLogLine>,
    #[serde(default)]
    pub generated_env: HashMap<String, String>,
    #[serde(default)]
    pub volumes: Vec<ComposeVolume>,
}

/// A backup or a restore of a volume, or an old backup to delete (#484).
#[derive(Debug, Clone, Deserialize, Default)]
#[serde(rename_all = "camelCase", default)]
pub struct DesiredVolumeOperation {
    pub id: String,
    pub kind: String,
    pub docker_volume: String,
    pub file: String,
    pub remote: bool,
    pub download_url: String,
    pub sha256: String,
    pub new_volume: bool,
}

#[derive(Debug, Clone, Serialize, Default, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct ObservedVolumeOperation {
    pub operation_id: String,
    pub status: String,
    pub error: String,
    pub size_bytes: i64,
    pub sha256: String,
    pub etags: Vec<String>,
}

#[derive(Debug, Clone, Default)]
pub struct HeartbeatResult {
    pub desired_workloads: Vec<DesiredWorkload>,
    pub desired_builds: Vec<DesiredBuild>,
    pub desired_edge: Option<DesiredEdgePlan>,
    pub desired_network: Option<DesiredNetworkPlan>,
    pub desired_wasm: Option<DesiredWasmPlan>,
    pub desired_agent_version: Option<String>,
    /// One-shot replacement bearer after UI/API RotateNodeToken (#13).
    pub rotated_node_token: Option<String>,
    pub desired_managed_databases: Vec<DesiredManagedDatabase>,
    pub desired_compose_stacks: Vec<DesiredComposeStack>,
    pub desired_volume_operations: Vec<DesiredVolumeOperation>,
    /// `None`: a panel older than the scheduled jobs, or a list that this agent cannot read.
    pub desired_job_runs: Option<DesiredJobRuns>,
    pub desired_image_cleanup: Option<DesiredImageCleanup>,
    /// Somebody wants the logs of the apps outside of Norix (#481).
    pub log_drains: bool,
}

/// It has the keys of the destinations: never write it to the log.
#[derive(Clone, Default, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct LogDrainPlan {
    pub drains: Vec<DesiredLogDrain>,
    pub apps: Vec<LogDrainApp>,
    pub allow: Vec<String>,
    pub organization_id: String,
    pub node_name: String,
}

#[derive(Clone, Default, PartialEq, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct DesiredLogDrain {
    pub id: String,
    pub kind: String,
    pub address: String,
    pub headers: std::collections::BTreeMap<String, String>,
    pub signing_secret: String,
    pub project_id: String,
    pub workload_id: String,
    pub logs: bool,
    pub metrics: bool,
    pub sandboxes: bool,
}

#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct LogDrainApp {
    pub id: String,
    pub name: String,
    pub project_id: String,
    pub project_name: String,
    pub environment_name: String,
    pub sandbox: bool,
}

#[derive(Debug, Clone, Default, PartialEq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct ObservedLogDrain {
    pub id: String,
    pub sent: i64,
    pub dropped: i64,
    pub failed: i64,
    pub waiting_bytes: i64,
    pub last_error: String,
    pub last_sent_at: i64,
}

/// What a person asked for (#732).
#[derive(Debug, Clone, Default, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct DesiredImageCleanup {
    pub id: String,
    pub list_only: bool,
    pub images: Vec<String>,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct ImagesToKeep {
    pub automatic: bool,
    pub keep: Vec<String>,
    pub built: Vec<String>,
    #[serde(deserialize_with = "deserialize_i64")]
    pub build_cache_mb: i64,
    #[serde(deserialize_with = "deserialize_i64")]
    pub low_percent: i64,
}

#[derive(Debug, Clone, Default, PartialEq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct NodeImage {
    pub name: String,
    pub size_bytes: i64,
    pub removed: bool,
    pub error: String,
    pub frees_bytes: i64,
}

#[derive(Debug, Clone, Default, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct ObservedImageCleanup {
    pub id: String,
    pub images: Vec<NodeImage>,
    pub freed_bytes: i64,
    pub error: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct DesiredJobRuns {
    pub runs: Vec<DesiredJobRun>,
}

/// One attempt of a scheduled job (#482).
#[derive(Debug, Clone, Default, Deserialize)]
#[serde(rename_all = "camelCase", default)]
pub struct DesiredJobRun {
    pub id: String,
    pub attempt: i32,
    pub started: bool,
    pub workload_id: String,
    pub project_id: String,
    pub network_name: String,
    pub image: String,
    pub command: String,
    pub env_vars: std::collections::BTreeMap<String, String>,
    #[serde(deserialize_with = "deserialize_i64")]
    pub memory_limit_mb: i64,
    pub cpu_shares: i32,
    pub timeout_seconds: u32,
}

#[derive(Debug, Clone, Default, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct ObservedJobRun {
    pub run_id: String,
    pub attempt: i32,
    pub status: &'static str,
    pub reason: &'static str,
    pub error: String,
    pub exit_code: i32,
    pub log: String,
}

#[derive(Debug, Clone, Default)]
pub struct WatchDesiredResult {
    pub fingerprint: String,
    pub changed: bool,
    pub timed_out: bool,
    pub desired: HeartbeatResult,
}

/// Reads each part of the desired state on its own: one bad item must not cost the others, and
/// above all not the new token of the node, which is sent only once (#375).
fn decode_desired(response: &Value) -> HeartbeatResult {
    HeartbeatResult {
        desired_workloads: items(response, "desiredWorkloads"),
        desired_builds: items(response, "desiredBuilds"),
        desired_edge: part(response, "desiredEdge"),
        desired_network: part(response, "desiredNetwork")
            .filter(|plan: &DesiredNetworkPlan| plan.generation > 0),
        desired_wasm: part(response, "desiredWasm")
            .filter(|plan: &DesiredWasmPlan| !plan.functions.is_empty()),
        desired_agent_version: text(response, "desiredAgentVersion"),
        rotated_node_token: text(response, "rotatedNodeToken"),
        desired_managed_databases: items(response, "desiredManagedDatabases"),
        desired_compose_stacks: items(response, "desiredComposeStacks"),
        desired_volume_operations: items(response, "desiredVolumeOperations"),
        desired_job_runs: part(response, "desiredJobRuns"),
        desired_image_cleanup: part(response, "desiredImageCleanup"),
        log_drains: response["logDrains"] == true,
    }
}

fn text(response: &Value, field: &str) -> Option<String> {
    let text = response.get(field)?.as_str()?.trim();
    (!text.is_empty()).then(|| text.to_string())
}

fn part<T: DeserializeOwned>(response: &Value, field: &str) -> Option<T> {
    let value = response.get(field).filter(|value| !value.is_null())?;
    T::deserialize(value)
        .inspect_err(|error| tracing::error!(field, %error, "ignoring a part of the desired state"))
        .ok()
}

fn items<T: DeserializeOwned>(response: &Value, field: &str) -> Vec<T> {
    let values = response.get(field).and_then(Value::as_array);
    let decode = |item: &Value| {
        T::deserialize(item)
            // Never the item: it can have passwords.
            .inspect_err(|error| {
                let id = item.get("id").and_then(Value::as_str).unwrap_or_default();
                tracing::error!(field, id, %error, "ignoring an item of the desired state");
            })
            .ok()
    };
    values.into_iter().flatten().filter_map(decode).collect()
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct ReportObservedRequest<'a> {
    node_id: &'a str,
    workloads: &'a [ObservedWorkload],
}

#[derive(Clone)]
pub struct AgentClient {
    http: Client,
    api_base: String,
}

impl AgentClient {
    pub(crate) fn api_base(&self) -> &str {
        &self.api_base
    }

    pub fn new(api_base: String) -> Result<Self> {
        let mut builder = Client::builder()
            .user_agent(format!("norix-agent/{}", env!("CARGO_PKG_VERSION")))
            .timeout(std::time::Duration::from_secs(60));
        // Optional mTLS identity (#13): NORIX_AGENT_CLIENT_CERT + NORIX_AGENT_CLIENT_KEY
        // (+ optional NORIX_AGENT_CA_CERT to trust the control-plane / CA).
        if let (Ok(cert_path), Ok(key_path)) = (
            std::env::var("NORIX_AGENT_CLIENT_CERT"),
            std::env::var("NORIX_AGENT_CLIENT_KEY"),
        ) {
            let cert_pem = std::fs::read(&cert_path)
                .with_context(|| format!("read NORIX_AGENT_CLIENT_CERT {cert_path}"))?;
            let key_pem = std::fs::read(&key_path)
                .with_context(|| format!("read NORIX_AGENT_CLIENT_KEY {key_path}"))?;
            let identity = reqwest::Identity::from_pem(&[cert_pem, key_pem].concat())
                .context("parse agent client TLS identity (PEM cert+key)")?;
            builder = builder.identity(identity);
            tracing::info!("agent mTLS client identity loaded");
        }
        if let Ok(ca_path) = std::env::var("NORIX_AGENT_CA_CERT") {
            let ca_pem = std::fs::read(&ca_path)
                .with_context(|| format!("read NORIX_AGENT_CA_CERT {ca_path}"))?;
            let ca =
                reqwest::Certificate::from_pem(&ca_pem).context("parse NORIX_AGENT_CA_CERT PEM")?;
            builder = builder.add_root_certificate(ca);
        }
        let http = builder.build().context("build http client")?;
        Ok(Self { http, api_base })
    }

    /// Asks the panel for the WebSocket of the web terminal (#196), with the certificates of the others.
    pub async fn open_socket(
        &self,
        path: &str,
        token: &str,
        key: &str,
    ) -> Result<reqwest::Response> {
        self.http
            .get(format!("{}/agent/{path}", self.api_base))
            .bearer_auth(token)
            .header("Connection", "Upgrade")
            .header("Upgrade", "websocket")
            .header("Sec-WebSocket-Version", "13")
            .header("Sec-WebSocket-Key", key)
            .send()
            .await
            .context("connect")
    }

    pub async fn enroll(
        &self,
        join_token: &str,
        node_name: &str,
        capabilities: &Capabilities,
    ) -> Result<NodeState> {
        let body = EnrollRequest {
            join_token,
            node_name,
            capabilities,
        };
        let response = self
            .post_json("/v1.AgentService/EnrollNode", None, &body)
            .await?;
        let parsed: EnrollResponse =
            serde_json::from_value(response).context("decode enroll response")?;
        Ok(NodeState {
            node_id: parsed.node_id,
            node_token: parsed.node_token,
            organization_id: parsed.organization_id,
        })
    }

    pub async fn heartbeat(
        &self,
        state: &NodeState,
        capabilities: &Capabilities,
        memory_free_mb: i64,
        cpu_usage_percent: f64,
        inventory: Option<&NodeInventory>,
        observed_managed_databases: &[ObservedManagedDatabase],
    ) -> Result<HeartbeatResult> {
        let running_workload_ids = inventory
            .map(|inv| {
                inv.replicas
                    .iter()
                    .filter(|replica| replica.state == "running")
                    .map(|replica| replica.workload_id.clone())
                    .collect()
            })
            .unwrap_or_default();
        let disk = crate::images::disk().await.unwrap_or_default();
        let app_usage = crate::usage::take();
        let body = HeartbeatRequest {
            node_id: &state.node_id,
            cpu_usage_percent,
            memory_free_mb,
            disk_free_mb: disk.free_mb,
            disk_total_mb: disk.total_mb,
            disk_use: crate::images::disk_use().await,
            status: "online",
            capabilities,
            running_workload_ids,
            observed_managed_databases,
            inventory,
            app_usage: &app_usage,
        };
        let response = self
            .post_json("/v1.AgentService/Heartbeat", Some(&state.node_token), &body)
            .await;
        if response.is_err() {
            crate::usage::give_back(app_usage);
        }
        let response = response?;
        Ok(decode_desired(&response))
    }

    /// Long-poll desired state (#44). Blocks until fingerprint changes or timeout.
    pub async fn watch_desired(
        &self,
        state: &NodeState,
        known_fingerprint: &str,
        timeout_seconds: u64,
    ) -> Result<WatchDesiredResult> {
        #[derive(Serialize)]
        #[serde(rename_all = "camelCase")]
        struct Body<'a> {
            node_id: &'a str,
            known_fingerprint: &'a str,
            timeout_seconds: i32,
        }
        let timeout_seconds = timeout_seconds.clamp(1, 30) as i32;
        let body = Body {
            node_id: &state.node_id,
            known_fingerprint,
            timeout_seconds,
        };
        // Request budget: server wait + small network cushion (client default is 60s).
        let response = self
            .post_json(
                "/v1.AgentService/WatchDesired",
                Some(&state.node_token),
                &body,
            )
            .await?;
        let mut desired = decode_desired(&response);
        desired.rotated_node_token = None; // Only the heartbeat rotates it.
        Ok(WatchDesiredResult {
            fingerprint: text(&response, "fingerprint").unwrap_or_default(),
            changed: response["changed"] == true,
            timed_out: response["timedOut"] == true,
            desired,
        })
    }

    pub async fn report_wasm(&self, state: &NodeState, wasm: &ObservedWasm) -> Result<()> {
        #[derive(Serialize)]
        #[serde(rename_all = "camelCase")]
        struct Body<'a> {
            node_id: &'a str,
            wasm: &'a ObservedWasm,
        }
        let body = Body {
            node_id: &state.node_id,
            wasm,
        };
        self.post_json(
            "/v1.AgentService/ReportWasm",
            Some(&state.node_token),
            &body,
        )
        .await?;
        Ok(())
    }

    pub async fn report_edge(&self, state: &NodeState, edge: &ObservedEdge) -> Result<()> {
        #[derive(Serialize)]
        #[serde(rename_all = "camelCase")]
        struct Body<'a> {
            node_id: &'a str,
            edge: &'a ObservedEdge,
        }
        let body = Body {
            node_id: &state.node_id,
            edge,
        };
        self.post_json(
            "/v1.AgentService/ReportEdge",
            Some(&state.node_token),
            &body,
        )
        .await?;
        Ok(())
    }

    pub async fn report_network(&self, state: &NodeState, network: &ObservedNetwork) -> Result<()> {
        #[derive(Serialize)]
        #[serde(rename_all = "camelCase")]
        struct Body<'a> {
            node_id: &'a str,
            network: &'a ObservedNetwork,
        }
        let body = Body {
            node_id: &state.node_id,
            network,
        };
        self.post_json(
            "/v1.AgentService/ReportNetwork",
            Some(&state.node_token),
            &body,
        )
        .await?;
        Ok(())
    }

    pub async fn report_observed(
        &self,
        state: &NodeState,
        workloads: &[ObservedWorkload],
    ) -> Result<()> {
        if workloads.is_empty() {
            return Ok(());
        }
        let body = ReportObservedRequest {
            node_id: &state.node_id,
            workloads,
        };
        self.post_json(
            "/v1.AgentService/ReportObserved",
            Some(&state.node_token),
            &body,
        )
        .await?;
        Ok(())
    }

    pub async fn report_compose_stack(
        &self,
        state: &NodeState,
        stack: &ObservedComposeStack,
    ) -> Result<()> {
        #[derive(Serialize)]
        #[serde(rename_all = "camelCase")]
        struct Body<'a> {
            node_id: &'a str,
            stack: &'a ObservedComposeStack,
        }
        let body = Body {
            node_id: &state.node_id,
            stack,
        };
        self.post_json(
            "/v1.AgentService/ReportComposeStack",
            Some(&state.node_token),
            &body,
        )
        .await?;
        Ok(())
    }

    pub async fn report_volume_operation(
        &self,
        state: &NodeState,
        operation: &ObservedVolumeOperation,
    ) -> Result<()> {
        self.post_json(
            "/v1.AgentService/ReportVolumeOperation",
            Some(&state.node_token),
            operation,
        )
        .await?;
        Ok(())
    }

    /// False when the panel ended this attempt: it must not start, or it has to stop.
    pub async fn report_job_run(&self, state: &NodeState, run: &ObservedJobRun) -> Result<bool> {
        let answer = self
            .post_json(
                "/v1.AgentService/ReportJobRun",
                Some(&state.node_token),
                run,
            )
            .await?;
        // The JSON of a false value has no field.
        Ok(answer["active"] == true)
    }

    /// An error is not an empty answer: without it, no image may be removed.
    pub async fn images_to_keep(&self, state: &NodeState) -> Result<ImagesToKeep> {
        let path = "/v1.AgentService/ImagesToKeep";
        let answer = self
            .post_json(path, Some(&state.node_token), &serde_json::json!({}))
            .await?;
        let plan: ImagesToKeep = serde_json::from_value(answer).context("read the images")?;
        // The panel always names some, at least the ones of its databases.
        anyhow::ensure!(!plan.keep.is_empty(), "the panel did not say what to keep");
        Ok(plan)
    }

    pub async fn report_image_cleanup(
        &self,
        state: &NodeState,
        report: &ObservedImageCleanup,
    ) -> Result<()> {
        let path = "/v1.AgentService/ReportImageCleanup";
        self.post_json(path, Some(&state.node_token), report)
            .await?;
        Ok(())
    }

    /// The id and the token of each one that has an identity.
    pub async fn identity_tokens(
        &self,
        state: &NodeState,
        ids: &[String],
    ) -> Result<Vec<(String, String)>> {
        let path = "/v1.AgentService/IdentityTokens";
        let body = serde_json::json!({ "ids": ids });
        let answer = self.post_json(path, Some(&state.node_token), &body).await?;
        let list = answer["tokens"].as_array().into_iter().flatten();
        Ok(list
            .filter_map(|item| Some((text(item, "id")?, text(item, "token")?)))
            .collect())
    }

    pub async fn log_drain_plan(&self, state: &NodeState) -> Result<LogDrainPlan> {
        let path = "/v1.AgentService/LogDrainPlan";
        let answer = self
            .post_json(path, Some(&state.node_token), &serde_json::json!({}))
            .await?;
        serde_json::from_value(answer).context("read the log drains")
    }

    pub async fn report_log_drains(
        &self,
        state: &NodeState,
        drains: &[ObservedLogDrain],
    ) -> Result<()> {
        let path = "/v1.AgentService/ReportLogDrains";
        let body = serde_json::json!({ "drains": drains });
        self.post_json(path, Some(&state.node_token), &body).await?;
        Ok(())
    }

    /// Around each request of a sandbox to its model (#486): `StartModelCall` and `EndModelCall`.
    pub async fn model_call(&self, state: &NodeState, step: &str, body: &Value) -> Result<Value> {
        let path = format!("/v1.AgentService/{step}ModelCall");
        self.post_json(&path, Some(&state.node_token), body).await
    }

    /// The URL for one part of a backup, from 1.
    pub async fn volume_upload_part(
        &self,
        state: &NodeState,
        operation_id: &str,
        part: usize,
    ) -> Result<String> {
        let body = serde_json::json!({ "operationId": operation_id, "part": part });
        let answer = self
            .post_json(
                "/v1.AgentService/VolumeUploadPart",
                Some(&state.node_token),
                &body,
            )
            .await?;
        text(&answer, "url").context("the panel gave no address for the upload")
    }

    /// A token of GitHub that reads the repository of a build, for one hour (#327).
    pub async fn git_token(&self, state: &NodeState, build_id: &str) -> Result<PrivateKey> {
        let answer = self
            .post_json(
                "/v1.AgentService/GitToken",
                Some(&state.node_token),
                &serde_json::json!({ "buildId": build_id }),
            )
            .await?;
        text(&answer, "token")
            .map(PrivateKey::from)
            .context("the panel gave no token for the repository")
    }

    pub async fn report_build(&self, state: &NodeState, build: &ObservedBuild) -> Result<()> {
        #[derive(Serialize)]
        #[serde(rename_all = "camelCase")]
        struct Body<'a> {
            node_id: &'a str,
            build: &'a ObservedBuild,
        }
        let body = Body {
            node_id: &state.node_id,
            build,
        };
        self.post_json(
            "/v1.AgentService/ReportBuild",
            Some(&state.node_token),
            &body,
        )
        .await?;
        Ok(())
    }

    async fn post_json<T: Serialize>(
        &self,
        procedure: &str,
        bearer: Option<&str>,
        body: &T,
    ) -> Result<Value> {
        let url = format!("{}{}", self.api_base, procedure);
        let mut request = self
            .http
            .post(url)
            .header("Content-Type", "application/json")
            .header("Connect-Protocol-Version", "1")
            .json(body);
        if let Some(token) = bearer {
            request = request.bearer_auth(token);
        }
        let response = request.send().await.context("connect request failed")?;
        let status = response.status();
        let payload = response
            .json::<Value>()
            .await
            .context("decode connect response")?;
        if !status.is_success() {
            let message = payload
                .get("message")
                .and_then(Value::as_str)
                .or_else(|| payload.get("error").and_then(Value::as_str))
                .unwrap_or("request failed");
            bail!("connect {procedure} failed ({status}): {message}");
        }
        if payload.get("code").is_some() && payload.get("message").is_some() {
            return Err(anyhow!(
                "connect {procedure} error: {}",
                payload
                    .get("message")
                    .and_then(Value::as_str)
                    .unwrap_or("unknown")
            ));
        }
        Ok(payload)
    }
}

#[cfg(test)]
mod decode_tests {
    use super::*;
    use serde_json::json;

    /// #375: the token is sent once, and the previous one no longer works.
    #[test]
    fn one_bad_item_does_not_cost_the_rest() {
        let desired = decode_desired(&json!({
            "rotatedNodeToken": " new-token ",
            "desiredAgentVersion": "1.0.0",
            "desiredWorkloads": [{"id": 5}, {"id": "app", "hostPort": "wrong"}],
            "desiredManagedDatabases": [{"id": "good"}, {"id": "bad", "hostPort": {}}],
            "desiredEdge": {"generation": []},
            "desiredNetwork": null,
        }));
        assert_eq!(desired.rotated_node_token.as_deref(), Some("new-token"));
        assert_eq!(desired.desired_agent_version.as_deref(), Some("1.0.0"));
        assert!(desired.desired_workloads.is_empty() && desired.desired_edge.is_none());
        let databases: Vec<_> = desired
            .desired_managed_databases
            .iter()
            .map(|database| database.id.as_str())
            .collect();
        assert_eq!(databases, ["good"]);
    }
}
