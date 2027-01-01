//! `norix idle`: an app that stops when nobody visits it, and wakes up with the next visit (#357).

use anyhow::Result;
use clap::Subcommand;
use serde_json::{json, Value};

use crate::client::ApiClient;
use crate::output::{print_value, OutputFormat};

#[derive(Debug, Subcommand)]
pub enum IdleCmd {
    /// Stop the app after some time without visits. Again, with another time, to change it
    On {
        #[arg(long)]
        workload_id: String,
        /// From 1m to 24h: 90s, 15m, 4h
        #[arg(long, default_value = "15m", value_parser = seconds)]
        after: u32,
    },
    /// Leave the app always on, as before
    Off {
        #[arg(long)]
        workload_id: String,
    },
    /// Start now an app that sleeps, without a visit
    Wake {
        #[arg(long)]
        workload_id: String,
    },
}

fn seconds(text: &str) -> Result<u32, String> {
    let digits = text.trim_end_matches(char::is_alphabetic);
    let each = match &text[digits.len()..] {
        "s" => 1,
        "m" => 60,
        "h" => 3600,
        _ => return Err("write the unit: 90s, 15m or 4h".into()),
    };
    let time = digits.parse().ok().and_then(|n: u32| n.checked_mul(each));
    time.filter(|time| (60..=86_400).contains(time))
        .ok_or_else(|| "it goes from 1m to 24h".into())
}

pub fn run(client: &ApiClient, output: OutputFormat, command: IdleCmd) -> Result<()> {
    let call = |method: &str, body: Value| {
        client.connect_json(&format!("/v1.WorkloadService/{method}"), &body)
    };
    let set = |id: &str, seconds: u32| {
        let body = json!({ "workloadId": id, "seconds": seconds });
        call("SetWorkloadIdle", body)
    };
    let (body, done) = match &command {
        IdleCmd::On { workload_id, after } => (
            set(workload_id, *after)?,
            "it stops without visits, and wakes up with the next one",
        ),
        IdleCmd::Off { workload_id } => (set(workload_id, 0)?, "it is always on"),
        IdleCmd::Wake { workload_id } => (
            call("WakeWorkload", json!({ "workloadId": workload_id }))?,
            "waking up",
        ),
    };
    if output == OutputFormat::Json {
        return print_value(output, &body);
    }
    println!("{done}");
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::seconds;

    #[test]
    fn the_time_has_a_unit_and_limits() {
        for (text, want) in [("90s", 90), ("15m", 900), ("24h", 86_400)] {
            assert_eq!(seconds(text), Ok(want));
        }
        for text in [
            "",
            "15",
            "m",
            "59s",
            "25h",
            "-5m",
            "99999999h",
            "5d",
            "1.5h",
        ] {
            assert!(seconds(text).is_err(), "{text}");
        }
    }
}
