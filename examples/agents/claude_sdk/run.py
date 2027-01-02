"""An agent of the Claude Agent SDK whose commands run in a sandbox of Norix.

python examples/agents/claude_sdk/run.py PROJECT_ID "Write a program that prints the first ten primes, and run it"
"""

import asyncio
import sys

from claude_agent_sdk import ResultMessage, query

from norix import NorixClient
from norix.agents.claude import sandbox_options


async def main(project: str, task: str) -> None:
    with NorixClient().sandbox(project, template="python", ttl_seconds=1800) as box:
        async for message in query(prompt=task, options=sandbox_options(box, max_turns=20)):
            if isinstance(message, ResultMessage):
                print(message.result)


asyncio.run(main(*sys.argv[1:3]))
