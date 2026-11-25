# Almacenes de variables por ámbito (resumen)

**Estado:** esquema y ADR en [#249](https://github.com/D2LE2/norix/issues/249); CRUD organización [#251](https://github.com/D2LE2/norix/issues/251); equipo [#252](https://github.com/D2LE2/norix/issues/252); proyecto + entorno [#253](https://github.com/D2LE2/norix/issues/253); app privada + refs [#254](https://github.com/D2LE2/norix/issues/254); merge completo [#250](https://github.com/D2LE2/norix/issues/250); stats Overview [#255](https://github.com/D2LE2/norix/issues/255). Guía: [environments-variables.md](./environments-variables.md).

Norix soporta variables/secretos **compartidos** en varios niveles más valores privados por aplicación ([#248](https://github.com/D2LE2/norix/issues/248)).

## Ámbitos

| Scope | Significado |
|-------|-------------|
| **organization** | Defaults del tenant. UI: Teams → variables de organización. |
| **team** | Por equipo. UI: detalle del equipo. |
| **project** / **environment** | Por proyecto / entorno. UI: detalle de proyecto. |
| **application** | Store privado del workload (`WorkloadService` application variable RPCs). El editor UI de `env_vars` sigue siendo la capa final. |
| **refs** | Opt-in en `workload_variable_refs` desde la edición de la app. |

## Merge

Al desplegar: organización → equipo → proyecto → entorno → store de app → refs → `env_vars`. Con `NORIX_ENV_STRICT=1` falla si hay conflicto de valores.

## Overview

`GetSharedVariableUsageStats` alimenta la tarjeta de Overview (solo conteos; sin secretos).
