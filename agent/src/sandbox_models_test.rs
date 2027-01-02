use super::*;

fn count(input: i64, cached: i64, output: i64) -> Count {
    Count {
        input,
        cached,
        output,
    }
}

/// In pieces of any size, as the network gives them.
fn whole(text: &str, size: usize) -> (Count, bool) {
    let mut reader = Reader::Whole(Box::default());
    for part in text.as_bytes().chunks(size) {
        assert_eq!(reader.read(Bytes::copy_from_slice(part)), part);
    }
    reader.end(400)
}

fn parts(text: &str, size: usize, hide: bool) -> (String, (Count, bool)) {
    let mut reader = Reader::Parts(Box::new(Events {
        hide,
        ..Events::default()
    }));
    let mut out = Vec::new();
    for part in text.as_bytes().chunks(size) {
        out.extend(reader.read(Bytes::copy_from_slice(part)));
    }
    out.extend(reader.rest());
    (String::from_utf8(out).unwrap(), reader.end(400))
}

const ANTHROPIC: &str = "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m\",\"usage\":{\"input_tokens\":25,\"cache_creation_input_tokens\":100,\"cache_read_input_tokens\":4000,\"output_tokens\":1}}}\n\n\
event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"\\\"usage\\\":{\\\"output_tokens\\\":0}\"}}\n\n\
event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":15}}\n\n\
event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n";

const OPENAI: &str = "data: {\"id\":\"c\",\"choices\":[{\"delta\":{\"content\":\"hi\"}}],\"usage\":null}\r\n\r\n\
data: {\"id\":\"c\",\"choices\":[],\"usage\":{\"prompt_tokens\":50,\"completion_tokens\":7,\"prompt_tokens_details\":{\"cached_tokens\":20}}}\r\n\r\n\
data: [DONE]\r\n\r\n";

#[test]
fn reads_the_use_of_a_whole_answer() {
    for size in [1, 7, 4096] {
        let text = r#"{"id":"x","content":[{"type":"tool_use","input":{"usage":{"input_tokens":0,"output_tokens":0}}},{"text":"\"usage\":{\"input_tokens\":1}"}],
            "usage" : {"input_tokens":10,"output_tokens":5,"server":{"a":[1,2]}}, "model":"m"}"#;
        assert_eq!(whole(text, size), (count(10, 0, 5), true));
        let last = r#"{"choices":[],"usage":{"prompt_tokens":9,"completion_tokens":3}}"#;
        assert_eq!(whole(last, size), (count(9, 0, 3), true));
    }
    // Never a zero in the place of what nobody said.
    for text in [
        r#"{"choices":[]}"#,
        r#"{"usage":null}"#,
        r#"{"usage":{"prompt_tokens":0,"completion_tokens":0}}"#,
        r#"[{"usage":{"prompt_tokens":5}}]"#,
        r#"{"a":{"usage":{"prompt_tokens":5}}}"#,
        r#"{"usage":{"prompt_tokens":5"#,
        "not json",
    ] {
        assert!(!whole(text, 3).1, "{text}");
    }
}

#[test]
fn reads_the_use_of_an_answer_in_parts() {
    for size in [1, 11, 4096] {
        let (out, end) = parts(ANTHROPIC, size, false);
        assert_eq!(
            (out.as_str(), end),
            (ANTHROPIC, (count(125, 4000, 15), true))
        );

        let (out, end) = parts(OPENAI, size, false);
        assert_eq!((out.as_str(), end), (OPENAI, (count(30, 20, 7), true)));
        // The program did not ask for the use: it does not see that event, and sees the others.
        let (out, end) = parts(OPENAI, size, true);
        assert_eq!(end, (count(30, 20, 7), true));
        assert!(out.contains("\"hi\"") && out.contains("[DONE]") && !out.contains("prompt_tokens"));
    }
    let responses = "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"input_tokens\":8,\"input_tokens_details\":{\"cached_tokens\":3},\"output_tokens\":2}}}\n\n";
    assert_eq!(parts(responses, 5, false).1, (count(5, 3, 2), true));
}

#[test]
fn an_answer_that_was_cut_is_not_known() {
    let cut = ANTHROPIC.find("event: message_delta").unwrap();
    // What it asked is known, and what it got is an estimate.
    let (out, end) = parts(&ANTHROPIC[..cut], 50, false);
    assert_eq!((out.len(), end), (cut, (count(125, 4000, 8), false)));
    let (_, end) = parts(
        &OPENAI[..OPENAI.find("data: {\"id\":\"c\",\"choices\":[]").unwrap()],
        50,
        false,
    );
    assert_eq!(end, (count(100, 0, 4), false));
    assert_eq!(parts("", 1, false).1, (count(0, 0, 0), false));
}

#[test]
fn what_a_request_says() {
    let ask = |path: &str, body: &str| read_ask(path, body.as_bytes());
    let Ok(one) = ask(
        "/v1/messages",
        r#"{"model":"a","model":"b","max_tokens":100,"stream":true}"#,
    ) else {
        panic!("a good request");
    };
    // Each field once: the provider cannot read another model.
    assert_eq!((one.model.as_str(), one.most, one.added), ("b", 100, false));
    assert_eq!(one.body, r#"{"max_tokens":100,"model":"b","stream":true}"#);

    let Ok(one) = ask(
        "/v1/chat/completions",
        r#"{"model":"a","n":3,"max_completion_tokens":10,"stream":true}"#,
    ) else {
        panic!("a good request");
    };
    assert_eq!((one.most, one.added), (30, true));
    assert!(
        String::from_utf8_lossy(&one.body).contains(r#""stream_options":{"include_usage":true}"#)
    );
    let asked = r#"{"model":"a","stream":true,"stream_options":{"include_usage":true}}"#;
    assert!(ask("/v1/chat/completions", asked).is_ok_and(|one| !one.added));
    let no = r#"{"model":"a","stream":true,"stream_options":{"include_usage":false}}"#;
    assert!(ask("/v1/chat/completions", no).is_ok_and(|one| one.added));

    assert!(ask("/v1/responses", r#"{"model":"a","background":true}"#).is_err());
    assert!(ask("/v1/responses", "[]").is_err() && ask("/v1/responses", "").is_err());
}

#[test]
fn a_refusal_says_if_to_try_again() {
    let end = refuse(
        StatusCode::TOO_MANY_REQUESTS,
        "insufficient_quota",
        "used up",
        0,
    );
    assert_eq!(end.headers()["x-should-retry"], "false");
    let wait = refuse(
        StatusCode::TOO_MANY_REQUESTS,
        "rate_limit_exceeded",
        "wait",
        5,
    );
    assert_eq!(wait.headers()["retry-after"], "5");
    assert!(!wait.headers().contains_key("x-should-retry"));
    assert!(
        is("model.norix")
            && is("Model.Norix")
            && !is("x.model.norix")
            && !is("model.norix.evil.test")
    );
}
