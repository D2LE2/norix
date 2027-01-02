"""An agent of LangGraph whose commands run in a sandbox of Norix. AGENT_MODEL is the model, with its provider.

AGENT_MODEL=openai:MODEL python examples/agents/langgraph/run.py PROJECT_ID "Write a program that prints ten primes, and run it"
"""

import os
import sys

from langchain.agents import create_agent

from norix import NorixClient
from norix.agents.langgraph import sandbox_tools

project, task = sys.argv[1:3]
with NorixClient().sandbox(project, template="python", ttl_seconds=1800) as box:
    agent = create_agent(os.environ["AGENT_MODEL"], tools=sandbox_tools(box), system_prompt="Work in the sandbox with your tools.")
    print(agent.invoke({"messages": [("user", task)]})["messages"][-1].text)
