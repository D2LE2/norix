"""The OpenAI Agents SDK: ``pip install openai-agents``."""

from __future__ import annotations

import asyncio
import json
from typing import Any

from agents import FunctionTool

from ..sandbox import Sandbox
from . import Tool, tools


def _adapt(one: Tool) -> FunctionTool:
    async def call(_: Any, arguments: str) -> str:
        try:
            given = json.loads(arguments or "{}")
        except ValueError:
            return "error: the arguments are not JSON"
        return await asyncio.to_thread(one.call, given)

    return FunctionTool(name=one.name, description=one.description, params_json_schema=one.parameters, on_invoke_tool=call)


def sandbox_tools(box: Sandbox, *, timeout: int = 300) -> list[FunctionTool]:
    """``Agent(name="coder", tools=sandbox_tools(box))``."""
    return [_adapt(one) for one in tools(box, timeout=timeout)]
