use std::borrow::Cow;
use std::io::IsTerminal;

use anyhow::Result;
use clap::ValueEnum;
use serde_json::Value;

#[derive(Debug, Clone, Copy, Default, PartialEq, Eq, ValueEnum)]
pub enum OutputFormat {
    #[default]
    Text,
    Json,
}

pub fn print_value(fmt: OutputFormat, value: &Value) -> Result<()> {
    match fmt {
        OutputFormat::Json => {
            println!("{}", serde_json::to_string_pretty(value)?);
        }
        OutputFormat::Text => {
            println!("{}", for_screen(&text_preview(value)));
        }
    }
    Ok(())
}

/// The text of an app, ready for a terminal: a program could write there an order for it, for example to
/// change the clipboard (#678). A file or another program gets the text as it is.
pub fn for_screen(text: &str) -> Cow<'_, str> {
    ready_for(std::io::stdout().is_terminal(), text)
}

/// The same for what goes to stderr, which can be a terminal when stdout is a file.
pub fn for_errors(text: &str) -> Cow<'_, str> {
    ready_for(std::io::stderr().is_terminal(), text)
}

pub fn ready_for(terminal: bool, text: &str) -> Cow<'_, str> {
    if terminal {
        Cow::Owned(without_orders(text))
    } else {
        Cow::Borrowed(text)
    }
}

/// Only the colours stay.
fn without_orders(text: &str) -> String {
    let mut out = String::with_capacity(text.len());
    let mut rest = text;
    while let Some(at) = rest.find(|c: char| c.is_control() && c != '\n' && c != '\t') {
        out.push_str(&rest[..at]);
        rest = &rest[at..];
        let colour = rest.strip_prefix("\x1b[").and_then(|code| {
            let end = code.find(|c: char| !c.is_ascii_digit() && c != ';')?;
            code[end..].starts_with('m').then_some(end + 3)
        });
        let skip = match colour {
            Some(length) => {
                out.push_str(&rest[..length]);
                length
            }
            None => rest.chars().next().map_or(0, char::len_utf8),
        };
        rest = &rest[skip..];
    }
    out + rest
}

fn text_preview(value: &Value) -> String {
    match value {
        Value::Object(map) => {
            if let Some(Value::Array(items)) = map.values().find(|v| v.is_array()) {
                return items.iter().map(row_line).collect::<Vec<_>>().join("\n");
            }
            map.iter()
                .map(|(k, v)| format!("{k}: {}", compact(v)))
                .collect::<Vec<_>>()
                .join("\n")
        }
        Value::Array(items) => items.iter().map(row_line).collect::<Vec<_>>().join("\n"),
        other => compact(other),
    }
}

fn row_line(value: &Value) -> String {
    match value {
        Value::Object(map) => {
            let id = map
                .get("id")
                .or_else(|| map.get("name"))
                .map(compact)
                .unwrap_or_else(|| compact(value));
            let name = map.get("name").map(compact).unwrap_or_default();
            let status = map
                .get("status")
                .or_else(|| map.get("role"))
                .map(compact)
                .unwrap_or_default();
            let extra = map
                .get("endpoint")
                .or_else(|| map.get("hostname"))
                .or_else(|| map.get("imageOrSource"))
                .or_else(|| map.get("image_or_source"))
                .map(compact)
                .unwrap_or_default();
            // A node that takes no new apps still says "online".
            let paused = ["draining", "cordoned"]
                .into_iter()
                .find(|key| map.get(*key) == Some(&Value::Bool(true)))
                .unwrap_or_default()
                .to_string();
            [id, name, status, paused, extra]
                .into_iter()
                .filter(|s| !s.is_empty())
                .collect::<Vec<_>>()
                .join("\t")
        }
        other => compact(other),
    }
}

fn compact(value: &Value) -> String {
    match value {
        Value::String(s) => s.clone(),
        Value::Number(n) => n.to_string(),
        Value::Bool(b) => b.to_string(),
        Value::Null => String::new(),
        other => other.to_string(),
    }
}

#[cfg(test)]
mod tests {
    use super::without_orders;

    #[test]
    fn an_app_cannot_give_orders_to_the_terminal() {
        for (text, want) in [
            ("a\tb\r\nñ 日本", "a\tb\nñ 日本"),
            ("\x1b[1;32mok\x1b[0m", "\x1b[1;32mok\x1b[0m"),
            ("\x1b]52;c;eA==\x07end", "]52;c;eA==end"),
            ("\x1b[2Jx\x1b[", "[2Jx["),
            ("\u{9b}2Jx", "2Jx"),
        ] {
            assert_eq!(without_orders(text), want, "{text:?}");
        }
    }
}
