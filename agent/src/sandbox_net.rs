//! The network of the sandboxes (#405): closed, and opened only to what the panel says.
//!
//! All of them are in one bridge where Docker does not let one reach another. The rules are of the server,
//! so nothing that runs inside can change them. A name like `example.com` works because this is also their
//! DNS: it answers only the allowed names, and opens their addresses before it answers.

use std::collections::HashMap;
use std::net::{IpAddr, Ipv4Addr, SocketAddr};
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::time::{Duration, Instant};

use anyhow::{ensure, Context, Result};
use tokio::net::UdpSocket;
use tokio::sync::{Mutex, Semaphore};
use tracing::{debug, warn};

use crate::egress::run;
use crate::sandbox::Wanted;
use crate::sandbox_broker::{self, Credential, PORT};
use crate::sandbox_panel::{self, Answer};
use crate::sandbox_watch::{Limits, Reach, Sample, Signal, Watch};

pub(crate) const NETWORK: &str = "norix-sandboxes";
pub(crate) const BRIDGE: &str = "norix-sbx0";
/// The first one that no other network of the server uses.
const SUBNETS: [&str; 4] = [
    "10.213.0.0/20",
    "10.214.0.0/20",
    "10.87.0.0/20",
    "172.29.0.0/20",
];
/// What one sandbox sends to another of its session, for the rules of Docker.
const TOGETHER: &str = "0x4e5831";
/// Programs keep the address of a name for longer than its DNS says.
const SHORTEST: u32 = 300;
/// Each new address writes the rules of all the sandboxes again.
const MOST_FOUND: usize = 1024;
const MOST_QUESTIONS: usize = 16;
/// Names of one sandbox that wait for a person. The panel has the same limit.
const MOST_WAITING: usize = 20;
/// Always closed: this server, the networks around it, and the data of the cloud. The only exception is one
/// address with its port (`is_exception`). 168.63.129.16 is the one of Azure, in a public range.
const PRIVATE: &str =
    "{ 0.0.0.0/8, 10.0.0.0/8, 100.64.0.0/10, 127.0.0.0/8, 169.254.0.0/16, 168.63.129.16/32, 172.16.0.0/12, \
     192.0.0.0/24, 192.168.0.0/16, 198.18.0.0/15, 224.0.0.0/3 }";

#[derive(Debug, Clone, PartialEq)]
enum Allowed {
    Range(Ipv4Addr, u8, Option<u16>),
    /// In lower case. With `true`, only the names below it.
    Name(String, bool, Option<u16>),
}

/// `example.com`, `*.example.com`, `203.0.113.0/24`, and any of them with `:443`.
fn parse_allowed(text: &str) -> Option<Allowed> {
    let text = text.trim().to_ascii_lowercase();
    let (host, port) = match text.rsplit_once(':') {
        Some((host, port)) => (host, Some(port.parse::<u16>().ok().filter(|p| *p > 0)?)),
        None => (text.as_str(), None),
    };
    let (address, prefix) = match host.split_once('/') {
        Some((address, prefix)) => (address, prefix.parse::<u8>().ok().filter(|p| *p <= 32)?),
        None => (host, 32),
    };
    if let Ok(ip) = address.parse::<Ipv4Addr>() {
        return Some(Allowed::Range(ip, prefix, port));
    }
    let (name, below) = match host.strip_prefix("*.") {
        Some(name) => (name, true),
        None => (host, false),
    };
    let good = |part: &str| {
        !part.is_empty()
            && part.len() < 64
            && part
                .chars()
                .all(|c| c.is_ascii_alphanumeric() || c == '-' || c == '_')
    };
    (name.contains('.') && name.len() < 254 && name.split('.').all(good))
        .then(|| Allowed::Name(name.into(), below, port))
}

/// One address of a private network with its port, such as a model in the office. The panel lets only an
/// administrator add it.
fn is_exception(to: Ipv4Addr, prefix: u8, port: Option<u16>) -> bool {
    let [a, b, ..] = to.octets();
    prefix == 32 && port.is_some() && (to.is_private() || a == 100 && (64..128).contains(&b))
}

/// A model in a private network, as the exceptions of the sandboxes: one address with its port, that is not the panel.
pub(crate) async fn is_private_place(to: Ipv4Addr, port: u16, panel: &str) -> Result<bool> {
    let place = Allowed::Range(to, 32, Some(port));
    Ok(is_exception(to, 32, Some(port)) && !is_panel(&place, panel).await?)
}

/// Whether an exception is the panel, in the same private network as this node.
async fn is_panel(item: &Allowed, panel: &str) -> Result<bool> {
    let Allowed::Range(to, prefix, port @ Some(number)) = item else {
        return Ok(false);
    };
    if !is_exception(*to, *prefix, *port) {
        return Ok(false);
    }
    let url = reqwest::Url::parse(panel).context("the address of the panel")?;
    let host = url.host_str().context("the address of the panel")?;
    let port = url.port_or_known_default().unwrap_or(443);
    let mut found = tokio::net::lookup_host((host.trim_matches(['[', ']']), port))
        .await
        .context("look for the address of the panel")?;
    Ok(found.any(|address| address == SocketAddr::from((*to, *number))))
}

#[derive(Debug, Clone)]
pub(crate) struct Member {
    pub(crate) ip: Ipv4Addr,
    open: bool,
    allowed: Vec<Allowed>,
    /// Addresses of the names, with the port, until when.
    found: HashMap<(Ipv4Addr, Option<u16>), Instant>,
    pub(crate) credentials: Vec<Credential>,
    /// It can ask its model (#486).
    pub(crate) model: bool,
    /// Names that it can reach after a person says yes (#490).
    holds: Vec<Allowed>,
    /// The ones that wait, with their addresses. Their connections get no answer, so the kernel of the sandbox tries
    /// again for about two minutes: after a yes, they go on.
    waiting: HashMap<String, Vec<(Ipv4Addr, Option<u16>)>>,
    /// Its calls with them at the same time.
    pub(crate) calls: Arc<Semaphore>,
    /// The ones of the same session see each other (#488). Empty: nobody.
    session: String,
    name: String,
    /// Its questions to the DNS at the same time.
    questions: Arc<Semaphore>,
}

impl Member {
    /// `None`: this name is not allowed. Else, the ports that it can use.
    fn ports_of(&self, name: &str) -> Option<Vec<Option<u16>>> {
        if self.open {
            return Some(Vec::new());
        }
        ports_in(&self.allowed, name)
    }
}

fn ports_in(rules: &[Allowed], name: &str) -> Option<Vec<Option<u16>>> {
    let ports: Vec<Option<u16>> = rules
        .iter()
        .filter_map(|item| match item {
            Allowed::Name(host, below, port) => {
                let matches = if *below {
                    name.strip_suffix(host.as_str())
                        .is_some_and(|rest| rest.ends_with('.'))
                } else {
                    name == host
                };
                matches.then_some(*port)
            }
            Allowed::Range(..) => None,
        })
        .collect();
    (!ports.is_empty()).then_some(ports)
}

/// The card of a micro-VM. Its kernel belongs to the sandbox, so it could take any address.
#[derive(Debug, Clone, PartialEq)]
struct Card {
    name: String,
    mac: String,
    ip: Ipv4Addr,
}

/// One look at the network of all of them.
#[derive(Default)]
pub(crate) struct Looked {
    pub reached: Vec<Reach>,
    pub signals: Vec<Signal>,
    /// Bytes sent and received by each sandbox.
    pub traffic: HashMap<String, [u64; 2]>,
}

pub(crate) type Members = Arc<Mutex<HashMap<String, Member>>>;

pub(crate) struct Network {
    gateway: Ipv4Addr,
    prefix: u8,
    resolv: PathBuf,
    /// The address of the panel. It is never an exception.
    panel: String,
    members: Members,
    vms: crate::vm::Shared,
    /// By sandbox.
    cards: Mutex<HashMap<String, Card>>,
    /// The ones that see each other: `pairs`.
    together: Mutex<Vec<(Ipv4Addr, Ipv4Addr)>>,
    /// What they reach. The DNS also writes here.
    watch: Watching,
    /// Why no sandbox can have a credential.
    broker_problem: String,
}

pub(crate) type Watching = Arc<Mutex<Watch>>;

/// Before the rules of `render`: in a bridge, one card reaches the others without passing through the server.
/// Each one with each other one of its session, in both ways.
fn pairs(members: &HashMap<String, Member>) -> Vec<(Ipv4Addr, Ipv4Addr)> {
    let mut all: Vec<_> = members
        .values()
        .filter(|one| !one.session.is_empty())
        .flat_map(|one| {
            let others = members.values();
            let others = others.filter(|it| it.session == one.session && it.ip != one.ip);
            others.map(|other| (one.ip, other.ip))
        })
        .collect();
    all.sort_unstable();
    all
}

fn pairs_set(pairs: &[(Ipv4Addr, Ipv4Addr)]) -> String {
    let all: Vec<String> = pairs.iter().map(|(a, b)| format!("{a} . {b}")).collect();
    let elements = match all.len() {
        0 => String::new(),
        _ => format!(" elements = {{ {} }}", all.join(", ")),
    };
    format!("  set together {{ type ipv4_addr . ipv4_addr;{elements} }}\n")
}

fn render_cards<'a>(
    cards: impl Iterator<Item = &'a Card>,
    together: &[(Ipv4Addr, Ipv4Addr)],
) -> String {
    let mut rules = String::new();
    for Card { name, mac, ip } in cards {
        rules.push_str(&format!(
            "    iifname {name} ether saddr != {mac} drop
    iifname {name} ether type arp arp saddr ip != {ip} drop
    iifname {name} ether type ip ip saddr != {ip} drop
    iifname {name} ether type != {{ ip, arp }} drop\n"
        ));
    }
    format!(
        "table bridge norix_sandbox\ndelete table bridge norix_sandbox\ntable bridge norix_sandbox {{
{}  chain prerouting {{
    type filter hook prerouting priority -300; policy accept;
{rules}  }}
  chain forward {{
    type filter hook forward priority -10; policy accept;
    meta ibrname {BRIDGE} ether type ip ip saddr . ip daddr @together accept
    meta ibrname {BRIDGE} ether type arp arp saddr ip . arp daddr ip @together accept
    meta ibrname {BRIDGE} drop
  }}
}}\n",
        pairs_set(together)
    )
}

fn render(members: &HashMap<String, Member>, gateway: Ipv4Addr) -> String {
    let now = Instant::now();
    let (mut any, mut ports) = (Vec::new(), Vec::new());
    let (mut exceptions, mut public) = (String::new(), String::new());
    let (mut calls, mut waits) = (String::new(), String::new());
    for member in members.values() {
        let ip = member.ip;
        if member.model || !member.credentials.is_empty() {
            calls.push_str(&format!(
                "    ip saddr {ip} ip daddr {gateway} tcp dport {PORT} accept\n"
            ));
        }
        for ((to, port), until) in &member.found {
            let left = until.saturating_duration_since(now).as_secs();
            if left > 0 {
                match port {
                    Some(port) => ports.push(format!("{ip} . {to} . {port} timeout {left}s")),
                    None => any.push(format!("{ip} . {to} timeout {left}s")),
                }
            }
        }
        for (to, port) in member.waiting.values().flatten() {
            let port = port.map(|p| format!(" meta l4proto {{ tcp, udp }} th dport {p}"));
            waits.push_str(&format!(
                "    iifname {BRIDGE} ip saddr {ip} ip daddr {to}{} drop\n",
                port.unwrap_or_default()
            ));
        }
        for item in &member.allowed {
            if let Allowed::Range(to, prefix, port) = item {
                let rules = if is_exception(*to, *prefix, *port) {
                    &mut exceptions
                } else {
                    &mut public
                };
                let port = port.map(|p| format!(" meta l4proto {{ tcp, udp }} th dport {p}"));
                rules.push_str(&format!(
                    "    iifname {BRIDGE} ip saddr {ip} ip daddr {to}/{prefix}{} accept\n",
                    port.unwrap_or_default()
                ));
            }
        }
        if member.open {
            public.push_str(&format!("    iifname {BRIDGE} ip saddr {ip} accept\n"));
        }
    }
    let elements = |items: Vec<String>| match items.len() {
        0 => String::new(),
        _ => format!(" elements = {{ {} }}", items.join(", ")),
    };
    // `table` first, so that `delete` works when the table does not exist.
    format!(
        "table inet norix_sandbox\ndelete table inet norix_sandbox\ntable inet norix_sandbox {{
{}  set names {{ type ipv4_addr . ipv4_addr; flags timeout;{} }}
  set ports {{ type ipv4_addr . ipv4_addr . inet_service; flags timeout;{} }}
  chain forward {{
    type filter hook forward priority -10; policy accept;
    iifname != {BRIDGE} oifname != {BRIDGE} accept
    iifname {BRIDGE} oifname {BRIDGE} ip saddr . ip daddr @together meta mark set {TOGETHER} accept
    iifname {BRIDGE} oifname {BRIDGE} drop
    ct direction reply accept
{exceptions}    iifname {BRIDGE} ip daddr {PRIVATE} reject with icmpx type admin-prohibited
    iifname {BRIDGE} ip saddr . ip daddr @names accept
    iifname {BRIDGE} meta l4proto {{ tcp, udp }} ip saddr . ip daddr . th dport @ports accept
{public}{waits}    reject with icmpx type admin-prohibited
  }}
  chain questions {{
    type filter hook prerouting priority raw; policy accept;
    iifname {BRIDGE} ip daddr {gateway} udp dport 53 notrack
  }}
  chain answers {{
    type filter hook output priority raw; policy accept;
    oifname {BRIDGE} ip saddr {gateway} udp sport 53 notrack
  }}
  chain input {{
    type filter hook input priority -10; policy accept;
    iifname != {BRIDGE} accept
    ct direction reply accept
    ip daddr {gateway} udp dport 53 accept
{calls}    reject with icmpx type admin-prohibited
  }}
}}\n",
        pairs_set(&pairs(members)),
        elements(any),
        elements(ports),
    )
}

/// Docker closes this bridge too. Only what has the mark of the rules of above passes, so without them it is closed.
async fn together_with_docker() -> Result<()> {
    let rule = format!("DOCKER-USER -i {BRIDGE} -o {BRIDGE} -m mark --mark {TOGETHER} -j ACCEPT");
    let args = |what| -> Vec<&str> { [what].into_iter().chain(rule.split(' ')).collect() };
    if run("iptables", &args("-C"), None, false).await.is_err() {
        (run("iptables", &args("-I"), None, false).await)
            .context("the rule of Docker for the sandboxes of a session")?;
    }
    Ok(())
}

async fn write_rules(members: &HashMap<String, Member>, gateway: Ipv4Addr) -> Result<()> {
    run("nft", &["-f", "-"], Some(&render(members, gateway)), false).await?;
    Ok(())
}

async fn docker(args: &[&str]) -> Result<String> {
    Ok(run("docker", args, None, false).await?.trim().to_string())
}

impl Network {
    pub(crate) async fn start(workdir: &Path, panel: &str, vms: crate::vm::Shared) -> Result<Self> {
        // Without the rights for this, there is no network at all.
        run("nft", &["list", "tables"], None, false).await?;
        let format = "{{range .IPAM.Config}}{{.Subnet}} {{.Gateway}}{{end}}";
        let mut found = docker(&["network", "inspect", "-f", format, NETWORK]).await;
        if found.is_err() {
            let mut last = Ok(String::new());
            for subnet in SUBNETS {
                let gateway = subnet.replace(".0/20", ".1");
                last = docker(&[
                    "network",
                    "create",
                    "--subnet",
                    subnet,
                    "--gateway",
                    &gateway,
                    "-o",
                    &format!("com.docker.network.bridge.name={BRIDGE}"),
                    "-o",
                    "com.docker.network.bridge.enable_icc=false",
                    "--label",
                    "norix.sandboxes=1",
                    NETWORK,
                ])
                .await;
                if last.is_ok() {
                    break;
                }
            }
            last.context("create the network of the sandboxes")?;
            found = docker(&["network", "inspect", "-f", format, NETWORK]).await;
        }
        let text = found?;
        let (subnet, gateway) = text
            .split_once(' ')
            .context("read the network of the sandboxes")?;
        let prefix = subnet.split_once('/').and_then(|(_, p)| p.parse().ok());
        let broker = sandbox_broker::listen(gateway.parse()?).await;
        let network = Self {
            broker_problem: broker
                .as_ref()
                .map_or_else(|error| format!("{error:#}"), |_| String::new()),
            gateway: gateway.parse().context("the gateway of the sandboxes")?,
            prefix: prefix.context("the size of the network of the sandboxes")?,
            resolv: workdir.join("sandbox-resolv.conf"),
            panel: panel.into(),
            members: Members::default(),
            cards: Mutex::default(),
            together: Mutex::default(),
            watch: Watching::default(),
            vms,
        };
        // Closed for the ones that are running since before this agent.
        write_rules(&HashMap::new(), network.gateway).await?;
        std::fs::write(&network.resolv, format!("nameserver {}\n", network.gateway))?;
        let socket = UdpSocket::bind((network.gateway, 53))
            .await
            .with_context(|| format!("the DNS of the sandboxes, on {}:53", network.gateway))?;
        tokio::spawn(serve_dns(
            Arc::new(socket),
            Arc::clone(&network.members),
            Arc::clone(&network.watch),
            network.gateway,
        ));
        match broker {
            Ok(listener) => {
                let (members, watch) = (Arc::clone(&network.members), Arc::clone(&network.watch));
                tokio::spawn(sandbox_broker::serve(listener, members, watch));
            }
            Err(error) => {
                warn!(error = %format!("{error:#}"), "the sandboxes of this node cannot have credentials")
            }
        }
        Ok(network)
    }

    /// Opens what this sandbox can reach, and says how to connect its container.
    pub(crate) async fn allow(&self, item: &Wanted) -> Result<Vec<String>> {
        let (id, mode) = (item.id.as_str(), item.egress_mode.as_str());
        let (credentials, model) = (&item.credentials, item.model);
        ensure!(
            credentials.is_empty() && !model || self.broker_problem.is_empty(),
            "this node cannot add credentials to the calls of a sandbox: {}",
            self.broker_problem
        );
        let mut allowed = Vec::new();
        if mode == "restricted" {
            for text in &item.egress_allow {
                let item =
                    parse_allowed(text).with_context(|| format!("\"{text}\" is not an address"))?;
                if is_panel(&item, &self.panel).await? {
                    warn!(id, address = %text, "a sandbox cannot reach the panel: this address stays closed");
                    continue;
                }
                allowed.push(item);
            }
        }
        let mut members = self.members.lock().await;
        let ip = match members.get(id) {
            Some(member) => member.ip,
            None => self.choose(id, &members).await?,
        };
        let same = members.get(id).filter(|old| old.allowed == allowed);
        let mut waiting = members
            .get(id)
            .map(|old| old.waiting.clone())
            .unwrap_or_default();
        let holds = item
            .hold_addresses
            .iter()
            .filter_map(|text| parse_allowed(text));
        let mut member = Member {
            holds: holds.collect(),
            waiting: HashMap::new(),
            ip,
            open: mode == "open",
            found: same.map(|old| old.found.clone()).unwrap_or_default(),
            credentials: credentials.clone(),
            model,
            session: item.session.clone(),
            name: item.session_name.clone(),
            calls: members
                .get(id)
                .map_or_else(sandbox_broker::calls, |old| Arc::clone(&old.calls)),
            questions: members.get(id).map_or_else(
                || Arc::new(Semaphore::new(MOST_QUESTIONS)),
                |old| Arc::clone(&old.questions),
            ),
            allowed,
        };
        // What waited and is open now: the program does not ask for the name again.
        let until = Instant::now() + Duration::from_secs(SHORTEST.into());
        waiting.retain(|name, places| {
            let Some(ports) = member.ports_of(name) else {
                return true;
            };
            for (ip, _) in places {
                let all = ports.iter().map(|port| ((*ip, *port), until));
                member.found.extend(all);
            }
            false
        });
        member.waiting = waiting;
        members.insert(id.into(), member);
        write_rules(&members, self.gateway).await?;
        self.join(&members).await?;
        drop(members);
        Ok([
            "--network",
            NETWORK,
            "--ip",
            &ip.to_string(),
            // Docker has a DNS of its own in each container, at 127.0.0.11, also without resolv.conf. With a
            // local resolver in the node it would ask outside of these rules.
            "--dns",
            &self.gateway.to_string(),
            "-v",
            &format!("{}:/etc/resolv.conf:ro", self.resolv.display()),
        ]
        .map(String::from)
        .into())
    }

    /// The address that the container has, or one that nobody has. Stopped ones keep theirs.
    async fn choose(&self, id: &str, members: &HashMap<String, Member>) -> Result<Ipv4Addr> {
        let format = "{{index .Config.Labels \"norix.sandbox_id\"}} {{range .NetworkSettings.Networks}}{{with .IPAMConfig}}{{.IPv4Address}}{{end}}{{end}}";
        let ids = docker(&["ps", "-aq", "--filter", "label=norix.sandbox_id"]).await?;
        let mut used: Vec<Ipv4Addr> = members.values().map(|member| member.ip).collect();
        for (owner, ip) in self.vms.addresses() {
            if owner == id {
                return Ok(ip);
            }
            used.push(ip);
        }
        if !ids.is_empty() {
            let mut args = vec!["inspect", "-f", format];
            args.extend(ids.split_whitespace());
            for line in run("docker", &args, None, true).await?.lines() {
                let (owner, ip) = line.split_once(' ').unwrap_or_default();
                if let Ok(ip) = ip.trim().parse() {
                    if owner == id {
                        return Ok(ip);
                    }
                    used.push(ip);
                }
            }
        }
        let first = u32::from(self.gateway);
        let last = first | (u32::MAX >> self.prefix);
        (first + 1..last)
            .map(Ipv4Addr::from)
            .find(|ip| !used.contains(ip))
            .context("the network of the sandboxes is full")
    }

    /// What the sandboxes reached since the last look, and what is strange.
    pub(crate) async fn look(&self, limits: &Limits) -> Result<Looked> {
        let members: HashMap<Ipv4Addr, String> = {
            let members = self.members.lock().await;
            let all = members.iter().map(|(id, member)| (member.ip, id.clone()));
            all.collect()
        };
        let mut watch = self.watch.lock().await;
        if !watch.there().await {
            watch.start(limits).await?;
        }
        let (reached, signals) = watch.look(&members).await?;
        let traffic = watch.count(&members).await?;
        watch.prepare(limits).await?;
        watch.forget(|id| members.values().any(|it| it == id));
        Ok(Looked {
            reached,
            signals,
            traffic,
        })
    }

    pub(crate) async fn mining(&self, looked: &mut Looked, sample: &Sample, cpus: i32) {
        let address = self.address(&sample.id).await.ok();
        let mut watch = self.watch.lock().await;
        watch.mining(&mut looked.signals, sample, cpus, address);
    }

    /// The gateway and the size of the network, for a micro-VM that has no Docker to tell it.
    pub(crate) fn way_out(&self) -> (String, u8) {
        (self.gateway.to_string(), self.prefix)
    }

    /// Makes the card of a micro-VM. Only that user can open it, and only that address can leave it.
    pub(crate) async fn plug(&self, name: &str, mac: &str, ip: Ipv4Addr, user: u32) -> Result<()> {
        self.guard(name, mac, ip).await?;
        let _ = run("ip", &["link", "delete", name], None, true).await;
        let user = user.to_string();
        let add = [
            "tuntap", "add", "dev", name, "mode", "tap", "user", &user, "vnet_hdr",
        ];
        run("ip", &add, None, false).await?;
        let up = ["link", "set", "dev", name, "master", BRIDGE, "up"];
        run("ip", &up, None, false).await?;
        Ok(())
    }

    /// Opens the way between the ones of each session.
    async fn join(&self, members: &HashMap<String, Member>) -> Result<()> {
        let now = pairs(members);
        let alone = now.is_empty();
        if std::mem::replace(&mut *self.together.lock().await, now.clone()) == now {
            return Ok(());
        }
        if !alone {
            together_with_docker().await?;
        }
        let no_cards = self.cards.lock().await.is_empty();
        if no_cards {
            return Ok(());
        }
        self.write_cards().await
    }

    async fn write_cards(&self) -> Result<()> {
        let cards = self.cards.lock().await;
        let rules = render_cards(cards.values(), &self.together.lock().await);
        (run("nft", &["-f", "-"], Some(&rules), false).await).context("the rules for micro-VMs")?;
        Ok(())
    }

    async fn guard(&self, name: &str, mac: &str, ip: Ipv4Addr) -> Result<()> {
        let card = Card {
            name: name.into(),
            mac: mac.into(),
            ip,
        };
        self.cards.lock().await.insert(name.into(), card);
        self.write_cards().await
    }

    /// The ones that are running since before this agent.
    pub(crate) async fn guard_again(&self) -> Result<()> {
        for (id, ip) in self.vms.addresses() {
            self.guard(&crate::vm::tap(&id), &crate::vm::mac(ip), ip)
                .await?;
        }
        Ok(())
    }

    /// It keeps its address, and reaches nothing.
    pub(crate) async fn close(&self, id: &str) {
        let mut members = self.members.lock().await;
        if let Some(member) = members.get_mut(id) {
            member.open = false;
            member.allowed.clear();
            member.found.clear();
            member.credentials.clear();
            member.session.clear();
            self.write(&members).await;
        }
    }

    pub(crate) async fn forget(&self, id: &str) {
        self.cards.lock().await.remove(&crate::vm::tap(id));
        let mut members = self.members.lock().await;
        if members.remove(id).is_some() {
            self.write(&members).await;
        }
    }

    /// Whoever loads the firewall of the server again can remove the rules, and without them the sandboxes are
    /// open.
    pub(crate) async fn repair(&self) {
        let table = ["list", "chain", "inet", "norix_sandbox", "input"];
        if run("nft", &table, None, false).await.is_err() {
            warn!("somebody removed the network rules of the sandboxes: writing them again");
            let members = self.members.lock().await;
            self.write(&members).await;
        }
        let table = ["list", "chain", "bridge", "norix_sandbox", "forward"];
        let cards = !self.cards.lock().await.is_empty();
        if cards && run("nft", &table, None, false).await.is_err() {
            warn!("somebody removed the rules of the micro-VMs: writing them again");
            if let Err(error) = self.write_cards().await {
                warn!(error = %format!("{error:#}"), "could not write the rules of the micro-VMs");
            }
        }
        if !self.together.lock().await.is_empty() {
            if let Err(error) = together_with_docker().await {
                warn!(error = %format!("{error:#}"), "the sandboxes of a session do not see each other");
            }
        }
    }

    async fn write(&self, members: &HashMap<String, Member>) {
        let written = write_rules(members, self.gateway).await;
        if let Err(error) = written.and(self.join(members).await) {
            warn!(error = %format!("{error:#}"), "could not close the network of a sandbox");
        }
    }

    pub(crate) async fn address(&self, id: &str) -> Result<Ipv4Addr> {
        let members = self.members.lock().await;
        Ok(members.get(id).context("the sandbox has no network")?.ip)
    }
}

/// NORIX_SANDBOX_DNS, or the servers of this machine, also one on itself.
fn upstream() -> Vec<SocketAddr> {
    if let Ok(ip) = std::env::var("NORIX_SANDBOX_DNS")
        .unwrap_or_default()
        .parse::<IpAddr>()
    {
        return vec![SocketAddr::new(ip, 53)];
    }
    let text = std::fs::read_to_string("/etc/resolv.conf").unwrap_or_default();
    text.lines()
        .filter_map(|line| line.trim().strip_prefix("nameserver"))
        .filter_map(|ip| ip.trim().parse::<IpAddr>().ok())
        .map(|ip| SocketAddr::new(ip, 53))
        .collect()
}

async fn serve_dns(socket: Arc<UdpSocket>, members: Members, watch: Watching, gateway: Ipv4Addr) {
    let mut buffer = [0u8; 1500];
    loop {
        let (count, from) = match socket.recv_from(&mut buffer).await {
            Ok(received) => received,
            Err(error) => {
                debug!(%error, "the DNS of the sandboxes");
                tokio::time::sleep(Duration::from_millis(50)).await;
                continue;
            }
        };
        // A sandbox that asks without end does not stop the others.
        let slot = members
            .lock()
            .await
            .values()
            .find(|member| IpAddr::V4(member.ip) == from.ip())
            .and_then(|member| Arc::clone(&member.questions).try_acquire_owned().ok());
        let Some(slot) = slot else {
            continue;
        };
        let (socket, members, watch, question) = (
            Arc::clone(&socket),
            Arc::clone(&members),
            Arc::clone(&watch),
            buffer[..count].to_vec(),
        );
        tokio::spawn(async move {
            let _slot = slot;
            if let Some(answer) = answer(&question, from.ip(), &members, &watch, gateway).await {
                let _ = socket.send_to(&answer, from).await;
            }
        });
    }
}

const NO_NAME: u8 = 3;
const FAILED: u8 = 2;

/// The same question with a result and no records.
fn refuse(question: &[u8], end: usize, code: u8) -> Vec<u8> {
    let mut out = question[..end].to_vec();
    out[2] = 0x80 | (question[2] & 0x01);
    out[3] = 0x80 | code;
    out[6..12].fill(0);
    out
}

/// The same question, with this address.
fn point(question: &[u8], end: usize, kind: u16, to: Ipv4Addr) -> Vec<u8> {
    let mut out = refuse(question, end, 0);
    if kind == 1 {
        out[7] = 1;
        out.extend([0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4]);
        out.extend(to.octets());
    }
    out
}

/// The addresses of a name, from the same servers as the sandboxes.
pub(crate) async fn find(name: &str) -> Vec<Ipv4Addr> {
    if let Ok(ip) = name.parse() {
        return vec![ip];
    }
    let mut question = vec![0, 0, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0];
    for part in name.split('.') {
        question.push(part.len().min(63) as u8);
        question.extend(part.bytes().take(63));
    }
    question.extend([0, 0, 1, 0, 1]);
    let end = question.len();
    let reply = ask(&question, end, upstream()).await;
    let found = reply.and_then(|reply| parse_addresses(&reply, end));
    found
        .unwrap_or_default()
        .into_iter()
        .map(|(ip, _)| ip)
        .collect()
}

/// As `PRIVATE`.
pub(crate) fn is_private(ip: Ipv4Addr) -> bool {
    let inside = |part: &str| {
        let (start, bits) = part.trim().split_once('/')?;
        let (start, bits): (Ipv4Addr, u32) = (start.parse().ok()?, bits.parse().ok()?);
        Some((u32::from(start) ^ u32::from(ip)) >> (32 - bits) == 0)
    };
    let list = PRIVATE.trim_matches(['{', '}', ' ']);
    list.split(',').any(|part| inside(part).unwrap_or(true))
}

/// The name in lower case, its type, and where the question ends.
fn parse_question(packet: &[u8]) -> Option<(String, u16, usize)> {
    if packet.len() < 17 || packet[2] & 0xf8 != 0 || packet[4..6] != [0, 1] {
        return None;
    }
    let (mut at, mut name) = (12, Vec::new());
    loop {
        let size = *packet.get(at)? as usize;
        at += 1;
        match size {
            0 => break,
            1..=63 => {
                name.push(String::from_utf8_lossy(packet.get(at..at + size)?).to_ascii_lowercase())
            }
            _ => return None,
        }
        at += size;
    }
    let kind = u16::from_be_bytes(packet.get(at..at + 2)?.try_into().ok()?);
    packet.get(at + 2..at + 4)?;
    Some((name.join("."), kind, at + 4))
}

/// The IPv4 addresses of an answer, and how long they are valid.
fn parse_addresses(packet: &[u8], question_end: usize) -> Option<Vec<(Ipv4Addr, u32)>> {
    let count = u16::from_be_bytes(packet.get(6..8)?.try_into().ok()?);
    let (mut at, mut out) = (question_end, Vec::new());
    for _ in 0..count {
        loop {
            let size = *packet.get(at)? as usize;
            at += 1;
            if size >= 0xc0 {
                at += 1;
                break;
            }
            if size == 0 {
                break;
            }
            at += size;
        }
        let head = packet.get(at..at + 10)?;
        let kind = u16::from_be_bytes([head[0], head[1]]);
        let ttl = u32::from_be_bytes([head[4], head[5], head[6], head[7]]);
        let size = u16::from_be_bytes([head[8], head[9]]) as usize;
        let data = packet.get(at + 10..at + 10 + size)?;
        if let (1, Ok(ip)) = (kind, <[u8; 4]>::try_from(data)) {
            out.push((Ipv4Addr::from(ip), ttl));
        }
        at += 10 + size;
    }
    Some(out)
}

async fn answer(
    question: &[u8],
    from: IpAddr,
    members: &Members,
    watch: &Watching,
    gateway: Ipv4Addr,
) -> Option<Vec<u8>> {
    let (name, kind, end) = parse_question(question)?;
    let (id, ports) = {
        let all = members;
        let members = all.lock().await;
        let (id, member) = members
            .iter()
            .find(|(_, member)| IpAddr::V4(member.ip) == from)?;
        if member.credentials.iter().any(|it| it.is(&name))
            || member.model && crate::sandbox_models::is(&name)
        {
            return Some(point(question, end, kind, gateway));
        }
        if let Some(name) = name.strip_suffix(".session") {
            // It is never asked outside: who is not there does not exist.
            let mut all = members.values();
            let other = all.find(|it| {
                !member.session.is_empty() && it.session == member.session && it.name == name
            });
            let Some(ip) = other.map(|it| it.ip) else {
                return Some(refuse(question, end, NO_NAME));
            };
            watch
                .lock()
                .await
                .named(member.ip, ip, &format!("{name}.session"));
            return Some(point(question, end, kind, ip));
        }
        match member.ports_of(&name) {
            Some(ports) => (id.clone(), ports),
            None if ports_in(&member.holds, &name).is_some() => {
                let id = id.clone();
                drop(members);
                return hold(question, end, kind, &name, &id, all, watch, gateway).await;
            }
            None => {
                watch.lock().await.refused(id, &name);
                return Some(refuse(question, end, NO_NAME));
            }
        }
    };
    // There is no IPv6 in this network.
    if kind == 28 {
        return Some(refuse(question, end, 0));
    }
    let Some(reply) = ask(question, end, upstream()).await else {
        return Some(refuse(question, end, FAILED));
    };
    let found = parse_addresses(&reply, end)?;
    if let IpAddr::V4(from) = from {
        let mut watch = watch.lock().await;
        for (ip, _) in &found {
            watch.named(from, *ip, &name);
        }
    }
    if ports.is_empty() {
        return Some(reply); // Everything is open.
    }
    let mut members = members.lock().await;
    let member = members.get_mut(&id)?;
    // The permission can be another one since the question.
    member.ports_of(&name)?;
    member.found.retain(|_, until| *until > Instant::now());
    if member.found.len() + found.len() * ports.len() > MOST_FOUND {
        return Some(refuse(question, end, FAILED));
    }
    let mut new = false;
    for (ip, ttl) in found {
        let until = Instant::now() + Duration::from_secs(ttl.clamp(SHORTEST, 86400).into());
        for port in &ports {
            new |= member
                .found
                .insert((ip, *port), until)
                .is_none_or(|old| old < Instant::now() + Duration::from_secs(60));
        }
    }
    if new {
        if let Err(error) = write_rules(&members, gateway).await {
            warn!(error = %format!("{error:#}"), %name, "could not open the address of a name");
            return Some(refuse(question, end, FAILED));
        }
    }
    Some(reply)
}

/// The name has its addresses, and nothing goes there until a person says yes.
#[allow(clippy::too_many_arguments)]
async fn hold(
    question: &[u8],
    end: usize,
    kind: u16,
    name: &str,
    id: &str,
    all: &Members,
    watch: &Watching,
    gateway: Ipv4Addr,
) -> Option<Vec<u8>> {
    // Only IPv4, and the name exists: the program asks for that one too.
    if kind != 1 {
        return Some(refuse(question, end, 0));
    }
    let Some(reply) = ask(question, end, upstream()).await else {
        return Some(refuse(question, end, FAILED));
    };
    let found = parse_addresses(&reply, end)?;
    let (from, first) = {
        let mut members = all.lock().await;
        let member = members.get_mut(id)?;
        let from = member.ip;
        // The rules can be other ones since the question.
        let ports = ports_in(&member.holds, name)?;
        if member.waiting.len() >= MOST_WAITING && !member.waiting.contains_key(name) {
            return Some(refuse(question, end, NO_NAME));
        }
        let places = found
            .iter()
            .take(16)
            .flat_map(|(ip, _)| ports.iter().map(|port| (*ip, *port)))
            .collect();
        let first = member.waiting.insert(name.into(), places).is_none();
        if let Err(error) = write_rules(&members, gateway).await {
            warn!(error = %format!("{error:#}"), %name, "could not hold the address of a name");
            return Some(refuse(question, end, FAILED));
        }
        (from, first)
    };
    for (ip, _) in &found {
        watch.lock().await.named(from, *ip, name);
    }
    if first {
        let (id, name) = (id.to_string(), name.to_string());
        let (all, watch) = (Arc::clone(all), Arc::clone(watch));
        tokio::spawn(async move {
            let answer = sandbox_panel::ask(&id, "address", &name, "").await;
            if answer == Answer::Yes {
                // The new list opens it, and takes it out of here. Without a list, nothing opens.
                tokio::time::sleep(Duration::from_secs(30)).await;
            } else {
                watch.lock().await.refused(&id, &name);
            }
            let mut members = all.lock().await;
            let waited = members
                .get_mut(&id)
                .and_then(|member| member.waiting.remove(&name));
            if waited.is_some() {
                // From now on its connections fail at once.
                if let Err(error) = write_rules(&members, gateway).await {
                    warn!(error = %format!("{error:#}"), %name, "could not close the address of a name");
                }
            }
        });
    }
    Some(reply)
}

/// Each server has two seconds.
async fn ask(question: &[u8], end: usize, servers: Vec<SocketAddr>) -> Option<Vec<u8>> {
    // Another number than the one that the sandbox chose: who knows it can send a false answer first.
    let mut sent = question.to_vec();
    sent[..2].copy_from_slice(&crate::compose_model::random_bytes(2).ok()?);
    for server in servers {
        let asked = async {
            let local: SocketAddr = if server.is_ipv4() {
                ([0, 0, 0, 0], 0).into()
            } else {
                ([0u16; 8], 0).into()
            };
            let socket = UdpSocket::bind(local).await?;
            socket.connect(server).await?;
            socket.send(&sent).await?;
            let mut buffer = vec![0u8; 4096];
            loop {
                let count = socket.recv(&mut buffer).await?;
                if count >= end
                    && buffer[..2] == sent[..2]
                    && buffer[12..end].eq_ignore_ascii_case(&sent[12..end])
                {
                    buffer.truncate(count);
                    buffer[..2].copy_from_slice(&question[..2]);
                    return Ok::<_, std::io::Error>(buffer);
                }
            }
        };
        if let Ok(Ok(reply)) = tokio::time::timeout(Duration::from_secs(2), asked).await {
            return Some(reply);
        }
    }
    None
}

#[cfg(test)]
mod tests {
    use super::*;

    fn question(name: &str, kind: u16) -> Vec<u8> {
        let mut out = vec![7, 7, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0];
        for part in name.split('.') {
            out.push(part.len() as u8);
            out.extend(part.as_bytes());
        }
        out.push(0);
        out.extend(kind.to_be_bytes());
        out.extend([0, 1]);
        out
    }

    #[test]
    fn what_can_be_allowed() {
        let name = |text: &str, below, port| Some(Allowed::Name(text.into(), below, port));
        assert_eq!(
            parse_allowed("Example.com"),
            name("example.com", false, None)
        );
        assert_eq!(
            parse_allowed("*.pypi.org:443"),
            name("pypi.org", true, Some(443))
        );
        assert_eq!(
            parse_allowed("203.0.113.0/24:80"),
            Some(Allowed::Range(Ipv4Addr::new(203, 0, 113, 0), 24, Some(80)))
        );
        for bad in [
            "",
            "localhost",
            "a b.com",
            "a.com:0",
            "1.2.3.4/40",
            "x;drop.com",
            "*",
            "a..com",
            "::1",
        ] {
            assert_eq!(parse_allowed(bad), None, "{bad}");
        }
    }

    #[test]
    fn only_the_allowed_names() {
        let allowed = ["example.com", "*.pypi.org:443"]
            .iter()
            .map(|t| parse_allowed(t).unwrap());
        let member = Member {
            session: String::new(),
            name: String::new(),
            credentials: Vec::new(),
            model: false,
            holds: Vec::new(),
            waiting: HashMap::new(),
            calls: sandbox_broker::calls(),
            ip: Ipv4Addr::new(10, 213, 0, 2),
            open: false,
            allowed: allowed.collect(),
            found: HashMap::new(),
            questions: Arc::new(Semaphore::new(1)),
        };
        assert_eq!(member.ports_of("example.com"), Some(vec![None]));
        assert_eq!(member.ports_of("files.pypi.org"), Some(vec![Some(443)]));
        for bad in [
            "pypi.org",
            "evilpypi.org",
            "a.example.com",
            "example.com.evil.net",
        ] {
            assert_eq!(member.ports_of(bad), None, "{bad}");
        }
        let rules = render(
            &HashMap::from([("a".into(), member)]),
            Ipv4Addr::new(10, 213, 0, 1),
        );
        assert!(!rules.contains("saddr 10.213.0.2 accept"), "{rules}");
    }

    #[test]
    fn a_private_address_opens_only_with_its_port() {
        let ip = Ipv4Addr::new(10, 213, 0, 2);
        let allow = [
            "192.168.1.20:11434",
            "192.168.1.21",
            "10.0.0.0/8:80",
            "169.254.169.254:80",
            "1.1.1.1",
        ];
        let allowed = allow
            .iter()
            .map(|text| parse_allowed(text).unwrap())
            .collect();
        let member = Member {
            session: String::new(),
            name: String::new(),
            credentials: Vec::new(),
            model: false,
            holds: Vec::new(),
            waiting: HashMap::new(),
            calls: sandbox_broker::calls(),
            ip,
            open: true,
            allowed,
            found: HashMap::new(),
            questions: Arc::new(Semaphore::new(1)),
        };
        let rules = render(
            &HashMap::from([("a".into(), member)]),
            Ipv4Addr::new(10, 213, 0, 1),
        );
        let (before, after) = rules
            .split_once(&format!("ip daddr {PRIVATE} reject"))
            .unwrap();
        // This one, and the ones of its session.
        assert_eq!(before.matches("ip daddr").count(), 2, "{rules}");
        assert!(before
            .contains("ip daddr 192.168.1.20/32 meta l4proto { tcp, udp } th dport 11434 accept"));
        assert!(
            after.contains("ip daddr 1.1.1.1/32 accept")
                && after.contains("saddr 10.213.0.2 accept")
        );
    }

    #[test]
    fn only_the_ones_of_a_session_see_each_other() {
        let member = |last: u8, session: &str| {
            let member = Member {
                session: session.into(),
                name: String::new(),
                ip: Ipv4Addr::new(10, 213, 0, last),
                open: false,
                allowed: vec![],
                found: HashMap::new(),
                credentials: vec![],
                model: false,
                holds: vec![],
                waiting: HashMap::new(),
                calls: sandbox_broker::calls(),
                questions: Arc::new(Semaphore::new(1)),
            };
            (last.to_string(), member)
        };
        let alone = HashMap::from([member(2, ""), member(3, ""), member(4, "one")]);
        assert!(pairs(&alone).is_empty());
        let all = HashMap::from([
            member(2, ""),
            member(3, "one"),
            member(4, "one"),
            member(5, "two"),
            member(6, "two"),
        ]);
        let set =
            "set together { type ipv4_addr . ipv4_addr; elements = { 10.213.0.3 . 10.213.0.4, \
            10.213.0.4 . 10.213.0.3, 10.213.0.5 . 10.213.0.6, 10.213.0.6 . 10.213.0.5 } }";
        assert!(pairs_set(&pairs(&all)).contains(set));
        let rules = render(&all, Ipv4Addr::new(10, 213, 0, 1));
        assert!(rules.contains(set));
        let (open, shut) = (
            rules.find("@together").unwrap(),
            rules.find("oifname norix-sbx0 drop").unwrap(),
        );
        assert!(open < shut, "{rules}");
    }

    #[test]
    fn a_micro_vm_has_one_address() {
        let card = Card {
            name: "nxva1".into(),
            mac: "02:4e:0a:d5:00:02".into(),
            ip: Ipv4Addr::new(10, 213, 0, 2),
        };
        let rules = render_cards([card].iter(), &[]);
        for rule in [
            "iifname nxva1 ether saddr != 02:4e:0a:d5:00:02 drop",
            "iifname nxva1 ether type ip ip saddr != 10.213.0.2 drop",
            "iifname nxva1 ether type arp arp saddr ip != 10.213.0.2 drop",
            "meta ibrname norix-sbx0 drop",
        ] {
            assert!(rules.contains(rule), "{rules}");
        }
    }

    #[test]
    fn reads_the_packets() {
        let asked = question("API.Example.com", 1);
        let (name, kind, end) = parse_question(&asked).unwrap();
        assert_eq!(
            (name.as_str(), kind, end),
            ("api.example.com", 1, asked.len())
        );
        let mut reply = asked.clone();
        reply[7] = 2;
        // An alias, and an address with a name that points to the one of before.
        reply.extend([0xc0, 12, 0, 5, 0, 1, 0, 0, 0, 9, 0, 2, 0xc0, 12]);
        reply.extend([0xc0, 12, 0, 1, 0, 1, 0, 0, 1, 0, 0, 4, 203, 0, 113, 9]);
        assert_eq!(
            parse_addresses(&reply, end),
            Some(vec![(Ipv4Addr::new(203, 0, 113, 9), 256)])
        );
        for size in 0..reply.len() {
            let _ = parse_question(&reply[..size]);
            assert_eq!(parse_addresses(&reply[..size], end), None);
        }
        let no = refuse(&asked, end, NO_NAME);
        assert_eq!((no[3] & 15, no.len()), (NO_NAME, end));
    }

    #[tokio::test]
    async fn the_sandbox_does_not_choose_the_number_of_a_question() {
        let server = UdpSocket::bind("127.0.0.1:0").await.unwrap();
        let address = server.local_addr().unwrap();
        let asked = question("example.com", 1);
        let end = asked.len();
        let numbers = tokio::spawn(async move {
            let (mut numbers, mut buffer) = (Vec::new(), [0u8; 512]);
            for _ in 0..4 {
                let (count, from) = server.recv_from(&mut buffer).await.unwrap();
                numbers.push([buffer[0], buffer[1]]);
                let mut reply = buffer[..count].to_vec();
                reply[0] ^= 1; // The number of another question.
                server.send_to(&reply, from).await.unwrap();
                reply[0] ^= 1;
                reply[13] = b'x'; // Another name.
                server.send_to(&reply, from).await.unwrap();
                reply[13] = b'e';
                reply[3] = 9; // The good one.
                server.send_to(&reply, from).await.unwrap();
            }
            numbers
        });
        for _ in 0..4 {
            let reply = ask(&asked, end, vec![address]).await.unwrap();
            assert_eq!((&reply[..2], reply[3]), (&asked[..2], 9));
            assert_eq!(reply[12..], asked[12..]);
        }
        let numbers = numbers.await.unwrap();
        assert!(numbers.iter().any(|number| number != &asked[..2]));
        assert!(numbers.iter().any(|number| *number != numbers[0]));
    }

    #[tokio::test]
    async fn the_panel_is_never_an_exception() {
        let panel = "http://192.168.1.5:8080/api";
        for (text, expected) in [
            ("192.168.1.5:8080", true),
            ("192.168.1.5:11434", false),
            ("192.168.1.6:8080", false),
            ("example.com:8080", false),
        ] {
            let item = parse_allowed(text).unwrap();
            assert_eq!(is_panel(&item, panel).await.unwrap(), expected, "{text}");
        }
    }

    #[tokio::test]
    async fn a_name_that_is_not_allowed_is_never_asked() {
        let ip = Ipv4Addr::new(10, 213, 0, 2);
        let member = Member {
            session: String::new(),
            name: String::new(),
            credentials: Vec::new(),
            model: false,
            holds: Vec::new(),
            waiting: HashMap::new(),
            calls: sandbox_broker::calls(),
            ip,
            open: false,
            allowed: Vec::new(),
            found: HashMap::new(),
            questions: Arc::new(Semaphore::new(1)),
        };
        let members = Members::default();
        members.lock().await.insert("a".into(), member);
        let asked = question("secret-data.evil.net", 1);
        let reply = answer(&asked, ip.into(), &members, &Watching::default(), ip)
            .await
            .unwrap();
        assert_eq!(reply[3] & 15, NO_NAME);
        let stranger = Ipv4Addr::new(10, 213, 0, 9);
        assert_eq!(
            answer(&asked, stranger.into(), &members, &Watching::default(), ip).await,
            None
        );
    }

    #[test]
    fn the_name_of_a_credential_is_this_node() {
        let mut question = vec![1, 2, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, 1, b'a', 5];
        question.extend(b"norix\0\0\x01\0\x01");
        let (name, kind, end) = parse_question(&question).unwrap();
        assert_eq!((name.as_str(), kind), ("a.norix", 1));
        let to = Ipv4Addr::new(10, 213, 0, 1);
        let answer = point(&question, end, kind, to);
        assert_eq!(parse_addresses(&answer, end).unwrap(), [(to, 60)]);
        assert!(parse_addresses(&point(&question, end, 28, to), end)
            .unwrap()
            .is_empty());
        for (ip, private) in [
            ([10, 1, 2, 3], true),
            ([169, 254, 169, 254], true),
            ([100, 127, 0, 1], true),
            ([224, 0, 0, 1], true),
            ([255, 255, 255, 255], true),
            ([127, 0, 0, 1], true),
            ([100, 128, 0, 1], false),
            ([8, 8, 8, 8], false),
            ([203, 0, 113, 2], false),
        ] {
            assert_eq!(is_private(ip.into()), private, "{ip:?}");
        }
    }
}
