# run in the release worktree: gate.py <sha> <ci run> <nightly run>
import sys
sha,run,night=sys.argv[1:4]
R='https://github.com/D2LE2/norix/'
CI=f'[CI]({R}actions/runs/{run})'
T={'docs/runbooks/V1_0_0_RELEASE_GATE.md':dict(
 serv='| Serverless functions |', load='| Load:', loadn='| Load: 32 nodes and 100 apps for an hour | [Measured again](https://github.com/D2LE2/norix/actions/runs/53190981752) on 2027-01-01, with everything of this version: 0 errors, 68 MiB the panel and 272 MiB PostgreSQL at most, and the memory of the panel does not grow. The nodes are simulated. [The figures before](../user/footprint.md#100-apps-and-32-nodes) | ready |', screens='| The screens of what is new:', back='| Each service comes back from a backup |', h='## Sandboxes (', nights='nightly run of',
 servn=f"| Apps that stop without visits | Its own table: [below](#apps-that-stop-without-visits-742) | ready |",
 screensn=f"| The screens of what is new: pause, copies, templates, volumes, activity, usage, rules and choosing a micro-VM | [#451]({R}issues/451) and [#342]({R}issues/342), approved and in `main` with [#801]({R}pull/801). The browser tests use a real panel, and a real node for the sandbox. The rules of one project and the keys that the node puts stay in the CLI, by decision | ready |",
 backn=f"| Each service comes back from a backup | [Nightly run of `{sha[:7]}`]({R}actions/runs/{night}), [`catalog-backups.sh`](../../test/smoke/catalog-backups.sh) ([#798]({R}issues/798)): the 24 that keep something. RabbitMQ keeps nothing. Not with volumes of more than 1 GB, nor on arm64 | ready |",
 sec=f"""## Apps that stop without visits ([#742]({R}issues/742))

| Criterion | Evidence | State |
|---|---|---|
| An app without visits stops and gives its memory back | {CI}, job *Logs, secrets, audit…*, [`idle-apps.sh`](../../test/smoke/idle-apps.sh). [Measured](../user/footprint.md#apps-that-sleep-without-visits) ([#725]({R}issues/725), [#362]({R}issues/362)) | ready |
| The first visit wakes it and gets its answer | The same test. p50 and p95 in the same table ([#359]({R}issues/359)) | ready |
| 100 visits at once start it once, and none is lost | The same test, by the domain | ready |
| Off by default, and an open connection keeps the app on | The same test, and `TestIdleApps` with PostgreSQL ([#357]({R}issues/357)). Norix cannot know that an app works when nobody enters: the panel and the guide warn | ready |
| If it does not wake up, the visitor gets a clear error and the owner a notice | The same test | ready |
| The panel tells "asleep" from "failed" | [`idle.spec.ts`](../../web/e2e/idle.spec.ts) ([#360]({R}issues/360)) | ready |
| An own security review | [What it found]({R}issues/742), corrected before it reached `main` | ready |
| On real servers | [#595]({R}issues/595) | **pending** |

"""),
'docs/runbooks/V1_0_0_RELEASE_GATE.es.md':dict(
 serv='| Funciones serverless |', load='| Carga:', loadn='| Carga: 32 nodos y 100 apps durante una hora | [Medida otra vez](https://github.com/D2LE2/norix/actions/runs/53190981752) el 2027-01-01, con todo lo de esta versión: 0 errores, 68 MiB el panel y 272 MiB PostgreSQL como máximo, y la memoria del panel no crece. Los nodos son simulados. [Las cifras de antes](../user/es/footprint.md#100-apps-y-32-nodos) | lista |', screens='| Las pantallas de lo nuevo:', back='| Cada servicio vuelve de una copia |', h='## Sandboxes (',
 servn=f"| Apps que se apagan sin visitas | Su propia tabla: [abajo](#apps-que-se-apagan-sin-visitas-742) | lista |",
 screensn=f"| Las pantallas de lo nuevo: pausa, copias, plantillas, volúmenes, actividad, uso, reglas y elegir una micro-VM | [#451]({R}issues/451) y [#342]({R}issues/342), aprobadas y en `main` con [#801]({R}pull/801). Las pruebas del navegador usan un panel de verdad, y un nodo de verdad para el sandbox. Las reglas de un proyecto y las claves que pone el nodo se quedan en la CLI, por decisión | lista |",
 backn=f"| Cada servicio vuelve de una copia | [Prueba nocturna de `{sha[:7]}`]({R}actions/runs/{night}), [`catalog-backups.sh`](../../test/smoke/catalog-backups.sh) ([#798]({R}issues/798)): los 24 que guardan algo. RabbitMQ no guarda nada. Sin probar con volúmenes de más de 1 GB, ni en arm64 | lista |",
 sec=f"""## Apps que se apagan sin visitas ([#742]({R}issues/742))

| Criterio | Evidencia | Estado |
|---|---|---|
| Una app sin visitas se para y devuelve su memoria | {CI}, job *Logs, secrets, audit…*, [`idle-apps.sh`](../../test/smoke/idle-apps.sh). [Medido](../user/es/footprint.md#apps-que-duermen-sin-visitas) ([#725]({R}issues/725), [#362]({R}issues/362)) | lista |
| La primera visita la despierta y recibe su respuesta | La misma prueba. p50 y p95 en la misma tabla ([#359]({R}issues/359)) | lista |
| 100 visitas a la vez la arrancan una vez, y no se pierde ninguna | La misma prueba, por el dominio | lista |
| Apagado por defecto, y una conexión abierta mantiene la app en marcha | La misma prueba, y `TestIdleApps` con PostgreSQL ([#357]({R}issues/357)). Norix no puede saber que una app trabaja cuando nadie entra: lo avisan el panel y la guía | lista |
| Si no despierta, el visitante ve un error claro y el dueño recibe un aviso | La misma prueba | lista |
| El panel distingue «dormida» de «falló» | [`idle.spec.ts`](../../web/e2e/idle.spec.ts) ([#360]({R}issues/360)) | lista |
| Una revisión de seguridad propia | [Lo que encontró]({R}issues/742), corregido antes de llegar a `main` | lista |
| En servidores reales | [#595]({R}issues/595) | **pendiente** |

""")}
for p,t in T.items():
    s=open(p).read()
    s=s.replace('53076193569',run).replace('53076193031',night).replace('3de4ab4',sha[:7])
    out=[]
    for l in s.split('\n'):
        for k in ('serv','screens','back','load'):
            if l.startswith(t[k]): l=t[k+'n']
        out.append(l)
    s='\n'.join(out)
    if '/issues/742))' not in s: s=s.replace(t['h'],t['sec']+t['h'],1)
    open(p,'w').write(s)
