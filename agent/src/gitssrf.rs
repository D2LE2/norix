//! Block SSRF via Git clone URLs (parity with control-plane `internal/gitssrf`, issue #4).
//!
//! Allowed schemes: `https://`, `ssh://`, and scp-like `user@host:path`.
//! After DNS lookup, loopback / RFC1918 / link-local / CGNAT / ULA are rejected
//! unless listed in `NORIX_GIT_SSRF_ALLOWLIST` (hostnames or CIDRs).

use std::env;
use std::net::{IpAddr, Ipv4Addr, Ipv6Addr, SocketAddr, ToSocketAddrs};
use std::str::FromStr;
use std::time::Duration;

use anyhow::{bail, Context, Result};
use reqwest::Url;

const ALLOWLIST_ENV: &str = "NORIX_GIT_SSRF_ALLOWLIST";

pub fn validate_git_url(raw: &str) -> Result<()> {
    let raw = raw.trim();
    if raw.is_empty() {
        bail!("git url is required");
    }
    let host = extract_host(raw)?;
    let allowlist = parse_allowlist(&env::var(ALLOWLIST_ENV).unwrap_or_default());
    if host_allowlisted(&host, &allowlist) {
        return Ok(());
    }
    checked_addresses(&host).map(drop)
}

/// The addresses that a name has now, all of them allowed.
fn checked_addresses(host: &str) -> Result<Vec<IpAddr>> {
    let allowlist = parse_allowlist(&env::var(ALLOWLIST_ENV).unwrap_or_default());
    if let Ok(ip) = IpAddr::from_str(host) {
        check_ip(ip, &allowlist).with_context(|| format!("git url host {host}"))?;
        return Ok(vec![ip]);
    }
    let any = host_allowlisted(host, &allowlist);

    // Resolve via std DNS (A/AAAA). ToSocketAddrs needs a port; 443 is unused for the check.
    let addrs: Vec<_> = format!("{host}:443")
        .to_socket_addrs()
        .with_context(|| format!("git url dns lookup {host:?}"))?
        .map(|a| a.ip())
        .collect();
    if addrs.is_empty() {
        bail!("git url dns lookup {host:?}: no addresses");
    }
    for ip in addrs.iter().filter(|_| !any) {
        check_ip(*ip, &allowlist)
            .with_context(|| format!("git url host {host} resolves to blocked address {ip}"))?;
    }
    Ok(addrs)
}

/// The address of a repository after its redirects, and the options that keep git there. Git follows a
/// redirect and looks up the name again without these checks (#678). `auth` is only for the first server.
/// When the server does not answer, the address stays the same and git says what is wrong.
pub async fn git_remote(raw: &str, auth: Option<&str>) -> Result<(String, Vec<String>)> {
    const QUESTION: &str = "/info/refs";
    let raw = raw.trim();
    if !raw.to_ascii_lowercase().starts_with("https://") {
        return Ok((raw.into(), Vec::new())); // ssh has no redirects
    }
    validate_git_url(raw)?;
    let first = Url::parse(raw).context("parse git url")?;
    let (mut url, mut moves) = (first.clone(), 0);
    let addresses = loop {
        let host = url.host_str().unwrap_or_default().to_string();
        let addresses = checked_addresses(host.trim_matches(['[', ']']))?;
        let next = match moves < 5 {
            true => {
                redirect(
                    &url,
                    &host,
                    &addresses,
                    auth.filter(|_| url.host() == first.host()),
                )
                .await
            }
            false => None,
        };
        let Some(mut next) = next else {
            break addresses;
        };
        let Some(path) = next.path().strip_suffix(QUESTION).map(String::from) else {
            break addresses; // a page to sign in
        };
        next.set_path(&path);
        next.set_query(None);
        if next.scheme() != "https" || next == url {
            break addresses;
        }
        if next.host() == first.host() {
            let _ = next.set_username(first.username());
            let _ = next.set_password(first.password());
        }
        (url, moves) = (next, moves + 1);
    };
    let mut options = vec!["-c".into(), "http.followRedirects=false".into()];
    if let Some(name) = url.domain() {
        let list: Vec<String> = addresses
            .iter()
            .map(|ip| match ip {
                IpAddr::V4(ip) => ip.to_string(),
                IpAddr::V6(ip) => format!("[{ip}]"),
            })
            .collect();
        let port = url.port_or_known_default().unwrap_or(443);
        options.push("-c".into());
        options.push(format!(
            "http.curloptResolve={name}:{port}:{}",
            list.join(",")
        ));
    }
    Ok((if moves == 0 { raw.into() } else { url.into() }, options))
}

/// Asks what git asks first, and returns where the server sends it.
async fn redirect(url: &Url, host: &str, addresses: &[IpAddr], auth: Option<&str>) -> Option<Url> {
    let mut question = url.clone();
    question.set_path(&format!("{}/info/refs", url.path().trim_end_matches('/')));
    question.set_query(Some("service=git-upload-pack"));
    let addresses: Vec<SocketAddr> = addresses.iter().map(|ip| (*ip, 0).into()).collect();
    let mut request = reqwest::Client::builder()
        .redirect(reqwest::redirect::Policy::none())
        .timeout(Duration::from_secs(30))
        .danger_accept_invalid_certs(cfg!(test))
        .resolve_to_addrs(host, &addresses)
        .build()
        .ok()?
        .get(question.clone())
        .header("User-Agent", "git/2 (norix)");
    if let Some(value) = auth {
        request = request.header("Authorization", value);
    }
    let answer = request.send().await.ok()?;
    if !answer.status().is_redirection() {
        return None;
    }
    question
        .join(answer.headers().get("Location")?.to_str().ok()?)
        .ok()
}

fn parse_allowlist(raw: &str) -> Vec<String> {
    raw.split(',')
        .map(|s| s.trim().to_ascii_lowercase())
        .filter(|s| !s.is_empty())
        .collect()
}

fn host_allowlisted(host: &str, allowlist: &[String]) -> bool {
    let h = host.to_ascii_lowercase();
    allowlist.iter().any(|e| e == &h)
}

fn extract_host(raw: &str) -> Result<String> {
    let lower = raw.to_ascii_lowercase();
    if lower.starts_with("https://") {
        return host_from_url(raw);
    }
    if lower.starts_with("http://") {
        bail!("git url scheme http is not allowed (use https)");
    }
    if lower.starts_with("ssh://") {
        return host_from_url(raw);
    }
    if lower.starts_with("file://") || lower.starts_with("git://") {
        let scheme = lower.split(':').next().unwrap_or("unknown");
        bail!("git url scheme {scheme} is not allowed");
    }
    if lower.contains("://") {
        let scheme = lower.split("://").next().unwrap_or("unknown");
        bail!("git url scheme {scheme} is not allowed");
    }
    parse_scp_host(raw)
}

fn host_from_url(raw: &str) -> Result<String> {
    // Minimal parse without pulling url crate: scheme://[userinfo@]host[:port][/…]
    let rest = raw
        .split_once("://")
        .map(|(_, r)| r)
        .ok_or_else(|| anyhow::anyhow!("parse git url: missing scheme"))?;
    let authority = rest.split(['/', '?', '#']).next().unwrap_or("");
    let hostport = authority.rsplit('@').next().unwrap_or("");
    // Two programs could find two different hosts here (#678).
    if authority.matches('@').count() > 1
        || authority.contains(|c: char| c == '\\' || c.is_whitespace())
        || hostport.contains('%')
    {
        bail!("git url has a host that is not clear");
    }
    let host = if hostport.starts_with('[') {
        hostport
            .trim_start_matches('[')
            .split(']')
            .next()
            .unwrap_or("")
            .to_string()
    } else {
        hostport.split(':').next().unwrap_or("").to_string()
    };
    if host.is_empty() {
        bail!("git url missing host");
    }
    Ok(host)
}

fn parse_scp_host(raw: &str) -> Result<String> {
    // Only what git reads in the same way as Norix: it takes the first `:`, and brackets (#678).
    let name = |text: &str| {
        let ok = |c: char| c.is_ascii_alphanumeric() || "._-".contains(c);
        !text.is_empty() && !text.starts_with(['-', '.']) && text.chars().all(ok)
    };
    let found = raw.split_once('@').and_then(|(user, rest)| {
        let host = match rest.strip_prefix('[') {
            Some(rest) => {
                let (ip, _) = rest.split_once("]:")?;
                Ipv6Addr::from_str(ip).ok().map(|_| ip)?
            }
            None => rest
                .split_once(':')
                .map(|(host, _)| host)
                .filter(|h| name(h))?,
        };
        name(user).then(|| host.to_string())
    });
    found.context("git url must be https://, ssh://, or scp-like user@host:path")
}

/// Where a request that a user asked for can go: the addresses that the name has now, all of them allowed.
/// `allow` is the list of the panel.
pub(crate) async fn addresses_outside(
    host: &str,
    port: u16,
    allow: &[String],
) -> Result<Vec<SocketAddr>> {
    let host = host.trim_matches(['[', ']']);
    let found: Vec<SocketAddr> = tokio::net::lookup_host((host, port))
        .await
        .with_context(|| format!("the name {host} has no address"))?
        .collect();
    if !host_allowlisted(host, allow) {
        for address in &found {
            check_ip(address.ip(), allow).with_context(|| format!("{host} cannot be used"))?;
        }
    }
    Ok(found)
}

/// Addresses of cloud providers that are inside a private range. A range in the allowlist does not open
/// them, only the address itself. The same list is in the panel.
const CLOUD_METADATA: [IpAddr; 5] = [
    IpAddr::V4(Ipv4Addr::new(169, 254, 169, 254)),
    IpAddr::V4(Ipv4Addr::new(169, 254, 170, 2)),
    IpAddr::V4(Ipv4Addr::new(100, 100, 100, 200)),
    IpAddr::V6(Ipv6Addr::new(0xfd00, 0xec2, 0, 0, 0, 0, 0, 0x254)),
    IpAddr::V6(Ipv6Addr::new(0xfd20, 0xce, 0, 0, 0, 0, 0, 0x254)),
];

fn check_ip(ip: IpAddr, allowlist: &[String]) -> Result<()> {
    let ip = ip.to_canonical();
    for entry in allowlist {
        if let Ok(allowed) = IpAddr::from_str(entry) {
            if allowed == ip {
                return Ok(());
            }
        }
        if cidr_contains(entry, ip) && !CLOUD_METADATA.contains(&ip) {
            return Ok(());
        }
    }
    if let Some(reason) = blocked_reason(ip) {
        bail!("{reason}");
    }
    Ok(())
}

fn cidr_contains(cidr: &str, ip: IpAddr) -> bool {
    let Some((base, bits)) = cidr.split_once('/') else {
        return false;
    };
    let Ok(prefix_len) = bits.parse::<u8>() else {
        return false;
    };
    match (IpAddr::from_str(base), ip) {
        (Ok(IpAddr::V4(base_ip)), IpAddr::V4(target)) => {
            if prefix_len > 32 {
                return false;
            }
            let mask = if prefix_len == 0 {
                0u32
            } else {
                u32::MAX << (32 - prefix_len)
            };
            (u32::from(base_ip) & mask) == (u32::from(target) & mask)
        }
        (Ok(IpAddr::V6(base_ip)), IpAddr::V6(target)) => {
            if prefix_len > 128 {
                return false;
            }
            let base_bytes = base_ip.octets();
            let target_bytes = target.octets();
            let full = (prefix_len / 8) as usize;
            let rem = prefix_len % 8;
            if base_bytes[..full] != target_bytes[..full] {
                return false;
            }
            if rem == 0 {
                return true;
            }
            let mask = 0xffu8 << (8 - rem);
            (base_bytes[full] & mask) == (target_bytes[full] & mask)
        }
        _ => false,
    }
}

fn blocked_reason(ip: IpAddr) -> Option<&'static str> {
    match ip {
        IpAddr::V4(v4) => blocked_v4(v4),
        IpAddr::V6(v6) => {
            if let Some(v4) = v6.to_ipv4_mapped() {
                return blocked_v4(v4);
            }
            // NAT64 (64:ff9b::/96) takes the packet to the IPv4 address that it has inside.
            if v6.segments()[..6] == [0x64, 0xff9b, 0, 0, 0, 0] {
                let bytes = v6.octets();
                return blocked_v4(Ipv4Addr::new(bytes[12], bytes[13], bytes[14], bytes[15]));
            }
            blocked_v6(v6)
        }
    }
}

fn blocked_v4(ip: Ipv4Addr) -> Option<&'static str> {
    if ip.is_loopback() {
        return Some("loopback addresses are not allowed");
    }
    if ip.is_unspecified() {
        return Some("unspecified addresses are not allowed");
    }
    if ip.is_link_local() {
        return Some("link-local / cloud metadata addresses are not allowed");
    }
    if ip.is_private() {
        return Some("private (RFC1918 / ULA) addresses are not allowed");
    }
    if ip.is_multicast() {
        return Some("multicast addresses are not allowed");
    }
    let octets = ip.octets();
    // CGNAT 100.64.0.0/10
    if octets[0] == 100 && (64..=127).contains(&octets[1]) {
        return Some("shared address space (CGNAT 100.64.0.0/10) is not allowed");
    }
    None
}

fn blocked_v6(ip: Ipv6Addr) -> Option<&'static str> {
    if ip.is_loopback() {
        return Some("loopback addresses are not allowed");
    }
    if ip.is_unspecified() {
        return Some("unspecified addresses are not allowed");
    }
    if (ip.segments()[0] & 0xffc0) == 0xfe80 {
        return Some("link-local addresses are not allowed");
    }
    // ULA fc00::/7
    if (ip.segments()[0] & 0xfe00) == 0xfc00 {
        return Some("private (RFC1918 / ULA) addresses are not allowed");
    }
    if ip.is_multicast() {
        return Some("multicast addresses are not allowed");
    }
    None
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn rejects_http_and_file() {
        assert!(validate_git_url("http://github.com/a/b.git").is_err());
        assert!(validate_git_url("file:///tmp/repo").is_err());
    }

    #[test]
    fn rejects_literal_private_and_metadata() {
        assert!(validate_git_url("https://127.0.0.1/repo.git").is_err());
        assert!(validate_git_url("https://10.0.0.1/repo.git").is_err());
        assert!(validate_git_url("https://169.254.169.254/latest").is_err());
        assert!(validate_git_url("https://[::1]/repo.git").is_err());
    }

    #[test]
    fn git_and_norix_see_the_same_host() {
        for url in [
            "git@10.0.0.5:x@github.com:y",
            "[git@127.0.0.1:5432]:x@github.com:y",
            "ssh://git@10.0.0.5:x@github.com/y",
            "https://github.com\\@10.0.0.5/y",
            "https://10.0.0.5?@github.com/y",
            "https://10.0.0.5#@github.com/y",
            "https://[64:ff9b::a9fe:a9fe]/y",
        ] {
            assert!(validate_git_url(url).is_err(), "{url}");
        }
        for (url, host) in [
            ("https://user:key@github.com/a/b.git", "github.com"),
            ("deploy_1@git.example.com:a/b@c.git", "git.example.com"),
            ("git@[2001:db8::1]:a", "2001:db8::1"),
        ] {
            assert_eq!(extract_host(url).unwrap(), host);
        }
    }

    /// A repository that moved keeps working, and nothing takes git to a private server (#678).
    #[tokio::test]
    async fn redirects_are_checked() {
        let dir = std::env::temp_dir().join(format!("norix-git-remote-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let script = r#"
import http.server, ssl, subprocess
subprocess.run("openssl req -x509 -newkey rsa:2048 -nodes -keyout k -out c -days 1 -subj /CN=localhost", shell=True, check=True, capture_output=True)
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        moved = {"/old/info/refs": "/new.git/info/refs", "/evil/info/refs": "https://127.0.0.1:1/x/info/refs", "/login/info/refs": "/sign-in"}
        to = moved.get(self.path.split("?")[0])
        self.send_response(302 if to else 401)
        if to: self.send_header("Location", to)
        self.send_header("Content-Length", "0"); self.end_headers()
    def log_message(self, *a): pass
s = http.server.HTTPServer(("127.0.0.1", 0), H)
c = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER); c.load_cert_chain("c", "k")
s.socket = c.wrap_socket(s.socket, server_side=True)
print(s.server_port, flush=True); s.serve_forever()"#;
        let mut server = std::process::Command::new("python3")
            .args(["-c", script])
            .current_dir(&dir)
            .stdout(std::process::Stdio::piped())
            .spawn()
            .unwrap();
        let mut port = String::new();
        let mut out = std::io::BufReader::new(server.stdout.take().unwrap());
        std::io::BufRead::read_line(&mut out, &mut port).unwrap();
        let base = format!("https://me:key@localhost:{}", port.trim());
        env::set_var(ALLOWLIST_ENV, "localhost");
        let mut answers = Vec::new();
        for path in ["old/", "evil", "login", "new.git"] {
            answers.push(git_remote(&format!("{base}/{path}"), None).await);
        }
        env::remove_var(ALLOWLIST_ENV);
        let _ = server.kill();
        let _ = server.wait();
        std::fs::remove_dir_all(&dir).unwrap();
        let (url, options) = answers[0].as_ref().unwrap();
        assert_eq!(*url, format!("{base}/new.git"));
        assert_eq!(options[1], "http.followRedirects=false");
        assert!(
            options[3].starts_with(&format!("http.curloptResolve=localhost:{}:", port.trim())),
            "{options:?}"
        );
        let evil = format!("{:#}", answers[1].as_ref().unwrap_err());
        assert!(evil.contains("loopback"), "{evil}");
        assert_eq!(answers[2].as_ref().unwrap().0, format!("{base}/login"));
        assert_eq!(answers[3].as_ref().unwrap().0, format!("{base}/new.git"));
    }

    #[test]
    fn extracts_scp_host() {
        assert_eq!(
            extract_host("git@github.com:org/repo.git").unwrap(),
            "github.com"
        );
    }
}
