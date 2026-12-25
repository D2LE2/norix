# Plan de trabajo: orden para resolver y cerrar issues

**Fecha:** 2026-12-25

Este documento dice **en qué orden** resolver los issues. El estado vivo está en [GitHub](https://github.com/D2LE2/norix/issues). Aquí solo aparecen issues abiertos; lo ya resuelto está en [`CHANGELOG.md`](../CHANGELOG.md). Si el orden cambia, actualiza este fichero en el mismo PR que cierra el issue.

## Cómo se decide el orden

1. **Lo que desbloquea va primero.** No se empieza un issue bloqueado.
2. **P0 antes que P1:** seguridad, pérdida de datos y documentación honesta.
3. **Las pruebas antes que los cambios grandes.**
4. **En serie si tocan los mismos ficheros.** Por ejemplo, #371 y #342 tocan `agent/src/microvm.rs`.

## Ahora: `v1.0.0-rc.1`

| Orden | Issue | Qué falta |
|---|---|---|
| 1 | [#318](https://github.com/D2LE2/norix/issues/318) | Recorrido completo de instalación a borrado, en inglés y español |
| 2 | [#456](https://github.com/D2LE2/norix/issues/456) | Publicar la versión: CHANGELOG, tag, firmas, versiones fijadas y prueba posterior |
| 3 | [#291](https://github.com/D2LE2/norix/issues/291) | Cerrar el epic |

## Después: `v1.0.0`

| Bloque | Issues, en orden | Notas |
|---|---|---|
| Agent | [#373](https://github.com/D2LE2/norix/issues/373) → [#371](https://github.com/D2LE2/norix/issues/371) → [#342](https://github.com/D2LE2/norix/issues/342) · [#341](https://github.com/D2LE2/norix/issues/341) | #373 es el que más afecta al uso diario |
| Datos | [#522](https://github.com/D2LE2/norix/issues/522) · [#347](https://github.com/D2LE2/norix/issues/347) · [#349](https://github.com/D2LE2/norix/issues/349) | Backups programados y su restauración probada |
| Plataforma estable (epic [#343](https://github.com/D2LE2/norix/issues/343)) | [#353](https://github.com/D2LE2/norix/issues/353) · [#346](https://github.com/D2LE2/norix/issues/346) · [#345](https://github.com/D2LE2/norix/issues/345) · [#344](https://github.com/D2LE2/norix/issues/344) · [#348](https://github.com/D2LE2/norix/issues/348) · [#350](https://github.com/D2LE2/norix/issues/350) con [#377](https://github.com/D2LE2/norix/issues/377) · [#351](https://github.com/D2LE2/norix/issues/351) · [#352](https://github.com/D2LE2/norix/issues/352) | Independientes entre sí |
| Terraform (epic [#333](https://github.com/D2LE2/norix/issues/333)) | [#335](https://github.com/D2LE2/norix/issues/335) → [#336](https://github.com/D2LE2/norix/issues/336) → [#337](https://github.com/D2LE2/norix/issues/337) | |
| Sandboxes (epic [#338](https://github.com/D2LE2/norix/issues/338)) | [#339](https://github.com/D2LE2/norix/issues/339) | Lo demás va en la v1.1.0 |
| Web (epic [#321](https://github.com/D2LE2/norix/issues/321)) | [#460](https://github.com/D2LE2/norix/issues/460) → [#380](https://github.com/D2LE2/norix/issues/380) → [#331](https://github.com/D2LE2/norix/issues/331) → [#459](https://github.com/D2LE2/norix/issues/459) · [#458](https://github.com/D2LE2/norix/issues/458) · [#324](https://github.com/D2LE2/norix/issues/324) · [#325](https://github.com/D2LE2/norix/issues/325) → [#300](https://github.com/D2LE2/norix/issues/300) · [#302](https://github.com/D2LE2/norix/issues/302) | Primero lo compartido |
| Funciones serverless (epic [#355](https://github.com/D2LE2/norix/issues/355)) | #356 → #357 → #358 → #359 → #360 → #362 · #363 | Necesita #341 |
| Calidad | [#379](https://github.com/D2LE2/norix/issues/379) | `gofmt` en CI |
| Versión | [#470](https://github.com/D2LE2/norix/issues/470) | Checklist de la v1.0.0 |

## Más adelante

| Milestone | Tema | Epic |
|---|---|---|
| [`v1.1.0`](https://github.com/D2LE2/norix/milestone/4) | Sandboxes útiles y aislados | [#383](https://github.com/D2LE2/norix/issues/383) |
| [`v1.2.0`](https://github.com/D2LE2/norix/milestone/5) | Sandboxes rápidos y persistentes | [#422](https://github.com/D2LE2/norix/issues/422) |
| `v1.3.0` | Plataforma para ejecutar agentes | [#478](https://github.com/D2LE2/norix/issues/478) |

## Cómo cerrar un issue

1. El PR enlaza el issue con `Fixes #N`.
2. Se cumplen **todas** las casillas de *Objetivo* y *Criterios de aceptación*. Si alguna se descarta, se explica en el PR y se tacha en el issue.
3. El PR dice cómo probarlo y, si cambia el uso, incluye documentación EN y ES y una entrada en `CHANGELOG.md`.
4. Los **epics** se cierran a mano, cuando sus hijos están cerrados o movidos de milestone con un motivo.
5. Si el issue ya está resuelto o su «Estado actual» es falso, comenta con la evidencia (fichero:línea o commit) y ciérralo o corrígelo.
