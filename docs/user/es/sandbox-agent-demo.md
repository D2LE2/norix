# Un asistente que escribe código, en un sandbox

Un ejemplo que puedes ejecutar en cinco minutos: un programa que escribe código, instala lo que necesita, ejecuta las pruebas, corrige lo que falla y arranca un servidor, todo dentro de un [sandbox](./sandboxes.md) (Beta). Si el código hace algo malo, pasa ahí y no en tu ordenador.

No tiene un modelo de IA, así que no necesita ninguna clave y siempre hace lo mismo. Las respuestas están escritas a mano en una función, y ahí es donde va el tuyo.

## Qué necesitas

- Un panel con [un nodo para sandboxes](./sandboxes.md#empezar).
- Python 3.10 o más nuevo en tu ordenador, y una copia de este repositorio.
- Un [token de acceso personal](./access.md#tokens-de-acceso-personal-pat) que pueda escribir.
- El id de un proyecto: está en la dirección de su página.

## Ejecútalo

```bash
git clone https://github.com/D2LE2/norix && cd norix
python3 -m venv .venv && . .venv/bin/activate
pip install ./sdk/python

export NORIX_API=https://panel.example.com
export NORIX_TOKEN=norix_pat_…
python3 examples/sandbox-agent-demo/agent.py <project-id>
```

Ves cada decisión y lo que volvió. El programa habla en inglés:

```text
sdk-1f0c9a7d3e: microvm
I need something to run the tests.
  $ pip install --quiet --root-user-action=ignore pytest
First, what it has to do.
  wrote /work/test_app.py
And the program.
  wrote /work/app.py
Does it work?
  $ cd /work && python -m pytest -q
  | FAILED test_app.py::test_total - AssertionError: …
The test says that the units do not count. I correct it.
  wrote /work/app.py
Does it work?
  $ cd /work && python -m pytest -q
  | 1 passed in 0.01s
The tests pass. I start the server.
  | {"total": 5.0}
It answers. I finished.
```

La primera línea dice el aislamiento que le dio tu nodo. Al final, el sandbox desaparece con todo lo que tiene dentro.

## Usa tu modelo

Abre [`agent.py`](../../../examples/sandbox-agent-demo/agent.py) y cambia `next_step(history)`. Recibe lo que se hizo, con sus resultados, y devuelve por qué, qué hacer (`write`, `run`, `serve` o `end`) y con qué. Envía `history` a tu modelo y devuelve su respuesta con esa forma.

El resto ya hace lo que un asistente necesita:

- **Solo alcanza los paquetes de Python** (`allow=["@python"]`), y no tu red. A tu modelo se le llama desde tu ordenador, así que su clave nunca está en el sandbox. Si el código necesita una clave, [el nodo puede añadirla](./sandboxes.md#claves-que-el-sandbox-nunca-tiene) sin dársela al sandbox.
- **Termina**: después de 20 pasos, o de 15 minutos si tu programa se para a mitad.

Para arrancar más rápido, pon los paquetes en una [plantilla](./sandboxes.md#plantillas). Para abrir un programa como Claude Code o Codex en un sandbox, mira [Agentes de programación](./sandboxes.md#agentes-de-programación).
