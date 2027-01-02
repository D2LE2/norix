//! What a sandbox needs the panel for while one of its programs waits: its model (#486), and a person (#490).

use std::sync::{Arc, OnceLock};
use std::time::Duration;

use anyhow::{Context, Result};
use serde_json::{json, Value};
use tokio::sync::Mutex;
use tokio::time::Instant;
use tracing::debug;

use crate::client::{AgentClient, NodeState};
use crate::sandbox_spans;

/// As in the panel. Then, no answer is a no.
pub(crate) const HOLD: Duration = Duration::from_secs(600);

struct Place {
    client: AgentClient,
    state: Arc<Mutex<NodeState>>,
}

static PLACE: OnceLock<Place> = OnceLock::new();

pub(crate) fn start(client: AgentClient, state: Arc<Mutex<NodeState>>) {
    PLACE.get_or_init(|| Place { client, state });
}

/// The address of the panel.
pub(crate) fn address() -> &'static str {
    PLACE.get().map_or("", |place| place.client.api_base())
}

pub(crate) async fn call(method: &str, body: &Value) -> Result<Value> {
    let place = PLACE
        .get()
        .context("the agent is not connected to a panel")?;
    let state = place.state.lock().await.clone();
    place.client.agent_call(&state, method, body).await
}

#[derive(Clone, Copy, Debug, PartialEq)]
pub(crate) enum Answer {
    Yes,
    No,
    /// Nobody answered, or the panel was not there.
    Late,
}

/// Waits for a person. Whatever is not a clear yes is not a yes.
pub(crate) async fn ask(sandbox: &str, kind: &str, what: &str, detail: &str) -> Answer {
    let body = json!({"sandboxId": sandbox, "kind": kind, "what": what, "detail": detail});
    let mut open = sandbox_spans::begin(sandbox, "sandbox.approval", None);
    if let Some(open) = &mut open {
        open.set("norix.approval.kind", kind);
        open.set("norix.approval.for", what);
    }
    let end = Instant::now() + HOLD;
    while Instant::now() < end {
        match call("AskSandboxHold", &body).await {
            Ok(answer) => match read(&answer) {
                Some(answer) => {
                    if let Some(open) = &mut open {
                        open.set("norix.approval.yes", answer == Answer::Yes);
                    }
                    return answer;
                }
                // The panel waited already. Without this pause, a mistake there would be a loop here.
                None => tokio::time::sleep(Duration::from_millis(200)).await,
            },
            Err(error) => {
                debug!(error = %format!("{error:#}"), sandbox, "a question for a person");
                tokio::time::sleep(Duration::from_secs(3)).await;
            }
        }
    }
    Answer::Late
}

/// `None`: ask again.
fn read(answer: &Value) -> Option<Answer> {
    match answer["state"].as_str() {
        // `none`: the rule went away, and the list of the panel has the new ones.
        Some("approved" | "none") => Some(Answer::Yes),
        Some("pending") => None,
        Some("expired") => Some(Answer::Late),
        _ => Some(Answer::No),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_a_clear_yes_is_a_yes() {
        for (state, want) in [
            ("approved", Some(Answer::Yes)),
            ("none", Some(Answer::Yes)),
            ("pending", None),
            ("denied", Some(Answer::No)),
            ("expired", Some(Answer::Late)),
            ("something new", Some(Answer::No)),
        ] {
            assert_eq!(read(&json!({ "state": state })), want, "{state}");
        }
        assert_eq!(read(&json!({})), Some(Answer::No));
    }
}
