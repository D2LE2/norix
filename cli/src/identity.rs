//! `norix identity`: who an app is, for a cloud or another system (#491).

use anyhow::{bail, Result};
use clap::Subcommand;
use serde_json::{json, Value};

use crate::client::ApiClient;
use crate::output::{for_screen, print_value, OutputFormat};

#[derive(Debug, Subcommand)]
pub enum IdentityCmd {
    /// What a cloud needs to trust an app: the issuer and the subject
    Show {
        #[arg(long)]
        workload_id: String,
    },
    /// Give the app a token, from its next deploy
    On {
        #[arg(long)]
        workload_id: String,
        /// For whom the token is: sts.amazonaws.com for AWS
        #[arg(long)]
        audience: String,
    },
    /// Take the token away, from its next deploy
    Off {
        #[arg(long)]
        workload_id: String,
    },
    /// Make new keys and delete the ones before, when somebody could have one
    Rotate {
        /// Until each cloud reads the new keys, the apps cannot enter there
        #[arg(long)]
        yes: bool,
    },
}

pub fn run(client: &ApiClient, output: OutputFormat, command: IdentityCmd) -> Result<()> {
    let call = |method: &str, body: Value| {
        client.connect_json(&format!("/v1.WorkloadService/{method}"), &body)
    };
    let set = |id: &str, audience: &str| {
        let body = json!({ "workloadId": id, "audience": audience });
        call("SetWorkloadIdentity", body)
    };
    let body = match &command {
        IdentityCmd::Show { workload_id } => {
            call("GetWorkloadIdentity", json!({ "workloadId": workload_id }))?
        }
        IdentityCmd::On {
            workload_id,
            audience,
        } => set(workload_id, audience)?,
        IdentityCmd::Off { workload_id } => set(workload_id, "")?,
        IdentityCmd::Rotate { yes } => {
            if !yes {
                bail!("the tokens of all the apps stop being good now, and the clouds take some minutes to read the new keys; repeat it with --yes");
            }
            call("RotateIdentityKeys", json!({}))?
        }
    };
    if output == OutputFormat::Json {
        return print_value(output, &body);
    }
    if matches!(command, IdentityCmd::Rotate { .. }) {
        println!("new keys");
        return Ok(());
    }
    let text = |key: &str| {
        body["identity"][key]
            .as_str()
            .unwrap_or_default()
            .to_string()
    };
    println!("issuer    {}", for_screen(&text("issuer")));
    println!("subject   {}", for_screen(&text("subject")));
    match text("audience").as_str() {
        "" => println!("audience  none: the app has no token"),
        audience => println!("audience  {}", for_screen(audience)),
    }
    Ok(())
}
