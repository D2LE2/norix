# Variables por ámbito (resumen)

Cómo guarda y combina Norix las variables compartidas. Para usarlas, lee [Entornos y variables](./environments-variables.md). Diseño: [ADR-007](../../adr/ADR-007-scoped-variable-stores.md).

Norix tiene variables y secretos **compartidos** en varios niveles (organización, equipo, proyecto y entorno), además de los privados de cada aplicación ([#248](https://github.com/D2LE2/norix/issues/248)).

## Ámbitos (`variable_scope_type`)

| Ámbito | Significado |
|-------|---------|
| **organization** | Valores para toda la organización. **Dónde:** Equipo y acceso → **Variables compartidas de la organización**; llamadas de `TeamService`. |
| **team** | Compartidas en un equipo. **Dónde:** detalle del equipo → **Variables compartidas del equipo**; llamadas de `TeamService`. |
| **project** | Compartidas en un proyecto. **Dónde:** proyecto → **Variables compartidas**; llamadas de `ProjectService`. |
| **environment** | Compartidas en un entorno del proyecto. **Dónde:** la misma página, con el entorno elegido; llamadas de `ProjectService`. |
| **application** | Privadas de una aplicación. **Dónde:** `WorkloadService.List/Upsert/DeleteApplicationSharedVariable`. El editor del panel usa `workloads.env_vars`, que se aplica al final. |
| **refs** | Enlaces voluntarios a una variable compartida (`workload_variable_refs`). **Dónde:** configuración de la aplicación; llamadas de `WorkloadService`. |

## Cifrado

Cada valor se guarda con **AES-GCM** y la clave `NORIX_BUILD_SECRETS_KEY` ([ADR-003](../../adr/ADR-003-build-secrets.md)).

Las listas nunca devuelven el valor real de una entrada `is_secret`: muestran `********`.

## Orden

`ResolveWorkloadEnv` combina: organización → equipo → proyecto → entorno → aplicación → refs → `env_vars`. El último gana. Con `NORIX_ENV_STRICT=1`, dos valores distintos para la misma clave son un error.

## Resumen del panel

`TeamService.GetSharedVariableUsageStats` alimenta la tarjeta **Variables compartidas** de la página Resumen. Solo cuenta; no muestra valores.
