# Almacenes de variables por ámbito (resumen)

**Estado:** esquema y ADR en [#249](https://github.com/xiron902224/norix/issues/249); CRUD de organización en [#251](https://github.com/xiron902224/norix/issues/251); CRUD de equipo en [#252](https://github.com/xiron902224/norix/issues/252); proyecto y entorno en [#253](https://github.com/xiron902224/norix/issues/253); app privada + refs en [#254](https://github.com/xiron902224/norix/issues/254).

Norix permitirá variables y secretos **compartidos** en varios niveles (organización, equipo, proyecto, entorno) y valores **privados** por aplicación, según la épica [#248](https://github.com/xiron902224/norix/issues/248).

## Ámbitos (`variable_scope_type`)

- **organization** — valores comunes a todo el servidor/plataforma. **CRUD:** Access → Teams → **Variables compartidas de la organización**; RPCs `TeamService.ListOrganizationSharedVariables` / `UpsertOrganizationSharedVariable` / `DeleteOrganizationSharedVariable`.
- **team** — compartidos dentro de un equipo (un almacén por `teams.id`). **CRUD:** Access → Teams → detalle del equipo → **Variables compartidas del equipo**; RPCs `TeamService.ListTeamSharedVariables` / `UpsertTeamSharedVariable` / `DeleteTeamSharedVariable`.
- **project** — compartidos en un proyecto. **CRUD:** Projects → detalle del proyecto → **Variables compartidas del proyecto**; RPCs `ProjectService.ListProjectSharedVariables` / `UpsertProjectSharedVariable` / `DeleteProjectSharedVariable` ([#253](https://github.com/xiron902224/norix/issues/253)).
- **environment** — compartidos en un entorno (`scope_id` = `environments.id`). **CRUD:** misma página con el entorno seleccionado; RPCs `ProjectService.ListEnvironmentSharedVariables` / `UpsertEnvironmentSharedVariable` / `DeleteEnvironmentSharedVariable` ([#253](https://github.com/xiron902224/norix/issues/253)).
- **application** — variables privadas de una app (workload).

## Cifrado y máscara

Cada valor se guarda cifrado con **AES-GCM** usando la misma clave que el resto del plano de control: `NORIX_BUILD_SECRETS_KEY` (véase [ADR-003](../adr/ADR-003-build-secrets.md) y [ADR-007](../adr/ADR-007-scoped-variable-stores.md) en inglés).

En listados y respuestas normales, las entradas marcadas como secreto no muestran el texto claro (`********`), igual que las variables de entorno de una app hoy.

## Orden al resolver (último gana)

Al desplegar, las capas se combinan en este orden: organización → equipo → proyecto → entorno → aplicación → referencias explícitas desde la app a claves compartidas. **Hoy:** organización + equipo en `ResolveWorkloadEnv` al construir el estado deseado del agente; `env_vars` de la app sigue ganando sobre capas compartidas. Las capas proyecto/entorno se guardan con [#253](https://github.com/xiron902224/norix/issues/253); el merge completo es [#250](https://github.com/xiron902224/norix/issues/250).

## Referencias desde una app

La tabla `workload_variable_refs` permite que una aplicación **consuma** una clave concreta de un almacén compartido sin copiarla (opt-in).

## RBAC (organización)

- **owner** / **admin** — listar, crear, actualizar y borrar variables compartidas de la organización.
- **member** — listar claves; configuración en claro; secretos enmascarados.

## RBAC (equipo)

- **owner** / **admin** de la organización — CRUD en cualquier almacén de equipo.
- **owner** / **admin** del equipo — CRUD en ese equipo.
- **member** del equipo (u org **member** sin admin de equipo) — listar; mismas reglas de máscara que organización.

## RBAC (proyecto / entorno)

- **owner** / **admin** — listar, crear, actualizar y borrar variables compartidas de proyecto y entorno.
- **member** — listar claves; configuración en claro; secretos enmascarados.

## Qué falta

- Variables privadas de aplicación + consumir refs compartidas ([#254](https://github.com/xiron902224/norix/issues/254)).
- Merge completo en `ResolveWorkloadEnv` (proyecto/entorno/app/refs) ([#250](https://github.com/xiron902224/norix/issues/250)).
