"""Sandboxes: run code apart from the rest, for a while. docs/user/sandboxes.md"""

from __future__ import annotations

import base64
import json
import os
import shutil
import urllib.parse
from contextlib import contextmanager
from dataclasses import dataclass
from typing import IO, TYPE_CHECKING, Any, Iterator, Mapping, Optional, Sequence, Union

if TYPE_CHECKING:
    from . import NorixClient

Command = Union[str, Sequence[str]]


@dataclass(frozen=True)
class Result:
    """What a command wrote, and how it ended. 124 with ``timed_out``: it reached its limit of time."""

    exit_code: int
    stdout: bytes
    stderr: bytes
    timed_out: bool = False

    @property
    def text(self) -> str:
        return self.stdout.decode("utf-8", "replace")


@dataclass(frozen=True)
class Output:
    """A part of what a command writes while it runs."""

    data: bytes
    error: bool = False
    """It is from the output for errors (stderr)."""


@dataclass(frozen=True)
class CodeResult:
    """What a piece of code did. ``outputs`` has what it showed, with the value of the last line at the end."""

    stdout: str
    stderr: str
    outputs: list[dict[str, Any]]
    error: Optional[dict[str, str]]
    timed_out: bool
    lost: bool

    @property
    def text(self) -> str:
        """The value of the last line."""
        last = self.outputs[-1] if self.outputs else {}
        return last.get("data", {}).get("text/plain", "") if last.get("result") else ""

    @property
    def images(self) -> list[bytes]:
        found = (one.get("data", {}) for one in self.outputs)
        return [base64.b64decode(data.get("image/png") or data["image/jpeg"]) for data in found if "image/png" in data or "image/jpeg" in data]


@dataclass(frozen=True)
class File:
    path: str
    size: int
    directory: bool
    modified_at: int
    mode: int


@dataclass(frozen=True)
class Port:
    port: int
    access: str
    url: str
    token: str = ""


class Sandbox:
    """One sandbox. With ``with``, it is destroyed at the end."""

    def __init__(self, client: "NorixClient", data: Mapping[str, Any]) -> None:
        self._client = client
        self._set(data)

    def _set(self, data: Mapping[str, Any]) -> None:
        self.data = dict(data)
        """Everything that the panel says of it."""
        self.id: str = data["id"]
        self.name: str = data.get("name", "")
        self.state: str = data.get("state", "").removeprefix("SANDBOX_STATE_").lower()
        self.tier: str = data.get("tier", "")

    def __repr__(self) -> str:
        return f"<Sandbox {self.name} {self.id} {self.state}>"

    def __enter__(self) -> "Sandbox":
        return self

    def __exit__(self, *_: Any) -> None:
        self.destroy()

    def _call(self, method: str, timeout: Optional[float] = None, **body: Any) -> Any:
        return self._client._connect(f"v1.SandboxService/{method}", {"id": self.id, **body}, timeout)

    def _change(self, method: str, **body: Any) -> "Sandbox":
        self._set(self._call(method, 150, **body)["sandbox"])
        return self

    def refresh(self) -> "Sandbox":
        return self._change("GetSandbox")

    def stop(self) -> "Sandbox":
        """Its files stay, and its programs end."""
        return self._change("StopSandbox")

    def start(self) -> "Sandbox":
        return self._change("StartSandbox")

    def pause(self) -> "Sandbox":
        """Its programs stop where they are, and use no memory. Only in a micro-VM."""
        return self._change("PauseSandbox")

    def resume(self) -> "Sandbox":
        return self._change("StartSandbox")

    def fork(self, count: int = 1, *, name: str = "", files_only: bool = False, ttl_seconds: int = 0) -> "list[Sandbox]":
        """Others like this one, that go on from here. All of them, or none."""
        found = self._call("ForkSandbox", 300, count=count, name=name, filesOnly=files_only, ttlSeconds=ttl_seconds)
        return [Sandbox(self._client, item) for item in found["sandboxes"]]

    def snapshot(self, name: str, *, memory: bool = False, outside: bool = False, ttl_seconds: int = 0) -> dict[str, Any]:
        """A copy to start others from: ``client.sandbox(project, snapshot_id=copy["id"])``."""
        limit = 135 * 60 if outside else 16 * 60
        return self._call("SnapshotSandbox", limit, name=name, memory=memory, outside=outside, ttlSeconds=ttl_seconds)["snapshot"]

    def screen(self) -> bytes:
        """What the screen of a browser or a desktop shows, a PNG."""
        return base64.b64decode(self._call("GetSandboxScreen")["png"])

    def input(self, *actions: Mapping[str, Any]) -> bytes:
        """Uses the mouse and the keyboard, and gives the screen after that: ``box.input({"kind": "click", "x": 200, "y": 300},
        {"kind": "type", "text": "hello"}, {"kind": "key", "text": "Return"})``."""
        return base64.b64decode(self._call("SendSandboxInput", actions=list(actions), screen=True)["screen"]["png"])

    def open_kit(self) -> tuple[str, str]:
        """The address and the token of its browser (CDP) or of its server of tools (MCP). The token goes in
        ``Authorization: Bearer``."""
        opened = self._call("OpenSandboxKit")
        return self._client.base_url + opened["path"], opened["token"]

    def diff(self) -> bytes:
        """What changed in the repository that it started with, for ``git apply``."""
        return base64.b64decode(self._call("GetSandboxDiff", 330).get("patch", ""))

    def open_pull_request(self, title: str, description: str = "", *, branch: str = "", into: str = "") -> str:
        """Proposes the changes in a new branch, and returns the address. Look at ``diff`` before."""
        return self._call("OpenSandboxPullRequest", 330, title=title, description=description, branch=branch, into=into)["url"]

    def checkpoint(self, label: str = "", *, metadata: Optional[Mapping[str, str]] = None, files_only: bool = False, keep: int = 0) -> dict[str, Any]:
        """A point to go back to with ``restore``. With ``keep``, the oldest ones are deleted until that many are left."""
        return self._call("CreateSandboxCheckpoint", 16 * 60, label=label, metadata=dict(metadata or {}), filesOnly=files_only, keep=keep)["checkpoint"]

    def checkpoints(self) -> list[dict[str, Any]]:
        """The oldest first. ``parentId`` says after which one each one is."""
        return self._call("ListSandboxCheckpoints").get("checkpoints", [])

    def restore(self, checkpoint_id: str = "") -> "Sandbox":
        """Goes back to a checkpoint, or to the last one. What it has now is lost."""
        return self._change("RestoreSandboxCheckpoint", checkpointId=checkpoint_id)

    @contextmanager
    def step(self, label: str, *, undo_on_error: bool = False, metadata: Optional[Mapping[str, str]] = None, files_only: bool = False, keep: int = 20) -> Iterator[dict[str, Any]]:
        """A checkpoint before something that can go wrong: ``with box.step("tests") as point: …``. With
        ``undo_on_error``, an exception inside also sends the sandbox back."""
        point = self.checkpoint(label, metadata=metadata, files_only=files_only, keep=keep)
        try:
            yield point
        except BaseException:
            if undo_on_error:
                self.restore(point["id"])
            raise

    def extend(self, ttl_seconds: int) -> "Sandbox":
        """It ends that many seconds from now."""
        return self._change("ExtendSandbox", ttlSeconds=ttl_seconds)

    def set_egress(self, allow: Sequence[str] = (), mode: str = "restricted") -> "Sandbox":
        """What it can reach: names and addresses, or everything with the mode "open"."""
        return self._change("SetSandboxEgress", egressMode=mode, egressAllow=list(allow))

    def set_credentials(self, credentials: Sequence[Mapping[str, Any]]) -> "Sandbox":
        """The keys that the node adds to its calls: ``{"host": "api.example.com", "value": "Bearer …"}``. All of them."""
        return self._change("SetSandboxCredentials", credentials=[dict(one) for one in credentials])

    def destroy(self) -> None:
        self._call("DestroySandbox")

    def run_code(self, code: str, *, language: str = "", context: str = "", timeout: int = 0, restart: bool = False) -> CodeResult:
        """Runs Python, or JavaScript, that keeps its variables for the next time. An error of the code is in
        ``error``, and not an exception here."""
        limit = (timeout or 300) + 60
        found = self._call("RunSandboxCode", limit, code=code, language=language, context=context, timeoutSeconds=timeout, restart=restart)
        end = found.get("end", {})
        return CodeResult(found.get("stdout", ""), found.get("stderr", ""), found.get("outputs", []), found.get("error"), end.get("timedOut", False), end.get("lost", False))

    def start_process(self, command: Command, *, env: Optional[Mapping[str, str]] = None, cwd: str = "") -> "Process":
        """A program in the background. It goes on when nobody looks."""
        found = self._call("StartSandboxProcess", 150, command=_command(command), env=dict(env or {}), cwd=cwd)
        return Process(self, found["process"])

    def processes(self) -> "list[Process]":
        return [Process(self, item) for item in self._call("ListSandboxProcesses").get("processes", [])]

    def stream(
        self,
        command: Command,
        *,
        env: Optional[Mapping[str, str]] = None,
        cwd: str = "",
        stdin: bytes = b"",
        timeout: int = 0,
    ) -> Iterator[Union[Output, Result]]:
        """The output while the command runs. The last one is a ``Result``, without the output."""
        body = {
            "command": _command(command),
            "env": dict(env or {}),
            "cwd": cwd,
            "stdin": base64.b64encode(stdin).decode(),
            "timeoutSeconds": timeout,
        }
        ended = None
        for event in self._events("StreamExecSandbox", body):
            if "stdout" in event:
                yield Output(base64.b64decode(event["stdout"]))
            elif "stderr" in event:
                yield Output(base64.b64decode(event["stderr"]), error=True)
            elif "exit" in event:
                ended = event["exit"]
        if ended is None:
            raise self._client._error({"message": "the command has no exit code"})
        yield Result(ended.get("code", 0), b"", b"", ended.get("timedOut", False))

    def _events(self, method: str, body: Mapping[str, Any]) -> Iterator[dict[str, Any]]:
        data = json.dumps({"id": self.id, **body}).encode()
        frame = b"\0" + len(data).to_bytes(4, "big") + data
        # Without a limit here: a command can be silent for hours.
        with self._client._open("POST", f"/api/v1.SandboxService/{method}", frame, "application/connect+json", None) as answer:
            while True:
                head = _exactly(answer, 5)
                event = json.loads(_exactly(answer, int.from_bytes(head[1:], "big")))
                if head[0] & 2:
                    if "error" in event:
                        raise self._client._error(event["error"])
                    return
                yield event

    def run(
        self,
        command: Command,
        *,
        env: Optional[Mapping[str, str]] = None,
        cwd: str = "",
        stdin: bytes = b"",
        timeout: int = 60,
    ) -> Result:
        """Runs a command and waits. A text goes to the shell, and a list is the program with its arguments."""
        out, err = bytearray(), bytearray()
        for part in self.stream(command, env=env, cwd=cwd, stdin=stdin, timeout=timeout):
            if isinstance(part, Result):
                return Result(part.exit_code, bytes(out), bytes(err), part.timed_out)
            (err if part.error else out).extend(part.data)
        raise AssertionError("a stream ends with its result")

    def _file(self, path: str) -> str:
        return f"/api/sandboxes/{self.id}/files?{urllib.parse.urlencode({'path': path})}"

    def write(self, path: str, data: Union[bytes, str, IO[bytes]], mode: str = "") -> None:
        """Writes a complete file. ``data`` can be an open file, of any size."""
        if isinstance(data, str):
            data = data.encode()
        url = self._file(path) + (f"&mode={mode}" if mode else "")
        self._client._open("PUT", url, data, "application/octet-stream", None).close()

    def read(self, path: str) -> bytes:
        with self._client._open("GET", self._file(path), None, None, None) as answer:
            return answer.read()

    def upload(self, local: Union[str, "os.PathLike[str]"], path: str) -> None:
        with open(local, "rb") as file:
            self.write(path, file)

    def download(self, path: str, local: Union[str, "os.PathLike[str]"]) -> None:
        """``local`` only appears when the file is complete."""
        part = f"{os.fspath(local)}.norix-part"
        try:
            with self._client._open("GET", self._file(path), None, None, None) as answer, open(part, "wb") as file:
                shutil.copyfileobj(answer, file)
            os.replace(part, local)
        except BaseException:
            if os.path.exists(part):
                os.remove(part)
            raise

    def files(self, path: str = "/root") -> list[File]:
        return [
            File(f["path"], int(f.get("sizeBytes", 0)), f.get("directory", False), int(f.get("modifiedAt", 0)), f.get("mode", 0) & 0o7777)
            for f in self._call("ListSandboxFiles", path=path).get("files", [])
        ]

    def make_dir(self, path: str) -> None:
        self._call("MakeSandboxDir", path=path)

    def remove(self, path: str, recursive: bool = False) -> None:
        self._call("DeleteSandboxFile", path=path, recursive=recursive)

    def expose(self, port: int, access: str = "token", domain: str = "") -> Port:
        """An address for a port: for who has its token, for everybody ("public") or for administrators ("private")."""
        data = self._call("ExposeSandboxPort", port=port, access=access, domain=domain)["port"]
        return Port(data["port"], data["access"], data.get("url", ""), data.get("token", ""))

    def close_port(self, port: int) -> None:
        self._call("CloseSandboxPort", port=port)


class Process:
    """A program in the background of a sandbox."""

    def __init__(self, sandbox: Sandbox, data: Mapping[str, Any]) -> None:
        self.sandbox = sandbox
        self.data = dict(data)
        self.id: str = data["id"]
        self.running: bool = data.get("running", False)
        self.exit_code: int = data.get("exitCode", 0)

    def follow(self, start: int = 0, wait: bool = True) -> Iterator[Union[bytes, int]]:
        """What it wrote, from that byte, and then what it writes. The last one is its exit code, if it ended."""
        for event in self.sandbox._events("FollowSandboxProcess", {"processId": self.id, "from": start, "noWait": not wait}):
            if "output" in event:
                yield base64.b64decode(event["output"])
            elif "exit" in event:
                yield event["exit"].get("code", 0)

    def signal(self, name: str = "TERM") -> None:
        self.sandbox._call("SignalSandboxProcess", processId=self.id, signal=name)


def _command(command: Command) -> list[str]:
    return ["/bin/sh", "-c", command] if isinstance(command, str) else list(command)


def _exactly(answer: Any, size: int) -> bytes:
    data = answer.read(size)
    if len(data) != size:
        raise ConnectionError("the panel closed the connection before the command ended")
    return data
