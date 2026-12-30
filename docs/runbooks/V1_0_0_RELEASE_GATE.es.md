# Checklist de la v1.0.0

🇬🇧 [English](./V1_0_0_RELEASE_GATE.md)

Lo que tiene que cumplirse antes de que exista el tag `v1.0.0` (#470). Una fila está `lista` solo con un enlace que cualquiera pueda abrir. El tag necesita todas las filas `listas`, o un motivo escrito para dejar una para después.

**Última revisión:** 2026-12-30, sobre `main` en `416fb85` ([#765](https://github.com/D2LE2/norix/pull/765)). «CI» es [su ejecución con ese commit](https://github.com/D2LE2/norix/actions/runs/52745977307): los 22 jobs pasaron.

## Confianza y seguridad (etapa 0)

| Criterio | Evidencia | Estado |
|---|---|---|
| Ningún issue abierto con la etiqueta `stage/0` | [Búsqueda](https://github.com/D2LE2/norix/issues?q=is%3Aopen+label%3Astage%2F0): 0 | lista |
| Análisis de vulnerabilidades sin resultados altos ni críticos | [CI](https://github.com/D2LE2/norix/actions/runs/52745977307), job *Security vulnerability scans* | lista |
| Revisión de seguridad de todo lo que cambió desde la rc.1 | [#678](https://github.com/D2LE2/norix/issues/678): no queda nada crítico ni alto abierto. Los webhooks antiguos ya no están y las dependencias están al día | lista |
| El [checklist de seguridad](./STAGE0_RC1_CHECKLIST.es.md) pasa con el commit del tag | Última vez: 2026-12-29, con `79432f5`, todo `pasa`. Después cambió código de `main`: las escrituras de la red, los dominios y los despliegues en la base de datos ([#744](https://github.com/D2LE2/norix/pull/744)), y el estilo del panel ([#733](https://github.com/D2LE2/norix/issues/733)). El agent, la CLI y los instaladores, no. Repítelo con el commit final | **pendiente** |
| Cada función tiene una etiqueta honesta | [Tabla de madurez](../../VISION.md#3-honest-status-feature-maturity), [#354](https://github.com/D2LE2/norix/issues/354) | lista |

Nadie de fuera del proyecto ha revisado la seguridad. El README lo dice.

## Funciona con varios servidores y después de actualizar (etapa 2)

| Criterio | Evidencia | Estado |
|---|---|---|
| Tres nodos en CI: desplegar, vaciar uno, matar el agent de otro | [CI](https://github.com/D2LE2/norix/actions/runs/52745977307), job *Multi-node E2E*, [`test/multinode/smoke.sh`](../../test/multinode/smoke.sh), [#312](https://github.com/D2LE2/norix/issues/312) | lista |
| Actualizar desde la última versión publicada | [CI](https://github.com/D2LE2/norix/actions/runs/52745977307), job *Upgrade smoke*, [`ci-upgrade-smoke.sh`](../../scripts/ci-upgrade-smoke.sh), [#313](https://github.com/D2LE2/norix/issues/313). Busca solo la última release. Actualiza un panel, no los tres nodos: eso está en [#595](https://github.com/D2LE2/norix/issues/595) | lista |
| Cifras publicadas de memoria y límites | [Consumo](../user/es/footprint.md) y [límites](../user/es/scale-limits.md) | lista |
| Carga: 32 nodos y 100 apps durante una hora | [#679](https://github.com/D2LE2/norix/issues/679): 0 errores, y la memoria del panel no crece. Los nodos son simulados | lista |
| Fallos provocados y todas las plantillas | [Prueba nocturna del 2026-12-30](https://github.com/D2LE2/norix/actions/runs/52754288174), con `416fb85`. Repítela con el commit del tag | lista |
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
| Funciones serverless | Quedan para la v1.6.0: [#355](https://github.com/D2LE2/norix/issues/355). La tabla de madurez dice *Planned* | para después |

**Experimental en la 1.0.0:** sandboxes, Wasm, micro-VM (Cloud Hypervisor y Firecracker) y los SDK. Pueden cambiar sin una 2.0.

## Decisiones de quien mantiene el proyecto

| Decisión | Estado |
|---|---|
| Comprobaciones obligatorias en `main` | Sí, el 2026-12-29. **Pendiente:** las tiene que activar la cuenta que administra el repositorio. Hoy GitHub no exige ninguna |
| Webhooks de antes de la rc.1 | Resuelto en [#678](https://github.com/D2LE2/norix/issues/678): dejan de funcionar en la 1.0.0. [Qué hacer antes de actualizar](../UPGRADE.es.md#a-la-100) |
| Publicar la 1.0.0 | **Pendiente** |

Las comprobaciones que hay que exigir, en *Settings → Branches* o *Rules*. Son las que se ejecutaron en cada uno de cinco pull requests recientes a `main` ([#751](https://github.com/D2LE2/norix/pull/751), [#752](https://github.com/D2LE2/norix/pull/752), [#754](https://github.com/D2LE2/norix/pull/754), [#760](https://github.com/D2LE2/norix/pull/760) y [#765](https://github.com/D2LE2/norix/pull/765)). Copia cada línea tal cual: `Managed databases smoke (#511,` no tiene final porque su nombre en `ci.yml` lleva un ` #`, que empieza un comentario.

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
Managed databases smoke (#511,
Micro-VM rootfs + smoke (#46)
Multi-node E2E (#37)
Patroni failover (#52)
PostgreSQL migrations and RLS
Railpack example builds (#18)
Screenshots of every page (#601)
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
