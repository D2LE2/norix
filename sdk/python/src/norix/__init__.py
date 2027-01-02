"""Norix Python SDK. It needs nothing else than Python."""

from __future__ import annotations

import base64
import json
import os
import time
import urllib.error
import urllib.request
from contextlib import contextmanager
from typing import Any, Iterator, Mapping, Optional, Sequence

from .batch import Batch
from .sandbox import CodeResult, File, Output, Port, Process, Result, Sandbox

REASONS = (
    "", "INVALID", "NOT_FOUND", "QUOTA", "NO_NODE", "ISOLATION", "NODE_OFFLINE", "NOT_RUNNING", "FILE", "UNSUPPORTED", "START",
    "POLICY",
)


def _base64(data: Any) -> str:
    return base64.b64encode(data.encode() if isinstance(data, str) else data).decode()


class NorixError(RuntimeError):
    """What the panel answered. ``code`` is of Connect, such as "not_found"; ``reason`` is only of the sandboxes."""

    def __init__(self, message: str, code: str = "", reason: str = "") -> None:
        super().__init__(message)
        self.code = code
        self.reason = reason


class NorixClient:
    """``base_url`` and ``token`` can come from NORIX_API and NORIX_TOKEN."""

    def __init__(self, base_url: Optional[str] = None, token: Optional[str] = None, timeout: float = 30.0) -> None:
        self.base_url = (base_url or os.environ.get("NORIX_API") or "http://127.0.0.1:8080").rstrip("/")
        self.token = token or os.environ.get("NORIX_TOKEN")
        self.timeout = timeout

    def health(self) -> str:
        """GET /healthz — returns body text (usually 'ok')."""
        with self._open("GET", "/healthz", None, None, self.timeout) as answer:
            return answer.read().decode("utf-8")

    def status(self) -> dict[str, Any]:
        """GET /status — public JSON component health."""
        with self._open("GET", "/status", None, None, self.timeout) as answer:
            return json.load(answer)

    def list_projects(self) -> Any:
        return self._connect("v1.ProjectService/ListProjects", {})

    def list_workloads(self, project_id: str) -> Any:
        return self._connect("v1.WorkloadService/ListWorkloads", {"projectId": project_id})

    def query_logs(self, query: str = "", limit: int = 100) -> Any:
        return self._connect("v1.MetricsService/QueryLogs", {"query": query, "limit": limit})

    def sandbox(
        self,
        project_id: str,
        name: str = "",
        *,
        template: str = "blank",
        agent: str = "",
        ttl_seconds: int = 3600,
        cpu: int = 0,
        memory_mb: int = 0,
        disk_mb: int = 0,
        isolation: str = "",
        idle_timeout_seconds: int = 0,
        idle_action: str = "",
        snapshot_id: str = "",
        volumes: Optional[Mapping[str, str]] = None,
        credentials: Sequence[Mapping[str, Any]] = (),
        egress: str = "restricted",
        allow: Sequence[str] = (),
        env: Optional[Mapping[str, str]] = None,
        secrets: Optional[Mapping[str, str]] = None,
        identity_audience: str = "",
        model_id: str = "",
        record: bool = False,
        session_id: str = "",
        git: str = "",
        git_ref: str = "",
    ) -> Sandbox:
        """Creates a sandbox and waits until it runs. ``template`` can be one of yours, and ``volumes`` is like
        ``{"data": "/data"}``. ``model_id`` is one of ``ListSandboxModels``, whose key never enters. ``record`` saves what its commands write, without its secrets. ``session_id`` is one of ``session``. ``git`` is a repository to start with: "owner/name" of an account of Repositories, or a public address. Without a size or an isolation: the ones of its template or its copy."""
        body = {
            "projectId": project_id,
            "name": name or f"sdk-{os.urandom(5).hex()}",
            "template": template,
            "agent": agent,
            "ttlSeconds": ttl_seconds,
            "cpu": cpu,
            "memoryMb": memory_mb,
            "diskMb": disk_mb,
            "isolation": isolation,
            "idleTimeoutSeconds": idle_timeout_seconds,
            "egressMode": egress,
            "egressAllow": list(allow),
            "env": dict(env or {}),
            "secrets": dict(secrets or {}),
            "identityAudience": identity_audience,
            "snapshotId": snapshot_id,
            "modelId": model_id,
            "record": record,
            "sessionId": session_id,
            "git": git and {"repository": git, "ref": git_ref},
            "idleAction": idle_action,
            "volumes": [{"volume": volume, "path": path} for volume, path in (volumes or {}).items()],
            "credentials": [dict(one) for one in credentials],
        }
        # A panel of 1.0.0 does not know all of them.
        body = {name: value for name, value in body.items() if value}
        # The first one of an image has to download it.
        return Sandbox(self, self._connect("v1.SandboxService/CreateSandbox", body, 150)["sandbox"])

    def get_sandbox(self, sandbox_id: str) -> Sandbox:
        return Sandbox(self, self._connect("v1.SandboxService/GetSandbox", {"id": sandbox_id})["sandbox"])

    def sandboxes(self, project_id: str = "") -> list[Sandbox]:
        found = self._connect("v1.SandboxService/ListSandboxes", {"projectId": project_id})
        return [Sandbox(self, item) for item in found.get("sandboxes", [])]

    def sandbox_api(self, method: str, timeout: Optional[float] = None, **body: Any) -> Any:
        """Any method of docs/reference/sandbox-api.md: ``client.sandbox_api("ListSandboxUsage", projectId=…)``."""
        return self._connect(f"v1.SandboxService/{method}", body, timeout)

    def snapshots(self, project_id: str = "") -> list[dict[str, Any]]:
        return self.sandbox_api("ListSandboxSnapshots", projectId=project_id).get("snapshots", [])

    def delete_snapshot(self, snapshot_id: str) -> None:
        self.sandbox_api("DeleteSandboxSnapshot", id=snapshot_id)

    @contextmanager
    def session(self, project_id: str, name: str, *, ttl_seconds: int = 0, max_sandboxes: int = 0) -> Iterator[dict[str, Any]]:
        """Sandboxes that work together: ``with client.session(project, "team") as team: client.sandbox(project, "db",
        session_id=team["id"])``. The others find that one as ``db.session``. All of them end with it."""
        body = {"projectId": project_id, "name": name, "ttlSeconds": ttl_seconds, "maxSandboxes": max_sandboxes}
        made = self.sandbox_api("CreateSandboxSession", **body)["session"]
        try:
            yield made
        finally:
            self.sandbox_api("DeleteSandboxSession", id=made["id"])

    def batch(
        self,
        project_id: str,
        command: Sequence[str],
        items: Sequence[Mapping[str, Any]],
        *,
        name: str = "batch",
        sandbox: Optional[Mapping[str, Any]] = None,
        max_concurrency: int = 0,
        timeout_seconds: int = 0,
        attempts: int = 0,
        artifacts: Sequence[str] = (),
    ) -> Batch:
        """Runs a command for each item, each one in its own sandbox, and returns at once: ``for run in client.batch(project,
        ["python3", "-c", "print(int(input()) ** 2)"], [{"input": str(n)} for n in range(20)], sandbox={"template": "python"}).results(): …``.
        An item can have ``name``, ``command``, ``input`` and ``env``. ``sandbox`` is as in CreateSandbox: ``template``, ``memoryMb``,
        ``egressAllow``, ``secrets``, ``modelId``…"""
        body = {
            "name": name,
            "command": list(command),
            "sandbox": {"projectId": project_id, **(sandbox or {})},
            "items": [{**item, "input": _base64(item.get("input", b""))} for item in items],
            "maxConcurrency": max_concurrency,
            "timeoutSeconds": timeout_seconds,
            "attempts": attempts,
            "artifacts": list(artifacts),
        }
        return Batch(self, self.sandbox_api("CreateSandboxBatch", 60, **body)["batch"])

    def get_batch(self, batch_id: str) -> Batch:
        return Batch(self, self.sandbox_api("GetSandboxBatch", id=batch_id)["batch"])

    def create_volume(self, project_id: str, name: str, *, size_mb: int = 0, isolation: str = "", source: str = "") -> dict[str, Any]:
        """Files that stay when a sandbox ends. ``source`` is another volume, to copy it."""
        body = {"projectId": project_id, "name": name, "sizeMb": size_mb, "isolation": isolation, "from": source}
        return self.sandbox_api("CreateSandboxVolume", 16 * 60, **body)["volume"]

    def volumes(self, project_id: str = "") -> list[dict[str, Any]]:
        return self.sandbox_api("ListSandboxVolumes", projectId=project_id).get("volumes", [])

    def delete_volume(self, volume_id: str) -> None:
        """Its files too, for ever."""
        self.sandbox_api("DeleteSandboxVolume", id=volume_id)

    def build_template(self, project_id: str, name: str, *, base: str = "blank", steps: Sequence[str] = (), **more: Any) -> dict[str, Any]:
        """Builds a new version and waits. ``more`` is as in BuildSandboxTemplate: ``startCommand``, ``isolation``…"""
        body = {"projectId": project_id, "name": name, "base": base, "steps": list(steps), **more}
        built = self.sandbox_api("BuildSandboxTemplate", 150, **body)["template"]
        while built["state"] == "building":
            time.sleep(1)
            built = self.sandbox_api("GetSandboxTemplate", id=built["id"])["template"]
        if built["state"] != "ready":
            raise NorixError(f"the template was not built: {built.get('message', '')}\n{built.get('log', '')}", "failed_precondition", "START")
        return built

    def templates(self, project_id: str = "") -> list[dict[str, Any]]:
        return self.sandbox_api("ListSandboxTemplates", projectId=project_id).get("templates", [])

    def delete_template(self, project_id: str, name: str, version: int = 0) -> None:
        """One version, or all of them with 0."""
        self.sandbox_api("DeleteSandboxTemplate", projectId=project_id, name=name, version=version)

    def _open(self, method: str, path: str, data: Any, content_type: Optional[str], timeout: Optional[float]) -> Any:
        headers = {"Connect-Protocol-Version": "1"}
        if content_type:
            headers["Content-Type"] = content_type
        if self.token:
            headers["Authorization"] = f"Bearer {self.token}"
        if hasattr(data, "fileno"):
            headers["Content-Length"] = str(os.fstat(data.fileno()).st_size - data.tell())
        request = urllib.request.Request(self.base_url + path, data=data, headers=headers, method=method)
        try:
            return urllib.request.urlopen(request, timeout=timeout)
        except urllib.error.HTTPError as error:
            text = error.read().decode("utf-8", "replace")
            try:
                answer = json.loads(text)
            except ValueError:
                answer = {"message": f"{method} {path}: HTTP {error.code} {text[:200]}"}
            raise self._error(answer) from None

    @staticmethod
    def _error(answer: Mapping[str, Any]) -> NorixError:
        reason = ""
        for detail in answer.get("details", []):
            if detail.get("type") == "v1.SandboxError":
                # A message with one number: its field and the number.
                value = base64.b64decode(detail.get("value", "") + "==")
                if len(value) == 2 and value[1] < len(REASONS):
                    reason = REASONS[value[1]]
        return NorixError(answer.get("message", "the panel gave no reason"), answer.get("code", ""), reason)

    def _connect(self, procedure: str, body: Mapping[str, Any], timeout: Optional[float] = None) -> Any:
        data = json.dumps(body).encode("utf-8")
        with self._open("POST", f"/api/{procedure}", data, "application/json", timeout or self.timeout) as answer:
            return json.load(answer)


__all__ = ["CodeResult", "File", "NorixClient", "NorixError", "Output", "Port", "Process", "Result", "Sandbox"]
