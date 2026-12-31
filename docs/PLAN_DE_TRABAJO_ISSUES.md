# Plan de trabajo: orden para resolver y cerrar issues

**Fecha:** 2026-12-31

Este documento dice **en qué orden** resolver los issues. El estado vivo está en [GitHub](https://github.com/D2LE2/norix/issues). Aquí solo aparecen issues abiertos; lo ya resuelto está en [`CHANGELOG.md`](../CHANGELOG.md). Si el orden cambia, actualiza este fichero en el mismo PR que cierra el issue.

## Cómo se decide el orden

1. **Lo que desbloquea va primero.** No se empieza un issue bloqueado.
2. **P0 antes que P1:** seguridad, pérdida de datos y documentación honesta.
3. **Las pruebas antes que los cambios grandes.**
4. **En serie si tocan los mismos ficheros.** Por ejemplo, #371 y #342 tocan `agent/src/microvm.rs`.

## Ahora: `v1.0.0`

Desde el 2026-12-30, todo lo que estaba previsto para la 1.1.0 y la 1.2.0 es parte de la 1.0.0. Lo que queda abierto en el milestone es de tres clases:

| Qué falta | Issues |
|---|---|
| **Que el dueño del proyecto apruebe pantallas.** El servidor, la API y la CLI están hechos | [#415](https://github.com/D2LE2/norix/issues/415) · [#647](https://github.com/D2LE2/norix/issues/647) · [#481](https://github.com/D2LE2/norix/issues/481) · [#483](https://github.com/D2LE2/norix/issues/483) · [#485](https://github.com/D2LE2/norix/issues/485) · [#491](https://github.com/D2LE2/norix/issues/491) · [#738](https://github.com/D2LE2/norix/issues/738) |
| **Pruebas que necesitan servidores, cuentas o personas de verdad** | [#595](https://github.com/D2LE2/norix/issues/595) · [#327](https://github.com/D2LE2/norix/issues/327) · [#420](https://github.com/D2LE2/norix/issues/420) · [#441](https://github.com/D2LE2/norix/issues/441) |
| **Decisiones y cierre** | [#475](https://github.com/D2LE2/norix/issues/475) · [#416](https://github.com/D2LE2/norix/issues/416) · [#740](https://github.com/D2LE2/norix/issues/740) · [#741](https://github.com/D2LE2/norix/issues/741) → [#470](https://github.com/D2LE2/norix/issues/470) |

## Más adelante

| Milestone | Tema | Epic |
|---|---|---|
| [`v1.3.0`](https://github.com/D2LE2/norix/milestone/6) | Micro-VMs | [#383](https://github.com/D2LE2/norix/issues/383) |
| [`v1.4.0`](https://github.com/D2LE2/norix/milestone/7) | Sandboxes rápidos y a escala | [#422](https://github.com/D2LE2/norix/issues/422) |
| [`v1.5.0`](https://github.com/D2LE2/norix/milestone/8) | Agentes en producción | [#478](https://github.com/D2LE2/norix/issues/478) |
| [`v1.6.0`](https://github.com/D2LE2/norix/milestone/9) | Funciones serverless | [#355](https://github.com/D2LE2/norix/issues/355) |
| [`Later`](https://github.com/D2LE2/norix/milestone/10) | Sin versión prevista | |

## Cómo cerrar un issue

1. El PR enlaza el issue con `Fixes #N`.
2. Se cumplen **todas** las casillas de *Objetivo* y *Criterios de aceptación*. Si alguna se descarta, se explica en el PR y se tacha en el issue.
3. El PR dice cómo probarlo y, si cambia el uso, incluye documentación EN y ES y una entrada en `CHANGELOG.md`.
4. Los **epics** se cierran a mano, cuando sus hijos están cerrados o movidos de milestone con un motivo.
5. Si el issue ya está resuelto o su «Estado actual» es falso, comenta con la evidencia (fichero:línea o commit) y ciérralo o corrígelo.
