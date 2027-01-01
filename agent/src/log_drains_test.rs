use super::*;
use crate::log_drain_send::tests::{line, server, target};

fn spool(name: &str, limit: u64) -> Spool {
    let dir = std::env::temp_dir().join(format!("norix-spool-{}-{name}", std::process::id()));
    let _ = std::fs::remove_dir_all(&dir);
    let spool = Spool::open(dir).unwrap();
    spool.lock().limit = limit;
    spool
}

#[test]
fn what_waits_never_passes_the_limit_and_what_goes_is_counted() {
    let spool = spool("limit", 20_000);
    for time in 0..500 {
        spool.push(&[line(time, &"x".repeat(500))]);
    }
    let report = spool.report("d");
    let on_disk: u64 = std::fs::read_dir(&spool.dir)
        .unwrap()
        .map(|f| f.unwrap().metadata().unwrap().len())
        .sum();
    assert!(on_disk <= 20_000, "{on_disk} bytes");
    assert_eq!(on_disk as i64, report.waiting_bytes);
    let waiting = spool.lock().batches.len() as i64;
    assert_eq!(report.dropped + waiting, 500);
    // The newest ones stay.
    assert_eq!(spool.lock().batches.back().unwrap().number, 499);
}

#[test]
fn it_goes_on_after_a_restart() {
    let first = spool("restart", 1 << 20);
    first.push(&[line(1, "one")]);
    first.push(&[line(2, "two"), line(3, "three")]);
    std::fs::write(first.dir.join("new.tmp"), "half").unwrap();
    let again = Spool::open(first.dir.clone()).unwrap();
    again.lock().limit = 1 << 20;
    let (batch, records) = again.next().unwrap();
    assert_eq!(records, [line(1, "one")]);
    again.finish(batch, 1, "");
    again.push(&[line(4, "four")]);
    let numbers: Vec<_> = again.lock().batches.iter().map(|b| b.number).collect();
    assert_eq!(numbers, [1, 2]);
}

#[test]
fn a_report_is_not_counted_twice() {
    let spool = spool("report", 1 << 20);
    spool.push(&[line(1, "one"), line(2, "two")]);
    let (batch, _) = spool.next().unwrap();
    spool.finish(batch, 1, "");
    let report = spool.report("d");
    assert_eq!((report.sent, report.dropped), (1, 1));
    spool.push(&[line(3, "three")]);
    let (batch, _) = spool.next().unwrap();
    spool.finish(batch, 1, "");
    spool.reported(&report);
    let next = spool.report("d");
    assert_eq!((next.sent, next.dropped), (1, 0));
}

#[test]
fn what_is_on_its_way_stays_when_there_is_no_space() {
    let spool = spool("sending", 1 << 20);
    spool.push(&[line(1, "one")]);
    let (batch, _) = spool.next().unwrap();
    spool.lock().limit = 10;
    spool.push(&[line(2, "two")]);
    assert!(spool.path(batch).exists());
    assert_eq!(spool.report("d").dropped, 1);
}

#[tokio::test(start_paused = true)]
async fn it_tries_again_and_loses_nothing() {
    let no = "HTTP/1.1 503 No\r\ncontent-length: 0\r\nconnection: close\r\n\r\n";
    let yes = "HTTP/1.1 200 OK\r\ncontent-length: 0\r\nconnection: close\r\n\r\n";
    let (address, server) = server(vec![no, no, yes, yes]).await;
    let spool = Arc::new(spool("again", 1 << 20));
    spool.push(&[line(1, "one")]);
    spool.push(&[line(2, "two")]);
    deliver(target("http", &address), Arc::clone(&spool)).await;
    let requests = server.await.unwrap();
    assert!(requests[2].contains("\"one\"") && requests[3].contains("\"two\""));
    let report = spool.report("d");
    assert_eq!(
        (
            report.sent,
            report.failed,
            report.dropped,
            report.waiting_bytes
        ),
        (2, 2, 0, 0)
    );
    assert_eq!(report.last_error, "");
}

fn frame(kind: u8, text: &str) -> Vec<u8> {
    let mut out = vec![kind, 0, 0, 0];
    out.extend((text.len() as u32).to_be_bytes());
    out.extend(text.bytes());
    out
}

#[test]
fn the_logs_of_docker() {
    let mut body = frame(1, "2024-02-29T12:34:56.000000001Z old\n");
    body.extend(frame(1, "2024-02-29T12:34:56.000000002Z one two\r\n"));
    body.extend(frame(2, "2024-02-29T12:34:57.5Z bad\n"));
    body.extend(frame(1, "2024-02-29T12:34:58.0Z cut\n"));
    body.truncate(body.len() - 3);
    let second = 1_709_210_096_000_000_000;
    let (lines, reached) = parse_logs(&body, second + 1);
    assert_eq!(
        lines,
        [
            (second + 2, false, "one two".to_string()),
            (second + 1_500_000_000, true, "bad".to_string()),
        ]
    );
    assert_eq!(reached, second + 1_500_000_000);
    // With a terminal there are no pieces.
    let (lines, _) = parse_logs(b"2024-02-29T12:34:56.2Z hi\r\n2024-02-29T12:3", 0);
    assert_eq!(lines, [(second + 200_000_000, false, "hi".to_string())]);
    assert_eq!(parse_logs(b"", 9), (vec![], 9));
}

#[test]
fn a_huge_line_does_not_stop_the_rest() {
    let time = 1_709_210_096_000_000_000;
    let mut body = Vec::new();
    while body.len() < READ_BYTES {
        body.extend(frame(
            1,
            &format!("2024-02-29T12:34:56Z {}", "x".repeat(16 * 1024)),
        ));
    }
    let (lines, reached) = parse_logs(&body, time);
    assert!(lines.is_empty());
    assert_eq!(past_a_wall(reached, time, body.len()), time + 1);
    // Without a full read, there is only nothing new.
    assert_eq!(past_a_wall(time, time, 100), time);
}

#[test]
fn the_measures_of_docker() {
    let stats = serde_json::json!({
        "cpu_stats": { "cpu_usage": { "total_usage": 7 } },
        "memory_stats": { "usage": 100, "stats": { "inactive_file": 30 } },
        "networks": { "eth0": { "rx_bytes": 1, "tx_bytes": 2 }, "eth1": { "rx_bytes": 3, "tx_bytes": 4 } },
    });
    let want = Content::Usage {
        cpu_nanos: 7,
        memory_bytes: 70,
        received_bytes: 4,
        sent_bytes: 6,
    };
    assert_eq!(parse_usage(&stats), want);
}

#[test]
fn only_who_asks_for_the_sandboxes_gets_them() {
    let mut exporter = Exporter::new(spool("sandboxes", 1).dir.clone(), Client::new());
    let drain = |id: &str, project: &str, sandboxes: bool| DesiredLogDrain {
        id: id.into(),
        project_id: project.into(),
        logs: true,
        sandboxes,
        ..Default::default()
    };
    let app = |id: &str, sandbox: bool| LogDrainApp {
        id: id.into(),
        project_id: "p1".into(),
        sandbox,
        ..Default::default()
    };
    exporter
        .follow(LogDrainPlan {
            drains: vec![
                drain("a1", "", true),
                drain("a2", "p1", true),
                drain("a3", "p2", true),
                drain("a4", "", false),
            ],
            apps: vec![app("s1", true), app("w1", false)],
            ..Default::default()
        })
        .unwrap();
    let written = || Written {
        lines: vec![sandbox_output::Line {
            time: 1,
            command: "c1".into(),
            stderr: true,
            text: "bad".into(),
        }],
        lost: 2,
    };
    // `other` is not in the plan: its node does not know whose it is.
    let all = ["s1", "w1", "other"].map(|id| (id.to_string(), written()));
    exporter.collect_sandboxes(all.into());
    for (id, lines) in [("a1", 1), ("a2", 1), ("a3", 0), ("a4", 0)] {
        let spool = &exporter.drains[id].spool;
        assert_eq!(spool.lock().batches.len(), lines, "{id}");
        assert_eq!(spool.report(id).dropped, 2 * lines as i64, "{id}");
    }
    let (_, records) = exporter.drains["a1"].spool.next().unwrap();
    assert_eq!(
        (records[0].app.id.as_str(), records[0].instance.as_str()),
        ("s1", "c1")
    );
}

#[test]
fn each_drain_takes_only_its_project() {
    let mut exporter = Exporter::new(spool("takers", 1).dir.clone(), Client::new());
    let plan = |id: &str, project: &str, workload: &str| DesiredLogDrain {
        id: id.into(),
        project_id: project.into(),
        workload_id: workload.into(),
        logs: true,
        ..Default::default()
    };
    let drains = vec![
        plan("a1", "", ""),
        plan("a2", "p1", ""),
        plan("a3", "p1", "w2"),
        plan("a4", "p2", ""),
    ];
    exporter
        .follow(LogDrainPlan {
            drains,
            ..Default::default()
        })
        .unwrap();
    let app = LogDrainApp {
        id: "w1".into(),
        project_id: "p1".into(),
        ..Default::default()
    };
    let mut names: Vec<_> = (exporter.takers(&app, |p| p.logs).iter())
        .map(|s| s.dir.file_name().unwrap().to_string_lossy().into_owned())
        .collect();
    names.sort();
    assert_eq!(names, ["a1", "a2"]);
    // One that is no longer in the plan leaves nothing.
    exporter
        .follow(LogDrainPlan {
            drains: vec![plan("a1", "", "")],
            ..Default::default()
        })
        .unwrap();
    assert!(!exporter.dir.join("a2").exists() && exporter.dir.join("a1").exists());
    assert!(exporter
        .follow(LogDrainPlan {
            drains: vec![plan("../a", "", "")],
            ..Default::default()
        })
        .is_err());
}
