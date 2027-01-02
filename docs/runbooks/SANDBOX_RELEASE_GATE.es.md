# Lista de salida de los sandboxes

**English:** [`SANDBOX_RELEASE_GATE.md`](./SANDBOX_RELEASE_GATE.md)

Qué tiene que ser verdad para que la 1.0.0 diga que los sandboxes son **Beta** (#421), y qué falta para más que eso (#453). Las dos listas eran de versiones propias; desde el 2026-12-31 son parte de la 1.0.0. Los criterios son los del [ADR-009](../adr/ADR-009-sandboxes-scope-and-releases.md).

Cada fila dice qué lo demuestra. Para comprobarlo otra vez, abre la última ejecución de `main` y mira el trabajo y la prueba. «Los tres» son un contenedor, gVisor y una micro-VM: `test/smoke/sandboxes.sh` hace las mismas pruebas en cada uno, y falla si la máquina no tiene KVM.

## Beta: qué hace falta

| Criterio | | Qué lo demuestra |
|---|---|---|
| El programa de la persona corre en la micro-VM, con sus variables y su código de salida | ✅ | `TestLiveSandboxCommands` en los tres (#342, #397) |
| Una API para los tres, con un programa propio dentro | ✅ | Las mismas pruebas en los tres; `guest/` y su protocolo con versión (#391, #472) |
| Un canal solo para sandboxes | ✅ | `sandboxhub` y `TestTheWindow`; dos paneles en la prueba (#446) |
| Internet cerrado por defecto, y lo decide el nodo | ✅ | `TestLiveSandboxNetwork`, `TestLiveSandboxInternet` en los tres (#396) |
| Direcciones para los puertos | ✅ | `TestLiveSandboxPorts`; HTTPS con un nombre propio en *Install and app domains smoke* (#437) |
| Copias de los archivos | ✅ | `TestLiveSandboxSnapshot` en los tres (#403) |
| Límites, historia y código hostil | ✅ | `TestLiveHostile…` en los tres (#419, #432); cuotas (#409) |
| Nunca menos aislamiento que el pedido | ✅ | `TestLiveSandboxIsolationIsNeverLower` |
| Vuelve cuando se reinicia el agente, el panel o el servidor | ✅ | `test/smoke/sandboxes.sh` (#413) |
| Una tarea real de un asistente en gVisor y en una micro-VM | ✅ | `examples/sandbox-agent-demo` en los tres, en los trabajos *Sandboxes in micro-VMs* y *Sandboxes in containers and gVisor* (#418) |
| La parte de E2B | ✅ Experimental | Los paquetes publicados, en los tres (#417) |
| Cuánto tarda en arrancar, medido en cada cambio | ✅ | La tabla del resumen de *Sandboxes in micro-VMs* (#400) |
| Actualizar conserva lo que está vivo | ✅ | *Upgrade smoke (N-1 → N)* (#473) |
| Ningún hallazgo crítico ni alto abierto | ✅ de las revisiones de una IA | La tabla de la [última revisión](https://github.com/D2LE2/norix/issues/795). Nadie de fuera ha mirado todavía |
| Los documentos no prometen de más | ✅ | [VISION.md](../../VISION.md), [Sandboxes](../user/es/sandboxes.md) |

**Resultado: Beta.** La etiqueta la decide la persona dueña del proyecto, en #470.

## Rápidos y a escala

| Criterio | | Qué lo demuestra |
|---|---|---|
| Copias con memoria, pausa y varios como uno | ✅ | `TestLiveSandboxFromMemory`, `TestLiveSandboxPause`, `TestLiveSandboxFork` en micro-VM (#423, #429, #430) |
| Después de una copia no se comparte nada: números al azar, identidad, dirección | ✅ | `TestLiveSandboxFork` en micro-VM (#426) |
| Plantillas que arrancan de su memoria, y otros ya listos | ✅ | `TestLiveSandboxTemplates` y la tabla de tiempos (#424, #425) |
| Copias fuera del nodo, cifradas | ✅ | La prueba con un S3: pierde la copia, la trae, y rechaza una cambiada (#427) |
| Claves que el sandbox nunca tiene | ✅ | `TestLiveSandboxCredentials` en los tres (#435) |
| Reglas de la organización, y peticiones | ✅ | `TestSandboxPolicies` (#447) |
| Uso por proyecto, sandbox y día | ✅ | `TestSandboxActivity` (#444) |
| Muchos: 5000 filas, varios paneles, vecinos | ✅ simulado | `TestManySandboxesInTheDatabase`, `TestLiveSandboxNeighbours` (#433, #445, #446) |
| La CLI, los SDK y Terraform con todo | ✅ | `every_procedure_exists_in_the_api`, las pruebas de los SDK, `TestAccNorixSandboxes` (#474, #450, #477) |
| El panel con todo | ✅ | `sandboxes.spec.ts`, `sandbox-saved.spec.ts` y `sandbox-rules.spec.ts`; las que dicen `with a real node` usan un panel y un nodo de verdad, en contenedor (#451, #342) |
| Una revisión de seguridad hecha por personas de fuera | ❌ | El [encargo](../security/SANDBOX_REVIEW_BRIEF.md) está listo (#476) |
| Servidores de verdad con KVM | ❌ | Hasta ahora, solo las máquinas de la CI |

**Resultado: está en la 1.0.0 como Beta.** No puede ser Estable mientras una de las dos últimas filas siga abierta.

## Para agentes de IA

Lo que pedían #478 y #479, que ahora es parte de la 1.0.0. «Los tres» son los aislamientos de arriba.

| Criterio | | Qué lo demuestra |
|---|---|---|
| Un modelo sin su clave, con presupuestos | ✅ | `TestLiveSandboxModel` en los tres, con un proveedor de prueba (#486) |
| Se pregunta antes a una persona | ✅ | `TestLiveSandboxHolds` en los tres (#490) |
| Trazas y grabaciones sin secretos | ✅ | `TestLiveSandboxTraces`, `TestLiveSandboxRecordings` en los tres; una traza entera en un Jaeger 2.11 de verdad, a mano (#489) |
| Volver a un paso | ✅ | `TestLiveSandboxCheckpoints` en los tres, con su tiempo en el resumen (#487) |
| Sandboxes que trabajan juntos, y nadie más entra | ✅ | `TestLiveSandboxSessions` en los tres (#488) |
| Código que conserva sus variables, y repositorios con una pull request | ✅ | `TestLiveSandboxCode`, `TestLiveSandboxGit` en los tres, con un Gitea simulado (#438, #492) |
| Muchos a la vez, y sandboxes que empiezan solos | ✅ | `TestLiveSandboxBatches`, `TestLiveSandboxTriggers` en los tres, con un NATS de verdad (#494, #495) |
| Navegador, escritorio y servidores MCP | ✅ | `TestLiveSandboxKits` en los tres, con los programas de verdad, y el tiempo de una pantalla (#439, #440, #493) |
| Agentes de otros frameworks | ✅ | `test/agents`: Claude Agent SDK, OpenAI Agents SDK y LangGraph, con un modelo de prueba (#442, #496) |
| Todo junto en una tarea | ✅ | `TestLiveAgentPlatform` en los tres: presupuesto, punto, preguntas, grabación y traza (#478) |
| Identidad para nubes, secretos y auditoría fuera, copias de volúmenes | ✅ simulado | *Logs, secrets, audit, identity and replica with real programs* (#481, #483, #485, #491) |
| Las páginas del panel | ❌ | Solo las de los modelos y las trazas. Las demás esperan a su diseño |
| Con un modelo de verdad, una cuenta de Git de verdad y un servidor de verdad | ❌ | Nadie lo ha probado todavía (#595) |

**Resultado: Beta**, y la GPU sigue Experimental y fuera de la 1.0.0 (#434): no hay un servidor con una para probarla. El escritorio es Beta porque sus programas pasan en los tres aislamientos; su imagen llega una a una, y no como un vídeo.

## Fuera de esto

Firecracker y Wasm para sandboxes están congelados. La GPU no es parte de la 1.0.0.
