use serde_json::json;

use super::*;

fn reading(cpu_nanos: u64, system_nanos: u64) -> Reading {
    Reading {
        cpu_nanos,
        system_nanos,
        memory_bytes: 0,
        memory_limit_bytes: 0,
        received_bytes: 0,
        sent_bytes: 0,
    }
}

#[test]
fn the_measures_of_docker() {
    let stats = json!({
        "cpu_stats": { "cpu_usage": { "total_usage": 7 }, "system_cpu_usage": 90 },
        "memory_stats": { "usage": 100, "limit": 200, "stats": { "inactive_file": 30 } },
        "networks": { "eth0": { "rx_bytes": 1, "tx_bytes": 2 }, "eth1": { "rx_bytes": 3, "tx_bytes": 4 } },
    });
    let want = Reading {
        memory_bytes: 70,
        memory_limit_bytes: 200,
        received_bytes: 4,
        sent_bytes: 6,
        ..reading(7, 90)
    };
    assert_eq!(parse(&stats), want);
}

#[test]
fn the_processor_is_a_part_of_the_whole_node() {
    const SECOND: u64 = 1_000_000_000;
    // Ten seconds of a node with one processor, and of one with four: Docker adds the time of all of them.
    let one = cpu(&reading(SECOND, 0), &reading(6 * SECOND, 10 * SECOND));
    assert_eq!(one, Some(50.0));
    let four = cpu(&reading(SECOND, 0), &reading(21 * SECOND, 40 * SECOND));
    assert_eq!(four, Some(50.0));
    // The clocks are not exact.
    let more = cpu(&reading(0, 0), &reading(11 * SECOND, 10 * SECOND));
    assert_eq!(more, Some(100.0));
}

#[test]
fn a_container_that_started_again_has_no_measure() {
    assert_eq!(cpu(&reading(900, 10), &reading(5, 20)), None);
    assert_eq!(cpu(&reading(1, 10), &reading(5, 10)), None);
}

#[test]
fn only_the_containers_of_norix_count() {
    let of = |name: &str, labels: Value| {
        container(&json!({ "Id": "ab12", "Names": [name], "Labels": labels }))
            .map(|(_, owner)| (owner.replica_id, owner.database_id))
    };
    let service = |name: &str, labels: Value| {
        container(&json!({ "Id": "ab12", "Names": [name], "Labels": labels }))
            .map(|(_, owner)| (owner.stack_id, owner.service))
    };
    let app = json!({ "norix.workload_id": "w", "norix.replica_id": "r" });
    assert_eq!(of("/norix-r", app), Some(("r".into(), "".into())));
    let database = json!({ "norix.managed_database_id": "d" });
    assert_eq!(
        of("/norix-mdb-d", database.clone()),
        Some(("".into(), "d".into()))
    );
    // Labels that come from an image.
    assert_eq!(of("/other", database), None);
    let app = json!({ "norix.workload_id": "w", "norix.replica_id": "r", "norix.managed_database_id": "d" });
    assert_eq!(of("/norix-mdb-d", app), Some(("r".into(), "".into())));

    let id = "3f2504e0-4f89-11d3-9a0c-0305e82c3301";
    let web = json!({ "norix.stack_id": id, "com.docker.compose.service": "web" });
    let want = Some((id.into(), "web".into()));
    assert_eq!(service("/norix-3f2504e04f89-web-1", web.clone()), want);
    assert_eq!(service("/a-name-of-the-file", web), want);
    // An image cannot say that an app is a Compose app, nor the other way round.
    let both = json!({ "norix.workload_id": "w", "norix.replica_id": "r", "norix.managed_database_id": "d",
        "norix.stack_id": id, "com.docker.compose.service": "web" });
    assert_eq!(service("/norix-3f2504e04f89-web-1", both.clone()), want);
    assert_eq!(
        of("/norix-aaaaaaaaaaaa", both.clone()),
        Some(("r".into(), "".into()))
    );
    assert_eq!(
        service("/norix-aaaaaaaaaaaa", both),
        Some(("".into(), "".into()))
    );
}

#[test]
fn a_service_is_all_its_containers() {
    let one = |memory_bytes, memory_limit_bytes| AppUsage {
        stack_id: "s".into(),
        service: "web".into(),
        ..usage_of("", 60.0, memory_bytes, memory_limit_bytes)
    };
    let mut web = one(10, 100);
    web.add(&one(5, 100));
    assert_eq!(
        web,
        AppUsage {
            cpu_percent: 100.0,
            ..one(15, 200)
        }
    );
    web.add(&one(1, 0));
    assert_eq!(web.memory_limit_bytes, 0);
    assert!(
        web.same_service(&one(0, 0))
            && !usage_of("r", 0.0, 0, 0).same_service(&usage_of("r", 0.0, 0, 0))
    );
}

fn usage_of(
    replica: &str,
    cpu_percent: f64,
    memory_bytes: u64,
    memory_limit_bytes: u64,
) -> AppUsage {
    AppUsage {
        replica_id: replica.into(),
        database_id: String::new(),
        stack_id: String::new(),
        service: String::new(),
        cpu_percent,
        memory_bytes,
        memory_limit_bytes,
    }
}

#[test]
fn a_heartbeat_takes_the_measure_once() {
    let usage = |memory_bytes| vec![usage_of("r", 1.5, memory_bytes, 0)];
    give_back(usage(1));
    assert_eq!(take(), usage(1));
    assert!(take().is_empty());
    // It did not arrive, and there is a newer one already.
    give_back(usage(3));
    give_back(usage(2));
    assert_eq!(take(), usage(3));
}
