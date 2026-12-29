use std::fs;
use std::path::PathBuf;

/// Resolve API base: `NORIX_API` / `NORIX_URL`, default localhost control plane.
pub fn api_base_from_env() -> String {
    std::env::var("NORIX_API")
        .or_else(|_| std::env::var("NORIX_URL"))
        .unwrap_or_else(|_| "http://127.0.0.1:8080".to_string())
}

pub fn normalize_api_base(raw: &str) -> String {
    raw.trim().trim_end_matches('/').to_string()
}

fn token_path() -> Option<PathBuf> {
    let home = std::env::var_os("HOME").map(PathBuf::from)?;
    Some(home.join(".norix").join("token"))
}

/// Token: `NORIX_TOKEN` env, else `~/.norix/token` (same as CLI).
pub fn token_from_env() -> Option<String> {
    if let Ok(t) = std::env::var("NORIX_TOKEN") {
        let t = t.trim().to_string();
        if !t.is_empty() {
            return Some(t);
        }
    }
    let path = token_path()?;
    let raw = fs::read_to_string(path).ok()?;
    let token = raw.trim().to_string();
    if token.is_empty() {
        None
    } else {
        Some(token)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn normalize_strips_slash() {
        assert_eq!(normalize_api_base("http://x:8080/"), "http://x:8080");
    }
}
