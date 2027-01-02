//! `norix sandbox model` (#486).

use anyhow::{ensure, Context, Result};
use clap::Subcommand;
use serde_json::{json, Value};

use crate::client::ApiClient;
use crate::output::{for_screen, print_value, OutputFormat};
use crate::sandbox::{call, one_id, table, START};

#[derive(Debug, Subcommand)]
pub enum ModelCmd {
    /// The models that are connected, and what they used this month
    #[command(visible_alias = "ls")]
    List,
    /// Connect one with its key. The sandboxes never have the key
    Connect {
        /// anthropic, openai, or compatible: with the API of OpenAI, such as Ollama, vLLM or OpenRouter
        #[arg(long)]
        provider: String,
        /// The name of a variable of this terminal that has the key. A compatible one can have none
        #[arg(long)]
        key: Option<String>,
        /// Only with compatible: https://openrouter.ai/api/v1, or http://192.168.1.20:11434/v1
        #[arg(long, default_value = "")]
        address: String,
        #[arg(long, default_value = "")]
        name: String,
        /// What all the team can use in a day. 0: 2 million
        #[arg(long, default_value_t = 0)]
        daily_tokens: i64,
        /// Without a limit
        #[arg(long, conflicts_with = "daily_tokens")]
        no_budget: bool,
        /// 0: no limit
        #[arg(long, default_value_t = 0)]
        per_minute: i32,
    },
    /// Change its key, its name, its address or its requests in a minute
    Change {
        /// Its name or its id
        #[arg(long)]
        model: String,
        #[arg(long)]
        name: Option<String>,
        /// It needs --key too
        #[arg(long)]
        address: Option<String>,
        /// The name of a variable of this terminal that has the new key
        #[arg(long)]
        key: Option<String>,
        #[arg(long)]
        per_minute: Option<i32>,
    },
    /// Forget its key, its budgets and its numbers. Its sandboxes go on without a model
    Disconnect {
        #[arg(long)]
        model: String,
    },
    /// Write a budget, or change the one for the same people, unit and period
    Budget {
        #[arg(long)]
        model: String,
        /// organization: all the sandboxes together. project: the ones of --project. sandbox: each one
        #[arg(long = "for", default_value = "organization")]
        scope: String,
        #[arg(long, default_value = "")]
        project: String,
        /// day, week or month, in UTC
        #[arg(long, default_value = "day")]
        period: String,
        #[arg(long, group = "limit", required_unless_present_any = ["usd", "remove"])]
        tokens: Option<i64>,
        /// In dollars. It needs the prices first
        #[arg(long, group = "limit")]
        usd: Option<f64>,
        /// Take it away
        #[arg(long)]
        remove: bool,
    },
    /// The prices that you pay, in dollars for each million tokens. Without options, it shows them
    Prices {
        #[arg(long)]
        model: String,
        /// NAME=sent/repeated/received, such as my-model=3/0.3/15. It can be repeated
        #[arg(long)]
        set: Vec<String>,
        /// Forget the price of this one
        #[arg(long)]
        remove: Vec<String>,
    },
    /// What they used, by day, sandbox, project or model
    Usage {
        /// Without it, all of them
        #[arg(long)]
        model: Option<String>,
        #[arg(long, default_value_t = 14)]
        days: i64,
        #[arg(long, default_value = "day")]
        by: String,
    },
}

/// From this terminal, and not from the command, that others can see.
fn key_of(variable: &str) -> Result<String> {
    std::env::var(variable)
        .with_context(|| format!("the variable {variable} is not set in this terminal"))
}

fn all(client: &ApiClient) -> Result<Value> {
    call(client, "ListSandboxModels", &json!({}), START)
}

pub fn find_model(client: &ApiClient, text: &str) -> Result<String> {
    one_id(&all(client)?["models"], "model", text)
}

/// The whole model, and its id.
fn one(client: &ApiClient, text: &str) -> Result<(Value, String)> {
    let all = all(client)?;
    let id = one_id(&all["models"], "model", text)?;
    let mut models = all["models"].as_array().into_iter().flatten();
    let model = models.find(|it| it["id"] == id.as_str());
    Ok((model.cloned().unwrap_or_default(), id))
}

fn read_price(text: &str) -> Result<Value> {
    let bad = || format!("\"{text}\" is not like my-model=3/0.3/15");
    let (name, prices) = text.rsplit_once('=').with_context(bad)?;
    let prices: Vec<f64> = prices
        .split('/')
        .map(|price| price.trim().parse().with_context(bad))
        .collect::<Result<_>>()?;
    let [input, cached, output] = prices[..] else {
        return Err(anyhow::anyhow!(bad()));
    };
    Ok(json!({"model": name, "input": input, "cached": cached, "output": output}))
}

/// The tokens go to the same level as the rest, for the columns.
fn flat(mut answer: Value, key: &str, inside: &str) -> Value {
    for item in answer[key].as_array_mut().into_iter().flatten() {
        if let Some(Value::Object(tokens)) = item.as_object_mut().and_then(|it| it.remove(inside)) {
            for (name, value) in tokens {
                item[name] = value;
            }
        }
    }
    answer
}

pub fn run(client: &ApiClient, output: OutputFormat, command: ModelCmd) -> Result<()> {
    match command {
        ModelCmd::List => {
            let answer = all(client)?;
            if output == OutputFormat::Json {
                return print_value(output, &answer);
            }
            let columns = [
                "name",
                "provider",
                "state",
                "input",
                "cached",
                "output",
                "unknownRequests",
                "usd",
                "sandboxes",
                "message",
            ];
            let shown = flat(answer.clone(), "models", "month");
            table(output, &shown, "models", &columns)?;
            for model in answer["models"].as_array().into_iter().flatten() {
                for budget in model["budgets"].as_array().into_iter().flatten() {
                    let text = |key: &str| budget[key].as_str().unwrap_or("-");
                    let name = for_screen(model["name"].as_str().unwrap_or_default());
                    println!(
                        "{name}: {} of {} {} a {}, for {} {}",
                        budget["used"].as_f64().unwrap_or(0.0),
                        budget["limit"].as_f64().unwrap_or(0.0),
                        text("unit"),
                        text("period"),
                        text("scope"),
                        budget["projectId"].as_str().unwrap_or_default(),
                    );
                }
            }
            Ok(())
        }
        ModelCmd::Connect {
            provider,
            key,
            address,
            name,
            daily_tokens,
            no_budget,
            per_minute,
        } => {
            let key = key.map_or(Ok(String::new()), |name| key_of(&name))?;
            let body = json!({
                "provider": provider, "key": key, "address": address, "name": name,
                "dailyTokens": daily_tokens, "noBudget": no_budget, "requestsPerMinute": per_minute,
            });
            print_value(output, &call(client, "ConnectSandboxModel", &body, START)?)
        }
        ModelCmd::Change {
            model,
            name,
            address,
            key,
            per_minute,
        } => {
            let mut body = json!({"id": find_model(client, &model)?});
            if let Some(key) = key {
                body["key"] = key_of(&key)?.into();
            }
            for (field, value) in [
                ("name", json!(name)),
                ("address", json!(address)),
                ("requestsPerMinute", json!(per_minute)),
            ] {
                if !value.is_null() {
                    body[field] = value;
                }
            }
            print_value(output, &call(client, "ChangeSandboxModel", &body, START)?)
        }
        ModelCmd::Disconnect { model } => {
            let body = json!({"id": find_model(client, &model)?});
            print_value(
                output,
                &call(client, "DisconnectSandboxModel", &body, START)?,
            )
        }
        ModelCmd::Budget {
            model,
            scope,
            project,
            period,
            tokens,
            usd,
            remove,
        } => {
            let (found, id) = one(client, &model)?;
            let unit = if usd.is_some() { "usd" } else { "tokens" };
            let same = |it: &&Value| {
                let is = |key: &str, text: &str| it[key].as_str().unwrap_or_default() == text;
                is("scope", &scope)
                    && is("projectId", &project)
                    && is("unit", unit)
                    && is("period", &period)
            };
            let old = found["budgets"]
                .as_array()
                .into_iter()
                .flatten()
                .find(same)
                .map(|it| it["id"].clone());
            ensure!(!remove || old.is_some(), "there is no budget like this one");
            let limit = usd.or(tokens.map(|it| it as f64)).unwrap_or(0.0);
            let body = json!({"modelId": id, "budget": {
                "id": old.unwrap_or(json!("")), "scope": scope, "projectId": project, "unit": unit, "period": period,
                "limit": if remove { 0.0 } else { limit },
            }});
            print_value(
                output,
                &call(client, "SetSandboxModelBudget", &body, START)?,
            )
        }
        ModelCmd::Prices { model, set, remove } => {
            let (found, id) = one(client, &model)?;
            let columns = ["model", "input", "cached", "output"];
            if set.is_empty() && remove.is_empty() {
                return table(output, &found, "prices", &columns);
            }
            let mut prices = found["prices"].as_array().cloned().unwrap_or_default();
            for name in &remove {
                let before = prices.len();
                prices.retain(|it| it["model"] != name.as_str());
                ensure!(prices.len() < before, "{name} has no price");
            }
            for text in &set {
                let price = read_price(text)?;
                prices.retain(|it| it["model"] != price["model"]);
                prices.push(price);
            }
            let body = json!({"modelId": id, "prices": prices});
            let answer = call(client, "SetSandboxModelPrices", &body, START)?;
            if output == OutputFormat::Json {
                return print_value(output, &answer);
            }
            table(output, &answer["model"], "prices", &columns)
        }
        ModelCmd::Usage { model, days, by } => {
            let id = model.map(|text| find_model(client, &text)).transpose()?;
            let now = std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH)?;
            let from = now.as_secs() as i64 - (days.clamp(1, 400) - 1) * 86400;
            let body = json!({"modelId": id.unwrap_or_default(), "from": from, "by": by});
            let answer = call(client, "ListSandboxModelUsage", &body, START)?;
            if output == OutputFormat::Json {
                return print_value(output, &answer);
            }
            let first = match by.as_str() {
                "sandbox" => "sandboxName",
                "project" => "projectId",
                "model" => "model",
                _ => "day",
            };
            let columns = [
                first,
                "requests",
                "input",
                "cached",
                "output",
                "unknownRequests",
                "unknownTokens",
                "usd",
            ];
            table(output, &flat(answer, "usage", "tokens"), "usage", &columns)
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_price_has_three_numbers() {
        let price = read_price("acme/model=large=3/0.3/15").unwrap();
        assert_eq!(
            price,
            json!({"model": "acme/model=large", "input": 3.0, "cached": 0.3, "output": 15.0})
        );
        for bad in ["m", "m=3", "m=3/4", "m=a/b/c", "m=1/2/3/4"] {
            assert!(read_price(bad).is_err(), "{bad}");
        }
    }
}
