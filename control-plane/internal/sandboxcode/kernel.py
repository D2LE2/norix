"""Runs pieces of Python one after the other, with the variables of before (#438). Norix puts it in a sandbox.

kernel.py <folder> <name>: it listens in <folder>/<name>.sock. Each connection is one piece of code: a line of JSON with
{"code"}, and the answer is lines of JSON until {"done"}. When who asked goes away, the code is interrupted.
"""
import ast
import asyncio
import base64
import inspect
import io
import json
import linecache
import os
import re
import signal
import socket
import subprocess
import sys
import threading
import time
import traceback
import types

FOLDER, NAME = sys.argv[1], sys.argv[2]
SOCKET = os.path.join(FOLDER, NAME + ".sock")
ROWS, COLUMNS = 1000, 200
LARGEST = 5 << 20
FORMATS = {
    "_repr_html_": "text/html", "_repr_markdown_": "text/markdown", "_repr_svg_": "image/svg+xml", "_repr_png_": "image/png",
    "_repr_jpeg_": "image/jpeg", "_repr_latex_": "text/latex", "_repr_json_": "application/json",
}

main = types.ModuleType("__main__")
main.__builtins__ = __builtins__
loop = asyncio.new_event_loop()
asyncio.set_event_loop(loop)


class Answer:
    """What goes to who asked. Two threads write."""

    def __init__(self, connection):
        self.connection, self.lock = connection, threading.Lock()

    def send(self, **event):
        data = (json.dumps(event) + "\n").encode()
        with self.lock:
            try:
                self.connection.sendall(data)
            except OSError:
                pass


answer = None


class Output:
    """File 1 or 2 of this process and of the programs that it starts."""

    def __init__(self, number, name):
        self.number, self.name = number, name
        self.read, write = os.pipe()
        os.dup2(write, number)
        os.close(write)
        self.mark = b"\x00" + os.urandom(12).hex().encode() + b"\x00"
        self.there = threading.Event()
        threading.Thread(target=self.copy, daemon=True).start()

    def copy(self):
        held = b""
        while True:
            held += os.read(self.read, 1 << 16)
            while self.mark in held:
                before, held = held.split(self.mark, 1)
                self.say(before)
                self.there.set()
            # The start of a mark, or of a letter, waits for the rest.
            keep = next((n for n in range(min(len(self.mark), len(held)), 0, -1) if self.mark.startswith(held[-n:])), 0)
            ready, held = held[: len(held) - keep], held[len(held) - keep:]
            cut = incomplete(ready)
            ready, held = ready[: len(ready) - cut], ready[len(ready) - cut:] + held
            self.say(ready)

    def say(self, data):
        if data and answer:
            answer.send(**{self.name: data.decode("utf-8", "replace")})

    def flush(self):
        """Returns when all that was written before is sent."""
        self.there.clear()
        os.write(self.number, self.mark)
        self.there.wait(5)


def incomplete(data):
    for back in range(1, min(4, len(data)) + 1):
        byte = data[-back]
        if byte & 0xC0 == 0xC0:
            return back if back < (2 if byte < 0xE0 else 3 if byte < 0xF0 else 4) else 0
        if byte < 0x80:
            return 0
    return 0


def flush():
    for stream in (sys.stdout, sys.stderr):
        try:
            stream.flush()
        except Exception:
            pass
    for output in outputs:
        output.flush()


def plain(value):
    """What JSON can say."""
    if value is None or isinstance(value, (bool, str)):
        return value
    if isinstance(value, int):
        return value if abs(value) < 1 << 53 else str(value)
    if isinstance(value, float):
        return value if value == value and abs(value) != float("inf") else None
    if hasattr(value, "item"):
        try:
            return plain(value.item())
        except Exception:
            pass
    return None if str(value) in ("NaT", "<NA>") else str(value)


def table(value):
    """A DataFrame of pandas or of polars, in parts that a page can show."""
    kind = type(value)
    if kind.__name__ != "DataFrame" or kind.__module__.split(".")[0] not in ("pandas", "polars"):
        return None
    columns = [str(name) for name in list(value.columns)[:COLUMNS]]
    few = value.head(ROWS)
    if kind.__module__.startswith("pandas"):
        few = few.iloc[:, :COLUMNS]
        rows = [[plain(cell) for cell in row] for row in few.itertuples(index=False, name=None)]
        index = [str(name) for name in few.index] if type(value.index).__name__ != "RangeIndex" else []
    else:
        rows, index = [[plain(cell) for cell in row[:COLUMNS]] for row in few.rows()], []
    return {"columns": columns, "rows": rows, "index": index, "totalRows": len(value), "totalColumns": len(value.columns)}


def describe(value):
    data = {}
    try:
        found = value._repr_mimebundle_() if callable(getattr(value, "_repr_mimebundle_", None)) and not isinstance(value, type) else None
        found = found[0] if isinstance(found, tuple) else found
        for name, content in (found or {}).items():
            data[name] = content
    except Exception:
        pass
    for method, name in FORMATS.items():
        if name not in data and not isinstance(value, type) and callable(getattr(value, method, None)):
            try:
                data[name] = getattr(value, method)()
            except Exception:
                continue
    if "text/plain" not in data:
        try:
            data["text/plain"] = repr(value)
        except Exception as error:
            data["text/plain"] = f"<{type(value).__name__}: {error}>"
    out = {}
    for name, content in data.items():
        if isinstance(content, tuple):
            content = content[0]
        if content is None:
            continue
        if isinstance(content, (bytes, bytearray)):
            content = base64.b64encode(content).decode()
        elif not isinstance(content, str):
            try:
                content = json.dumps(content)
            except Exception:
                continue
        if name == "text/plain" and len(content) > 100_000:
            content = content[:100_000] + "…"
        if len(content) <= LARGEST:
            out[name] = content
    return out


def display(*values):
    """Shows something in the middle of the code: an image, a table, a page."""
    flush()
    for value in values:
        try:
            rows = table(value)
        except Exception:
            rows = None
        answer.send(output={"data": describe(value), "table": rows, "result": False})


def figures():
    """The charts that matplotlib has open."""
    plots = sys.modules.get("matplotlib.pyplot")
    if not plots:
        return
    for number in plots.get_fignums():
        figure, image = plots.figure(number), io.BytesIO()
        try:
            figure.savefig(image, format="png", bbox_inches="tight")
            answer.send(output={"data": {"image/png": base64.b64encode(image.getvalue()).decode(), "text/plain": repr(figure)}, "table": None, "result": False})
        except Exception:
            traceback.print_exc()
    plots.close("all")


def shell(command):
    """A line that starts with ! or with %pip, as in a notebook."""
    return subprocess.run(command, shell=True).returncode


def translate(code):
    def one(found):
        space, percent, command = found.groups()
        if percent and not command.startswith("pip "):
            return found.group(0)
        return f"{space}__norix_shell__({(sys.executable + ' -m ' if percent else '') + command!r})"

    try:
        ast.parse(code)
        return code
    except SyntaxError:
        return re.sub(r"(?m)^([ \t]*)(?:(%)|!)(.+)$", one, code)


def run(code, number):
    """Returns the error, or None."""
    name = f"<code {number}>"
    try:
        code = translate(code)
        linecache.cache[name] = (len(code), None, code.splitlines(True), name)
        tree = ast.parse(code, name)
        last = tree.body.pop() if tree.body and isinstance(tree.body[-1], ast.Expr) and not code.rstrip().endswith(";") else None
        flags = ast.PyCF_ALLOW_TOP_LEVEL_AWAIT
        value = None
        for part, mode in ((tree, "exec"), (last and ast.Expression(last.value), "eval")):
            if part is None:
                continue
            value = eval(compile(part, name, mode, flags=flags, dont_inherit=True), main.__dict__)
            if inspect.iscoroutine(value):
                value = loop.run_until_complete(value)
        figures()
        if last is not None and value is not None:
            main.__dict__["_"] = value
            flush()
            try:
                rows = table(value)
            except Exception:
                rows = None
            answer.send(output={"data": describe(value), "table": rows, "result": True})
        return None
    except SystemExit as error:
        return None if error.code in (None, 0) else {"name": "SystemExit", "value": str(error.code), "traceback": ""}
    except BaseException as error:
        lines = traceback.TracebackException.from_exception(error)
        while lines.stack and lines.stack[0].filename == __file__:
            del lines.stack[0]
        return {"name": type(error).__name__, "value": str(error), "traceback": "".join(lines.format())}


def interrupt_when_gone(connection, ended):
    """Nobody waits for it any more, or its time ended."""
    try:
        connection.recv(1)
    except OSError:
        pass
    if ended.is_set():
        return
    me = os.getpid()
    os.kill(me, signal.SIGINT)
    if not ended.wait(5):
        os._exit(1)  # It does not listen. The next piece of code starts again, and says so.


def listen():
    server = socket.socket(socket.AF_UNIX)
    try:
        other = socket.socket(socket.AF_UNIX)
        other.connect(SOCKET)
        sys.exit(0)  # Another one was faster.
    except OSError:
        pass
    try:
        os.unlink(SOCKET)
    except OSError:
        pass
    server.bind(SOCKET)
    os.chmod(SOCKET, 0o600)
    server.listen(16)
    return server


signal.signal(signal.SIGINT, signal.default_int_handler)  # Also when who started this ignored it.
server = listen()
with open(os.path.join(FOLDER, NAME + ".pid"), "w") as file:
    file.write(str(os.getpid()))
os.environ.setdefault("MPLBACKEND", "Agg")
outputs = [Output(1, "stdout"), Output(2, "stderr")]
sys.stdout = io.TextIOWrapper(os.fdopen(1, "wb", 0), encoding="utf-8", errors="replace", write_through=True)
sys.stderr = io.TextIOWrapper(os.fdopen(2, "wb", 0), encoding="utf-8", errors="replace", write_through=True)
sys.stdin = open(os.devnull)
sys.path.insert(0, "")
sys.argv = [""]
main.display, main.__norix_shell__ = display, shell
sys.modules["__main__"] = main
count = 0
while True:
    try:
        connection, _ = server.accept()
        with connection, connection.makefile("rb") as lines:
            asked = json.loads(lines.readline() or b"{}")
            if "code" not in asked:
                continue
            count += 1
            answer, ended, started = Answer(connection), threading.Event(), time.monotonic()
            threading.Thread(target=interrupt_when_gone, args=(connection, ended), daemon=True).start()
            error = run(asked["code"], count)
            ended.set()
            flush()
            if error:
                answer.send(error=error)
            answer.send(done={"count": count, "milliseconds": int((time.monotonic() - started) * 1000)})
            answer = None
            try:
                connection.shutdown(socket.SHUT_RDWR)
            except OSError:
                pass
    except KeyboardInterrupt:
        pass  # It came after the end of the code.
    except Exception:
        answer = None
