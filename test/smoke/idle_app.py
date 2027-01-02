"""The app of idle-apps.sh: a page, a slow download and a WebSocket. And the client of the WebSocket."""

import base64
import hashlib
import os
import socket
import ssl
import sys
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class App(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.headers.get("Upgrade", "").lower() == "websocket":
            key = self.headers["Sec-WebSocket-Key"] + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
            self.send_response(101)
            self.send_header("Upgrade", "websocket")
            self.send_header("Connection", "Upgrade")
            self.send_header("Sec-WebSocket-Accept", base64.b64encode(hashlib.sha1(key.encode()).digest()).decode())
            self.end_headers()
            while heard := self.connection.recv(1024):
                self.connection.sendall(heard)
            self.close_connection = True
            return
        self.send_response(200)
        self.end_headers()
        for n in range(int(self.path[6:]) if self.path.startswith("/slow/") else 0):
            self.wfile.write(b"%d\n" % n)
            self.wfile.flush()
            time.sleep(1)
        self.wfile.write(b"hello\n")

    def log_message(self, *_):
        pass


class Server(ThreadingHTTPServer):
    # Python keeps only 5 that wait. With 100 at once, Linux then leaves some without an answer, also without Norix.
    request_queue_size = 128


def websocket(host, port, seconds):
    """Says something at the start and after `seconds`, through Caddy. The frames only have to come back as they are."""
    context = ssl._create_unverified_context()
    stream = context.wrap_socket(socket.create_connection(("127.0.0.1", port)), server_hostname=host)
    stream.sendall(f"GET / HTTP/1.1\r\nHost: {host}\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: {base64.b64encode(os.urandom(16)).decode()}\r\n\r\n".encode())
    answer = b""
    while b"\r\n\r\n" not in answer:
        answer += stream.recv(1024)
    assert answer.startswith(b"HTTP/1.1 101 "), answer
    for wait in (0, seconds):
        time.sleep(wait)
        frame = b"\x81\x82" + bytes(4) + b"ok"
        stream.sendall(frame)
        assert stream.recv(1024) == frame
    print("ok")


if sys.argv[1:]:
    websocket(sys.argv[1], int(sys.argv[2]), int(sys.argv[3]))
else:
    if os.environ.get("ONLY_ONCE"):
        os.mkdir("/ran")  # The second time it fails.
    eaten = b"x" * (int(os.environ.get("EAT_MB", "0")) << 20)
    time.sleep(float(os.environ.get("SLOW", "0")))
    Server(("", 80), App).serve_forever()
