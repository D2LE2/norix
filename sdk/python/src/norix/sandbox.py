"""Sandboxes: run code apart from the rest, for a while. docs/user/sandboxes.md"""

from __future__ import annotations

import base64
import json
import os
import shutil
import urllib.parse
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

    def extend(self, ttl_seconds: int) -> "Sandbox":
        """It ends that many seconds from now."""
        return self._change("ExtendSandbox", ttlSeconds=ttl_seconds)

    def set_egress(self, allow: Sequence[str] = (), mode: str = "restricted") -> "Sandbox":
        """What it can reach: names and addresses, or everything with the mode "open"."""
        return self._change("SetSandboxEgress", egressMode=mode, egressAllow=list(allow))

    def destroy(self) -> None:
        self._call("DestroySandbox")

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
        body = json.dumps(
            {
                "id": self.id,
                "command": ["/bin/sh", "-c", command] if isinstance(command, str) else list(command),
                "env": dict(env or {}),
                "cwd": cwd,
                "stdin": base64.b64encode(stdin).decode(),
                "timeoutSeconds": timeout,
            }
        ).encode()
        frame = b"\0" + len(body).to_bytes(4, "big") + body
        path = "/api/v1.SandboxService/StreamExecSandbox"
        # Without a limit here: a command can be silent for hours.
        with self._client._open("POST", path, frame, "application/connect+json", None) as answer:
            ended = None
            while True:
                head = _exactly(answer, 5)
                event = json.loads(_exactly(answer, int.from_bytes(head[1:], "big")))
                if head[0] & 2:
                    if "error" in event:
                        raise self._client._error(event["error"])
                    break
                if "stdout" in event:
                    yield Output(base64.b64decode(event["stdout"]))
                elif "stderr" in event:
                    yield Output(base64.b64decode(event["stderr"]), error=True)
                elif "exit" in event:
                    ended = event["exit"]
        if ended is None:
            raise self._client._error({"message": "the command has no exit code"})
        yield Result(ended.get("code", 0), b"", b"", ended.get("timedOut", False))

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

    def expose(self, port: int, access: str = "token") -> Port:
        """An address for a port: for who has its token, for everybody ("public") or for administrators ("private")."""
        data = self._call("ExposeSandboxPort", port=port, access=access)["port"]
        return Port(data["port"], data["access"], data.get("url", ""), data.get("token", ""))

    def close_port(self, port: int) -> None:
        self._call("CloseSandboxPort", port=port)


def _exactly(answer: Any, size: int) -> bytes:
    data = answer.read(size)
    if len(data) != size:
        raise ConnectionError("the panel closed the connection before the command ended")
    return data
