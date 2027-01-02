# Sandboxes en tus agentes

**English:** [agent-frameworks.md](../agent-frameworks.md)

Un agente que escribiste con el **Claude Agent SDK**, el **OpenAI Agents SDK** o **LangGraph** puede ejecutar sus órdenes en un [sandbox](./sandboxes.md), y no en tu ordenador. El agente y la clave de su modelo se quedan en tu programa: al sandbox solo va lo que ejecuta.

Están en el SDK para Python, en **Beta**. Todavía no está en PyPI, así que instálalo desde el repositorio:

```bash
pip install "norix[claude] @ git+https://github.com/D2LE2/norix#subdirectory=sdk/python"    # u openai, o langgraph
export NORIX_API=https://panel.example.com NORIX_TOKEN=…
```

## Claude Agent SDK

```python
from claude_agent_sdk import query
from norix import NorixClient
from norix.agents.claude import sandbox_options

with NorixClient().sandbox(project, template="python") as box:
    async for message in query(prompt="Arregla los tests", options=sandbox_options(box, max_turns=20)):
        print(message)
```

Por sí solo, este SDK da al agente herramientas que ejecutan órdenes y cambian archivos **en tu ordenador**. `sandbox_options` las quita, no carga los ajustes de tu ordenador y deja solo las del sandbox.

## OpenAI Agents SDK

```python
from agents import Agent, Runner
from norix.agents.openai import sandbox_tools

agent = Agent(name="coder", tools=sandbox_tools(box))
result = await Runner.run(agent, "Arregla los tests")
```

## LangGraph

```python
from langchain.agents import create_agent
from norix.agents.langgraph import sandbox_tools

agent = create_agent("PROVEEDOR:MODELO", tools=sandbox_tools(box))
```

También son herramientas para un `ToolNode` de tu propio grafo.

## Qué puede hacer el agente

| Herramienta | Qué hace |
|---|---|
| `run_command` | Una orden, 5 minutos como mucho: `timeout=` lo cambia. El código de salida está en la respuesta si no es 0 |
| `read_file`, `write_file` | Un archivo de texto entero |

- El modelo recibe como mucho 30 000 letras de cada respuesta: el principio y el final. Lo que sale mal también es una respuesta, así puede probar otra cosa.
- El sandbox no tiene internet hasta que se lo des con `allow=["pypi.org:443"]`. Con `git=`, [el código está ahí](./sandbox-git.md).
- Lo que escribe una orden son datos, y puede llevar órdenes de otra persona. En los dos últimos, las herramientas que añadas tú se ejecutan en tu ordenador.
- Para otro framework, `norix.agents.tools(box)` tiene las mismas herramientas con su nombre, su descripción, su JSON Schema y una función.

Hay tres programas completos en [`examples/agents`](https://github.com/D2LE2/norix/tree/main/examples/agents). La CI los ejecuta con un sandbox de verdad y un modelo de prueba, con estas versiones: Claude Agent SDK 0.2.205, OpenAI Agents SDK 0.30.0, LangChain 1.7.1 y LangGraph 1.3.6. No se probaron con un modelo de verdad.
