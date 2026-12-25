# Proyectos y aplicaciones

## Proyectos

Un **proyecto** agrupa las aplicaciones relacionadas de tu organización.

1. Abre **Proyectos**
2. Crea un proyecto (solo necesita un nombre)
3. Ábrelo para gestionar sus aplicaciones

### Entornos (#223)

El orden es: **Proyecto → Entorno → Aplicación**.

Cada proyecto tiene al menos un **entorno** (`production` por defecto). Sirven para separar producción, pruebas o demos sin duplicar el proyecto.

- **Cambiar**: las pestañas del proyecto filtran las aplicaciones por entorno.
- **Nueva aplicación**: se crea en el entorno elegido.
- **Añadir entorno**: solo pide un nombre; Norix crea un identificador único en el proyecto.
- **Eliminar**: solo cuando no tiene aplicaciones, y nunca `production`.

Cada entorno tiene sus [variables compartidas](./environments-variables.md) y cada aplicación, las suyas privadas.

## Aplicaciones (workloads)

Una **aplicación** (*workload*) es lo que se despliega: una imagen, una imagen construida desde Git, un servicio de Compose u otro runtime.

Campos habituales:

- nombre
- imagen
- variables de entorno
- memoria máxima de cada réplica, en MB (512 por defecto, 64 como mínimo); un cambio se aplica en el siguiente despliegue
- servidor: **Automático** reparte las réplicas; un servidor elegido las recibe todas mientras esté online y tenga sitio, y si no, van a otro. Vuelven a él en el siguiente despliegue, no antes
- puertos

Con varias réplicas, la página de la aplicación muestra el servidor, el estado y la dirección de cada una.

Desde la aplicación puedes desplegar, ver logs, asignar dominios, construir desde Git, abrir **Despliegues** para volver a una versión anterior ([guía](./releases-rollback.md)) y elegir la **estrategia de actualización** en **Configuración** ([guía](./rolling-updates.md)).

### Variables de entorno

1. **Crear**: proyecto → **Nuevo recurso** (imagen o Git) → **Environment variables** → **Add** → clave y valor.
2. **Ver**: aplicación → **General** muestra las claves con el valor `********`, nunca el real.
3. **Editar**: aplicación → **Variables de entorno** → cambia el valor, o deja `********` para conservarlo → **Save changes**. Para borrar una clave, quita su fila.

Los valores se guardan cifrados. Para la API, `********` significa «sin cambios».

- **Import .env** añade las claves de un fichero al editor. Después, guarda.
- **Reveal** (solo owner o admin) muestra los valores reales en el editor y lo anota en la auditoría como `workload.env_revealed`. Pide confirmación.

## Consejos

- Haz cambios pequeños en las variables, y no guardes secretos en Git.
- Las variables están **cifradas en la base de datos** (AES-GCM, `NORIX_BUILD_SECRETS_KEY`). El agent recibe el valor real al crear el contenedor. Para cambiar la clave, consulta [Operaciones S7](../../runbooks/S7_OPERATIONS.es.md).
- Antes de quitar un nodo, usa **Drain** para mover sus aplicaciones. Las que tienen [volúmenes persistentes](./volumes.md) se quedan: drain solo avisa.
- Al borrar una aplicación, sigue en la lista hasta que su servidor confirma que el contenedor ya no existe: consulta [Desplegar](./deploying.md#delete).
