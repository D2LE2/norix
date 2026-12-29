# Entornos y variables compartidas

Norix combina **entornos de proyecto** con **variables compartidas jerárquicas** para que cada app reciba un env predecible al desplegar ([epic #248](https://github.com/D2LE2/norix/issues/248), [ADR-007](../../adr/ADR-007-scoped-variable-stores.md)).

## Entornos

Cada proyecto tiene uno o más **entornos** (por ejemplo `production`, `staging`). Cada app pertenece a un entorno. La página del proyecto tiene una pestaña por entorno.

Cada entorno tiene sus propios nombres, bases de datos y red privada ([#616](https://github.com/D2LE2/norix/issues/616)):

- `web` puede estar en Producción y en Staging a la vez.
- Una app llega por su nombre solo a las bases de datos de su entorno. Los nombres internos son `<app>.<proyecto>.norix.internal` en Producción y `<app>.<entorno>.<proyecto>.norix.internal` en los demás.
- Un puerto que una app publica en su servidor sigue abierto para todo lo que llegue a ese servidor. Para limitar a dónde se conecta una app, mira [Redes](./network.md).
- Las [apps con Compose](./compose-stacks.md) también son de un entorno. Las de antes de 1.0.0 están en Producción. Actualiza los agents: uno viejo pone una app con Compose nueva en la red de Producción.

**Los entornos creados antes de esta versión** siguen compartiendo la red de Producción, para que nada deje de funcionar al actualizar. Sus bases de datos están ahora en Producción. Dos entornos que comparten red no pueden tener una app con el mismo nombre. Para separar uno, crea un entorno nuevo y lleva allí sus apps. También hay que actualizar el agente de cada nodo.

### Copiar una app a otro entorno

En la app, abre el menú junto a **Desplegar** y pulsa **Duplicar en otro entorno**. Elige el entorno y el nombre.

- Copia la imagen o el repositorio, el puerto, la memoria, las réplicas, la comprobación de salud, el límite de internet y los volúmenes, que quedan vacíos.
- No copia dominios, datos ni variables compartidas. La copia usa las variables compartidas de su propio entorno.
- La ventana enseña las variables que se copian con su valor. Desmarca las que deben ser distintas, como `DATABASE_URL`.
- La copia queda parada hasta que la despliegues, para que antes revises sus variables.

Para borrar un entorno vacío, abre **Zona de peligro** en el proyecto; `production` se queda siempre.

Ver también: [primeros pasos](./getting-started.md), [almacenes de variables](./variable-stores.md).

## Ámbitos (scopes)

| Capa | Dónde se edita | Alcance |
|------|----------------|---------|
| Organización | Acceso → Teams → variables de organización | Todo el tenant |
| Equipo | Detalle del equipo → variables del equipo | Ese equipo |
| Proyecto | Proyecto → **Variables compartidas**, para *todas las apps del proyecto* | Ese proyecto |
| Entorno | Proyecto → **Variables compartidas**, para *las apps de* ese entorno | Solo ese env |
| Privado de app | Edición de app → editor de env (`env_vars`) y store de app | Una app |
| Referencias | Edición de app → **Shared variable refs** | Opt-in a claves superiores |

## Orden de merge (gana la capa posterior)

Al construir el estado deseado del agente (`ResolveWorkloadEnv`):

1. organización  
2. equipo  
3. proyecto  
4. entorno  
5. store privado de app  
6. `workload_variable_refs` (el alias opcional es el nombre de env)  
7. `env_vars` de la app (editor privado de la UI)

Una app recibe siempre los niveles 1 a 5. Una referencia (6) solo hace falta para darle otro nombre a una variable o para que gane. Solo puede apuntar a la organización, el equipo, el proyecto o el entorno de la app.

Con `NORIX_ENV_STRICT=1`, el panel **rechaza el despliegue** si la misma clave aparece en dos niveles con valores distintos (el mismo valor está permitido).

Si una variable no se puede usar (un conflicto en modo estricto, o un valor guardado con otra `NORIX_BUILD_SECRETS_KEY`), solo espera esa app. Su página dice qué variable es, sus contenedores siguen en marcha y las demás apps del nodo no se ven afectadas.

**Volver a esta versión** recupera las variables de esa versión como variables privadas de la app, así que desde entonces ganan a las compartidas.

## Secretos

- `is_secret` se cifra con AES-GCM (`NORIX_BUILD_SECRETS_KEY`).
- List/Get devuelven `********`; Reveal es owner/admin y queda auditado.
- Las refs no copian el secreto a la fila de la app: apuntan a la entrada del store.

## Uso

Equipo y acceso → **Variables compartidas** muestra agregados (claves por scope, refs, apps con refs, top keys, no usadas) **sin** valores secretos.

## Notas de amenaza (operadores)

- Trata `NORIX_BUILD_SECRETS_KEY` como clave KMS.
- Prefiere refs compartidas a duplicar secretos en cada app.
- Los members listan claves; solo mutators escriben; el reveal queda en auditoría.
- No pongas secretos en repos compose si un store o ref basta.

## Relacionado

- English: [../environments-variables.md](../environments-variables.md)
- ADR: [ADR-007](../../adr/ADR-007-scoped-variable-stores.md)
- Notas cortas: [variable-stores.md](./variable-stores.md)
