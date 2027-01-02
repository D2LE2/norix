//! What the sandboxes use and reach (#406, #409, #412, #444). The node counts it from outside, in a table of
//! nftables of its own, so nothing inside can change it, and changing the rules of `sandbox_net` does not lose it.
//!
//! It counts connections and bytes. It does not look at what they say.

use std::collections::{HashMap, HashSet};
use std::net::Ipv4Addr;
use std::time::{Duration, Instant};

use anyhow::{Context, Result};
use serde::{Deserialize, Serialize};
use serde_json::Value;

use crate::egress::run;
use crate::sandbox_net::BRIDGE;

/// Different destinations of one sandbox in one report. More than these are one line, without names.
const MOST_REPORTED: usize = 200;
/// The same signal of the same sandbox is said again after this.
const SAY_AGAIN: Duration = Duration::from_secs(600);
/// Where the programs that mine coins usually connect.
const MINING_PORTS: [u16; 6] = [3333, 4444, 5555, 7777, 14433, 14444];
/// How long the processors have to be full before it means something.
const BUSY: Duration = Duration::from_secs(600);

/// From the panel, for all the sandboxes of the node.
#[derive(Debug, Clone, PartialEq, Deserialize)]
#[serde(default)]
pub(crate) struct Limits {
    /// Connections at the same time of each sandbox.
    pub connections: u32,
    /// Megabits in a second, out. 0: no limit.
    pub mbit: u32,
    /// New destinations in a minute before it looks like a scan.
    pub destinations: u32,
    /// Without it, going over a limit is only said.
    pub enforce: bool,
}

impl Default for Limits {
    fn default() -> Self {
        Self {
            connections: 1000,
            mbit: 0,
            destinations: 300,
            enforce: false,
        }
    }
}

/// Where a sandbox went, or could not go, since the last report.
#[derive(Debug, Clone, PartialEq, Serialize)]
pub(crate) struct Reach {
    pub id: String,
    /// The name that it asked for, or an address.
    pub to: String,
    pub port: u16,
    pub allowed: bool,
    pub count: u64,
    /// That it sent there.
    pub bytes: u64,
    /// The node asked for it, with a key: it has its own span.
    #[serde(skip)]
    pub call: bool,
}

#[derive(Debug, Clone, Default, PartialEq, Serialize)]
pub(crate) struct Sample {
    pub id: String,
    /// Since it started: smaller than before when it is another start.
    pub cpu_us: u64,
    pub memory: u64,
    pub disk: u64,
    pub sent: u64,
    pub received: u64,
}

#[derive(Debug, Clone, PartialEq, Serialize)]
pub(crate) struct Signal {
    pub id: String,
    /// `connections`, `bandwidth`, `scan` or `mining`.
    pub kind: &'static str,
    pub detail: String,
}

type Place = (Ipv4Addr, Ipv4Addr, u16);

#[derive(Default)]
pub(crate) struct Watch {
    limits: Option<Limits>,
    tried: HashMap<Place, (u64, u64)>,
    passed: HashMap<Place, (u64, u64)>,
    /// The names that the DNS of Norix gave for an address, for each sandbox.
    names: HashMap<Ipv4Addr, HashMap<Ipv4Addr, String>>,
    refused: HashMap<String, HashMap<String, u64>>,
    /// Calls with a credential: how many, and their bytes.
    called: HashMap<(String, String, u16), (u64, u64)>,
    /// New destinations of the last minute.
    fresh: HashMap<String, Vec<(Instant, usize)>>,
    /// Since when its processors are full, and what it had used.
    busy: HashMap<String, (Instant, Instant, u64)>,
    said: HashMap<(String, &'static str), Instant>,
    /// Bytes sent and received, in the last look at each address and in all the life of each sandbox: an address
    /// is of another sandbox later, and the counters start again with other limits.
    seen: [HashMap<Ipv4Addr, u64>; 2],
    traffic: HashMap<String, [u64; 2]>,
}

/// Always, whatever the limits say: the server has one table for the connections of everybody, also its apps.
const MOST_CONNECTIONS: u32 = 4096;

/// Names that are kept of each sandbox, so that one cannot take the place of the others.
const MOST_NAMES: usize = 1024;
/// New destinations of one sandbox that are written down: these at once, and then these in a minute.
const NEW_AT_ONCE: u32 = 600;
const NEW_IN_A_MINUTE: u32 = 50;

fn render(limits: &Limits) -> String {
    let refuse = if limits.enforce {
        " reject with icmpx type admin-prohibited"
    } else {
        ""
    };
    let mut rules = String::new();
    if limits.connections > 0 {
        // The set with `ct count` has an element for each sandbox that is over it.
        rules.push_str(&format!(
            "    ct state new add @open {{ ip saddr ct count over {} }} update @many {{ ip saddr }}{refuse}\n",
            limits.connections
        ));
    }
    if limits.mbit > 0 {
        let rate = u64::from(limits.mbit) * 125;
        let refuse = if limits.enforce { " drop" } else { "" };
        rules.push_str(&format!(
            "    update @speed {{ ip saddr limit rate over {rate} kbytes/second burst {} kbytes }} update @fast {{ ip saddr }}{refuse}\n",
            rate * 2
        ));
    }
    let place = "type ipv4_addr . ipv4_addr . inet_service; size 32768; flags dynamic,timeout; timeout 10m;";
    // `known` has no counter: looking for something in a set that has one can also count.
    let this = "ip saddr . ip daddr . th dport";
    let one = "type ipv4_addr; size 8192; flags dynamic,timeout;";
    format!(
        "table inet norix_sandbox_watch\ndelete table inet norix_sandbox_watch\ntable inet norix_sandbox_watch {{
  set known {{ {place} }}
  set tried {{ {place} counter; }}
  set passed {{ {place} counter; }}
  set room {{ {one} timeout 10m; }}
  set scanning {{ {one} timeout 1m; }}
  set sent {{ {one} timeout 1h; counter; }}
  set received {{ {one} timeout 1h; counter; }}
  set many {{ {one} timeout 1m; }}
  set fast {{ {one} timeout 1m; }}
  set speed {{ {one} timeout 1m; }}
  set open {{ type ipv4_addr; size 8192; flags dynamic; }}
  set everything {{ type ipv4_addr; size 8192; flags dynamic; }}
  chain most {{
    ct state new add @everything {{ ip saddr ct count over {MOST_CONNECTIONS} }} drop
  }}
  chain write {{
    {this} @known update @known {{ {this} }} update @tried {{ {this} }} return
    update @room {{ ip saddr limit rate over {NEW_IN_A_MINUTE}/minute burst {NEW_AT_ONCE} packets }} update @scanning {{ ip saddr }} return
    update @known {{ {this} }} update @tried {{ {this} }}
  }}
  chain here {{
    type filter hook input priority -11; policy accept;
    iifname {BRIDGE} jump most
  }}
  chain before {{
    type filter hook forward priority -11; policy accept;
    oifname {BRIDGE} update @received {{ ip daddr }}
    iifname != {BRIDGE} accept
    jump most
    ct state new meta l4proto {{ tcp, udp }} jump write
{rules}  }}
  chain after {{
    type filter hook forward priority -9; policy accept;
    iifname != {BRIDGE} accept
    update @sent {{ ip saddr }}
    meta l4proto {{ tcp, udp }} {this} @known update @passed {{ {this} }}
  }}
}}\n"
    )
}

/// The elements of a set: what they are, and their packets and bytes.
async fn read_set(name: &str) -> Result<Vec<(Vec<Value>, u64, u64)>> {
    let args = ["-j", "list", "set", "inet", "norix_sandbox_watch", name];
    let text = run("nft", &args, None, false).await?;
    parse_set(&text).with_context(|| format!("read the set {name}"))
}

fn parse_set(text: &str) -> Option<Vec<(Vec<Value>, u64, u64)>> {
    let all: Value = serde_json::from_str(text).ok()?;
    let mut sets = all["nftables"].as_array()?.iter();
    let set = sets.find_map(|item| item.get("set"))?;
    let elements = set["elem"].as_array().cloned().unwrap_or_default();
    Some(
        elements
            .into_iter()
            .map(|item| {
                // An element without anything more is only its value.
                let inner = item.get("elem").unwrap_or(&item);
                let value = inner.get("val").unwrap_or(inner);
                let parts = value["concat"].as_array().cloned();
                let count = |key: &str| inner["counter"][key].as_u64().unwrap_or(0);
                (
                    parts.unwrap_or_else(|| vec![value.clone()]),
                    count("packets"),
                    count("bytes"),
                )
            })
            .collect(),
    )
}

fn ip(value: &Value) -> Option<Ipv4Addr> {
    value.as_str()?.parse().ok()
}

async fn places(name: &str) -> Result<HashMap<Place, (u64, u64)>> {
    let all = read_set(name).await?.into_iter();
    Ok(all
        .filter_map(|(parts, packets, bytes)| match &parts[..] {
            [from, to, port] => {
                let port = port.as_u64()? as u16;
                Some(((ip(from)?, ip(to)?, port), (packets, bytes)))
            }
            _ => None,
        })
        .collect())
}

async fn by_address(name: &str) -> Result<HashMap<Ipv4Addr, u64>> {
    let all = read_set(name).await?.into_iter();
    Ok(all
        .filter_map(|(parts, _, bytes)| Some((ip(parts.first()?)?, bytes)))
        .collect())
}

/// What is new since the last look. A counter that is smaller started again.
fn grown(now: (u64, u64), before: Option<&(u64, u64)>) -> (u64, u64) {
    let (packets, bytes) = before.copied().unwrap_or_default();
    if now.0 < packets {
        return now;
    }
    (now.0 - packets, now.1.saturating_sub(bytes))
}

impl Watch {
    pub(crate) async fn there(&self) -> bool {
        let table = ["list", "chain", "inet", "norix_sandbox_watch", "after"];
        self.limits.is_some() && run("nft", &table, None, false).await.is_ok()
    }

    /// With other limits the counters start again, so whoever asks looks at them before.
    pub(crate) async fn prepare(&mut self, limits: &Limits) -> Result<()> {
        match self.limits.as_ref() == Some(limits) {
            true => Ok(()),
            false => self.start(limits).await,
        }
    }

    pub(crate) async fn start(&mut self, limits: &Limits) -> Result<()> {
        run("nft", &["-f", "-"], Some(&render(limits)), false).await?;
        self.limits = Some(limits.clone());
        self.tried.clear();
        self.passed.clear();
        self.seen = Default::default();
        Ok(())
    }

    pub(crate) async fn count(
        &mut self,
        members: &HashMap<Ipv4Addr, String>,
    ) -> Result<HashMap<String, [u64; 2]>> {
        let now = [by_address("sent").await?, by_address("received").await?];
        Ok(self.add(members, now))
    }

    fn add(
        &mut self,
        members: &HashMap<Ipv4Addr, String>,
        now: [HashMap<Ipv4Addr, u64>; 2],
    ) -> HashMap<String, [u64; 2]> {
        for (way, now) in now.into_iter().enumerate() {
            for (ip, bytes) in &now {
                let before = self.seen[way].get(ip).copied().unwrap_or(0);
                if let Some(id) = members.get(ip) {
                    let new = bytes.checked_sub(before).unwrap_or(*bytes);
                    self.traffic.entry(id.clone()).or_default()[way] += new;
                }
            }
            self.seen[way] = now;
        }
        self.traffic.clone()
    }

    pub(crate) fn refused(&mut self, id: &str, name: &str) {
        let mine = self.refused.entry(id.to_string()).or_default();
        if mine.len() < MOST_NAMES || mine.contains_key(name) {
            *mine.entry(name.to_string()).or_default() += 1;
        }
    }

    pub(crate) fn called(&mut self, id: &str, name: &str, port: u16, bytes: u64) {
        let key = (id.to_string(), name.to_string(), port);
        if self.called.len() < 4096 || self.called.contains_key(&key) {
            let all = self.called.entry(key).or_default();
            *all = (all.0 + 1, all.1 + bytes);
        }
    }

    pub(crate) fn named(&mut self, from: Ipv4Addr, to: Ipv4Addr, name: &str) {
        let mine = self.names.entry(from).or_default();
        if mine.len() >= MOST_NAMES {
            mine.clear();
        }
        mine.insert(to, name.into());
    }

    fn name(&self, from: Ipv4Addr, to: Ipv4Addr) -> Option<&String> {
        self.names.get(&from)?.get(&to)
    }

    /// `members` has the sandbox of each address.
    pub(crate) async fn look(
        &mut self,
        members: &HashMap<Ipv4Addr, String>,
    ) -> Result<(Vec<Reach>, Vec<Signal>)> {
        let (tried, passed) = (places("tried").await?, places("passed").await?);
        let reached = self.compare(members, tried, passed);
        let mut signals = Vec::new();
        let limits = self.limits.clone().unwrap_or_default();
        for (set, kind, detail) in [
            (
                "many",
                "connections",
                format!(
                    "more than {} connections at the same time",
                    limits.connections
                ),
            ),
            (
                "fast",
                "bandwidth",
                format!("more than {} megabits in a second", limits.mbit),
            ),
            (
                "scanning",
                "scan",
                "it tries more new destinations than Norix writes down".into(),
            ),
        ] {
            for from in by_address(set).await?.into_keys() {
                if let Some(id) = members.get(&from) {
                    self.say(&mut signals, id, kind, detail.clone());
                }
            }
        }
        self.scans(&mut signals, &reached, limits.destinations);
        Ok((reached, signals))
    }

    fn compare(
        &mut self,
        members: &HashMap<Ipv4Addr, String>,
        tried: HashMap<Place, (u64, u64)>,
        passed: HashMap<Place, (u64, u64)>,
    ) -> Vec<Reach> {
        let mut out = Vec::new();
        let mut counts: HashMap<&String, usize> = HashMap::new();
        for (place, now) in &tried {
            let (from, to, port) = place;
            let Some(id) = members.get(from) else {
                continue;
            };
            let (count, _) = grown(*now, self.tried.get(place));
            let all = passed.get(place).copied();
            let (_, bytes) = grown(all.unwrap_or_default(), self.passed.get(place));
            if count == 0 && bytes == 0 {
                continue;
            }
            let of_one = counts.entry(id).or_default();
            *of_one += 1;
            let name = self.name(*from, *to).cloned();
            out.push(Reach {
                id: id.clone(),
                to: name.unwrap_or_else(|| to.to_string()),
                port: *port,
                allowed: all.is_some(),
                count,
                bytes,
                call: false,
            });
        }
        for ((id, to, port), (count, bytes)) in self.called.drain() {
            out.push(Reach {
                id,
                to,
                port,
                allowed: true,
                count,
                bytes,
                call: true,
            });
        }
        for (id, names) in self.refused.drain() {
            out.extend(names.into_iter().map(|(to, count)| Reach {
                id: id.clone(),
                to,
                port: 0,
                allowed: false,
                count,
                bytes: 0,
                call: false,
            }));
        }
        self.tried = tried;
        self.passed = passed;
        self.names.retain(|from, _| members.contains_key(from));
        out
    }

    fn scans(&mut self, signals: &mut Vec<Signal>, reached: &[Reach], most: u32) {
        let mut places: HashMap<&String, HashSet<(&String, u16)>> = HashMap::new();
        for one in reached {
            let of_one = places.entry(&one.id).or_default();
            of_one.insert((&one.to, one.port));
        }
        let now = Instant::now();
        let mut found = Vec::new();
        for (id, places) in places {
            let last = self.fresh.entry(id.clone()).or_default();
            last.push((now, places.len()));
            last.retain(|(when, _)| now.duration_since(*when) < Duration::from_secs(60));
            let count: usize = last.iter().map(|(_, count)| count).sum();
            if most > 0 && count > most as usize {
                found.push((id.clone(), count));
            }
        }
        for (id, count) in found {
            let detail = format!("it tried {count} different destinations in a minute");
            self.say(signals, &id, "scan", detail);
        }
    }

    /// Its processors are full for long, and it talks with a place where coins are mined.
    pub(crate) fn mining(
        &mut self,
        signals: &mut Vec<Signal>,
        sample: &Sample,
        cpus: i32,
        address: Option<Ipv4Addr>,
    ) {
        let now = Instant::now();
        let start = (now, now, sample.cpu_us);
        let (since, last, used) = *self.busy.get(&sample.id).unwrap_or(&start);
        let passed = now.duration_since(last).as_micros() as u64;
        let full = passed == 0
            || sample.cpu_us.saturating_sub(used)
                >= passed * u64::from(cpus.max(1) as u32) * 9 / 10;
        let since = if full { since } else { now };
        self.busy
            .insert(sample.id.clone(), (since, now, sample.cpu_us));
        let mines = |(place, _): (&Place, &(u64, u64))| {
            Some(place.0) == address
                && (MINING_PORTS.contains(&place.2)
                    || self.name(place.0, place.1).is_some_and(|name| {
                        name.contains("stratum")
                            || name.starts_with("pool.")
                            || name.contains("xmr")
                    }))
        };
        if now.duration_since(since) >= BUSY && self.passed.iter().any(mines) {
            let detail = "its processors are full since 10 minutes ago, and it talks with a place where coins are mined";
            self.say(signals, &sample.id, "mining", detail.into());
        }
    }

    fn say(&mut self, signals: &mut Vec<Signal>, id: &str, kind: &'static str, detail: String) {
        let key = (id.to_string(), kind);
        let now = Instant::now();
        let before = self.said.get(&key);
        if before.is_some_and(|when| now.duration_since(*when) < SAY_AGAIN) {
            return;
        }
        self.said.insert(key, now);
        signals.push(Signal {
            id: id.into(),
            kind,
            detail,
        });
    }

    pub(crate) fn forget(&mut self, there: impl Fn(&str) -> bool) {
        self.fresh.retain(|id, _| there(id));
        self.busy.retain(|id, _| there(id));
        self.traffic.retain(|id, _| there(id));
        self.said.retain(|(id, _), _| there(id));
    }
}

/// The ones with more connections, and one line for the rest: a scan would fill the database.
pub(crate) fn shorten(mut reached: Vec<Reach>) -> Vec<Reach> {
    reached.sort_by_key(|one| std::cmp::Reverse((one.bytes, one.count)));
    let mut counts: HashMap<String, usize> = HashMap::new();
    let mut rest: HashMap<(String, bool), Reach> = HashMap::new();
    let mut out = Vec::new();
    for one in reached {
        let count = counts.entry(one.id.clone()).or_default();
        *count += 1;
        if *count <= MOST_REPORTED {
            out.push(one);
            continue;
        }
        let key = (one.id.clone(), one.allowed);
        let all = rest.entry(key).or_insert_with(|| Reach {
            to: "others".into(),
            port: 0,
            count: 0,
            bytes: 0,
            ..one.clone()
        });
        all.count += one.count;
        all.bytes += one.bytes;
    }
    out.extend(rest.into_values());
    out
}

/// Microseconds of processor and bytes of memory of a control group of version 2.
pub(crate) fn group(path: &str) -> Option<(u64, u64)> {
    let read = |name: &str| std::fs::read_to_string(format!("/sys/fs/cgroup{path}/{name}")).ok();
    let field = |text: &str, name: &str| -> Option<u64> {
        let line = text.lines().find_map(|line| line.strip_prefix(name))?;
        line.trim().parse().ok()
    };
    let cpu = field(&read("cpu.stat")?, "usage_usec ")?;
    let memory: u64 = read("memory.current")?.trim().parse().ok()?;
    // The files that the kernel can forget at any moment are not its memory.
    let files = field(&read("memory.stat")?, "inactive_file ").unwrap_or(0);
    Some((cpu, memory.saturating_sub(files)))
}

/// The control group of a process.
pub(crate) fn group_of(pid: &str) -> Option<String> {
    let text = std::fs::read_to_string(format!("/proc/{pid}/cgroup")).ok()?;
    let path = text.lines().find_map(|line| line.strip_prefix("0::"))?;
    Some(path.trim().to_string())
}

#[cfg(test)]
mod tests {
    use super::*;

    const ONE: Ipv4Addr = Ipv4Addr::new(10, 213, 0, 2);
    const SITE: Ipv4Addr = Ipv4Addr::new(203, 0, 113, 9);

    #[test]
    fn the_traffic_is_of_each_sandbox() {
        let mut watch = Watch::default();
        let of = |id: &str| HashMap::from([(ONE, id.to_string())]);
        let bytes = |sent, received| {
            [
                HashMap::from([(ONE, sent)]),
                HashMap::from([(ONE, received)]),
            ]
        };
        watch.add(&of("a"), bytes(100, 10));
        assert_eq!(watch.add(&of("a"), bytes(150, 10))["a"], [150, 10]);
        // Other limits: the counters start again.
        watch.seen = Default::default();
        assert_eq!(watch.add(&of("a"), bytes(20, 5))["a"], [170, 15]);
        watch.forget(|_| false);
        // Its address is of another one.
        let now = watch.add(&of("b"), bytes(25, 5));
        assert_eq!(now["b"], [5, 0]);
        assert!(!now.contains_key("a"));
    }

    #[test]
    fn reads_what_nft_says() {
        let text = r#"{"nftables":[{"metainfo":{"version":"1.0.9"}},{"set":{"name":"tried","elem":[
            {"elem":{"val":{"concat":["10.213.0.2","203.0.113.9",443]},"expires":590,"counter":{"packets":3,"bytes":180}}}]}}]}"#;
        let all = parse_set(text).unwrap();
        assert_eq!((all[0].1, all[0].2, all[0].0.len()), (3, 180, 3));
        let plain = r#"{"nftables":[{"set":{"elem":["10.213.0.2"]}}]}"#;
        assert_eq!(ip(&parse_set(plain).unwrap()[0].0[0]), Some(ONE));
        assert_eq!(parse_set(r#"{"nftables":[{"set":{}}]}"#).unwrap().len(), 0);
        assert!(parse_set("{}").is_none());
    }

    #[test]
    fn says_only_what_is_new() {
        let members = HashMap::from([(ONE, "a".to_string())]);
        let mut watch = Watch::default();
        watch.named(ONE, SITE, "example.com");
        watch.refused("a", "evil.test");
        let tried = HashMap::from([((ONE, SITE, 443), (2, 120)), ((ONE, SITE, 22), (1, 60))]);
        let passed = HashMap::from([((ONE, SITE, 443), (9, 5000))]);
        let mut seen = watch.compare(&members, tried.clone(), passed.clone());
        seen.sort_by_key(|one| one.port);
        let line = |one: &Reach| {
            format!(
                "{} {} {} {} {}",
                one.to, one.port, one.allowed, one.count, one.bytes
            )
        };
        let lines: Vec<String> = seen.iter().map(line).collect();
        assert_eq!(
            lines,
            [
                "evil.test 0 false 1 0",
                "example.com 22 false 1 0",
                "example.com 443 true 2 5000"
            ]
        );
        assert!(watch.compare(&members, tried.clone(), passed).is_empty());
        let more = HashMap::from([((ONE, SITE, 443), (12, 6000))]);
        assert_eq!(watch.compare(&members, tried, more)[0].bytes, 1000);
    }

    #[test]
    fn one_sandbox_does_not_take_the_place_of_the_others() {
        let mut watch = Watch::default();
        let two = Ipv4Addr::new(10, 213, 0, 3);
        watch.named(two, SITE, "example.com");
        for n in 0..5000u32 {
            watch.refused("a", &format!("{n}.test"));
            watch.named(ONE, Ipv4Addr::from(n), "x.test");
        }
        watch.refused("b", "evil.test");
        assert_eq!(watch.refused["a"].len(), MOST_NAMES);
        assert_eq!(watch.refused["b"]["evil.test"], 1);
        assert_eq!(watch.name(two, SITE).unwrap(), "example.com");
    }

    #[test]
    fn many_destinations_are_a_scan_and_a_few_lines() {
        let one = |port| Reach {
            id: "a".into(),
            to: "x".into(),
            port,
            allowed: false,
            count: 1,
            bytes: 0,
            call: false,
        };
        let all: Vec<Reach> = (0..500).map(one).collect();
        let (mut watch, mut signals) = (Watch::default(), Vec::new());
        watch.scans(&mut signals, &all[..100], 300);
        assert!(signals.is_empty(), "installing packages is not a scan");
        watch.scans(&mut signals, &all, 300);
        watch.scans(&mut signals, &all, 300);
        assert_eq!(signals.len(), 1);
        assert_eq!(signals[0].kind, "scan");
        let short = shorten(all);
        assert_eq!(short.len(), MOST_REPORTED + 1);
        assert_eq!(short.iter().map(|one| one.count).sum::<u64>(), 500);
    }
}
