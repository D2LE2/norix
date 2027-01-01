"""A small internet for test/smoke/sandboxes.sh: a DNS and web servers, in a network namespace of their own."""
import http.server
import socket
import threading

NAMES = {
    b"allowed.test": "203.0.113.2",
    b"a.wild.test": "203.0.113.3",
    b"other.test": "203.0.113.3",
    b"rebind.test": "192.168.177.20",  # A public name with an address of the private network.
}


class Page(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b"the internet\n")

    def do_POST(self):
        """An API that needs a key (#435). It never says the key."""
        body = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        good = self.headers.get("X-Key") == "the-real-key"
        self.send_response(200 if good else 401)
        self.end_headers()
        self.wfile.write(b"%s %d bytes, for %s\n" % (b"good" if good else b"bad", len(body), self.headers["Host"].encode()))

    def log_message(self, *_):
        pass


def dns():
    server = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    server.bind(("203.0.113.2", 53))
    while True:
        question, client = server.recvfrom(1500)
        end, labels = 12, []
        while question[end]:
            labels.append(question[end + 1 : end + 1 + question[end]])
            end += 1 + question[end]
        end += 5
        address = NAMES.get(b".".join(labels).lower())
        head = question[:2] + (b"\x81\x80" if address else b"\x81\x83") + b"\0\1" + (b"\0\1" if address else b"\0\0") + b"\0\0\0\0"
        answer = b"\xc0\x0c\0\1\0\1\0\0\0\x05\0\4" + socket.inet_aton(address) if address else b""
        server.sendto(head + question[12:end] + answer, client)


for port in (80, 443, 11434):
    threading.Thread(target=http.server.ThreadingHTTPServer(("0.0.0.0", port), Page).serve_forever, daemon=True).start()
dns()
