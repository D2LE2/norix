# Sandboxes in your agents

**Español:** [es/agent-frameworks.md](./es/agent-frameworks.md)

An agent that you wrote with the **Claude Agent SDK**, the **OpenAI Agents SDK** or **LangGraph** can run its commands in a [sandbox](./sandboxes.md), and not in your computer. The agent and the key of its model stay in your program: only what it runs goes to the sandbox.

They are in the SDK for Python, in **Beta**. It is not in PyPI yet, so install it from the repository:

```bash
pip install "norix[claude] @ git+https://github.com/D2LE2/norix#subdirectory=sdk/python"    # or openai, or langgraph
export NORIX_API=https://panel.example.com NORIX_TOKEN=…
```

## Claude Agent SDK

```python
from claude_agent_sdk import query
from norix import NorixClient
from norix.agents.claude import sandbox_options

with NorixClient().sandbox(project, template="python") as box:
    async for message in query(prompt="Fix the tests", options=sandbox_options(box, max_turns=20)):
        print(message)
```

By itself, this SDK gives the agent tools that run commands and change files **in your computer**. `sandbox_options` takes them away, does not load the settings of your computer, and leaves only the ones of the sandbox.

## OpenAI Agents SDK

```python
from agents import Agent, Runner
from norix.agents.openai import sandbox_tools

agent = Agent(name="coder", tools=sandbox_tools(box))
result = await Runner.run(agent, "Fix the tests")
```

## LangGraph

```python
from langchain.agents import create_agent
from norix.agents.langgraph import sandbox_tools

agent = create_agent("PROVIDER:MODEL", tools=sandbox_tools(box))
```

They are also tools for a `ToolNode` of your own graph.

## What the agent can do

| Tool | What it does |
|---|---|
| `run_command` | A command, at most 5 minutes: `timeout=` changes it. The exit code is in the answer if it is not 0 |
| `read_file`, `write_file` | A whole text file |

- The model gets at most 30,000 letters of each answer: the beginning and the end. What goes wrong is an answer too, so it can try something else.
- The sandbox has no internet until you give it with `allow=["pypi.org:443"]`. With `git=`, [the code is there](./sandbox-git.md).
- What a command writes is data, and it can have orders from somebody else. In the last two, the tools that you add yourself run in your computer.
- For another framework, `norix.agents.tools(box)` has the same tools with their name, their description, their JSON Schema and a function.

There are three complete programs in [`examples/agents`](https://github.com/D2LE2/norix/tree/main/examples/agents). CI runs them with a real sandbox and a model of test, with these versions: Claude Agent SDK 0.2.205, OpenAI Agents SDK 0.30.0, LangChain 1.7.1 and LangGraph 1.3.6. They were not tried with a real model.
