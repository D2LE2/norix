import json
import threading
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer

from norix import NorixClient, NorixError, REASONS
from norix.sandbox import Sandbox


def frame(end: int, message: dict) -> bytes:
    data = json.dumps(message).encode()
    return bytes([end]) + len(data).to_bytes(4, "big") + data


class Panel(BaseHTTPRequestHandler):
    status, body = 200, b""

    def do_POST(self) -> None:
        self.rfile.read(int(self.headers["Content-Length"]))
        self.send_response(Panel.status)
        self.end_headers()
        self.wfile.write(Panel.body)

    def log_message(self, *_: object) -> None:
        pass


class Errors(unittest.TestCase):
    def setUp(self) -> None:
        self.server = HTTPServer(("127.0.0.1", 0), Panel)
        threading.Thread(target=self.server.serve_forever, daemon=True).start()
        self.client = NorixClient(f"http://127.0.0.1:{self.server.server_port}/", "t")

    def tearDown(self) -> None:
        self.server.shutdown()
        self.server.server_close()

    def test_the_reason(self) -> None:
        # What the panel sends for ISOLATION: {"type": …, "value": the protobuf in base64}.
        answer = {"code": "failed_precondition", "message": "no gVisor", "details": [{"type": "v1.SandboxError", "value": "CAU"}]}
        Panel.status, Panel.body = 400, json.dumps(answer).encode()
        with self.assertRaises(NorixError) as refused:
            self.client.sandbox("p")
        self.assertEqual((str(refused.exception), refused.exception.code, refused.exception.reason), ("no gVisor", "failed_precondition", "ISOLATION"))
        Panel.status, Panel.body = 502, b"<html>"
        with self.assertRaisesRegex(NorixError, "HTTP 502"):
            self.client.list_projects()

    def test_a_command_that_is_cut_is_not_a_success(self) -> None:
        box = Sandbox(self.client, {"id": "1"})
        Panel.status, Panel.body = 200, frame(0, {"stdout": "aGk="})
        with self.assertRaises(ConnectionError):
            box.run("x")
        Panel.body = frame(2, {"error": {"code": "unavailable", "message": "the node left"}})
        with self.assertRaisesRegex(NorixError, "the node left"):
            box.run("x")
        Panel.body = frame(0, {"exit": {}}) + frame(2, {})
        self.assertEqual(box.run("x").exit_code, 0)

    def test_the_reasons_are_the_ones_of_the_api(self) -> None:
        from pathlib import Path
        import re

        proto = Path(__file__).parents[3].joinpath("proto/v1/sandbox.proto").read_text()
        names = re.findall(r"SANDBOX_ERROR_REASON_(\w+) = (\d+);", proto)
        self.assertEqual([REASONS[int(number)] for _, number in names[1:]], [name for name, _ in names[1:]])


if __name__ == "__main__":
    unittest.main()
