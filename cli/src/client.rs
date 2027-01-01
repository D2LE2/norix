use anyhow::{bail, Context, Result};
use reqwest::blocking::{Client, RequestBuilder, Response};
use reqwest::header::{AUTHORIZATION, CONTENT_TYPE};
use reqwest::Method;
use serde::Serialize;
use serde_json::Value;
use std::time::Duration;

use crate::config::normalize_api_base;

#[derive(Clone)]
pub struct ApiClient {
    http: Client,
    api_base: String,
    token: Option<String>,
}

impl ApiClient {
    pub fn new(api_base: &str, token: Option<String>) -> Result<Self> {
        let http = Client::builder()
            .user_agent(format!("norix-cli/{}", env!("CARGO_PKG_VERSION")))
            .timeout(Duration::from_secs(30))
            .build()
            .context("build HTTP client")?;
        Ok(Self {
            http,
            api_base: normalize_api_base(api_base),
            token,
        })
    }

    pub fn require_token(&self) -> Result<&str> {
        self.token
            .as_deref()
            .filter(|t| !t.is_empty())
            .context("authenticate with `norix login --token …` or set NORIX_TOKEN")
    }

    pub fn healthz(&self) -> Result<(u16, String)> {
        let url = format!("{}/healthz", self.api_base);
        let resp = self.http.get(url).send().context("GET /healthz")?;
        let status = resp.status().as_u16();
        let body = resp.text().unwrap_or_default();
        Ok((status, body.trim().to_string()))
    }

    pub fn connect_json<T: Serialize>(&self, procedure: &str, body: &T) -> Result<Value> {
        self.connect_json_timeout(procedure, body, None)
    }

    /// Same as connect_json but with an optional per-request timeout (sandbox run/exec).
    pub fn connect_json_timeout<T: Serialize>(
        &self,
        procedure: &str,
        body: &T,
        timeout: Option<Duration>,
    ) -> Result<Value> {
        let mut req = self
            .request(
                Method::POST,
                &format!("/api/{}", procedure.trim_start_matches('/')),
            )
            .header(CONTENT_TYPE, "application/json")
            .header("Connect-Protocol-Version", "1")
            .json(body);
        if let Some(timeout) = timeout {
            req = req.timeout(timeout);
        }
        let text = self.send(req)?.text().unwrap_or_default();
        if text.trim().is_empty() {
            return Ok(Value::Object(Default::default()));
        }
        serde_json::from_str(&text).with_context(|| format!("decode {procedure} response"))
    }

    pub fn url(&self, path: &str) -> String {
        format!("{}{path}", self.api_base)
    }

    pub fn request(&self, method: Method, path: &str) -> RequestBuilder {
        let request = self.http.request(method, self.url(path));
        match self.token.as_deref() {
            Some(token) if !token.is_empty() => {
                request.header(AUTHORIZATION, format!("Bearer {token}"))
            }
            _ => request,
        }
    }

    /// Sends it, and says what the panel answers when it refuses.
    pub fn send(&self, request: RequestBuilder) -> Result<Response> {
        let response = request.send().context("the panel does not answer")?;
        let status = response.status();
        if status.is_success() {
            return Ok(response);
        }
        let text = response.text().unwrap_or_default();
        // Connect answers {"code": "...", "message": "..."}. A proxy in the way answers something else.
        let error: Value = serde_json::from_str(&text).unwrap_or_default();
        if let (Some(code), Some(message)) = (error["code"].as_str(), error["message"].as_str()) {
            // The reason of a sandbox does not change with the version, so a script can look for it.
            let reason = error["details"][0]["debug"]["reason"].as_str();
            match reason.and_then(|it| it.strip_prefix("SANDBOX_ERROR_REASON_")) {
                Some(reason) => bail!("{message} ({code}, {reason})"),
                None => bail!("{message} ({code})"),
            }
        }
        bail!("HTTP {status}: {}", text.trim())
    }
}
