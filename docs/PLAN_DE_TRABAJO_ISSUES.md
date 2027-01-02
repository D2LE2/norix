# Plan de trabajo: orden para resolver y cerrar issues

**Fecha:** 2027-01-01

Este documento dice **en qué orden** resolver los issues. El estado vivo está en [GitHub](https://github.com/D2LE2/norix/issues). Aquí solo aparecen issues abiertos; lo ya resuelto está en [`CHANGELOG.md`](../CHANGELOG.md). Si el orden cambia, actualiza este fichero en el mismo PR que cierra el issue.

## Cómo se decide el orden

1. **Lo que desbloquea va primero.** No se empieza un issue bloqueado.
2. **P0 antes que P1:** seguridad, pérdida de datos y documentación honesta.
3. **Las pruebas antes que los cambios grandes.**
4. **En serie si tocan los mismos ficheros.**

## Ahora: `v1.0.0`

Desde el 2026-12-30, todo lo que estaba previsto para la 1.1.0 y la 1.2.0 es parte de la 1.0.0, y desde el 2026-12-31, también lo de la 1.3.0 y la 1.4.0: micro-VM, copias, plantillas y escala. Desde el 2027-01-02 lo son también los agentes en producción ([#478](https://github.com/D2LE2/norix/issues/478)), que eran la 1.5.0. Lo que queda abierto en el milestone es de tres clases:

| Qué falta | Issues |
|---|---|
| **Pruebas que necesitan servidores, cuentas o personas de verdad** | [#595](https://github.com/D2LE2/norix/issues/595) · [#327](https://github.com/D2LE2/norix/issues/327) · [#420](https://github.com/D2LE2/norix/issues/420) · [#441](https://github.com/D2LE2/norix/issues/441) · [#481](https://github.com/D2LE2/norix/issues/481) · [#483](https://github.com/D2LE2/norix/issues/483) · [#485](https://github.com/D2LE2/norix/issues/485) · [#491](https://github.com/D2LE2/norix/issues/491) · [#647](https://github.com/D2LE2/norix/issues/647) · [#738](https://github.com/D2LE2/norix/issues/738) · [#476](https://github.com/D2LE2/norix/issues/476) |
| **Páginas de los agentes, que esperan a su diseño** | [#438](https://github.com/D2LE2/norix/issues/438) · [#439](https://github.com/D2LE2/norix/issues/439) · [#440](https://github.com/D2LE2/norix/issues/440) · [#487](https://github.com/D2LE2/norix/issues/487) · [#488](https://github.com/D2LE2/norix/issues/488) · [#489](https://github.com/D2LE2/norix/issues/489) · [#490](https://github.com/D2LE2/norix/issues/490) · [#492](https://github.com/D2LE2/norix/issues/492) · [#493](https://github.com/D2LE2/norix/issues/493) · [#494](https://github.com/D2LE2/norix/issues/494) · [#495](https://github.com/D2LE2/norix/issues/495) |
| **Decisiones y cierre** | [#416](https://github.com/D2LE2/norix/issues/416) · [#740](https://github.com/D2LE2/norix/issues/740) · [#741](https://github.com/D2LE2/norix/issues/741) → [#470](https://github.com/D2LE2/norix/issues/470) |

## Más adelante

| Milestone | Tema | Epic |
|---|---|---|
| [`Later`](https://github.com/D2LE2/norix/milestone/10) | Sin versión prevista | |

## Cómo cerrar un issue

1. El PR enlaza el issue con `Fixes #N`.
2. Se cumplen **todas** las casillas de *Objetivo* y *Criterios de aceptación*. Si alguna se descarta, se explica en el PR y se tacha en el issue.
3. El PR dice cómo probarlo y, si cambia el uso, incluye documentación EN y ES y una entrada en `CHANGELOG.md`.
4. Los **epics** se cierran a mano, cuando sus hijos están cerrados o movidos de milestone con un motivo.
5. Si el issue ya está resuelto o su «Estado actual» es falso, comenta con la evidencia (fichero:línea o commit) y ciérralo o corrígelo.
