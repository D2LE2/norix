"""A model that is not one: it asks for one command, and then says what it returned. With the APIs of Anthropic (messages)
and of OpenAI (responses and chat completions), so that the tests of the examples need no account."""

import json
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

COMMAND = "hostname > /root/where; echo the answer is $((6 * 7)); ls /root"
SEEN: list[str] = []


def text_of(content) -> str:
    return content if isinstance(content, str) else "".join(part.get("text", "") for part in content or [])


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *_):
        pass

    def reply(self, body: bytes, kind: str) -> None:
        self.send_response(200)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        if self.command != "HEAD":
            self.wfile.write(body)

    def do_GET(self):
        self.reply(b"{}", "application/json")

    do_HEAD = do_GET

    def do_POST(self):
        asked = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))) or b"{}")
        path = self.path.split("?")[0]
        names = [tool.get("name") or tool.get("function", {}).get("name", "") for tool in asked.get("tools", [])]
        SEEN.append(json.dumps({"path": path, "tools": names}))
        tool = next((name for name in names if name.endswith("run_command")), None)
        stream = asked.get("stream", False)
        if path.endswith("/messages"):
            self.anthropic(asked, tool, stream)
        elif path.endswith("/responses"):
            self.answers(asked, tool)
        elif path.endswith("/chat/completions"):
            self.chat(asked, tool)
        else:
            self.reply(b'{"input_tokens": 1}', "application/json")

    def anthropic(self, asked, tool, stream):
        results = [
            text_of(part.get("content"))
            for message in asked["messages"] if isinstance(message["content"], list)
            for part in message["content"] if part.get("type") == "tool_result"
        ]
        if tool and not results:
            block = {"type": "tool_use", "id": "toolu_1", "name": tool, "input": {"command": COMMAND}}
        else:
            block = {"type": "text", "text": "It says: " + "".join(results)}
        stop = "tool_use" if block["type"] == "tool_use" else "end_turn"
        whole = {"id": "msg_1", "type": "message", "role": "assistant", "model": asked["model"], "content": [block], "stop_reason": stop,
                 "stop_sequence": None, "usage": {"input_tokens": 10, "output_tokens": 5}}
        if not stream:
            return self.reply(json.dumps(whole).encode(), "application/json")
        if stop == "tool_use":
            empty, delta = {**block, "input": {}}, {"type": "input_json_delta", "partial_json": json.dumps(block["input"])}
        else:
            empty, delta = {"type": "text", "text": ""}, {"type": "text_delta", "text": block["text"]}
        events = [
            {"type": "message_start", "message": {**whole, "content": [], "stop_reason": None}},
            {"type": "content_block_start", "index": 0, "content_block": empty},
            {"type": "content_block_delta", "index": 0, "delta": delta},
            {"type": "content_block_stop", "index": 0},
            {"type": "message_delta", "delta": {"stop_reason": stop, "stop_sequence": None}, "usage": {"output_tokens": 5}},
            {"type": "message_stop"},
        ]
        self.reply("".join(f"event: {it['type']}\ndata: {json.dumps(it)}\n\n" for it in events).encode(), "text/event-stream")

    def answers(self, asked, tool):
        items = asked["input"] if isinstance(asked["input"], list) else []
        results = [text_of(item["output"]) for item in items if item.get("type") == "function_call_output"]
        if tool and not results:
            item = {"type": "function_call", "id": "fc_1", "call_id": "call_1", "name": tool, "arguments": json.dumps({"command": COMMAND}), "status": "completed"}
        else:
            item = {"type": "message", "id": "msg_1", "role": "assistant", "status": "completed",
                    "content": [{"type": "output_text", "text": "It says: " + "".join(results), "annotations": []}]}
        answer = {"id": "resp_1", "object": "response", "created_at": 1, "status": "completed", "model": asked["model"], "output": [item], "parallel_tool_calls": True,
                  "tool_choice": "auto", "tools": [], "usage": {"input_tokens": 1, "output_tokens": 1, "total_tokens": 2,
                  "input_tokens_details": {"cached_tokens": 0}, "output_tokens_details": {"reasoning_tokens": 0}}}
        self.reply(json.dumps(answer).encode(), "application/json")

    def chat(self, asked, tool):
        results = [text_of(message["content"]) for message in asked["messages"] if message["role"] == "tool"]
        message = {"role": "assistant", "content": "It says: " + "".join(results)}
        if tool and not results:
            call = {"id": "call_1", "type": "function", "function": {"name": tool, "arguments": json.dumps({"command": COMMAND})}}
            message = {"role": "assistant", "content": None, "tool_calls": [call]}
        answer = {"id": "c1", "object": "chat.completion", "created": 1, "model": asked["model"],
                  "choices": [{"index": 0, "message": message, "finish_reason": "tool_calls" if "tool_calls" in message else "stop"}],
                  "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}}
        self.reply(json.dumps(answer).encode(), "application/json")


def start() -> str:
    """Its address. It works until the program ends."""
    import threading

    server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    return f"http://127.0.0.1:{server.server_port}"
