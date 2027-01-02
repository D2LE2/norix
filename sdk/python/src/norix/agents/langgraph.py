"""LangGraph and LangChain: ``pip install langgraph langchain``."""

from __future__ import annotations

from typing import Any

from langchain_core.tools import StructuredTool

from ..sandbox import Sandbox
from . import Tool, tools


def _adapt(one: Tool) -> StructuredTool:
    def call(**args: Any) -> str:
        return one.call(args)

    return StructuredTool.from_function(func=call, name=one.name, description=one.description, args_schema=one.parameters)


def sandbox_tools(box: Sandbox, *, timeout: int = 300) -> list[StructuredTool]:
    """For ``create_agent(model, tools=sandbox_tools(box))``, or for a ``ToolNode`` of your graph."""
    return [_adapt(one) for one in tools(box, timeout=timeout)]
