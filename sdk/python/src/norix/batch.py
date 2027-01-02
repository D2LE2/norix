"""The same work many times, each one in its own sandbox."""

from __future__ import annotations

import shutil
import time
from dataclasses import dataclass
from typing import TYPE_CHECKING, Any, Iterator

if TYPE_CHECKING:
    from . import NorixClient


@dataclass
class Run:
    """How an item ended. ``state`` is succeeded, failed, timeout or cancelled."""

    id: str
    position: int
    name: str
    state: str
    exit_code: int
    stdout: str
    stderr: str
    message: str
    attempt: int
    artifacts_bytes: int


class Batch:
    """``data`` is what the panel said the last time: its ``summary`` has how many ended, and how."""

    def __init__(self, client: NorixClient, data: dict[str, Any]) -> None:
        self._client = client
        self.data = data

    @property
    def id(self) -> str:
        return self.data["id"]

    def refresh(self) -> Batch:
        self.data = self._client.sandbox_api("GetSandboxBatch", id=self.id)["batch"]
        return self

    def results(self) -> Iterator[Run]:
        """Each item when it ends, in the order of the items."""
        after = 0
        while True:
            runs = self._client.sandbox_api("ListSandboxRuns", batchId=self.id, after=after, limit=100).get("runs", [])
            for it in runs:
                if it["state"] in ("waiting", "running"):
                    time.sleep(1)
                    break
                after = it["position"]
                yield Run(
                    it["id"], after, it["name"], it["state"], it.get("exitCode", 0), it.get("stdout", ""), it.get("stderr", ""),
                    it.get("message", ""), it.get("attempt", 0), int(it.get("artifactsBytes", 0)),
                )
            else:
                if len(runs) < 100:
                    self.refresh()
                    return

    def wait(self) -> list[Run]:
        return list(self.results())

    def save_artifacts(self, run: Run, path: str) -> None:
        """Writes the files of an item in ``path``, a .tar.gz."""
        with self._client._open("GET", f"/api/sandbox-runs/{run.id}/artifacts", None, None, 600) as answer, open(path, "wb") as file:
            shutil.copyfileobj(answer, file)

    def cancel(self) -> Batch:
        """Stops what runs. What ended stays."""
        self.data = self._client.sandbox_api("CancelSandboxBatch", id=self.id)["batch"]
        return self

    def delete(self) -> None:
        """Forgets its results and its files."""
        self._client.sandbox_api("DeleteSandboxBatch", id=self.id)
