"""The Claude Agent SDK: ``pip install claude-agent-sdk``."""

from __future__ import annotations

import asyncio
from typing import Any

from claude_agent_sdk import ClaudeAgentOptions, SdkMcpTool, create_sdk_mcp_server

from ..sandbox import Sandbox
from . import Tool, tools

SERVER = "norix"


def _adapt(one: Tool) -> SdkMcpTool[Any]:
    async def call(args: dict[str, Any]) -> dict[str, Any]:
        return {"content": [{"type": "text", "text": await asyncio.to_thread(one.call, args)}]}

    return SdkMcpTool(name=one.name, description=one.description, input_schema=one.parameters, handler=call)


def sandbox_options(box: Sandbox, *, timeout: int = 300, **more: Any) -> ClaudeAgentOptions:
    """Options for ``query`` or ``ClaudeSDKClient`` where the agent only works in ``box``. Without this, its own tools run
    commands and change files in your computer: here they are off, and so are the settings and the servers of this computer.
    ``more`` is for the rest, such as ``model`` or ``system_prompt``."""
    found = tools(box, timeout=timeout)
    fixed: dict[str, Any] = {
        "tools": [],
        "mcp_servers": {SERVER: create_sdk_mcp_server(SERVER, tools=[_adapt(one) for one in found])},
        "allowed_tools": [f"mcp__{SERVER}__{one.name}" for one in found],
        "strict_mcp_config": True,
        "setting_sources": [],
        "permission_mode": "dontAsk",
    }
    if wrong := sorted(fixed.keys() & more.keys()):
        raise ValueError(f"{', '.join(wrong)}: sandbox_options sets it, so that nothing runs in this computer")
    return ClaudeAgentOptions(**fixed, **more)
