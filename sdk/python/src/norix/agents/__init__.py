"""A sandbox as the tools of an agent: ``norix.agents.claude``, ``norix.agents.openai`` and ``norix.agents.langgraph``.

The agent and the key of its model stay in your program. Only what it runs goes to the sandbox. This module has what the
three share, and needs nothing else than Python: use ``tools`` for another framework."""

from __future__ import annotations

from dataclasses import dataclass
from typing import Any, Callable, Mapping

from .. import NorixError
from ..sandbox import Sandbox

MOST = 30_000
"""The letters of a tool that the model gets: the beginning and the end."""


@dataclass(frozen=True)
class Tool:
    """``call`` always returns text. What goes wrong is text too, so the model can try something else."""

    name: str
    description: str
    parameters: dict[str, Any]
    call: Callable[[Mapping[str, Any]], str]


def _short(text: str) -> str:
    if len(text) <= MOST:
        return text
    return f"{text[: MOST // 2]}\n… {len(text) - MOST} letters are not here …\n{text[-MOST // 2 :]}"


def tools(box: Sandbox, *, timeout: int = 300) -> list[Tool]:
    """What an agent can do in ``box``. ``timeout`` is the most seconds of a command."""

    def run(args: Mapping[str, Any]) -> str:
        done = box.run(str(args["command"]), timeout=timeout)
        parts = [done.stdout.decode("utf-8", "replace"), done.stderr.decode("utf-8", "replace")]
        if done.timed_out:
            parts.append(f"(stopped after {timeout} seconds)")
        elif done.exit_code:
            parts.append(f"(exit code {done.exit_code})")
        return "\n".join(part.rstrip("\n") for part in parts if part) or "(it wrote nothing)"

    def read(args: Mapping[str, Any]) -> str:
        return box.read(str(args["path"])).decode("utf-8", "replace")

    def write(args: Mapping[str, Any]) -> str:
        box.write(str(args["path"]), str(args["content"]))
        return "written"

    def safe(work: Callable[[Mapping[str, Any]], str]) -> Callable[[Mapping[str, Any]], str]:
        def call(args: Mapping[str, Any]) -> str:
            try:
                return _short(work(args))
            except KeyError as missing:
                return f"error: the argument {missing} is missing"
            except (NorixError, OSError) as error:
                return f"error: {error}"

        return call

    def tool(name: str, description: str, call: Callable[[Mapping[str, Any]], str], **fields: str) -> Tool:
        properties = {field: {"type": "string", "description": about} for field, about in fields.items()}
        schema = {"type": "object", "properties": properties, "required": list(fields), "additionalProperties": False}
        return Tool(name, description, schema, safe(call))

    return [
        tool("run_command", "Run a shell command in the sandbox. Returns what it writes.", run, command="For sh"),
        tool("read_file", "Read a text file of the sandbox.", read, path="Complete path, such as /root/main.py"),
        tool("write_file", "Write a text file in the sandbox. It replaces the one that is there.", write, path="Complete path", content="The whole file"),
    ]
