//! Norix MCP server (stdio) — tools against the Connect control-plane API (#53).
//!
//! Logs go to **stderr**; stdout is reserved for MCP JSON-RPC.

mod client;
mod config;
mod server;

use anyhow::{Context, Result};
use rmcp::{transport::stdio, ServiceExt};
use tracing_subscriber::EnvFilter;

use crate::client::ApiClient;
use crate::server::NorixMcp;

#[tokio::main]
async fn main() -> Result<()> {
    tracing_subscriber::fmt()
        .with_env_filter(
            EnvFilter::try_from_default_env().unwrap_or_else(|_| EnvFilter::new("info")),
        )
        .with_writer(std::io::stderr)
        .with_ansi(false)
        .init();

    let api = config::normalize_api_base(&config::api_base_from_env());
    let token = config::token_from_env().context(
        "set NORIX_TOKEN to a personal access token (norix_pat_…) or run `norix login --token …`",
    )?;
    let client = ApiClient::new(&api, token)?;
    tracing::info!(%api, "starting norix-mcp (stdio)");

    let service = NorixMcp::new(client)
        .serve(stdio())
        .await
        .context("serve MCP over stdio")?;
    service.waiting().await.context("MCP session ended")?;
    Ok(())
}
