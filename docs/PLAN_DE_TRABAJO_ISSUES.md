# Plan de trabajo: orden para resolver y cerrar issues

**Fecha:** 2026-12-27

Este documento dice **en qué orden** resolver los issues. El estado vivo está en [GitHub](https://github.com/D2LE2/norix/issues). Aquí solo aparecen issues abiertos; lo ya resuelto está en [`CHANGELOG.md`](../CHANGELOG.md). Si el orden cambia, actualiza este fichero en el mismo PR que cierra el issue.

## Cómo se decide el orden

1. **Lo que desbloquea va primero.** No se empieza un issue bloqueado.
2. **P0 antes que P1:** seguridad, pérdida de datos y documentación honesta.
3. **Las pruebas antes que los cambios grandes.**
4. **En serie si tocan los mismos ficheros.** Por ejemplo, #371 y #342 tocan `agent/src/microvm.rs`.

## Ahora: `v1.0.0`, estable y segura

| Orden | Issues | Notas |
|---|---|---|
| 1. Panel | [#676](https://github.com/D2LE2/norix/issues/676) | De npm y Node a Bun |
| 2. Seguridad | [#677](https://github.com/D2LE2/norix/issues/677) → [#648](https://github.com/D2LE2/norix/issues/648) → [#371](https://github.com/D2LE2/norix/issues/371) → [#388](https://github.com/D2LE2/norix/issues/388) | |
| 3. Dependencias y webhooks antiguos | [#678](https://github.com/D2LE2/norix/issues/678) | La revisión de seguridad es su última parte |
| 4. Estabilidad | [#480](https://github.com/D2LE2/norix/issues/480) · [#341](https://github.com/D2LE2/norix/issues/341) · [#384](https://github.com/D2LE2/norix/issues/384) | |
| 5. Funciones | [#658](https://github.com/D2LE2/norix/issues/658) · [#484](https://github.com/D2LE2/norix/issues/484) · [#482](https://github.com/D2LE2/norix/issues/482) · [#327](https://github.com/D2LE2/norix/issues/327) | Las pantallas nuevas necesitan un diseño aprobado |
| 6. Prueba de carga | [#679](https://github.com/D2LE2/norix/issues/679) | Después de las funciones |
| 7. Versión | [#595](https://github.com/D2LE2/norix/issues/595) → [#470](https://github.com/D2LE2/norix/issues/470) | Servidores reales y checklist final |

## Más adelante

| Milestone | Tema | Epic |
|---|---|---|
| [`v1.1.0`](https://github.com/D2LE2/norix/milestone/4) | Sandboxes para agentes de IA en los nodos, aislados con gVisor (beta) | |
| [`v1.2.0`](https://github.com/D2LE2/norix/milestone/5) | Equipos, integraciones y Terraform | [#333](https://github.com/D2LE2/norix/issues/333) |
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
