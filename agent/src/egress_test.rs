use serde_json::json;

use super::*;

const LIMITED: &str = "0b1c2d3e-0000-4000-8000-000000000001";
const FREE: &str = "0b1c2d3e-0000-4000-8000-000000000002";

fn limit(allowed: &[&str]) -> DesiredEgressLimit {
    DesiredEgressLimit {
        workload_id: LIMITED.into(),
        network_name: "norix-p-shop".into(),
        project_id: String::new(),
        allowed: allowed.iter().map(ToString::to_string).collect(),
    }
}

fn container(id: &str, workload: &str, known: bool) -> Container {
    Container {
        id: id.into(),
        workload_id: workload.into(),
        known,
        networks: vec!["norix-p-shop".into()],
    }
}

fn shop(containers: &[Container]) -> Vec<Network> {
    let raw = json!([{
        "Id": "0123456789abcdef", "Driver": "bridge", "Options": {},
        "Containers": {
            "a": {"IPv4Address": "172.20.0.2/16", "IPv6Address": ""},
            "b": {"IPv4Address": "172.20.0.3/16", "IPv6Address": "fd00::3/64"},
            "old": {"IPv4Address": "172.20.0.4/16", "IPv6Address": ""},
            "db": {"IPv4Address": "172.20.0.5/16", "IPv6Address": ""},
            "new": {"IPv4Address": "172.20.0.6/16", "IPv6Address": ""},
        },
    }]);
    parse_networks(&raw.to_string(), containers).unwrap()
}

fn containers() -> Vec<Container> {
    vec![
        container("a", LIMITED, true),
        container("b", FREE, true),
        container("old", "unknown", false),
        container("db", "", true),
    ]
}

#[test]
fn only_the_limited_app_loses_the_internet() {
    let rules = render(&[limit(&[])], &shop(&containers()), &[]);
    assert!(!rules.contains("172.20.0.2"), "{rules}");
    assert!(rules.contains("iifname \"br-0123456789ab\" ip saddr 172.20.0.3 accept"));
    assert!(rules.contains("ip6 saddr fd00::3 accept"));
    assert!(rules.contains("ip saddr 172.20.0.5 accept"), "a database");
    assert!(
        !rules.contains("172.20.0.4"),
        "an unknown container is closed"
    );
    assert!(
        !rules.contains("172.20.0.6"),
        "it started after the list was read: it may have a limit"
    );
    assert!(rules.contains("oifname \"br-0123456789ab\" accept"));
    let last = rules.lines().rev().nth(2).unwrap();
    assert!(last.contains("reject"), "{last}");
}

#[test]
fn a_list_opens_only_its_addresses_and_dns() {
    let limits = [limit(&["1.1.1.1", "10.0.0.0/8", "2001:db8::/32"])];
    let dns: IpAddr = "192.168.1.1".parse().unwrap();
    let rules = render(&limits, &shop(&containers()), &[dns]);
    assert!(rules.contains("ip saddr 172.20.0.2 ip daddr 1.1.1.1/32 accept"));
    assert!(rules.contains("ip saddr 172.20.0.2 ip daddr 10.0.0.0/8 accept"));
    assert!(rules.contains("daddr 192.168.1.1 meta l4proto { tcp, udp } th dport 53 accept"));
    assert!(!rules.contains("2001:db8"), "the app has no IPv6 address");
}

#[test]
fn text_from_the_panel_never_reaches_the_rules() {
    let bad = [
        "1.1.1.1 accept\n flush ruleset",
        "example.com",
        "1.1.1.1/33",
        "",
    ];
    let rules = render(&[limit(&bad)], &shop(&containers()), &[]);
    assert!(!rules.contains("ip saddr 172.20.0.2"), "{rules}");
    assert!(!rules.contains("flush") && !rules.contains("example"));
}

#[test]
fn without_limits_the_table_is_removed() {
    let rules = render(&[], &[], &[]);
    assert!(
        rules.ends_with("delete table inet norix_egress\n"),
        "{rules}"
    );
}

#[test]
fn an_engine_without_a_known_bridge_is_an_error() {
    let raw = json!([{"Id": "0123456789abcdef", "Driver": "overlay"}]).to_string();
    assert!(parse_networks(&raw, &[]).is_err());
}

#[test]
fn the_network_of_a_limited_app_is_known_before_it_starts() {
    let names = limited_networks(&[limit(&[])], &[]);
    assert_eq!(names.into_iter().collect::<Vec<_>>(), ["norix-p-shop"]);
}

#[test]
fn reads_the_container_list() {
    let line = "abc|app|replica|norix-p-shop,bridge";
    let parsed = Container::parse(line).unwrap();
    assert!(parsed.known);
    assert_eq!(parsed.networks, ["norix-p-shop", "bridge"]);
    assert!(!Container::parse("abc|app||bridge").unwrap().known);
    assert!(
        Container::parse("abc|||bridge").unwrap().known,
        "not from Norix"
    );
}

/// Needs root, Docker and `nft`: `cargo test --no-run`, then the test binary with
/// `--ignored real_containers`. It changes only the table and containers of this test.
#[tokio::test]
#[ignore = "needs root, Docker and nft"]
async fn real_containers() {
    const NET: &str = "norix-egress-test";
    let image = std::env::var("EGRESS_TEST_IMAGE").unwrap_or_else(|_| "alpine:3.20".into());
    let outside = std::env::var("EGRESS_TEST_TARGET").unwrap_or_else(|_| "1.1.1.1:80".into());
    let (outside_ip, _) = outside.split_once(':').unwrap();
    let docker = |args: Vec<String>| async move {
        let args: Vec<&str> = args.iter().map(String::as_str).collect();
        run("docker", &args, None, false).await
    };
    let words = |text: &str| text.split(' ').map(String::from).collect::<Vec<_>>();
    let clean = || async {
        let _ = docker(words("rm -f norix-egress-limited norix-egress-free")).await;
        let _ = docker(words("network rm norix-egress-test")).await;
    };
    clean().await;

    let dir = std::env::temp_dir().join(format!("norix-egress-{}", std::process::id()));
    let runtime = Runtime::detect().await.unwrap();
    let guard = EgressGuard::start(runtime, &dir);
    let mut limit = limit(&[]);
    limit.network_name = NET.into();
    guard.set(std::slice::from_ref(&limit)).await;

    let start = |name: &'static str, workload: &'static str, port: &'static str| {
        let mut args = words("run -d --init --network norix-egress-test");
        args.extend(["--name".into(), name.into(), "-p".into(), port.into()]);
        args.extend(["--label".into(), format!("norix.workload_id={workload}")]);
        args.extend(["--label".into(), format!("norix.replica_id={name}")]);
        args.push(image.clone());
        args.extend(["sh".into(), "-c".into()]);
        args.push("while true; do echo hello | nc -l -p 8080; done".into());
        docker(args)
    };
    let connects = |from: &'static str, to: String| async move {
        let (host, port) = to.split_once(':').unwrap();
        let args = format!("exec {from} nc -w 3 {host} {port}");
        let args: Vec<&str> = args.split(' ').collect();
        run("docker", &args, None, false).await.is_ok()
    };

    start("norix-egress-limited", LIMITED, "127.0.0.1:18471:8080")
        .await
        .unwrap();
    assert!(
        !connects("norix-egress-limited", outside.clone()).await,
        "closed from the first moment, before any refresh"
    );
    start("norix-egress-free", FREE, "127.0.0.1:18472:8080")
        .await
        .unwrap();
    guard.refresh().await.unwrap();
    assert!(connects("norix-egress-free", outside.clone()).await);
    assert!(!connects("norix-egress-limited", outside.clone()).await);
    assert!(connects("norix-egress-limited", "norix-egress-free:8080".into()).await);
    assert!(connects("norix-egress-free", "norix-egress-limited:8080".into()).await);
    let visit = || async {
        use tokio::io::AsyncReadExt;
        let mut stream = tokio::net::TcpStream::connect("127.0.0.1:18471").await?;
        let mut text = String::new();
        stream.read_to_string(&mut text).await?;
        std::io::Result::Ok(text)
    };
    assert_eq!(visit().await.unwrap(), "hello\n", "visits still work");

    limit.allowed = vec![outside_ip.into()];
    guard.set(std::slice::from_ref(&limit)).await;
    assert!(connects("norix-egress-limited", outside.clone()).await);
    limit.allowed = vec!["192.0.2.1".into()];
    guard.set(std::slice::from_ref(&limit)).await;
    assert!(!connects("norix-egress-limited", outside.clone()).await);

    // The rules are read again and again while the app starts, as the agent does.
    for _ in 0..4 {
        let mut restart = Box::pin(docker(words("restart -t 0 norix-egress-limited")));
        loop {
            tokio::select! {
                done = &mut restart => break drop(done.unwrap()),
                done = guard.refresh() => done.unwrap(),
            };
        }
        assert!(!connects("norix-egress-limited", outside.clone()).await);
    }

    guard.set(&[]).await;
    assert!(
        connects("norix-egress-limited", outside).await,
        "open again without a restart"
    );
    clean().await;
    let _ = std::fs::remove_dir_all(dir);
}
