# Puerta de salida de la v1.1.0

🇬🇧 [English](./V1_1_0_RELEASE_GATE.md)

Lo que tiene que ser cierto antes de que exista la etiqueta `v1.1.0` (#740). Una fila está `lista` solo con algo que cualquiera pueda abrir o ejecutar. La etiqueta necesita todas las filas `listas`, o un motivo escrito para dejarlas. Solo un maintainer etiqueta y publica.

> **Desde el 2026-12-30 esto forma parte de la 1.0.0**, y no es una versión aparte. Donde esta página dice `v1.1.0`, lee `v1.0.0` (#470).

**Última revisión:** 2026-12-30, en `develop`, antes de llegar a `main`.

## Los sandboxes

| Criterio | Evidencia | Estado |
|---|---|---|
| Un comando corre en un nodo, en gVisor, desde la API, la CLI, los dos SDK y el MCP | [`test/smoke/sandboxes.sh`](../../test/smoke/sandboxes.sh), en el trabajo de CI *Multi-node E2E* | lista |
| Lo mismo desde el panel | Las pantallas necesitan un sí: [#415](https://github.com/D2LE2/norix/issues/415), [#647](https://github.com/D2LE2/norix/issues/647) | **pendiente** |
| Nunca menos aislamiento del pedido | `TestChooseSandboxNode`, `TestLiveSandboxIsolationIsNeverLower` | lista |
| Sin permiso: ni internet, ni panel, ni nodos, ni otros sandboxes | `TestLiveSandboxNetwork`, `TestLiveSandboxInternet`, `TestLiveSandboxesDoNotSeeEachOther` | lista |
| Código hostil, en CI, con gVisor | `TestLiveHostile…`, desde el 2026-12-30: antes, un filtro del script las dejaba fuera, [modelo de amenazas](../threat-model-sandboxes.es.md). Lo que necesita KVM es de la 1.3.0 | lista |
| Terminan y no dejan nada, también si el agent arranca de nuevo | [`test/smoke/sandboxes.sh`](../../test/smoke/sandboxes.sh) | lista |
| Las guías dicen qué no protegen | [Sandboxes](../user/es/sandboxes.md#lo-que-no-protege) | lista |
| Se anuncia como **beta** | [Guía](../user/es/sandboxes.md), [tabla de madurez](../../VISION.md#3-honest-status-feature-maturity), panel y CLI | lista |

## Igual en todas las versiones

| Criterio | Evidencia | Estado |
|---|---|---|
| Todos los issues del milestone cerrados, o movidos con un motivo | [Milestone](https://github.com/D2LE2/norix/milestone/4) | **pendiente** |
| Revisión de seguridad de todo lo que cambió desde la 1.0.0 | El código de los sandboxes en el panel y en el agent se leyó el 2026-12-30: nada crítico ni alto, y cinco fallos menores, arreglados con sus pruebas. La CLI, los SDK, las herramientas de los asistentes, los agentes de programación y el instalador de gVisor se leyeron el mismo día: un fallo menor, arreglado con su prueba. Falta repetirlo todo sobre el commit de la etiqueta, con la [lista](./STAGE0_RC1_CHECKLIST.es.md). Nadie de fuera ha hecho una ([#476](https://github.com/D2LE2/norix/issues/476)) | **pendiente** |
| Prueba de carga, no peor que la 1.0.0 | [Sandboxes](../user/es/load-tests.md#sandboxes): medidos. La de una hora, sobre el commit de la etiqueta | **pendiente** |
| Panel, agent y PostgreSQL por debajo de 500 MiB | El trabajo de CI que mide la memoria, en cada cambio | lista |
| Actualizar desde la 1.0.0 con apps y datos, y volver | Trabajo de CI *Upgrade smoke*, cuando `v1.0.0` esté publicada | **pendiente** |
| El panel funciona con agents de la 1.0.0 | `NORIX_AGENT_BIN=<agent de la 1.0.0> test/smoke/image-cleanup.sh`: despliega, limpia y vuelve atrás. La página dice que ningún servidor puede crear sandboxes. Repetirlo con el agent publicado | **pendiente** |
| Servidores reales, amd64 y arm64, con el instalador | Sin hacer | **pendiente** |
| Ninguna guía promete más de lo probado | [Tabla de madurez](../../VISION.md#3-honest-status-feature-maturity) | lista |

## Decisiones del maintainer

Están en un comentario de [#740](https://github.com/D2LE2/norix/issues/740).

## Pasos

1. Decidir las pantallas y terminarlas, o escribir por qué esperan.
2. Hacer cada fila `pendiente` sobre el commit que se va a publicar.
3. En el PR de la versión: `VERSION`, la fecha en `CHANGELOG.md` y esta página completa. Esperar a que toda la CI esté verde.
4. Unirlo y etiquetar el commit de la unión, como en la 1.0.0.
5. Esto no publica los SDK. Para hacerlo, elegir antes los nombres y las cuentas en PyPI y npm.
