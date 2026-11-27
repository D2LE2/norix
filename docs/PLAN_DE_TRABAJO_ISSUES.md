# Plan de trabajo: orden para resolver y cerrar issues

**Fecha:** 2026-11-26 · **Base:** `main` en be9ef4e + PR [#381](https://github.com/D2LE2/norix/pull/381) · **Issues abiertos:** 87 (75 en `v1.0.0-rc.1`, 9 en `v1.0.0`, 3 sin milestone)

Este documento propone **en qué orden** atacar el backlog para llegar a `v1.0.0-rc.1` y después a `v1.0.0`. Es una foto: el estado vivo de cada issue está en [GitHub](https://github.com/D2LE2/norix/issues) y en los milestones [`v1.0.0-rc.1`](https://github.com/D2LE2/norix/milestone/2) y [`v1.0.0`](https://github.com/D2LE2/norix/milestone/3). Cuando el orden cambie, actualiza este fichero en el mismo PR que cierre el issue.

---

## Cómo se decidió el orden

1. **Lo que desbloquea va primero.** #315 bloquea a #293, que bloquea a #292. Un issue bloqueado no se empieza hasta que su bloqueador está mergeado.
2. **P0 antes que P1.** Seguridad, pérdida de datos y honestidad de la documentación son bloqueantes del release.
3. **Las victorias rápidas (talla S) se cierran pronto.** Reducen superficie de ataque con poco riesgo y bajan el número de issues abiertos.
4. **Las barreras de CI antes que los cambios grandes.** Con E2E multinodo, upgrade smoke y Playwright como checks obligatorios, los refactors de las fases siguientes no rompen nada en silencio.
5. **No paralelizar issues que tocan los mismos ficheros.** Por ejemplo, #315, #372 y #373 tocan `agent/src/runtime.rs` y deben ir en serie.
6. **Lo que no es necesario para rc.1 se mueve a `v1.0.0`.** Ver la [propuesta de re-milestone](#propuesta-mover-fuera-de-rc1).

## Vista rápida

```text
Fase 0  Higiene ............ #381 (merge) · #379 · PRs de dependabot
Fase 1  Victorias rápidas .. #369 · #374 · #375 · #354
Fase 2  Núcleo P0 .......... #315 → #293 → #292      ‖  #365 (RLS)
Fase 3  Barreras de CI ..... #312 · #313 · #314
Fase 4  Seguridad residual . #366 · #368 · #378 · #370 · #367 → #319 (checklist)
Fase 5  Runtimes del agent . #372 → #373 · #371 → #342 → #340 · #341 · #376 → #339
Fase 6  Terraform .......... #334 → #335 → #336 (→ #337)
Fase 7  Plataforma estable . #353 · #344 · #345 · #346 · #347 · #348 · #349 · #350+#377 · #351 · #352
Fase 8  Web ................ #295 · #311 → #322 → #331 → #323 #324 #325 #326 → #300 #302 → resto
Fase 9  Cierre rc.1 ........ #318 · #332 → release v1.0.0-rc.1 → cerrar #291
Fase 10 v1.0.0 ............. #356 → #357 → #358 → #359 → #360 → #362 · #363 (· #361)
```

Las fases 4–8 pueden avanzar **en paralelo por tracks** si hay varias personas (ver [Tracks paralelos](#tracks-paralelos)). La única dependencia dura entre fases es: **fase 2 (#315) antes que fase 5 en `runtime.rs`**.

---

## Fase 0 — Higiene (antes de empezar)

| Orden | Issue / PR | Qué hacer | Por qué ahora | Talla |
|---|---|---|---|---|
| 0.1 | PR [#381](https://github.com/D2LE2/norix/pull/381) | Revisar y mergear la auditoría (código + docs) | Corrige bugs y deja la documentación alineada con el código; los issues nuevos la citan | — |
| 0.2 | [#379](https://github.com/D2LE2/norix/issues/379) | `gofmt -w` + check en CI | Si se hace después, cada PR de Go arrastra diffs de formato ajenos | S |
| 0.3 | PRs de dependabot (#135–#138, #206–#209, #271, #272) | Mergear los parches; revisar aparte los saltos mayores (`recharts` 3, `dirs` 7, `httpmock` 0.9, `tokio-tungstenite` 0.30) | Reduce ruido y riesgo antes de tocar `web/` y el agent | — |

## Fase 1 — Victorias rápidas (1–3 días)

Arreglos pequeños, aislados y de alto valor. Se pueden repartir entre varias personas desde el primer día.

| Orden | Issue | Qué resuelve | Por qué ahora | Talla |
|---|---|---|---|---|
| 1.1 | [#369](https://github.com/D2LE2/norix/issues/369) | API admin de Caddy en `0.0.0.0:2019` | Exposición sin autenticación; el cambio es pequeño | S |
| 1.2 | [#374](https://github.com/D2LE2/norix/issues/374) | Clones temporales filtrados y `dockerfile_path` fuera del repo | Lectura de ficheros del host; llenado de `/tmp` | S |
| 1.3 | [#375](https://github.com/D2LE2/norix/issues/375) | El fallback del heartbeat pierde `rotatedNodeToken` | Deja nodos aislados con 401 | S |
| 1.4 | [#354](https://github.com/D2LE2/norix/issues/354) | Matriz de madurez honesta (VISION) | P0 de docs; #381 ya hizo la mayor parte, falta auditar fila a fila | M |

## Fase 2 — Núcleo P0: ciclo de vida fiable y aislamiento

Es el corazón de rc.1: **sin esto no hay release**. Dos líneas en paralelo porque tocan zonas distintas.

**Línea A — reconcile y deletes (agent + control plane), estrictamente en serie:**

| Orden | Issue | Qué resuelve | Depende de | Talla |
|---|---|---|---|---|
| 2.A1 | [#315](https://github.com/D2LE2/norix/issues/315) | Reconcile idempotente por réplica + adopción al arrancar (PR 1: I2 → I1+I5 → I3) | — | L |
| 2.A2 | [#293](https://github.com/D2LE2/norix/issues/293) | Delete en dos fases, badge `deleting`, purge con ack; incluye el purge bloqueado por réplicas sin nodo (ver comentario del issue) | #315 PR 1 | L |
| 2.A3 | [#292](https://github.com/D2LE2/norix/issues/292) | Errores comprensibles en los deletes. **Antes de empezar:** añadir dos casos reproducibles al issue | #293 | L |

**Línea B — aislamiento de tenants (control plane + BD):**

| Orden | Issue | Qué resuelve | Depende de | Talla |
|---|---|---|---|---|
| 2.B1 | [#365](https://github.com/D2LE2/norix/issues/365) | Los handlers usan el pool owner y RLS no se aplica con superusuario | — (coordinar el cambio de rol owner con #378) | L |

## Fase 3 — Barreras de CI (en cuanto #315 PR 1 esté mergeado)

Convierte en **checks obligatorios** lo que ya existe. Dos de los tres issues están casi hechos.

| Orden | Issue | Qué falta realmente | Talla |
|---|---|---|---|
| 3.1 | [#313](https://github.com/D2LE2/norix/issues/313) | El job `upgrade-smoke` ya existe: falta el runbook N-1→N (EN/ES) y marcarlo como obligatorio | M → S |
| 3.2 | [#312](https://github.com/D2LE2/norix/issues/312) | El job `multinode-e2e` ya existe: falta hacerlo obligatorio y que falle de forma visible si se salta en `main` | L → M |
| 3.3 | [#314](https://github.com/D2LE2/norix/issues/314) | `lifecycle.spec.ts` ya existe: falta conectar Playwright a CI y afirmar el estado `deleting` (#293) | M |

## Fase 4 — Seguridad residual (Stage 0)

| Orden | Issue | Qué resuelve | Notas | Talla |
|---|---|---|---|---|
| 4.1 | [#366](https://github.com/D2LE2/norix/issues/366) | Fuerza bruta en login y TOTP | | M |
| 4.2 | [#368](https://github.com/D2LE2/norix/issues/368) | Bootstrap del primer admin detrás de proxy / IP pública | Coordinar con #378 (punto 6) | M |
| 4.3 | [#378](https://github.com/D2LE2/norix/issues/378) | Instaladores: cosign fail-open, `agent.env`, owner SUPERUSER… | El punto 9 lo cierra #365 | M |
| 4.4 | [#370](https://github.com/D2LE2/norix/issues/370) | Secretos del agent en disco y argv; BD gestionadas en `0.0.0.0` | | M |
| 4.5 | [#367](https://github.com/D2LE2/norix/issues/367) | Secreto HMAC independiente del token de la URL | P2; #381 ya cerró los vectores más graves | M |
| 4.6 | [#319](https://github.com/D2LE2/norix/issues/319) | Checklist Stage 0: verificar y **cerrar** | Se cierra cuando 4.1–4.5, #365 y #369/#374 estén mergeados | M |

## Fase 5 — Runtimes del agent (después de #315)

`runtime.rs` y `microvm.rs` se tocan en serie para evitar conflictos.

| Orden | Issue | Qué resuelve | Depende de | Talla |
|---|---|---|---|---|
| 5.1 | [#372](https://github.com/D2LE2/norix/issues/372) | Stop deja `-next`; cutover del rolling sin comprobar `rename`; puerto de surge | #315 (mismo fichero y runtime falso) | M |
| 5.2 | [#373](https://github.com/D2LE2/norix/issues/373) | Pull de tags mutables; umbrales de probes | #372 (puerto observado) | M |
| 5.3 | [#371](https://github.com/D2LE2/norix/issues/371) | Micro-VM: zombies, PID reciclado, rootfs bajo VM viva | — | M |
| 5.4 | [#342](https://github.com/D2LE2/norix/issues/342) | El guest ejecuta el entrypoint OCI; `runtime=microvm` en UI/API | #371 | L |
| 5.5 | [#340](https://github.com/D2LE2/norix/issues/340) | Sandboxes micro-VM ejecutan el argv (o se deja de anunciar), y opt-out en la CLI | #342 | L |
| 5.6 | [#341](https://github.com/D2LE2/norix/issues/341) | Supervisión de `wasmtime serve` + smoke en CI | — (base para #358) | M |
| 5.7 | [#376](https://github.com/D2LE2/norix/issues/376) | Contenedores de sandbox filtrados; cuota | — | M |
| 5.8 | [#339](https://github.com/D2LE2/norix/issues/339) | Tests de integración de sandboxes + límites CP-local | #376 | M |
| — | [#338](https://github.com/D2LE2/norix/issues/338) | **Epic:** se cierra cuando 5.3–5.8 estén cerrados | | XL |

## Fase 6 — Terraform a Stable

| Orden | Issue | Qué resuelve | Talla |
|---|---|---|---|
| 6.1 | [#334](https://github.com/D2LE2/norix/issues/334) | Llamar a Deploy / DeployFromGit tras crear o actualizar (P0, solo en el provider) | M |
| 6.2 | [#335](https://github.com/D2LE2/norix/issues/335) | Tests unitarios en CI + TF_ACC ampliado | M |
| 6.3 | [#336](https://github.com/D2LE2/norix/issues/336) | `env_vars` sensible + docs para el Registry + release versionado | M |
| 6.4 | [#337](https://github.com/D2LE2/norix/issues/337) | Más recursos (BD, variables, plantillas, nodos). **Candidato a `v1.0.0`** | L |
| — | [#333](https://github.com/D2LE2/norix/issues/333) | **Epic:** se cierra con 6.1–6.3 (y 6.4 si se mantiene en rc.1) | XL |

## Fase 7 — Plataforma a Stable (hijos de #343)

Son independientes entre sí: repartir por área. Orden sugerido según impacto en el walkthrough de rc.1.

| Orden | Issue | Qué falta | Talla |
|---|---|---|---|
| 7.1 | [#353](https://github.com/D2LE2/norix/issues/353) | Variables: fixtures de integración con BD y enmascarado (el merge y el modo estricto ya existen) | M |
| 7.2 | [#346](https://github.com/D2LE2/norix/issues/346) | Dominios: test de integración de route health + HTTPS OOTB | M |
| 7.3 | [#345](https://github.com/D2LE2/norix/issues/345) | Nodos: paridad de ciclo de vida en la CLI + UX de delete/drain (el gate de CI ya está en #312) | L |
| 7.4 | [#344](https://github.com/D2LE2/norix/issues/344) | Equipos y acceso: invitaciones + tests de SSO/PAT/cuotas | L |
| 7.5 | [#347](https://github.com/D2LE2/norix/issues/347) | BD gestionadas: smoke de provisión y backup en CI | M |
| 7.6 | [#348](https://github.com/D2LE2/norix/issues/348) | Mesh: conectividad WireGuard en CI multinodo | M |
| 7.7 | [#350](https://github.com/D2LE2/norix/issues/350) + [#377](https://github.com/D2LE2/norix/issues/377) | Previews: happy path del webhook + nombres únicos por repo (mismo fichero, un solo PR) | M + S |
| 7.8 | [#349](https://github.com/D2LE2/norix/issues/349) | Ops: test de backup/restore del Postgres del CP | M |
| 7.9 | [#351](https://github.com/D2LE2/norix/issues/351) | CLI: tests de integración + documento de paridad con la API | M |
| 7.10 | [#352](https://github.com/D2LE2/norix/issues/352) | MCP: tests de contrato + notas de alcance de PAT | M |
| — | [#343](https://github.com/D2LE2/norix/issues/343) | **Epic:** se cierra cuando 7.1–7.10 estén cerrados | XL |

## Fase 8 — Web

Primero los **patrones compartidos** (para no rehacer cada página dos veces), después el **flujo New resource** y por último los rediseños de páginas.

| Orden | Issue | Qué resuelve | Depende de | Talla |
|---|---|---|---|---|
| 8.1 | [#295](https://github.com/D2LE2/norix/issues/295) | Conectar la barra de progreso a la carga de datos (la barra ya existe) | — | M → S |
| 8.2 | [#311](https://github.com/D2LE2/norix/issues/311) | `ResourceEmpty` / error / loading en las páginas restantes | — | M |
| 8.3 | [#380](https://github.com/D2LE2/norix/issues/380) | Code splitting (chunk de 1,78 MB) | #295 (fallbacks de Suspense) | M |
| 8.4 | [#322](https://github.com/D2LE2/norix/issues/322) | Un único «New resource» → página «Choose a resource» | — | L |
| 8.5 | [#331](https://github.com/D2LE2/norix/issues/331) | Shell compartido de wizards (stepper) | #322 | M |
| 8.6 | [#323](https://github.com/D2LE2/norix/issues/323) · [#324](https://github.com/D2LE2/norix/issues/324) · [#325](https://github.com/D2LE2/norix/issues/325) · [#326](https://github.com/D2LE2/norix/issues/326) | Orígenes de aplicación, selector de BD, catálogo de servicios, tabla de recursos | #322, #331 | L/M |
| — | [#321](https://github.com/D2LE2/norix/issues/321) | **Epic:** se cierra con 8.4–8.6 | | XL |
| 8.7 | [#300](https://github.com/D2LE2/norix/issues/300) · [#302](https://github.com/D2LE2/norix/issues/302) | Rediseños P1: detalle de aplicación y dominios | #293 (estado `deleting`) | L/M |
| 8.8 | [#296](https://github.com/D2LE2/norix/issues/296)–[#306](https://github.com/D2LE2/norix/issues/306), [#310](https://github.com/D2LE2/norix/issues/310) | Rediseños P2. **Antes de cada uno:** añadir 3–5 defectos concretos con captura (ver nota de triage) | #311 | M/L |
| 8.9 | [#317](https://github.com/D2LE2/norix/issues/317) · [#320](https://github.com/D2LE2/norix/issues/320) · [#316](https://github.com/D2LE2/norix/issues/316) | i18n residual, accesibilidad, paginación | Al final, cuando las páginas estén estables | M |
| 8.10 | [#307](https://github.com/D2LE2/norix/issues/307) · [#308](https://github.com/D2LE2/norix/issues/308) | Rediseños P3 (sandboxes/previews/wasm, observabilidad) | Fase 5 | M/S |

## Fase 9 — Cierre de rc.1

| Orden | Issue | Qué hacer |
|---|---|---|
| 9.1 | [#318](https://github.com/D2LE2/norix/issues/318) | Walkthrough rc.1 (EN/ES): instalar → desplegar → dominio → HTTPS → rollback → borrar, sobre un VPS limpio |
| 9.2 | [#332](https://github.com/D2LE2/norix/issues/332) | Documento de posicionamiento (con la sección de Functions de #363 si se fusionan) |
| 9.3 | — | Publicar `v1.0.0-rc.1` (release + assets + cosign) y actualizar los pins `v1.0.0-beta.5` de README/instaladores |
| 9.4 | [#291](https://github.com/D2LE2/norix/issues/291) | **Epic rc.1:** cerrar cuando el milestone quede en 0 o con lo pendiente movido a `v1.0.0` con justificación |

## Fase 10 — `v1.0.0`: Serverless Functions (epic [#355](https://github.com/D2LE2/norix/issues/355))

No empezar hasta que rc.1 esté publicado (lo dice el propio epic #291).

| Orden | Issue | Qué resuelve | Depende de |
|---|---|---|---|
| 10.1 | [#356](https://github.com/D2LE2/norix/issues/356) | ADR-008: modelo de invoke, wake y scale-to-zero | — |
| 10.2 | [#357](https://github.com/D2LE2/norix/issues/357) | Contrato proto + CP (invoke, idle TTL, cuotas, métricas) | #356 |
| 10.3 | [#358](https://github.com/D2LE2/norix/issues/358) | Agent: scale-to-zero de Wasm + cold start | #357, #341 |
| 10.4 | [#359](https://github.com/D2LE2/norix/issues/359) | Edge + CP: wake y enrutado de funciones frías vía Caddy | #357, #358 |
| 10.5 | [#360](https://github.com/D2LE2/norix/issues/360) | UI de Functions en «Choose a resource» | #322, #357 |
| 10.6 | [#362](https://github.com/D2LE2/norix/issues/362) · [#363](https://github.com/D2LE2/norix/issues/363) | Prueba de footprint (amplía `docs/user/footprint.md`) + posicionamiento | #358 |
| 10.7 | [#361](https://github.com/D2LE2/norix/issues/361) | Firecracker oneshot para Functions no Wasm (Experimental, P3) | #342, #358 |

---

## Propuesta: mover fuera de rc.1

Estos issues están en el milestone `v1.0.0-rc.1` pero **no son necesarios** para su criterio de salida (sin ghosts, matriz honesta, flujo New resource usable, E2E mínimos). Moverlos a `v1.0.0` acorta el camino a rc.1:

| Issue | Motivo |
|---|---|
| [#327](https://github.com/D2LE2/norix/issues/327) Git provider apps (XL) | Funcionalidad nueva; los webhooks por token ya cubren el caso básico |
| [#328](https://github.com/D2LE2/norix/issues/328) Deploy key para Git privado (L) | Funcionalidad nueva |
| [#329](https://github.com/D2LE2/norix/issues/329) Catálogo en oleadas (XL) | Crecimiento continuo, no bloqueante |
| [#330](https://github.com/D2LE2/norix/issues/330) Deploy canvas (XL, P3, Experimental) | Experimental por definición |
| [#337](https://github.com/D2LE2/norix/issues/337) Más recursos de Terraform (L, P2) | El epic #333 puede cerrarse con #334–#336 |

## Tracks paralelos

Si hay varias personas, este reparto evita que dos PRs toquen los mismos ficheros:

| Track | Perfil | Secuencia |
|---|---|---|
| **A — Agent (Rust)** | Rust, Docker | #375 → #374 → #369 → #315 → #372 → #373 → #371 → #342 → #340 → #341 → #370 |
| **B — Control plane (Go)** | Go, Postgres | #379 → #365 → #366 → #368 → #376 → #339 → #353 → #350+#377 → #367 |
| **C — Web (React)** | React, UX | #295 → #311 → #380 → #322 → #331 → #323–#326 → #300/#302 → rediseños |
| **D — CI, instaladores y docs** | Shell, GitHub Actions | #354 → #313 → #312 → #314 → #378 → #334–#336 → #318 |

Puntos de sincronización: **#293** necesita a A (#315) y C (badge `deleting`); **#365** y **#378** comparten el cambio de rol owner (B y D).

## Cómo cerrar un issue

1. El PR enlaza el issue con `Fixes #N` (se cierra al mergear a `main`).
2. Se cumplen **todas** las casillas de *Objetivo* y *Criterios de aceptación* del issue. Si alguna se descarta, se explica en el PR y se tacha en el issue.
3. La descripción del PR incluye **Cómo probarlo** y, si toca UX u operación, docs EN y ES y entrada en `CHANGELOG.md` (*Unreleased*).
4. Los **epics** no se cierran con un PR: se cierran a mano cuando todos sus hijos están cerrados o movidos de milestone con justificación.
5. Si al empezar descubres que el issue ya está resuelto o su «Estado actual» es falso, comenta con la evidencia (fichero:línea o commit) y ciérralo o reescópalo, como se hizo en el triage del 2026-11-25.
