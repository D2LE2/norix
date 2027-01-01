use anyhow::{bail, Context, Result};
use reqwest::Client;
use serde::{Deserialize, Serialize};
use serde_json::{json, Value};
use std::collections::HashMap;
use std::path::{Path, PathBuf};
use std::time::Duration;
use tracing::{debug, info, warn};

use crate::client::{DesiredEdgePlan, DesiredEdgeRoute, ObservedEdge};
use crate::fsutil::{create_private_dir, private_dir, write_private};

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
struct EdgeState {
    last_generation: i64,
    last_config: String,
}

pub async fn apply_edge(plan: &DesiredEdgePlan, workdir: &Path) -> ObservedEdge {
    let mut logs = vec![format!(
        "edge generation {} routes={}",
        plan.generation,
        plan.routes.len()
    )];
    let admin = if plan.caddy_admin_url.is_empty() {
        "http://127.0.0.1:2019".to_string()
    } else {
        plan.caddy_admin_url.trim_end_matches('/').to_string()
    };
    let client = Client::builder()
        .timeout(Duration::from_secs(10))
        .build()
        .unwrap_or_else(|_| Client::new());

    if let Err(error) = ping_caddy(&client, &admin).await {
        return ObservedEdge {
            generation: plan.generation,
            status: "failed".into(),
            message: format!("caddy admin unreachable at {admin}: {error}"),
            log_lines: {
                logs.push(error.to_string());
                logs
            },
            route_statuses: HashMap::new(),
        };
    }

    let state_path = edge_state_path(workdir);
    let previous = read_state(&state_path);
    let previous_config = fetch_config(&client, &admin)
        .await
        .unwrap_or(previous.last_config.clone());

    let (config, mut route_statuses, build_logs) = match build_config(
        plan,
        Panel::from_env().as_ref(),
        admin_config(&previous_config, &admin_listen_override()),
    ) {
        Ok(value) => value,
        Err(error) => {
            return ObservedEdge {
                generation: plan.generation,
                status: "failed".into(),
                message: error.to_string(),
                log_lines: {
                    logs.push(error.to_string());
                    logs
                },
                route_statuses: HashMap::new(),
            };
        }
    };
    logs.extend(build_logs);

    if let Err(error) = load_config(&client, &admin, &config).await {
        logs.push(format!("load failed: {error}"));
        if !previous_config.is_empty() {
            let _ = load_config(&client, &admin, &previous_config).await;
            logs.push("rolled back previous caddy config".into());
            return ObservedEdge {
                generation: plan.generation,
                status: "rolled_back".into(),
                message: error.to_string(),
                log_lines: logs,
                route_statuses: fail_all(plan),
            };
        }
        return ObservedEdge {
            generation: plan.generation,
            status: "failed".into(),
            message: error.to_string(),
            log_lines: logs,
            route_statuses: fail_all(plan),
        };
    }

    let mut unhealthy = Vec::new();
    for route in &plan.routes {
        if route.action != "upsert" || route.upstream.is_empty() {
            continue;
        }
        if !agent_can_probe_upstream(&route.upstream) {
            logs.push(format!(
                "skip health check for {} → {} (project network)",
                route.hostname, route.upstream
            ));
            route_statuses.insert(route.domain_id.clone(), "active".into());
            continue;
        }
        // For an app that stops without visits, this would be one. Its own health check says how it is.
        if of_a_door(&route.upstream) {
            route_statuses.insert(route.domain_id.clone(), "active".into());
            continue;
        }
        let health_url = route.upstream.replace("host.docker.internal", "127.0.0.1");
        if let Err(error) = health_check(&client, &health_url).await {
            warn!(hostname = %route.hostname, %error, "edge health check failed");
            logs.push(format!(
                "health check failed for {} → {}: {error}",
                route.hostname, route.upstream
            ));
            // Only this domain has a problem. Going back would also undo the changes of the others.
            route_statuses.insert(route.domain_id.clone(), "failed".into());
            unhealthy.push(format!("{}: {error}", route.hostname));
            continue;
        }
        route_statuses.insert(route.domain_id.clone(), "active".into());
        logs.push(format!("healthy {} → {}", route.hostname, route.upstream));
    }

    write_state(
        &state_path,
        &EdgeState {
            last_generation: plan.generation,
            last_config: config,
        },
    );
    debug!(generation = plan.generation, "edge config active");
    logs.push("edge config active".into());
    ObservedEdge {
        generation: plan.generation,
        status: "active".into(),
        message: unhealthy.join("; "),
        log_lines: logs,
        route_statuses,
    }
}

fn admin_listen_override() -> String {
    std::env::var("NORIX_CADDY_ADMIN_LISTEN").unwrap_or_default()
}

/// The admin API has no authentication, so Norix never opens it wider than the operator did (#369).
/// It keeps the settings Caddy already has. `None` leaves Caddy its own default: `CADDY_ADMIN` or
/// `localhost:2019`.
fn admin_config(current_config: &str, listen_override: &str) -> Option<Value> {
    let current = serde_json::from_str::<Value>(current_config)
        .ok()
        .and_then(|config| config.get("admin").cloned())
        .filter(Value::is_object);
    let listen = listen_override.trim();
    if listen.is_empty() {
        return current;
    }
    let mut admin = current.unwrap_or_else(|| json!({}));
    admin["listen"] = json!(listen);
    Some(admin)
}

/// The panel shares ports 80 and 443 with the apps (#518), so its route goes in every config.
#[derive(Debug, Clone)]
pub struct Panel {
    domain: String,
    upstream: String,
    acme_ca: String,
}

impl Panel {
    pub fn from_env() -> Option<Self> {
        let var = |name: &str| std::env::var(name).unwrap_or_default().trim().to_string();
        let domain = var("NORIX_PANEL_DOMAIN").to_ascii_lowercase();
        let upstream = var("NORIX_PANEL_UPSTREAM");
        (!domain.is_empty() && !upstream.is_empty()).then(|| Self {
            domain,
            upstream,
            acme_ca: var("NORIX_ACME_CA"),
        })
    }
}

/// The agent that the installer starts next to the control plane.
pub fn next_to_panel() -> bool {
    std::env::var("NORIX_PANEL_UPSTREAM").is_ok_and(|upstream| !upstream.trim().is_empty())
}

/// Puts the panel in Caddy when it is not there: at the first start, after its domain changes, or if
/// Caddy lost its configuration. It also brings back the routes of the apps from the last good one.
pub async fn keep_panel(workdir: PathBuf) {
    let Some(panel) = Panel::from_env() else {
        return;
    };
    let client = Client::builder()
        .timeout(Duration::from_secs(10))
        .build()
        .unwrap_or_else(|_| Client::new());
    let mut reported = false;
    loop {
        match put_panel(&client, "http://127.0.0.1:2019", &panel, &workdir).await {
            Ok(changed) => {
                if changed {
                    info!(domain = %panel.domain, "panel published");
                }
                reported = false;
            }
            Err(error) if !reported => {
                warn!(%error, domain = %panel.domain, "could not publish the panel; trying again");
                reported = true;
            }
            Err(_) => {}
        }
        tokio::time::sleep(Duration::from_secs(10)).await;
    }
}

async fn put_panel(client: &Client, admin: &str, panel: &Panel, workdir: &Path) -> Result<bool> {
    let live = fetch_config(client, admin).await?;
    if hosts(&live).contains(&panel.domain) && live.contains(REST_ID) {
        return Ok(false);
    }
    let saved = read_state(&edge_state_path(workdir)).last_config;
    let current = if live.contains("\"norix\"") {
        &live
    } else {
        &saved
    };
    let config = add_panel(
        current,
        panel,
        admin_config(&live, &admin_listen_override()),
    )?;
    load_config(client, admin, &config).await?;
    Ok(true)
}

/// Every host that a config serves.
fn hosts(config: &str) -> Vec<String> {
    let config: Value = serde_json::from_str(config).unwrap_or_default();
    let servers = config.pointer("/apps/http/servers").cloned();
    let mut hosts = Vec::new();
    for server in servers
        .iter()
        .filter_map(Value::as_object)
        .flat_map(|servers| servers.values())
    {
        for route in server["routes"].as_array().into_iter().flatten() {
            for matcher in route["match"].as_array().into_iter().flatten() {
                for host in matcher["host"].as_array().into_iter().flatten() {
                    hosts.extend(host.as_str().map(String::from));
                }
            }
        }
    }
    hosts
}

/// Adds the panel to a config made by `build_config`, or to an empty one.
fn add_panel(current: &str, panel: &Panel, admin: Option<Value>) -> Result<String> {
    let (panel_only, _, _) = build_config(&DesiredEdgePlan::default(), Some(panel), admin)?;
    let mut config: Value = serde_json::from_str(&panel_only)?;
    let current: Value = serde_json::from_str(current).unwrap_or_default();
    let is_panel = |item: &Value| {
        item["@id"]
            .as_str()
            .is_some_and(|id| id.starts_with(PANEL_ID))
    };
    let copy = |config: &mut Value, path: &str, keep_last: usize| {
        let Some(items) = current.pointer(path).and_then(Value::as_array) else {
            return;
        };
        let items = items.iter().filter(|item| !is_panel(item)).cloned();
        if let Some(target) = config.pointer_mut(path).and_then(Value::as_array_mut) {
            // The current one already ends with the answer for unknown hosts.
            target.truncate(target.len() - keep_last);
            target.extend(items);
        }
    };
    copy(&mut config, "/apps/http/servers/norix/routes", 1);
    copy(&mut config, "/apps/tls/automation/policies", 0);
    // The first one that matches is the one, and these match everything.
    for (path, after) in [
        ("/apps/http/servers/norix/routes", 1),
        ("/apps/tls/automation/policies", 0),
    ] {
        let items = config.pointer_mut(path).and_then(Value::as_array_mut);
        let Some(items) = items else { continue };
        let is_rest = |item: &Value| {
            let id = item["@id"].as_str();
            id.is_some_and(|id| id.starts_with(REST_ID))
        };
        if let Some(at) = items.iter().position(is_rest) {
            let rest = items.remove(at);
            items.insert(items.len().saturating_sub(after), rest);
        }
    }
    Ok(config.to_string())
}

const PANEL_ID: &str = "norix-panel";
/// The names that are not of an app: they can be of a port of a sandbox (#437), and only the panel knows.
const REST_ID: &str = "norix-panel-rest";

/// Names that no public authority can certify.
fn is_local_name(host: &str) -> bool {
    let local = [
        "localhost",
        "local",
        "internal",
        "test",
        "example",
        "invalid",
        "lan",
        "home",
        "arpa",
    ];
    host.parse::<std::net::IpAddr>().is_ok()
        || !host.contains('.')
        || host
            .rsplit('.')
            .next()
            .is_some_and(|last| local.contains(&last))
}

/// Public hosts answer on port 80 only to send the browser to HTTPS.
fn https_redirect(hosts: &[String]) -> Value {
    json!({
        "match": [{"host": hosts, "protocol": "http"}],
        "handle": [{
            "handler": "static_response",
            "status_code": 308,
            "headers": {"Location": ["https://{http.request.host}{http.request.uri}"]}
        }],
        "terminal": true
    })
}

fn acme_issuer(ca: &str) -> Value {
    let mut issuer = json!({"module": "acme"});
    if !ca.is_empty() {
        issuer["ca"] = json!(ca);
    }
    let email = std::env::var("NORIX_ACME_EMAIL").unwrap_or_default();
    if !email.trim().is_empty() {
        issuer["email"] = json!(email.trim());
    }
    issuer
}

/// Sends the traffic of a domain to its replicas. A request waits a few seconds for a container
/// that is starting, and the reloads for other apps do not close open WebSockets.
fn app_proxy(route: &DesiredEdgeRoute) -> Value {
    let upstreams = if route.upstreams.is_empty() {
        std::slice::from_ref(&route.upstream)
    } else {
        &route.upstreams
    };
    let dials: Vec<Value> = upstreams
        .iter()
        .map(|upstream| {
            let dial = upstream
                .trim_start_matches("http://")
                .trim_start_matches("https://");
            json!({"dial": dial})
        })
        .collect();
    let mut proxy = json!({
        "handler": "reverse_proxy",
        "upstreams": dials,
        "load_balancing": {
            "selection_policy": {"policy": "round_robin"},
            "try_duration": "5s"
        },
        "stream_close_delay": "5m"
    });
    if dials.len() > 1 {
        // A replica that refuses connections gets no traffic for a while.
        proxy["health_checks"] = json!({"passive": {"fail_duration": "10s"}});
    }
    proxy
}

fn build_config(
    plan: &DesiredEdgePlan,
    panel: Option<&Panel>,
    admin: Option<Value>,
) -> Result<(String, HashMap<String, String>, Vec<String>)> {
    let mut logs = Vec::new();
    let mut route_statuses = HashMap::new();
    let mut routes: Vec<Value> = Vec::new();
    let mut internal_hosts = Vec::new();
    let mut acme_hosts = Vec::new();
    let mut policies = Vec::new();

    if let Some(panel) = panel {
        let host = std::slice::from_ref(&panel.domain);
        let mut redirect = https_redirect(host);
        redirect["@id"] = json!(format!("{PANEL_ID}-redirect"));
        routes.push(redirect);
        routes.push(json!({
            "@id": PANEL_ID,
            "match": [{"host": host}],
            "handle": [
                {"handler": "encode", "encodings": {"gzip": {}}},
                {"handler": "reverse_proxy", "upstreams": [{"dial": panel.upstream}]}
            ],
            "terminal": true
        }));
        let issuer = if is_local_name(&panel.domain) {
            json!({"module": "internal"})
        } else {
            acme_issuer(&panel.acme_ca)
        };
        policies.push(json!({
            "@id": format!("{PANEL_ID}-tls"),
            "subjects": host,
            "issuers": [issuer]
        }));
    }

    for route in &plan.routes {
        if route.action == "delete" {
            route_statuses.insert(route.domain_id.clone(), "deleted".into());
            logs.push(format!("delete {}", route.hostname));
            continue;
        }
        if route.upstream.is_empty() {
            route_statuses.insert(route.domain_id.clone(), "failed".into());
            logs.push(format!("skip {} (no upstream)", route.hostname));
            continue;
        }
        routes.push(json!({
            "match": [{"host": [route.hostname]}],
            "handle": [app_proxy(route)]
        }));
        if route.tls_mode == "acme" {
            acme_hosts.push(route.hostname.clone());
        } else {
            internal_hosts.push(route.hostname.clone());
        }
        route_statuses.insert(route.domain_id.clone(), "provisioning".into());
        logs.push(format!(
            "route {} tls={} upstream={}",
            route.hostname, route.tls_mode, route.upstream
        ));
    }
    if !acme_hosts.is_empty() {
        routes.insert(0, https_redirect(&acme_hosts));
    }
    if let Some(panel) = panel {
        routes.push(json!({
            "@id": REST_ID,
            "handle": [{
                "handler": "reverse_proxy",
                "upstreams": [{"dial": panel.upstream}],
                "headers": {"request": {"set": {"X-Norix-Edge": ["1"]}}}
            }],
            "terminal": true
        }));
    }
    routes.push(json!({
        "handle": [{
            "handler": "static_response",
            "body": "norix edge",
            "status_code": 200
        }]
    }));

    let mut apps = json!({
        "http": {
            "servers": {
                "norix": {
                    "listen": [":80", ":443"],
                    "routes": routes
                }
            }
        }
    });

    if !internal_hosts.is_empty() {
        policies.push(json!({
            "subjects": internal_hosts,
            "issuers": [{"module": "internal"}]
        }));
    }
    if !acme_hosts.is_empty() {
        policies.push(json!({
            "subjects": acme_hosts,
            "issuers": [acme_issuer(&plan.acme_ca)]
        }));
    }
    if let Some(panel) = panel {
        policies.push(json!({
            "@id": format!("{REST_ID}-tls"),
            "on_demand": true,
            "issuers": [acme_issuer(&panel.acme_ca)]
        }));
    }
    if !policies.is_empty() {
        apps["tls"] = json!({"automation": {"policies": policies}});
    }
    if let Some(panel) = panel {
        // Only for the ports that are open now: the panel says which ones.
        let ask = format!("http://{}/api/sandbox-domains/ask", panel.upstream);
        apps["tls"]["automation"]["on_demand"] =
            json!({"permission": {"module": "http", "endpoint": ask}});
    }

    let mut payload = json!({"apps": apps});
    if let Some(admin) = admin {
        payload["admin"] = admin;
    }
    Ok((payload.to_string(), route_statuses, logs))
}

fn fail_all(plan: &DesiredEdgePlan) -> HashMap<String, String> {
    plan.routes
        .iter()
        .map(|route| (route.domain_id.clone(), "failed".into()))
        .collect()
}

async fn ping_caddy(client: &Client, admin: &str) -> Result<()> {
    let response = client
        .get(format!("{admin}/config/"))
        .send()
        .await
        .context("caddy ping")?;
    if !response.status().is_success() {
        bail!("status {}", response.status());
    }
    Ok(())
}

async fn fetch_config(client: &Client, admin: &str) -> Result<String> {
    let response = client
        .get(format!("{admin}/config/"))
        .send()
        .await
        .context("fetch caddy config")?;
    let status = response.status();
    let body = response.text().await.unwrap_or_default();
    if !status.is_success() {
        bail!("status {status}");
    }
    Ok(body)
}

async fn load_config(client: &Client, admin: &str, config: &str) -> Result<()> {
    let response = client
        .post(format!("{admin}/load"))
        .header("Content-Type", "application/json")
        .body(config.to_string())
        .send()
        .await
        .context("load caddy config")?;
    let status = response.status();
    let body = response.text().await.unwrap_or_default();
    if !status.is_success() {
        bail!("load status {status}: {}", body.trim());
    }
    Ok(())
}

/// Docker DNS names on the project network are not resolvable from the agent.
fn agent_can_probe_upstream(upstream: &str) -> bool {
    let host = upstream
        .trim_start_matches("https://")
        .trim_start_matches("http://")
        .split('/')
        .next()
        .unwrap_or("");
    let host = host.rsplit_once(':').map(|(h, _)| h).unwrap_or(host);
    matches!(
        host,
        "localhost" | "127.0.0.1" | "::1" | "host.docker.internal"
    ) || host.parse::<std::net::IpAddr>().is_ok()
}

fn of_a_door(upstream: &str) -> bool {
    let port = upstream.rsplit_once(':').map(|(_, port)| port);
    let port = port.and_then(|port| port.trim_end_matches('/').parse().ok());
    crate::idle::doors().is_some_and(|doors| port.is_some_and(|port| doors.has(port)))
}

async fn health_check(client: &Client, upstream: &str) -> Result<()> {
    let response = client
        .get(upstream)
        .timeout(Duration::from_secs(3))
        .send()
        .await
        .context("health check")?;
    if response.status().as_u16() >= 500 {
        bail!("upstream status {}", response.status());
    }
    Ok(())
}

/// The state has the whole Caddy config. `/tmp` is not safe for it: any local user can create the
/// directory first (#370).
fn edge_state_path(workdir: &Path) -> PathBuf {
    let result = match std::env::var("NORIX_EDGE_STATE_DIR") {
        Ok(dir) if !dir.trim().is_empty() => {
            let dir = PathBuf::from(dir);
            create_private_dir(&dir).map(|()| dir)
        }
        _ => {
            let dir = workdir.join("edge");
            private_dir(&dir).map(|()| dir)
        }
    };
    result
        .unwrap_or_else(|error| {
            warn!(%error, "could not create the edge state directory");
            workdir.to_path_buf()
        })
        .join("state.json")
}

fn read_state(path: &Path) -> EdgeState {
    std::fs::read_to_string(path)
        .ok()
        .and_then(|raw| serde_json::from_str(&raw).ok())
        .unwrap_or_default()
}

fn write_state(path: &Path, state: &EdgeState) {
    if let Ok(raw) = serde_json::to_string_pretty(state) {
        if let Err(error) = write_private(path, raw) {
            warn!(%error, "could not save the edge state");
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn state_is_private_and_inside_the_workdir() {
        let workdir = std::env::temp_dir().join(format!("norix-edge-{}", std::process::id()));
        let path = edge_state_path(&workdir);
        assert_eq!(path, workdir.join("edge/state.json"));
        write_state(&path, &EdgeState::default());
        assert_eq!(crate::fsutil::mode(&path), 0o600);
        assert_eq!(crate::fsutil::mode(&workdir.join("edge")), 0o700);
        std::fs::remove_dir_all(&workdir).unwrap();
    }

    #[test]
    fn admin_api_is_never_opened_by_norix() {
        let previous = r#"{"admin":{"listen":"10.0.0.5:2019","enforce_origin":true},"apps":{}}"#;
        for (current, listen, want) in [
            ("", "", None),
            ("null", "", None),
            ("{\"apps\":{}}", " ", None),
            (
                previous,
                "",
                Some(json!({"listen": "10.0.0.5:2019", "enforce_origin": true})),
            ),
            (
                previous,
                "127.0.0.1:2019",
                Some(json!({"listen": "127.0.0.1:2019", "enforce_origin": true})),
            ),
            (
                "null",
                "127.0.0.1:2019",
                Some(json!({"listen": "127.0.0.1:2019"})),
            ),
        ] {
            let admin = admin_config(current, listen);
            assert_eq!(admin, want, "current={current} listen={listen}");
            let (config, _, _) = build_config(&DesiredEdgePlan::default(), None, admin).unwrap();
            let config: Value = serde_json::from_str(&config).unwrap();
            assert_eq!(config.get("admin").cloned(), want);
            assert!(config["apps"]["http"]["servers"]["norix"].is_object());
        }
    }

    fn panel(domain: &str) -> Panel {
        Panel {
            domain: domain.into(),
            upstream: "127.0.0.1:8000".into(),
            acme_ca: String::new(),
        }
    }

    fn plan(hosts: &[(&str, &str)]) -> DesiredEdgePlan {
        let routes = hosts
            .iter()
            .map(|(host, tls)| {
                json!({"domainId": host, "hostname": host, "upstream": "http://127.0.0.1:20000",
                       "tlsMode": tls, "action": "upsert"})
            })
            .collect::<Vec<_>>();
        serde_json::from_value(json!({"generation": 1, "routes": routes})).unwrap()
    }

    #[test]
    fn a_domain_reaches_every_ready_replica() {
        let dials = |plan: &DesiredEdgePlan| {
            let (config, _, _) = build_config(plan, None, None).unwrap();
            let config: Value = serde_json::from_str(&config).unwrap();
            let proxy =
                config["apps"]["http"]["servers"]["norix"]["routes"][0]["handle"][0].clone();
            let dials: Vec<String> = proxy["upstreams"]
                .as_array()
                .unwrap()
                .iter()
                .map(|u| u["dial"].as_str().unwrap().to_string())
                .collect();
            (dials, proxy.get("health_checks").is_some())
        };
        let mut plan = plan(&[("b.localhost", "internal")]);
        // A control plane that only knows one upstream.
        assert_eq!(dials(&plan), (vec!["127.0.0.1:20000".into()], false));
        plan.routes[0].upstreams = vec![
            "http://127.0.0.1:20000".into(),
            "http://127.0.0.1:20001".into(),
        ];
        assert_eq!(
            dials(&plan),
            (
                vec!["127.0.0.1:20000".into(), "127.0.0.1:20001".into()],
                true
            )
        );
    }

    #[test]
    fn the_routes_of_the_apps_never_remove_the_panel() {
        let plan = plan(&[("a.example.com", "acme"), ("b.localhost", "internal")]);
        let (config, _, _) = build_config(&plan, Some(&panel("p.example.com")), None).unwrap();
        for host in ["p.example.com", "a.example.com", "b.localhost"] {
            assert!(hosts(&config).contains(&host.to_string()), "{config}");
        }
        let config: Value = serde_json::from_str(&config).unwrap();
        let routes = config
            .pointer("/apps/http/servers/norix/routes")
            .unwrap()
            .as_array()
            .unwrap();
        // The ones for unknown hosts match everything, so they must be the last ones: the panel, that knows the names
        // of the sandboxes, and an answer without it.
        let open: Vec<_> = routes.iter().filter(|r| r.get("match").is_none()).collect();
        assert_eq!(open.len(), 2);
        assert_eq!(routes[routes.len() - 2]["@id"], REST_ID);
        assert!(routes.last().unwrap().get("match").is_none());
        // Plain HTTP only leads to HTTPS for public names; the local one keeps answering.
        let redirects = routes
            .iter()
            .filter(|r| r.pointer("/match/0/protocol").is_some())
            .map(|r| r["match"][0]["host"].to_string())
            .collect::<String>();
        assert!(redirects.contains("a.example.com") && redirects.contains("p.example.com"));
        assert!(!redirects.contains("b.localhost"));
    }

    #[test]
    fn a_new_panel_domain_keeps_the_apps() {
        let plan = plan(&[("a.example.com", "acme")]);
        let (old, _, _) = build_config(&plan, None, None).unwrap();
        let config = add_panel(&old, &panel("p.example.com"), None).unwrap();
        assert!(hosts(&config).contains(&"a.example.com".to_string()));
        assert!(hosts(&config).contains(&"p.example.com".to_string()));
        let policies = serde_json::from_str::<Value>(&config).unwrap();
        let policies = policies.pointer("/apps/tls/automation/policies").unwrap();
        let policies = policies.as_array().unwrap();
        assert_eq!(policies.len(), 3);
        assert_eq!(policies[2]["on_demand"], true);
        // Again, with the panel there already.
        let config = add_panel(&config, &panel("p.example.com"), None).unwrap();
        let config: Value = serde_json::from_str(&config).unwrap();
        let routes = config.pointer("/apps/http/servers/norix/routes").unwrap();
        let ids: Vec<_> = routes
            .as_array()
            .unwrap()
            .iter()
            .map(|r| r["@id"].as_str())
            .collect();
        assert_eq!(ids.iter().filter(|id| **id == Some(REST_ID)).count(), 1);
        assert_eq!(ids[ids.len() - 2], Some(REST_ID), "{ids:?}");
        let ask = config.pointer("/apps/tls/automation/on_demand/permission/endpoint");
        assert!(ask
            .unwrap()
            .as_str()
            .unwrap()
            .ends_with("/api/sandbox-domains/ask"));
        // An empty proxy gets at least the panel.
        let config = add_panel("", &panel("p.example.com"), None).unwrap();
        assert_eq!(hosts(&config), ["p.example.com", "p.example.com"]);
    }

    #[test]
    fn only_public_names_ask_for_a_public_certificate() {
        for host in ["panel.localhost", "norix.lan", "10.0.0.1", "server"] {
            assert!(is_local_name(host), "{host}");
        }
        assert!(!is_local_name("norix.example.com"));
    }
}
