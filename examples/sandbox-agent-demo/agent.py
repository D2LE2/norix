"""An assistant that writes code, looks at what happens and corrects it, in a sandbox of Norix.

    pip install ./sdk/python
    export NORIX_API=https://panel.example.com NORIX_TOKEN=norix_pat_…
    python3 examples/sandbox-agent-demo/agent.py <project-id>

There is no model here, so it always does the same and costs nothing: next_step() has the answers of one, written by
hand. To use a real model, send it `history` and return what it says in the same way. Nothing else changes.
"""

import sys
import time

from norix import NorixClient, Sandbox

TEST = """
from app import total

def test_total():
    assert total([{"price": 2.5, "units": 2}, {"price": 1, "units": 3}]) == 8
"""

APP = """
import http.server, json

def total(items):
    return sum(item["price"] for item in items)

class Page(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        body = json.dumps({"total": total([{"price": 2.5, "units": 2}])}).encode()
        self.send_response(200)
        self.end_headers()
        self.wfile.write(body)

if __name__ == "__main__":
    http.server.ThreadingHTTPServer(("0.0.0.0", 8000), Page).serve_forever()
"""


def next_step(history):
    """What a model would answer. `history` has each action with its result."""
    done = len(history)
    if done == 0:
        return "I need something to run the tests.", "run", "pip install --quiet --root-user-action=ignore pytest"
    if done == 1:
        return "First, what it has to do.", "write", ("/work/test_app.py", TEST)
    if done == 2:
        return "And the program.", "write", ("/work/app.py", APP)
    action, result = history[-1]
    if action == "write":
        return "Does it work?", "run", "cd /work && python -m pytest -q"
    if action == "run" and result.exit_code != 0:
        fixed = APP.replace('item["price"]', 'item["price"] * item["units"]')
        return "The test says that the units do not count. I correct it.", "write", ("/work/app.py", fixed)
    if action == "run":
        return "The tests pass. I start the server.", "serve", "exec python /work/app.py"
    return "It answers. I finished.", "end", None


def act(box: Sandbox, action, value):
    if action == "write":
        box.write(*value)
        print(f"  wrote {value[0]}")
        return None
    if action == "run":
        print(f"  $ {value}")
        result = box.run(value, timeout=300)
        print("".join(f"  | {line}\n" for line in (result.stdout + result.stderr).decode(errors="replace").splitlines()[-12:]), end="")
        return result
    box.start_process(value)  # It goes on when nobody looks.
    for _ in range(50):
        answer = box.run("python -c 'import urllib.request as u; print(u.urlopen(\"http://127.0.0.1:8000\").read().decode())'")
        if answer.exit_code == 0:
            print(f"  | {answer.text.strip()}")
            return answer
        time.sleep(0.2)
    raise SystemExit("the server does not answer")


def main():
    if len(sys.argv) != 2:
        raise SystemExit(__doc__)
    client = NorixClient()
    # It can only reach the packages of Python: nothing that this code does goes anywhere else.
    with client.sandbox(sys.argv[1], template="python", allow=["@python"], ttl_seconds=900) as box:
        print(f"{box.name}: {box.tier}")
        history = []
        while len(history) < 20:  # A model can go round and round.
            why, action, value = next_step(history)
            print(why)
            if action == "end":
                return
            history.append((action, act(box, action, value)))
        raise SystemExit("too many steps")


if __name__ == "__main__":
    main()
