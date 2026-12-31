"""Norix Python SDK. It needs nothing else than Python."""

from __future__ import annotations

import base64
import json
import os
import urllib.error
import urllib.request
from typing import Any, Mapping, Optional, Sequence

from .sandbox import File, Output, Port, Result, Sandbox

REASONS = (
    "", "INVALID", "NOT_FOUND", "QUOTA", "NO_NODE", "ISOLATION", "NODE_OFFLINE", "NOT_RUNNING", "FILE", "UNSUPPORTED", "START",
    "POLICY",
)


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
        cpu: int = 1,
        memory_mb: int = 512,
        disk_mb: int = 0,
        isolation: str = "best-available",
        idle_timeout_seconds: int = 0,
        egress: str = "restricted",
        allow: Sequence[str] = (),
        env: Optional[Mapping[str, str]] = None,
        secrets: Optional[Mapping[str, str]] = None,
        identity_audience: str = "",
    ) -> Sandbox:
        """Creates a sandbox and waits until it runs."""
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
        }
        # The first one of an image has to download it.
        return Sandbox(self, self._connect("v1.SandboxService/CreateSandbox", body, 150)["sandbox"])

    def get_sandbox(self, sandbox_id: str) -> Sandbox:
        return Sandbox(self, self._connect("v1.SandboxService/GetSandbox", {"id": sandbox_id})["sandbox"])

    def sandboxes(self, project_id: str = "") -> list[Sandbox]:
        found = self._connect("v1.SandboxService/ListSandboxes", {"projectId": project_id})
        return [Sandbox(self, item) for item in found.get("sandboxes", [])]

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


__all__ = ["File", "NorixClient", "NorixError", "Output", "Port", "Result", "Sandbox"]
