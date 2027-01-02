# Checklist de la v1.0.0

🇬🇧 [English](./V1_0_0_RELEASE_GATE.md)

Lo que tiene que cumplirse antes de que exista el tag `v1.0.0` (#470). Una fila está `lista` solo con un enlace que cualquiera pueda abrir. El tag necesita todas las filas `listas`, o un motivo escrito para dejar una para después.

**Última revisión:** 2027-01-02, sobre `main` en `e4db90c`. «CI» es [su ejecución con ese commit](https://github.com/D2LE2/norix/actions/runs/53262062817): pasaron todos los jobs. Desde el 2026-12-30 esta versión incluye lo que estaba previsto para la 1.1.0 y la 1.2.0, así que esta página sustituye a las de [#740](https://github.com/D2LE2/norix/issues/740) y [#741](https://github.com/D2LE2/norix/issues/741).

## Confianza y seguridad (etapa 0)

| Criterio | Evidencia | Estado |
|---|---|---|
| Ningún issue abierto con la etiqueta `stage/0` | [Búsqueda](https://github.com/D2LE2/norix/issues?q=is%3Aopen+label%3Astage%2F0): 0 | lista |
| Análisis de vulnerabilidades sin resultados altos ni críticos | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), job *Security vulnerability scans* | lista |
| Revisión de seguridad de todo lo que cambió desde la rc.1 | [#678](https://github.com/D2LE2/norix/issues/678) hasta el 29-12-2026, [#771](https://github.com/D2LE2/norix/issues/771), [#795](https://github.com/D2LE2/norix/issues/795) y [#794](https://github.com/D2LE2/norix/issues/794) para todo lo que entró después: sandboxes, integraciones, réplica, servicios, Terraform y sus pantallas. Lo que se encontró está arreglado, con sus pruebas. No queda nada crítico ni alto abierto | lista |
| El [checklist de seguridad](./STAGE0_RC1_CHECKLIST.es.md) pasa con el commit del tag | Última vez: 2027-01-02, con `e4db90c`, todo `pasa`. Repítelo si el código cambia antes del tag | lista |
| Cada función tiene una etiqueta honesta | [Tabla de madurez](../../VISION.md#3-honest-status-feature-maturity), [#354](https://github.com/D2LE2/norix/issues/354) | lista |

Nadie de fuera del proyecto ha revisado la seguridad. El README lo dice.

## Funciona con varios servidores y después de actualizar (etapa 2)

| Criterio | Evidencia | Estado |
|---|---|---|
| Tres nodos en CI: desplegar, vaciar uno, matar el agent de otro | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), job *Multi-node E2E*, [`test/multinode/smoke.sh`](../../test/multinode/smoke.sh), [#312](https://github.com/D2LE2/norix/issues/312) | lista |
| Actualizar desde la última versión publicada | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), job *Upgrade smoke*, [`ci-upgrade-smoke.sh`](../../scripts/ci-upgrade-smoke.sh), [#313](https://github.com/D2LE2/norix/issues/313). Busca solo la última release. Actualiza un panel, no los tres nodos: eso está en [#595](https://github.com/D2LE2/norix/issues/595) | lista |
| Cifras publicadas de memoria y límites | [Consumo](../user/es/footprint.md) y [límites](../user/es/scale-limits.md) | lista |
| Carga: 32 nodos y 100 apps durante una hora | [Medida otra vez](https://github.com/D2LE2/norix/actions/runs/53249107933) el 2027-01-02, con todo lo de esta versión: 0 errores, 70 MiB el panel y 286 MiB PostgreSQL como máximo, y la memoria del panel no crece. Los nodos son simulados. [Las cifras de antes](../user/es/footprint.md#100-apps-y-32-nodos) | lista |
| Fallos provocados y todos los servicios | [prueba nocturna de `e4db90c`](https://github.com/D2LE2/norix/actions/runs/53262100163): pasaron los cuatro jobs, con los 25 servicios | lista |
| Las mismas pruebas en servidores reales | [#595](https://github.com/D2LE2/norix/issues/595) | **pendiente** |
| El [recorrido](../user/es/walkthrough.md) desde un servidor vacío | Última vez con la rc.1 ([#318](https://github.com/D2LE2/norix/issues/318)). Repítelo con esta versión | **pendiente** |

## El producto

| Criterio | Evidencia | Estado |
|---|---|---|
| Panel nuevo | [#602](https://github.com/D2LE2/norix/issues/602) | lista |
| Un solo camino para crear cualquier cosa | [#321](https://github.com/D2LE2/norix/issues/321) | lista |
| Funciones principales | [#343](https://github.com/D2LE2/norix/issues/343) | lista |
| El estilo más cuidado de todo el panel | [#733](https://github.com/D2LE2/norix/issues/733), y [#764](https://github.com/D2LE2/norix/issues/764) para el móvil. La CI compara cada página con su imagen | lista |
| El disco de los nodos: aviso y limpieza | [#732](https://github.com/D2LE2/norix/issues/732). La limpieza automática está apagada hasta que alguien la activa | lista |
| Cuentas de GitHub, GitLab y Gitea | [#327](https://github.com/D2LE2/norix/issues/327): el código está en `main`. La CI usa un Gitea de verdad, y GitHub y GitLab simulados. Sin probar con cuentas reales | **pendiente** |
| Apps que se apagan sin visitas | Su propia tabla: [abajo](#apps-que-se-apagan-sin-visitas-742) | lista |

## Apps que se apagan sin visitas ([#742](https://github.com/D2LE2/norix/issues/742))

| Criterio | Evidencia | Estado |
|---|---|---|
| Una app sin visitas se para y devuelve su memoria | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), job *Logs, secrets, audit…*, [`idle-apps.sh`](../../test/smoke/idle-apps.sh). [Medido](../user/es/footprint.md#apps-que-duermen-sin-visitas) ([#725](https://github.com/D2LE2/norix/issues/725), [#362](https://github.com/D2LE2/norix/issues/362)) | lista |
| La primera visita la despierta y recibe su respuesta | La misma prueba. p50 y p95 en la misma tabla ([#359](https://github.com/D2LE2/norix/issues/359)) | lista |
| 100 visitas a la vez la arrancan una vez, y no se pierde ninguna | La misma prueba, por el dominio | lista |
| Apagado por defecto, y una conexión abierta mantiene la app en marcha | La misma prueba, y `TestIdleApps` con PostgreSQL ([#357](https://github.com/D2LE2/norix/issues/357)). Norix no puede saber que una app trabaja cuando nadie entra: lo avisan el panel y la guía | lista |
| Si no despierta, el visitante ve un error claro y el dueño recibe un aviso | La misma prueba | lista |
| El panel distingue «dormida» de «falló» | [`idle.spec.ts`](../../web/e2e/idle.spec.ts) ([#360](https://github.com/D2LE2/norix/issues/360)) | lista |
| Una revisión de seguridad propia | [Lo que encontró](https://github.com/D2LE2/norix/issues/742), corregido antes de llegar a `main` | lista |
| En servidores reales | [#595](https://github.com/D2LE2/norix/issues/595) | **pendiente** |

## Lo que usa cada app, los asistentes, el mapa y los dominios

| Criterio | Evidencia | Estado |
|---|---|---|
| El panel enseña el procesador y la memoria de cada app y base de datos, y dice cuándo no hay datos | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), [`idle-apps.sh`](../../test/smoke/idle-apps.sh) y [`managed-databases.sh`](../../test/smoke/managed-databases.sh), con contenedores de verdad ([#820](https://github.com/D2LE2/norix/issues/820)) | lista |
| Métricas de 1 hora, 1 día y 7 días, y el resumen se puede repetir | `TestSevenDaysInQuarters` con PostgreSQL, [`metrics-period.spec.ts`](../../web/e2e/metrics-period.spec.ts) ([#821](https://github.com/D2LE2/norix/issues/821)) | lista |
| Preguntas para copiar a un asistente de IA, y las herramientas que las responden | [`assistant-requests.spec.ts`](../../web/e2e/assistant-requests.spec.ts) ([#822](https://github.com/D2LE2/norix/issues/822)) | lista |
| Cada pregunta, con un asistente de verdad | [#822](https://github.com/D2LE2/norix/issues/822), junto con [#441](https://github.com/D2LE2/norix/issues/441) | **pendiente** |
| El mapa de un proyecto dice qué depende de qué, sin el valor de ninguna variable | `TestProjectConnections` con PostgreSQL, [`project-map.spec.ts`](../../web/e2e/project-map.spec.ts) ([#823](https://github.com/D2LE2/norix/issues/823)) | lista |
| Un límite de memoria para una base de datos, sin pararla | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), [`managed-databases.sh`](../../test/smoke/managed-databases.sh) con los cuatro motores, y [`postgres-replica.sh`](../../test/smoke/postgres-replica.sh) para su réplica ([#832](https://github.com/D2LE2/norix/issues/832)) | lista |
| Lo que gasta una app de Compose, y sus límites son reales | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), [`git-providers.sh`](../../test/smoke/git-providers.sh), con contenedores de verdad ([#833](https://github.com/D2LE2/norix/issues/833)) | lista |
| Una app no le quita el nombre a un puerto de un sandbox | `TestSandboxReview` con PostgreSQL ([#828](https://github.com/D2LE2/norix/issues/828)) | lista |
| Un dominio nuevo puede esperar a un código en su DNS. Apagado por defecto | `TestANewDomainProvesWhoseItIs`, con un DNS simulado ([#829](https://github.com/D2LE2/norix/issues/829)) | lista |
| Lo mismo, con un DNS público | [#595](https://github.com/D2LE2/norix/issues/595) | **pendiente** |
| Una revisión de seguridad propia de todo esto | [Lo que encontró](https://github.com/D2LE2/norix/issues/820#issuecomment-8300572627), corregido antes de llegar a una versión | lista |

## Sandboxes ([#740](https://github.com/D2LE2/norix/issues/740))

| Criterio | Evidencia | Estado |
|---|---|---|
| Un comando corre en un nodo, en gVisor, desde el panel, la API, la CLI, los dos SDK y el MCP | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), job *Sandboxes in containers and gVisor*, [`test/smoke/sandboxes.sh`](../../test/smoke/sandboxes.sh) | lista |
| Nunca menos aislamiento del pedido | `TestChooseSandboxNode`, `TestLiveSandboxIsolationIsNeverLower` | lista |
| Sin permiso: ni internet, ni panel, ni nodos, ni otros sandboxes | `TestLiveSandboxNetwork`, `TestLiveSandboxInternet`, `TestLiveSandboxesDoNotSeeEachOther` | lista |
| Código hostil, en CI, en contenedor, gVisor y micro-VM | `TestLiveHostile…`, [modelo de amenazas](../threat-model-sandboxes.es.md) | lista |
| Micro-VM, copias, pausa, plantillas, volúmenes, reglas y varios paneles | [Lista de salida de los sandboxes](./SANDBOX_RELEASE_GATE.es.md), con lo que demuestra cada cosa. Solo en las máquinas de la CI | lista |
| Micro-VM en un servidor de verdad con KVM | [#595](https://github.com/D2LE2/norix/issues/595) | **pendiente** |
| Las pantallas de lo nuevo: pausa, copias, plantillas, volúmenes, actividad, uso, reglas y elegir una micro-VM | [#451](https://github.com/D2LE2/norix/issues/451) y [#342](https://github.com/D2LE2/norix/issues/342), aprobadas y en `main` con [#801](https://github.com/D2LE2/norix/pull/801). Las pruebas del navegador usan un panel de verdad, y un nodo de verdad para el sandbox. Las reglas de un proyecto y las claves que pone el nodo se quedan en la CLI, por decisión | lista |
| Una revisión de seguridad de personas de fuera | [#476](https://github.com/D2LE2/norix/issues/476): el encargo está listo | **pendiente** |
| Terminan y no dejan nada, también si el agent arranca de nuevo | [`test/smoke/sandboxes.sh`](../../test/smoke/sandboxes.sh) | lista |
| Las guías dicen qué no protegen, y que son **beta** | [Sandboxes](../user/es/sandboxes.md#lo-que-no-protege) | lista |
| La terminal, los archivos, la red y los puertos en el panel | [#415](https://github.com/D2LE2/norix/issues/415), [#786](https://github.com/D2LE2/norix/pull/786). La CI crea uno en un nodo, escribe en su terminal, sube un archivo y lo borra desde el navegador | lista |
| Un agente de programación trabaja en un sandbox | La pantalla está. Sin probar con la clave de un modelo de verdad: [#647](https://github.com/D2LE2/norix/issues/647) | **pendiente** |

## Equipos, integraciones y bases de datos ([#741](https://github.com/D2LE2/norix/issues/741))

| Criterio | Evidencia | Estado |
|---|---|---|
| Un secreto de Vault y otro de AWS llegan a una app, y no están en registros, auditoría ni API | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), [`test/smoke/external-secrets.sh`](../../test/smoke/external-secrets.sh). AWS es simulado ([#483](https://github.com/D2LE2/norix/issues/483)) | lista |
| Logs, métricas y auditoría llegan fuera. Con el destino caído, las apps siguen y Norix dice qué se perdió | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), [`test/smoke/log-drains.sh`](../../test/smoke/log-drains.sh) y [`test/smoke/audit-export.sh`](../../test/smoke/audit-export.sh) ([#481](https://github.com/D2LE2/norix/issues/481), [#485](https://github.com/D2LE2/norix/issues/485)) | lista |
| Lo mismo, con servicios de fuera de verdad: uno de logs y métricas, y uno de auditoría | [#481](https://github.com/D2LE2/norix/issues/481) y [#485](https://github.com/D2LE2/norix/issues/485): hace falta una cuenta | **pendiente** |
| Una app entra en una nube sin una clave guardada | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), [`test/smoke/identity.sh`](../../test/smoke/identity.sh), con un Vault de verdad. Sin probar con AWS ni Google Cloud ([#491](https://github.com/D2LE2/norix/issues/491)) | **pendiente** |
| Terraform crea, importa, cambia y destruye cada recurso, y un segundo plan sale vacío | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), job *Managed databases smoke* ([#333](https://github.com/D2LE2/norix/issues/333)) | lista |
| Cada servicio arranca, y escribe en su volumen | [prueba nocturna de `e4db90c`](https://github.com/D2LE2/norix/actions/runs/53262100163), `TestEveryTemplateStarts` ([#329](https://github.com/D2LE2/norix/issues/329)) | lista |
| Cada servicio vuelve de una copia | [Prueba nocturna de `e4db90c`](https://github.com/D2LE2/norix/actions/runs/53262100163), [`catalog-backups.sh`](../../test/smoke/catalog-backups.sh) ([#798](https://github.com/D2LE2/norix/issues/798)): los 24 que guardan algo. RabbitMQ no guarda nada. Sin probar con volúmenes de más de 1 GB, ni en arm64 | lista |
| Réplica de PostgreSQL: el ciclo completo, con la pérdida de un nodo | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), [`test/smoke/postgres-replica.sh`](../../test/smoke/postgres-replica.sh) ([#738](https://github.com/D2LE2/norix/issues/738)) | lista |
| MariaDB: el ciclo completo | [CI](https://github.com/D2LE2/norix/actions/runs/53262062817), [`test/smoke/managed-databases.sh`](../../test/smoke/managed-databases.sh) ([#739](https://github.com/D2LE2/norix/issues/739)). En arm64, solo en la CI: [#595](https://github.com/D2LE2/norix/issues/595) | lista |
| Sus páginas en el panel | [#782](https://github.com/D2LE2/norix/pull/782), [#783](https://github.com/D2LE2/norix/pull/783), [#784](https://github.com/D2LE2/norix/pull/784) y [#785](https://github.com/D2LE2/norix/pull/785), con sus pruebas en el navegador | lista |

**Beta en la 1.0.0:** los sandboxes y todo lo de la segunda tabla. **Experimental:** Wasm, las apps en una micro-VM (Cloud Hypervisor y Firecracker), la parte de E2B y los SDK. Todo ello puede cambiar sin una 2.0.

## Decisiones de quien mantiene el proyecto

| Decisión | Estado |
|---|---|
| Comprobaciones obligatorias en `main` | Sí, el 2026-12-29. **Pendiente:** las tiene que activar la cuenta que administra el repositorio. Hoy GitHub no exige ninguna |
| Webhooks de antes de la rc.1 | Resuelto en [#678](https://github.com/D2LE2/norix/issues/678): dejan de funcionar en la 1.0.0. [Qué hacer antes de actualizar](../UPGRADE.es.md#a-la-100) |
| Los nombres, los límites y los ADR de lo que entró el 2026-12-30 | **Pendiente:** la lista está en un comentario de [#740](https://github.com/D2LE2/norix/issues/740) |
| Publicar la 1.0.0 | **Pendiente** |

Las comprobaciones que hay que exigir, en *Settings → Branches* o *Rules*. Son las que se ejecutan en cada pull request a `main` desde [#769](https://github.com/D2LE2/norix/pull/769). Copia cada línea tal cual: `Managed databases smoke (#511,` no tiene final porque su nombre en `ci.yml` lleva un ` #`, que empieza un comentario.

```text
Alerts of the service objectives (#480)
Browser E2E (#314)
Build Control Plane (Go)
Build Rust Agent
Build Rust CLI
Build Rust MCP server
Build Terraform provider
Build Web Dashboard
Compose example (#35)
Footprint and benchmark (#43)
Install and app domains smoke (#518)
k6 health smoke (#40)
Logs, secrets, audit, identity and replica with real programs
Managed databases smoke (#511,
Micro-VM rootfs + smoke (#46)
Multi-node E2E (#37)
Patroni failover (#52)
PostgreSQL migrations and RLS
Railpack example builds (#18)
Sandboxes in containers and gVisor (#389)
Sandboxes in micro-VMs (#391)
Screenshots of every page (#601)
SDKs of the sandboxes (#416)
Security vulnerability scans
Upgrade smoke (N-1 → N)
Validate Protobuf Contracts
```

## Pasos

1. Congela `main`: solo entran arreglos de esta lista.
2. Prueba [#327](https://github.com/D2LE2/norix/issues/327) con cuentas reales. Haz [#595](https://github.com/D2LE2/norix/issues/595) y el checklist de seguridad con el commit que se va a publicar. Corrige y repite hasta que todo pase.
3. En el PR de la versión: escribe la fecha en `CHANGELOG.md`, completa esta página y espera a que toda la CI esté en verde.
4. Mézclalo y crea el tag sobre el commit de la mezcla **justo después**: desde la mezcla, los comandos del README apuntan a `v1.0.0`.

   ```bash
   git fetch origin main && git tag -a v1.0.0 -m "Release v1.0.0" <commit de la mezcla> && git push origin v1.0.0
   ```

5. El [workflow de la release](../../.github/workflows/release.yml) construye, firma y publica. Comprueba que la release no es una versión previa, que tiene los mismos 20 archivos que la rc.1 y que una [firma es válida](../../README.es.md#verificar-binarios-del-release-bajar--verificar--ejecutar).
6. Instálala en un servidor vacío con el comando del README, despliega una app, bórrala, y actualiza una rc.1 a esta versión.
7. Publica la web: `gh workflow run pages.yml --ref main`.
8. Cierra #327, #595, #470 y el milestone.

Si el paso 5 falla antes de publicar nada, ejecútalo otra vez con `gh run rerun <run> --failed`. Si hay que cambiar el código, para: un tag no se mueve. Si una versión publicada está mal, no muevas su tag: publica la 1.0.1.
