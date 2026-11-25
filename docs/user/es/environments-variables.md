# Entornos y variables compartidas

Norix combina **entornos de proyecto** con **variables compartidas jerárquicas** para que cada app reciba un env predecible al desplegar ([epic #248](https://github.com/D2LE2/norix/issues/248), [ADR-007](../../adr/ADR-007-scoped-variable-stores.md)).

## Entornos

Cada proyecto tiene uno o más **entornos** (por ejemplo `production`, `staging`). Cada workload pertenece a un entorno. Usa las pestañas de entorno en la página del proyecto; las claves de scope environment y las listas de apps siguen el entorno seleccionado.

Ver también: [primeros pasos](./getting-started.md), [almacenes de variables](./variable-stores.md).

## Ámbitos (scopes)

| Capa | Dónde se edita | Alcance |
|------|----------------|---------|
| Organización | Acceso → Teams → variables de organización | Todo el tenant |
| Equipo | Detalle del equipo → variables del equipo | Ese equipo |
| Proyecto | Proyecto → variables del proyecto | Ese proyecto |
| Entorno | Proyecto → env seleccionado → variables del entorno | Solo ese env |
| Privado de app | Edición de app → editor de env (`env_vars`) y store de aplicación | Un workload |
| Referencias | Edición de app → **Shared variable refs** | Opt-in a claves superiores |

## Orden de merge (gana la capa posterior)

Al construir el estado deseado del agente (`ResolveWorkloadEnv`):

1. organización  
2. equipo  
3. proyecto  
4. entorno  
5. store privado de aplicación  
6. `workload_variable_refs` (el alias opcional es el nombre de env)  
7. `env_vars` del workload (editor privado de la UI)

Con `NORIX_ENV_STRICT=1` en el control plane, la resolución **falla** si la misma clave aparece en dos capas con valores distintos (mismo valor está permitido).

## Secretos

- `is_secret` se cifra con AES-GCM (`NORIX_BUILD_SECRETS_KEY`).
- List/Get devuelven `********`; Reveal es owner/admin y queda auditado.
- Las refs no copian el secreto a la fila de la app: apuntan a la entrada del store.

## Overview de uso

Overview muestra agregados (claves por scope, refs, apps con refs, top keys, no usadas) **sin** valores secretos.

## Notas de amenaza (operadores)

- Trata `NORIX_BUILD_SECRETS_KEY` como clave KMS.
- Prefiere refs compartidas a duplicar secretos en cada app.
- Los members listan claves; solo mutators escriben; el reveal queda en auditoría.
- No pongas secretos en repos compose si un store o ref basta.

## Relacionado

- English: [../environments-variables.md](../environments-variables.md)
- ADR: [ADR-007](../../adr/ADR-007-scoped-variable-stores.md)
- Notas cortas: [variable-stores.md](./variable-stores.md)
