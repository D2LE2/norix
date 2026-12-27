use rmcp::{
    handler::server::{router::tool::ToolRouter, wrapper::Parameters},
    model::{
        CallToolResult, ContentBlock, ErrorData as McpError, Implementation, ProtocolVersion,
        ServerCapabilities, ServerConfig,
    },
    schemars, tool, tool_handler, tool_router, ServerHandler,
};
use serde::Deserialize;
use serde_json::{json, Value};

use crate::client::ApiClient;

fn ok_json(v: &Value) -> Result<CallToolResult, McpError> {
    Ok(CallToolResult::success(vec![ContentBlock::text(
        serde_json::to_string_pretty(v).unwrap_or_else(|_| v.to_string()),
    )]))
}

fn map_err(err: impl std::fmt::Display) -> McpError {
    McpError::internal_error(err.to_string(), None)
}

#[derive(Debug, Deserialize, schemars::JsonSchema)]
pub struct DeployArgs {
    /// Project UUID.
    pub project_id: String,
    /// Workload name when creating a new workload.
    pub name: String,
    /// Container image (required when creating; with workload_id it replaces the current one).
    #[serde(default)]
    pub image: Option<String>,
    /// Existing workload UUID (skip create).
    #[serde(default)]
    pub workload_id: Option<String>,
    /// Container listen port (default: 80 when creating, the current one with workload_id).
    #[serde(default)]
    pub port: Option<i32>,
}

#[derive(Debug, Deserialize, schemars::JsonSchema)]
pub struct ProjectWorkloadArgs {
    pub project_id: String,
    pub workload_id: String,
}

#[derive(Debug, Deserialize, schemars::JsonSchema)]
pub struct LogsArgs {
    pub project_id: String,
    pub workload_id: String,
    /// Tail last N lines (default 100).
    #[serde(default = "default_tail")]
    pub tail_lines: i32,
}

fn default_tail() -> i32 {
    100
}

#[derive(Debug, Deserialize, schemars::JsonSchema)]
pub struct RollbackArgs {
    pub project_id: String,
    pub workload_id: String,
    /// Specific release UUID. If omitted, uses previous release (index 1).
    #[serde(default)]
    pub release_id: Option<String>,
}

#[derive(Debug, Deserialize, schemars::JsonSchema)]
pub struct ScaleArgs {
    pub project_id: String,
    pub workload_id: String,
    /// Desired replica count (1..platform max).
    pub replicas: i32,
}

#[derive(Clone)]
pub struct NorixMcp {
    client: ApiClient,
    tool_router: ToolRouter<Self>,
}

#[tool_router]
impl NorixMcp {
    pub fn new(client: ApiClient) -> Self {
        Self {
            client,
            tool_router: Self::tool_router(),
        }
    }

    /// Create (optional) and deploy a container image workload.
    #[tool(
        name = "norix_deploy",
        description = "Create (optional) and deploy a Norix workload from a container image. Uses WorkloadService CreateWorkload + Deploy."
    )]
    async fn deploy(
        &self,
        Parameters(args): Parameters<DeployArgs>,
    ) -> Result<CallToolResult, McpError> {
        let image = args.image.filter(|s| !s.is_empty());
        let id = if let Some(id) = args.workload_id.filter(|s| !s.is_empty()) {
            if let Some(image) = image {
                let mut workload = self
                    .client
                    .find_workload(&args.project_id, &id)
                    .await
                    .map_err(map_err)?;
                if workload["sourceKind"] == "git" {
                    return Err(McpError::invalid_params(
                        "this workload deploys from Git: image cannot replace it",
                        None,
                    ));
                }
                workload["imageOrSource"] = json!(image);
                self.client
                    .connect_json(
                        "/v1.WorkloadService/UpdateWorkload",
                        &json!({ "workload": workload }),
                    )
                    .await
                    .map_err(map_err)?;
            }
            id
        } else {
            let image = image
                .ok_or_else(|| McpError::invalid_params("image is required when creating", None))?;
            let created = self
                .client
                .connect_json(
                    "/v1.WorkloadService/CreateWorkload",
                    &json!({
                        "workload": {
                            "projectId": args.project_id,
                            "name": args.name,
                            "imageOrSource": image,
                            "containerPort": args.port.unwrap_or(80),
                            "sourceKind": "image",
                            "replicaCount": 1,
                            "memoryLimitMb": "512",
                            "cpuShares": 1024
                        }
                    }),
                )
                .await
                .map_err(map_err)?;
            created
                .pointer("/workload/id")
                .and_then(Value::as_str)
                .ok_or_else(|| McpError::internal_error("create missing workload id", None))?
                .to_string()
        };
        let deployed = self
            .client
            .connect_json(
                "/v1.WorkloadService/Deploy",
                &json!({
                    "workload": { "id": id },
                    "containerPort": args.port.unwrap_or(0)
                }),
            )
            .await
            .map_err(map_err)?;
        ok_json(&deployed)
    }

    /// Return status fields for a workload in a project.
    #[tool(
        name = "norix_status",
        description = "Get Norix workload status (name, status, replicas, endpoint, generations, last error). Requires project_id + workload_id."
    )]
    async fn status(
        &self,
        Parameters(args): Parameters<ProjectWorkloadArgs>,
    ) -> Result<CallToolResult, McpError> {
        let wl = self
            .client
            .find_workload(&args.project_id, &args.workload_id)
            .await
            .map_err(map_err)?;
        let summary = json!({
            "id": wl.get("id"),
            "name": wl.get("name"),
            "status": wl.get("status"),
            "ready": wl.get("ready"),
            "replicaCount": wl.get("replicaCount"),
            "endpoint": wl.get("endpoint"),
            "hostPort": wl.get("hostPort"),
            "assignedNodeId": wl.get("assignedNodeId"),
            "desiredGeneration": wl.get("desiredGeneration"),
            "observedGeneration": wl.get("observedGeneration"),
            "lastError": wl.get("lastError"),
            "imageOrSource": wl.get("imageOrSource"),
        });
        ok_json(&summary)
    }

    /// Tail recent workload runtime logs.
    #[tool(
        name = "norix_logs",
        description = "Fetch recent Norix workload runtime log lines (tail). Does not follow/stream."
    )]
    async fn logs(
        &self,
        Parameters(args): Parameters<LogsArgs>,
    ) -> Result<CallToolResult, McpError> {
        // Ensure workload exists in project (clearer error than opaque API miss).
        let _ = self
            .client
            .find_workload(&args.project_id, &args.workload_id)
            .await
            .map_err(map_err)?;
        let body = self
            .client
            .connect_json(
                "/v1.WorkloadService/GetWorkloadLogs",
                &json!({
                    "workloadId": args.workload_id,
                    "tailLines": args.tail_lines.max(1)
                }),
            )
            .await
            .map_err(map_err)?;
        ok_json(&body)
    }

    /// Roll back a workload to a previous release.
    #[tool(
        name = "norix_rollback",
        description = "Roll back a Norix workload to a release. Omit release_id to use the previous release (index 1)."
    )]
    async fn rollback(
        &self,
        Parameters(args): Parameters<RollbackArgs>,
    ) -> Result<CallToolResult, McpError> {
        let _ = self
            .client
            .find_workload(&args.project_id, &args.workload_id)
            .await
            .map_err(map_err)?;
        let release_id = if let Some(id) = args.release_id.filter(|s| !s.is_empty()) {
            id
        } else {
            let body = self
                .client
                .connect_json(
                    "/v1.WorkloadService/ListWorkloadReleases",
                    &json!({ "workloadId": args.workload_id, "limit": 20 }),
                )
                .await
                .map_err(map_err)?;
            let releases = body
                .get("releases")
                .and_then(Value::as_array)
                .ok_or_else(|| McpError::invalid_params("no releases", None))?;
            releases
                .get(1)
                .and_then(|r| r.get("id"))
                .and_then(Value::as_str)
                .ok_or_else(|| {
                    McpError::invalid_params("previous release (index 1) not found", None)
                })?
                .to_string()
        };
        let body = self
            .client
            .connect_json(
                "/v1.WorkloadService/RollbackWorkload",
                &json!({
                    "workloadId": args.workload_id,
                    "releaseId": release_id
                }),
            )
            .await
            .map_err(map_err)?;
        ok_json(&body)
    }

    /// Set workload replica count via UpdateWorkload.
    #[tool(
        name = "norix_scale",
        description = "Scale a Norix workload by setting replica_count (UpdateWorkload). Uses existing workload fields from ListWorkloads."
    )]
    async fn scale(
        &self,
        Parameters(args): Parameters<ScaleArgs>,
    ) -> Result<CallToolResult, McpError> {
        if args.replicas < 1 {
            return Err(McpError::invalid_params("replicas must be >= 1", None));
        }
        let mut wl = self
            .client
            .find_workload(&args.project_id, &args.workload_id)
            .await
            .map_err(map_err)?;
        if let Some(obj) = wl.as_object_mut() {
            obj.insert("replicaCount".into(), json!(args.replicas));
        }
        let body = self
            .client
            .connect_json(
                "/v1.WorkloadService/UpdateWorkload",
                &json!({ "workload": wl }),
            )
            .await
            .map_err(map_err)?;
        ok_json(&body)
    }
}

#[tool_handler(router = self.tool_router)]
impl ServerHandler for NorixMcp {
    fn get_info(&self) -> ServerConfig {
        ServerConfig::new(ServerCapabilities::builder().enable_tools().build())
            .with_server_info(Implementation::new(
                "norix-mcp",
                env!("CARGO_PKG_VERSION"),
            ))
            .with_protocol_version(ProtocolVersion::LATEST)
            .with_instructions(
                "Norix control-plane MCP tools. Auth: NORIX_TOKEN (PAT norix_pat_…) or ~/.norix/token; API: NORIX_API/NORIX_URL. Tools: norix_deploy, norix_status, norix_logs, norix_rollback, norix_scale. Prefer least-privilege PATs; never call secret-reveal endpoints.".to_string(),
            )
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn tool_router_lists_required_tools() {
        let router = NorixMcp::tool_router();
        for name in [
            "norix_deploy",
            "norix_status",
            "norix_logs",
            "norix_rollback",
            "norix_scale",
        ] {
            assert!(router.has_route(name), "missing tool {name}");
        }
        assert_eq!(router.list_all().len(), 5);
    }

    fn server(mock: &httpmock::MockServer) -> NorixMcp {
        NorixMcp::new(ApiClient::new(&mock.base_url(), "norix_pat_test".into()).unwrap())
    }

    // What a client reads to know how to call each tool.
    #[test]
    fn tools_say_their_required_arguments() {
        let mut found: Vec<(String, Vec<String>)> = NorixMcp::tool_router()
            .list_all()
            .into_iter()
            .map(|tool| {
                assert!(tool.description.is_some_and(|text| !text.is_empty()));
                let schema = Value::Object((*tool.input_schema).clone());
                let mut required: Vec<String> = schema["required"]
                    .as_array()
                    .into_iter()
                    .flatten()
                    .filter_map(|name| name.as_str().map(String::from))
                    .collect();
                required.sort();
                (tool.name.to_string(), required)
            })
            .collect();
        found.sort();
        let want = [
            ("norix_deploy", vec!["name", "project_id"]),
            ("norix_logs", vec!["project_id", "workload_id"]),
            ("norix_rollback", vec!["project_id", "workload_id"]),
            ("norix_scale", vec!["project_id", "replicas", "workload_id"]),
            ("norix_status", vec!["project_id", "workload_id"]),
        ];
        let want: Vec<(String, Vec<String>)> = want
            .into_iter()
            .map(|(name, args)| (name.into(), args.into_iter().map(String::from).collect()))
            .collect();
        assert_eq!(found, want);
    }

    // UpdateWorkload replaces the whole app: a field that the tool does not send back is lost.
    #[tokio::test]
    async fn scale_keeps_the_rest_of_the_app() {
        let mock = httpmock::MockServer::start_async().await;
        mock.mock(|when, then| {
            when.path("/api/v1.WorkloadService/ListWorkloads");
            then.json_body(json!({ "workloads": [{ "id": "w1", "name": "web", "containerPort": 3000, "replicaCount": 1 }] }));
        });
        let update = mock.mock(|when, then| {
            when.path("/api/v1.WorkloadService/UpdateWorkload")
                .json_body(json!({ "workload": { "id": "w1", "name": "web", "containerPort": 3000, "replicaCount": 3 } }));
            then.json_body(json!({}));
        });
        let args = ScaleArgs {
            project_id: "p1".into(),
            workload_id: "w1".into(),
            replicas: 3,
        };
        server(&mock).scale(Parameters(args)).await.unwrap();
        update.assert();
    }

    #[tokio::test]
    async fn a_token_that_can_only_look_says_why_it_fails() {
        let mock = httpmock::MockServer::start_async().await;
        mock.mock(|when, then| {
            when.path("/api/v1.WorkloadService/Deploy");
            then.status(403).json_body(json!({ "code": "permission_denied", "message": "this access token can only look, not change anything" }));
        });
        let args = DeployArgs {
            project_id: "p1".into(),
            name: "web".into(),
            image: None,
            workload_id: Some("w1".into()),
            port: None,
        };
        let error = server(&mock).deploy(Parameters(args)).await.unwrap_err();
        assert!(error.message.contains("can only look"), "{}", error.message);
    }
}
