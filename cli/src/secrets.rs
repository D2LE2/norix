//! `norix secrets`: the managers of secrets outside of Norix (#483).

use anyhow::{bail, Context, Result};
use clap::{Args, Subcommand};
use serde_json::{json, Value};

use crate::client::ApiClient;
use crate::output::{for_screen, print_value, OutputFormat};

#[derive(Debug, Subcommand)]
pub enum SecretsCmd {
    /// List the stores
    Ls,
    /// Connect Vault or OpenBao, with an AppRole or with the identity of Norix. With the name of one that exists, it changes that one
    Vault(Vault),
    /// Connect AWS Secrets Manager, with an access key
    Aws(Aws),
    /// Read one secret, to see if the store works. It does not show the value
    Check {
        name: String,
        /// kv/app in Vault, or the name of the secret in AWS
        path: String,
        #[arg(long)]
        key: Option<String>,
    },
    /// Deploy again the apps that use a store, so they get the new values
    Redeploy { name: String },
    /// Disconnect a store
    Delete {
        name: String,
        /// Also when there are apps that use it: their next deploy will fail
        #[arg(long)]
        force: bool,
    },
}

#[derive(Debug, Args)]
pub struct Vault {
    /// Part of the references: ${secret:NAME:kv/app#KEY}
    #[arg(long, default_value = "vault")]
    name: String,
    #[arg(long)]
    address: String,
    #[arg(long, default_value = "", required_unless_present = "jwt_role")]
    role_id: String,
    /// @FILE reads it from a file, so it does not stay in the history of the terminal
    #[arg(long, default_value = "", required_unless_present = "jwt_role")]
    secret_id: String,
    /// The role of the JWT method of Vault: Norix signs a token, and there is no key to save
    #[arg(long, conflicts_with_all = ["role_id", "secret_id"])]
    jwt_role: Option<String>,
    /// For whom that token is: the `bound_audiences` of the role
    #[arg(long, default_value = "vault")]
    jwt_audience: String,
    #[arg(long, default_value = "")]
    namespace: String,
    /// Only the apps of this project can use it
    #[arg(long, default_value = "")]
    project: String,
}

#[derive(Debug, Args)]
pub struct Aws {
    /// Part of the references: ${secret:NAME:prod/db#password}
    #[arg(long, default_value = "aws")]
    name: String,
    #[arg(long)]
    region: String,
    #[arg(long)]
    access_key_id: String,
    /// @FILE reads it from a file, so it does not stay in the history of the terminal
    #[arg(long)]
    secret_access_key: String,
    /// Only for another server that works like AWS
    #[arg(long, default_value = "")]
    address: String,
    /// Only the apps of this project can use it
    #[arg(long, default_value = "")]
    project: String,
}

/// `@FILE` is what the file has.
pub fn from_file(value: &str) -> Result<String> {
    match value.strip_prefix('@') {
        Some(file) => Ok(std::fs::read_to_string(file)
            .with_context(|| format!("read {file}"))?
            .trim()
            .to_string()),
        None => Ok(value.to_string()),
    }
}

pub fn run(client: &ApiClient, output: OutputFormat, command: SecretsCmd) -> Result<()> {
    let call = |method: &str, body: Value| {
        client.connect_json(&format!("/v1.TeamService/{method}"), &body)
    };
    let body = match &command {
        SecretsCmd::Ls => call("ListSecretStores", json!({}))?,
        SecretsCmd::Vault(vault) => call(
            "SaveSecretStore",
            json!({
                "store": { "name": vault.name, "kind": "vault", "projectId": vault.project },
                "address": vault.address, "namespace": vault.namespace,
                "roleId": vault.role_id, "secretId": from_file(&vault.secret_id)?,
                "jwtRole": vault.jwt_role,
                "jwtAudience": vault.jwt_role.as_ref().map(|_| &vault.jwt_audience),
            }),
        )?,
        SecretsCmd::Aws(aws) => call(
            "SaveSecretStore",
            json!({
                "store": { "name": aws.name, "kind": "aws", "projectId": aws.project },
                "address": aws.address, "region": aws.region,
                "accessKeyId": aws.access_key_id, "secretAccessKey": from_file(&aws.secret_access_key)?,
            }),
        )?,
        SecretsCmd::Check { name, path, key } => call(
            "CheckSecretStore",
            json!({ "name": name, "path": path, "key": key }),
        )?,
        SecretsCmd::Redeploy { name } => call("RedeploySecretStoreApps", json!({ "name": name }))?,
        SecretsCmd::Delete { name, force } => {
            call("DeleteSecretStore", json!({ "name": name, "force": force }))?
        }
    };
    let failed: Vec<_> = body["failed"].as_array().into_iter().flatten().collect();
    if output == OutputFormat::Json {
        print_value(output, &body)?;
    } else {
        let line = |store: &Value| {
            let text = |key: &str| store[key].as_str().unwrap_or_default().to_string();
            format!("{}  {}  {}", text("name"), text("kind"), text("target"))
        };
        match &command {
            SecretsCmd::Ls => {
                for store in body["stores"].as_array().into_iter().flatten() {
                    println!("{}", for_screen(&line(store)));
                }
            }
            SecretsCmd::Vault(_) | SecretsCmd::Aws(_) => {
                println!("{}", for_screen(&line(&body["store"])));
            }
            SecretsCmd::Check { .. } => println!("Norix can read it"),
            SecretsCmd::Delete { .. } => println!("deleted"),
            SecretsCmd::Redeploy { .. } => {
                for name in body["deployed"].as_array().into_iter().flatten() {
                    println!("{}", for_screen(name.as_str().unwrap_or_default()));
                }
                for problem in &failed {
                    eprintln!("{}", for_screen(problem.as_str().unwrap_or_default()));
                }
            }
        }
    }
    if !failed.is_empty() {
        bail!("{} apps could not be deployed", failed.len());
    }
    Ok(())
}
