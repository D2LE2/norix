use anyhow::{bail, Context, Result};
use reqwest::header::{AUTHORIZATION, CONTENT_TYPE};
use reqwest::Client;
use serde::Serialize;
use serde_json::Value;
use std::time::Duration;

use crate::config::normalize_api_base;

#[derive(Clone)]
pub struct ApiClient {
    http: Client,
    api_base: String,
    token: String,
}

impl ApiClient {
    pub fn new(api_base: &str, token: String) -> Result<Self> {
        if token.trim().is_empty() {
            bail!("NORIX_TOKEN (or ~/.norix/token) is required");
        }
        let http = Client::builder()
            .user_agent(format!("norix-mcp/{}", env!("CARGO_PKG_VERSION")))
            .timeout(Duration::from_secs(60))
            .build()
            .context("build HTTP client")?;
        Ok(Self {
            http,
            api_base: normalize_api_base(api_base),
            token,
        })
    }

    pub async fn connect_json<T: Serialize + ?Sized>(
        &self,
        procedure: &str,
        body: &T,
    ) -> Result<Value> {
        let path = if procedure.starts_with('/') {
            procedure.to_string()
        } else {
            format!("/{procedure}")
        };
        let url = format!("{}{}{path}", self.api_base, "/api");
        let resp = self
            .http
            .post(url)
            .header(CONTENT_TYPE, "application/json")
            .header("Connect-Protocol-Version", "1")
            .header(AUTHORIZATION, format!("Bearer {}", self.token))
            .json(body)
            .send()
            .await
            .with_context(|| format!("POST {procedure}"))?;
        let status = resp.status();
        let text = resp.text().await.unwrap_or_default();
        if !status.is_success() {
            bail!("API {procedure}: HTTP {status}: {}", text.trim());
        }
        if text.trim().is_empty() {
            return Ok(Value::Object(Default::default()));
        }
        serde_json::from_str(&text).with_context(|| format!("decode {procedure} response"))
    }

    pub async fn find_workload(&self, project_id: &str, workload_id: &str) -> Result<Value> {
        let body = self
            .connect_json(
                "/v1.WorkloadService/ListWorkloads",
                &serde_json::json!({ "projectId": project_id }),
            )
            .await?;
        let workloads = body
            .get("workloads")
            .and_then(Value::as_array)
            .cloned()
            .unwrap_or_default();
        workloads
            .into_iter()
            .find(|w| w.get("id").and_then(Value::as_str) == Some(workload_id))
            .with_context(|| format!("workload {workload_id} not found in project {project_id}"))
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use httpmock::prelude::*;

    #[tokio::test]
    async fn connect_json_posts_bearer() {
        let server = MockServer::start();
        let mock = server.mock(|when, then| {
            when.method(POST)
                .path("/api/v1.WorkloadService/ListWorkloads")
                .header("authorization", "Bearer norix_pat_test");
            then.status(200)
                .header("content-type", "application/json")
                .body(r#"{"workloads":[{"id":"w1","name":"app"}]}"#);
        });
        let client = ApiClient::new(&server.base_url(), "norix_pat_test".into()).unwrap();
        let found = client.find_workload("p1", "w1").await.unwrap();
        assert_eq!(found["name"], "app");
        mock.assert();
    }

    #[tokio::test]
    async fn connect_json_surfaces_http_error() {
        let server = MockServer::start();
        server.mock(|when, then| {
            when.method(POST).path("/api/v1.WorkloadService/Deploy");
            then.status(401).body("unauthorized");
        });
        let client = ApiClient::new(&server.base_url(), "bad".into()).unwrap();
        let err = client
            .connect_json("/v1.WorkloadService/Deploy", &serde_json::json!({}))
            .await
            .unwrap_err();
        assert!(err.to_string().contains("401"), "{err}");
    }
}
