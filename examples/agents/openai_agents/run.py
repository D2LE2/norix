"""An agent of the OpenAI Agents SDK whose commands run in a sandbox of Norix.

python examples/agents/openai_agents/run.py PROJECT_ID "Write a program that prints the first ten primes, and run it"
"""

import asyncio
import sys

from agents import Agent, Runner

from norix import NorixClient
from norix.agents.openai import sandbox_tools


async def main(project: str, task: str) -> None:
    with NorixClient().sandbox(project, template="python", ttl_seconds=1800) as box:
        agent = Agent(name="coder", instructions="Work in the sandbox with your tools.", tools=sandbox_tools(box))
        print((await Runner.run(agent, task, max_turns=20)).final_output)


asyncio.run(main(*sys.argv[1:3]))
