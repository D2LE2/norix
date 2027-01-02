//! `norix sandbox kit`, `screen` and `input` (#439, #440, #493).

use std::path::Path;

use anyhow::{bail, Context, Result};
use base64::{engine::general_purpose::STANDARD as B64, Engine};
use clap::Subcommand;
use serde_json::{json, Value};

use crate::client::ApiClient;
use crate::output::{print_value, OutputFormat};
use crate::sandbox::{build_template, call, find, table, START};

#[derive(Debug, Subcommand)]
pub enum KitCmd {
    /// A browser, a desktop and servers of tools (MCP) that a sandbox can have
    #[command(visible_alias = "ls")]
    List,
    /// Make its template, once in each project. Then: norix sandbox create --template browser
    Prepare {
        /// One of the list
        kit: String,
        #[arg(long)]
        project: String,
        /// The name of the template: the one of the kit, if you do not say it
        #[arg(long, default_value = "")]
        name: String,
        /// One more command for its template, to add programs. It can be repeated
        #[arg(long = "run")]
        steps: Vec<String>,
        #[arg(long, default_value = "")]
        isolation: String,
    },
    /// Give a program the address and the token of the browser or of the server of tools of a sandbox
    Open {
        #[arg(long)]
        id: String,
    },
    /// The token stops working
    Close {
        #[arg(long)]
        id: String,
    },
}

pub fn run(client: &ApiClient, output: OutputFormat, command: KitCmd) -> Result<()> {
    match command {
        KitCmd::List => {
            let answer = call(client, "ListSandboxKits", &json!({}), START)?;
            table(
                output,
                &answer,
                "kits",
                &["id", "name", "version", "memoryMb", "website"],
            )
        }
        KitCmd::Prepare {
            kit,
            project,
            name,
            steps,
            isolation,
        } => {
            let body = json!({"projectId": project, "kit": kit, "name": name, "steps": steps, "isolation": isolation});
            build_template(client, output, &body)
        }
        KitCmd::Open { id } => {
            let body = json!({"id": find(client, &id)?});
            let answer = call(client, "OpenSandboxKit", &body, START)?;
            if output == OutputFormat::Json {
                return print_value(output, &answer);
            }
            println!(
                "{}",
                client.url(answer["path"].as_str().unwrap_or_default())
            );
            println!("{}", answer["token"].as_str().unwrap_or_default());
            eprintln!(
                "norix: send the token in the header \"Authorization: Bearer\". It is not shown again"
            );
            Ok(())
        }
        KitCmd::Close { id } => {
            let body = json!({"id": find(client, &id)?});
            print_value(output, &call(client, "CloseSandboxKit", &body, START)?)
        }
    }
}

fn save_screen(screen: &Value, file: &Path) -> Result<()> {
    let png = B64.decode(screen["png"].as_str().unwrap_or_default())?;
    std::fs::write(file, png).with_context(|| format!("write {}", file.display()))?;
    eprintln!(
        "norix: {} has the screen, {} x {}",
        file.display(),
        screen["width"],
        screen["height"]
    );
    Ok(())
}

pub fn screen(client: &ApiClient, id: &str, file: &Path) -> Result<()> {
    let body = json!({"id": find(client, id)?});
    save_screen(&call(client, "GetSandboxScreen", &body, START)?, file)
}

/// "click 200 300", "type hello", "key ctrl+l", "scroll 200 300 down 3", "drag 1 2 3 4", "wait 500".
fn action(text: &str) -> Result<Value> {
    let (kind, rest) = text.split_once(' ').unwrap_or((text, ""));
    let words: Vec<&str> = rest.split_whitespace().collect();
    let number = |at: usize| -> Result<i32> {
        let word = words.get(at).copied().unwrap_or("nothing");
        word.parse()
            .with_context(|| format!("\"{text}\" needs a number, and has {word}"))
    };
    Ok(match kind {
        "move" | "click" | "double" | "right" => {
            let mut action = json!({"kind": "click", "x": number(0)?, "y": number(1)?});
            match kind {
                "move" => action["kind"] = json!("move"),
                "double" => action["count"] = json!(2),
                "right" => action["button"] = json!("right"),
                _ => {}
            }
            action
        }
        "drag" => {
            json!({"kind": "drag", "x": number(0)?, "y": number(1)?, "toX": number(2)?, "toY": number(3)?})
        }
        "scroll" => {
            let count = if words.len() > 3 { number(3)? } else { 3 };
            json!({"kind": "scroll", "x": number(0)?, "y": number(1)?, "direction": words.get(2).unwrap_or(&"down"), "count": count})
        }
        "type" | "key" => json!({"kind": kind, "text": rest}),
        "wait" => json!({"kind": "wait", "milliseconds": number(0)?}),
        _ => bail!("\"{text}\": write click, double, right, move, drag, scroll, type, key or wait"),
    })
}

pub fn input(client: &ApiClient, id: &str, actions: &[String], file: Option<&Path>) -> Result<()> {
    let actions: Vec<Value> = actions
        .iter()
        .map(|text| action(text))
        .collect::<Result<_>>()?;
    let body = json!({"id": find(client, id)?, "actions": actions, "screen": file.is_some()});
    let answer = call(client, "SendSandboxInput", &body, START)?;
    match file {
        Some(file) => save_screen(&answer["screen"], file),
        None => Ok(()),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn reads_the_actions() {
        for (text, want) in [
            ("click 20 30", json!({"kind": "click", "x": 20, "y": 30})),
            (
                "double 1 2",
                json!({"kind": "click", "x": 1, "y": 2, "count": 2}),
            ),
            (
                "scroll 5 6",
                json!({"kind": "scroll", "x": 5, "y": 6, "direction": "down", "count": 3}),
            ),
            (
                "type two  spaces",
                json!({"kind": "type", "text": "two  spaces"}),
            ),
            ("key ctrl+l", json!({"kind": "key", "text": "ctrl+l"})),
            ("wait 200", json!({"kind": "wait", "milliseconds": 200})),
        ] {
            assert_eq!(action(text).unwrap(), want);
        }
        for text in ["click 20", "fly 1 2", "wait long"] {
            assert!(action(text).is_err(), "{text}");
        }
    }
}
