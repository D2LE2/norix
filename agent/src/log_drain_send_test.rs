use tokio::net::TcpListener;
use tokio_rustls::rustls::pki_types::{PrivateKeyDer, PrivatePkcs8KeyDer};
use tokio_rustls::rustls::ServerConfig;
use tokio_rustls::TlsAcceptor;

use super::*;

pub(crate) fn target(kind: &str, address: &str) -> Target {
    Target {
        plan: DesiredLogDrain {
            id: "d1".into(),
            kind: kind.into(),
            address: address.into(),
            headers: [("authorization".to_string(), "Bearer s3cret".to_string())].into(),
            signing_secret: "key".into(),
            logs: true,
            ..Default::default()
        },
        allow: vec!["127.0.0.1".into()],
        organization: "o1".into(),
        node: "node one".into(),
    }
}

pub(crate) fn line(time: u64, text: &str) -> Record {
    Record {
        time,
        app: Arc::new(LogDrainApp {
            id: "w1".into(),
            name: "web".into(),
            project_id: "p1".into(),
            project_name: "My \"shop\"]".into(),
            environment_name: "Production".into(),
            sandbox: false,
        }),
        instance: "r1".into(),
        content: Content::Line {
            stderr: false,
            text: text.into(),
        },
    }
}

/// Answers each request with the next answer, and gives back what it received.
pub(crate) async fn server(
    answers: Vec<&'static str>,
) -> (String, tokio::task::JoinHandle<Vec<String>>) {
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let address = format!("http://{}", listener.local_addr().unwrap());
    let task = tokio::spawn(async move {
        let mut seen = Vec::new();
        for answer in answers {
            let (mut stream, _) = listener.accept().await.unwrap();
            let mut text = Vec::new();
            loop {
                let mut piece = [0; 4096];
                let count = stream.read(&mut piece).await.unwrap();
                text.extend_from_slice(&piece[..count]);
                let request = String::from_utf8_lossy(&text);
                let Some((head, body)) = request.split_once("\r\n\r\n") else {
                    continue;
                };
                let length = head.to_lowercase();
                let length = length.split("content-length: ").nth(1).unwrap();
                let length: usize = length.lines().next().unwrap().parse().unwrap();
                if body.len() >= length {
                    break;
                }
            }
            stream.write_all(answer.as_bytes()).await.unwrap();
            seen.push(String::from_utf8(text).unwrap());
        }
        seen
    });
    (address, task)
}

const OK: &str = "HTTP/1.1 200 OK\r\ncontent-length: 0\r\nconnection: close\r\n\r\n";

#[test]
fn a_signature_that_others_can_check() {
    // printf '10.{"a":1}\n' | openssl dgst -sha256 -hmac key
    assert_eq!(
        signature("key", 10, "{\"a\":1}\n"),
        "t=10,v1=980f3eeceadb76e39beae39d0a24ea9bc61ca4c3fdd33916813ee27de3b2b58f"
    );
}

#[test]
fn times() {
    assert_eq!(time_text(0), "1970-01-01T00:00:00.000000000Z");
    assert_eq!(
        time_text(1_709_210_096_000_000_007),
        "2024-02-29T12:34:56.000000007Z"
    );
    assert_eq!(
        time_text(1_798_761_599_999_999_999),
        "2026-12-31T23:59:59.999999999Z"
    );
}

#[tokio::test]
async fn http_sends_lines_with_their_app_and_a_signature() {
    let (address, server) = server(vec![OK]).await;
    let target = target("http", &format!("{address}/in?key=1"));
    let refused = send(&target, 7, &[line(1, "hello"), line(2, "bye")]).await;
    assert_eq!(refused, Ok(0));
    let request = server.await.unwrap().remove(0);
    let (head, body) = request.split_once("\r\n\r\n").unwrap();
    assert!(head.starts_with("POST /in?key=1 "), "{head}");
    assert!(head.contains("authorization: Bearer s3cret"), "{head}");
    assert!(head.contains("x-norix-delivery: d1-7"), "{head}");
    let signed = head.split("x-norix-signature: ").nth(1).unwrap();
    let signed = signed.lines().next().unwrap();
    let stamp = signed[2..].split(',').next().unwrap().parse().unwrap();
    assert_eq!(signed, signature("key", stamp, body));
    let lines: Vec<Value> = body
        .lines()
        .map(|l| serde_json::from_str(l).unwrap())
        .collect();
    assert_eq!(lines.len(), 2);
    assert_eq!(lines[0]["message"], "hello");
    assert_eq!(lines[0]["organization_id"], "o1");
    assert_eq!(lines[0]["project_id"], "p1");
    assert_eq!(lines[0]["app"], "web");
}

#[tokio::test]
async fn otlp_groups_by_app_and_counts_what_was_refused() {
    let partial = "HTTP/1.1 200 OK\r\ncontent-length: 45\r\nconnection: close\r\n\r\n{\"partialSuccess\":{\"rejectedLogRecords\":\"1\"}}";
    let (address, server) = server(vec![partial, OK]).await;
    let mut usage = line(3, "");
    usage.content = Content::Usage {
        cpu_nanos: 1_500_000_000,
        memory_bytes: 1024,
        received_bytes: 5,
        sent_bytes: 6,
    };
    let records = [line(1, "hello"), line(2, "bye"), usage];
    assert_eq!(send(&target("otlp", &address), 1, &records).await, Ok(1));
    let requests = server.await.unwrap();
    let body = |i: usize| -> Value {
        serde_json::from_str(requests[i].split_once("\r\n\r\n").unwrap().1).unwrap()
    };
    assert!(requests[0].starts_with("POST /v1/logs "));
    let logs = &body(0)["resourceLogs"];
    assert_eq!(logs.as_array().unwrap().len(), 1);
    let sent = &logs[0]["scopeLogs"][0]["logRecords"];
    assert_eq!(sent.as_array().unwrap().len(), 2);
    assert_eq!(sent[0]["timeUnixNano"], "1");
    assert_eq!(sent[0]["body"]["stringValue"], "hello");
    assert!(requests[1].starts_with("POST /v1/metrics "));
    let metrics = &body(1)["resourceMetrics"][0]["scopeMetrics"][0]["metrics"];
    assert_eq!(metrics[0]["sum"]["dataPoints"][0]["asDouble"], 1.5);
    assert_eq!(metrics[1]["gauge"]["dataPoints"][0]["asInt"], "1024");
}

#[tokio::test]
async fn what_can_be_tried_again_and_what_cannot() {
    for (answer, want) in [
        ("HTTP/1.1 503 No\r\ncontent-length: 0\r\nconnection: close\r\n\r\n", true),
        ("HTTP/1.1 401 No\r\ncontent-length: 0\r\nconnection: close\r\n\r\n", true),
        ("HTTP/1.1 302 No\r\nlocation: http://10.0.0.1\r\ncontent-length: 0\r\nconnection: close\r\n\r\n", true),
        ("HTTP/1.1 400 No\r\ncontent-length: 0\r\nconnection: close\r\n\r\n", false),
    ] {
        let (address, _server) = server(vec![answer]).await;
        let failure = send(&target("http", &address), 1, &[line(1, "x")]).await.unwrap_err();
        assert_eq!(matches!(failure, Failure::Again(_)), want, "{failure:?}");
    }
}

#[tokio::test]
async fn never_the_network_of_this_server() {
    for address in [
        "http://127.0.0.1:1",
        "http://localhost:1",
        "http://10.1.2.3",
        "http://169.254.169.254",
        "http://[::1]:1",
    ] {
        let mut target = target("http", address);
        target.allow = vec![];
        let failure = send(&target, 1, &[line(1, "x")]).await.unwrap_err();
        assert!(
            format!("{failure:?}").contains("not allowed"),
            "{address}: {failure:?}"
        );
    }
    // A range that the panel allows does not open the metadata of the cloud.
    let mut target = target("http", "http://169.254.169.254");
    target.allow = vec!["169.254.0.0/16".into()];
    let failure = send(&target, 1, &[line(1, "x")]).await.unwrap_err();
    assert!(
        format!("{failure:?}").contains("not allowed"),
        "{failure:?}"
    );
}

#[test]
fn a_line_of_a_sandbox_says_it() {
    let mut record = line(1, "hello");
    record.app = Arc::new(LogDrainApp {
        id: "s1".into(),
        name: "lab".into(),
        sandbox: true,
        ..Default::default()
    });
    let records = [record];
    let sent: Value = serde_json::from_str(&json_lines(&target("http", ""), &records)).unwrap();
    assert_eq!(
        (&sent["sandbox"], &sent["sandbox_id"]),
        (&json!("lab"), &json!("s1"))
    );
    assert!(sent["app"].is_null() && sent["app_id"].is_null());
    let text = syslog_line(&target("syslog", ""), &records[0]).unwrap();
    assert!(text.contains(" sandbox_id=\"s1\"]"), "{text}");
    let text = otlp(&target("otlp", ""), &records)[0].1.to_string();
    assert!(
        text.contains("norix.sandbox.id") && !text.contains("norix.workload.id"),
        "{text}"
    );
}

#[test]
fn a_line_of_syslog() {
    let text = syslog_line(
        &target("syslog", ""),
        &line(1_709_210_096_123_456_789, "GET / 200"),
    )
    .unwrap();
    assert_eq!(
        text,
        "<134>1 2024-02-29T12:34:56.123456Z node_one web r1 - [norix@32473 organization=\"o1\" \
         project=\"My \\\"shop\\\"\\]\" project_id=\"p1\" environment=\"Production\" app_id=\"w1\"] GET / 200"
    );
}

#[tokio::test]
async fn syslog_goes_with_tls_and_a_certificate_that_is_checked() {
    let made = rcgen::generate_simple_self_signed(["127.0.0.1".to_string()]).unwrap();
    let certificate = made.cert.der().clone();
    let key = PrivateKeyDer::from(PrivatePkcs8KeyDer::from(made.signing_key.serialize_der()));
    let config = ServerConfig::builder_with_provider(provider())
        .with_safe_default_protocol_versions()
        .unwrap()
        .with_no_client_auth()
        .with_single_cert(vec![certificate.clone()], key)
        .unwrap();
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let address = listener.local_addr().unwrap().to_string();
    let server = tokio::spawn(async move {
        let acceptor = TlsAcceptor::from(Arc::new(config));
        let (stream, _) = listener.accept().await.unwrap();
        assert!(
            acceptor.accept(stream).await.is_err(),
            "it trusted a stranger"
        );
        let (stream, _) = listener.accept().await.unwrap();
        let mut stream = acceptor.accept(stream).await.unwrap();
        let mut text = String::new();
        stream.read_to_string(&mut text).await.unwrap();
        text
    });
    let target = target("syslog", &address);
    let records = [line(1, "one"), line(2, "two")];
    assert!(syslog(&target, &records, RootCertStore::empty())
        .await
        .is_err());
    let mut roots = RootCertStore::empty();
    roots.add(certificate).unwrap();
    syslog(&target, &records, roots).await.unwrap();
    let text = server.await.unwrap();
    let first = syslog_line(&target, &records[0]).unwrap();
    assert!(
        text.starts_with(&format!("{} {first}", first.len())),
        "{text}"
    );
    assert!(text.ends_with(" two"));
}
