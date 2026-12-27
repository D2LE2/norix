# Checklist de la v1.0.0

🇬🇧 [English](./V1_0_0_RELEASE_GATE.md)

Lo que tiene que cumplirse antes de que exista el tag `v1.0.0` (#470). Una fila está `lista` solo con un enlace que cualquiera pueda abrir. El tag necesita todas las filas `listas`, o un motivo escrito para dejar una para después.

**Última revisión:** 2026-12-27, sobre `main` después de [#673](https://github.com/D2LE2/norix/pull/673).

## Confianza y seguridad (etapa 0)

| Criterio | Evidencia | Estado |
|---|---|---|
| Ningún issue abierto con la etiqueta `stage/0` | [Búsqueda](https://github.com/D2LE2/norix/issues?q=is%3Aopen+label%3Astage%2F0): 0 | lista |
| Análisis de vulnerabilidades sin resultados altos ni críticos | Job de CI *Security vulnerability scans*, en cada cambio | lista |
| El [checklist de seguridad](./STAGE0_RC1_CHECKLIST.es.md) pasa con el commit del tag | Última vez: 2026-12-25, para la rc.1. Después han cambiado el inicio de sesión, los tokens y los límites de red | **pendiente** |
| Cada función tiene una etiqueta honesta | [Tabla de madurez](../../VISION.md#3-honest-status-feature-maturity), [#354](https://github.com/D2LE2/norix/issues/354) | lista |

Nadie de fuera del proyecto ha revisado la seguridad. El README lo dice.

## Funciona con varios servidores y después de actualizar (etapa 2)

| Criterio | Evidencia | Estado |
|---|---|---|
| Tres nodos en CI: desplegar, vaciar uno, matar el agent de otro | Job de CI *Multi-node E2E*, [`test/multinode/smoke.sh`](../../test/multinode/smoke.sh), [#312](https://github.com/D2LE2/norix/issues/312) | lista |
| Actualizar desde la última versión publicada | Job de CI *Upgrade smoke*, [`ci-upgrade-smoke.sh`](../../scripts/ci-upgrade-smoke.sh), [#313](https://github.com/D2LE2/norix/issues/313). Busca solo la última release. Actualiza un panel, no los tres nodos: eso está en [#595](https://github.com/D2LE2/norix/issues/595) | lista |
| Cifras publicadas de memoria y límites | [Consumo](../user/es/footprint.md) y [límites](../user/es/scale-limits.md) | lista |
| Fallos provocados y todas las plantillas | [Prueba nocturna del 2026-12-27](https://github.com/D2LE2/norix/actions/runs/52104349757). Repítela con el commit del tag | lista |
| Las mismas pruebas en servidores reales | [#595](https://github.com/D2LE2/norix/issues/595) | **pendiente** |
| El [recorrido](../user/es/walkthrough.md) desde un servidor vacío | Última vez con la rc.1 ([#318](https://github.com/D2LE2/norix/issues/318)). Repítelo con esta versión | **pendiente** |

## El producto

| Criterio | Evidencia | Estado |
|---|---|---|
| Panel nuevo | [#602](https://github.com/D2LE2/norix/issues/602) | ver el issue |
| Un solo camino para crear cualquier cosa | [#321](https://github.com/D2LE2/norix/issues/321) | ver el issue |
| Funciones principales | [#343](https://github.com/D2LE2/norix/issues/343) | lista |
| Funciones serverless | Quedan para la v1.1.0: [#355](https://github.com/D2LE2/norix/issues/355). La tabla de madurez dice *Planned* | para después |

**Experimental en la 1.0.0:** sandboxes, Wasm, micro-VM (Cloud Hypervisor y Firecracker) y los SDK. Pueden cambiar sin una 2.0.

## Decisiones de quien mantiene el proyecto

| Decisión | Por qué |
|---|---|
| Comprobaciones obligatorias en `main` | Hoy GitHub no exige ninguna. #470 pide las de varios nodos y de actualización |
| Los webhooks de antes de la rc.1 dejan de funcionar en la v1.1.0 | Lo dice la [guía](../user/es/deploying.md), pero la 1.0.0 promete no romper nada hasta la 2.0. Hay que quitarlos ahora, mantenerlos o anunciar la excepción en las notas |

## Pasos

1. Congela `main`: solo entran arreglos de esta lista.
2. Haz [#595](https://github.com/D2LE2/norix/issues/595) y el checklist de seguridad con el commit que se va a publicar. Corrige y repite hasta que todo pase.
3. En el PR de la versión: escribe la fecha en `CHANGELOG.md`, completa esta página y espera a que toda la CI esté en verde.
4. Mézclalo y crea el tag sobre el commit de la mezcla **justo después**: desde la mezcla, los comandos del README apuntan a `v1.0.0`.

   ```bash
   git fetch origin main && git tag -a v1.0.0 -m "Release v1.0.0" <commit de la mezcla> && git push origin v1.0.0
   ```

5. El [workflow de la release](../../.github/workflows/release.yml) construye, firma y publica. Comprueba que la release no es una versión previa, que tiene los mismos 20 archivos que la rc.1 y que una [firma es válida](../../README.es.md#verificar-binarios-del-release-bajar--verificar--ejecutar).
6. Instálala en un servidor vacío con el comando del README, despliega una app, bórrala, y actualiza una rc.1 a esta versión.
7. Publica la web: `gh workflow run pages.yml --ref main`.
8. Cierra #595, #470 y el milestone.

Si el paso 5 falla antes de publicar nada, ejecútalo otra vez con `gh run rerun <run> --failed`. Si hay que cambiar el código, para: un tag no se mueve. Si una versión publicada está mal, no muevas su tag: publica la 1.0.1.
