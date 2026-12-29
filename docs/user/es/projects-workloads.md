# Proyectos y apps

## Proyectos

Un **proyecto** agrupa las apps relacionadas de tu organización.

1. Abre **Proyectos**
2. Crea un proyecto (solo necesita un nombre)
3. Ábrelo para gestionar sus apps

### Entornos (#223)

El orden es: **Proyecto → Entorno → App**.

Cada proyecto tiene al menos un **entorno** (`production` por defecto). Sirven para separar producción, pruebas o demos sin duplicar el proyecto.

- **Cambiar**: las pestañas del proyecto filtran las apps por entorno.
- **Nueva app**: se crea en el entorno elegido.
- **Añadir entorno**: solo pide un nombre; Norix crea un identificador único en el proyecto.
- **Eliminar**: solo cuando no tiene apps, y nunca `production`.

Cada entorno tiene sus [variables compartidas](./environments-variables.md) y cada app, las suyas privadas.

## Apps (apps)

Una **app** (*app*) es lo que se despliega: una imagen, una imagen construida desde Git, un servicio de Compose u otro runtime.

Campos habituales:

- nombre
- imagen
- variables de entorno
- memoria máxima de cada réplica, en MB (512 por defecto, 64 como mínimo); un cambio se aplica en el siguiente despliegue
- servidor: **Automático** reparte las réplicas; un servidor elegido las recibe todas mientras esté conectado y tenga sitio, y si no, van a otro. Vuelven a él en el siguiente despliegue, no antes
- puertos

El **Resumen** de una app dice dónde se abre, qué hacer después, en qué nodo está cada réplica y cómo fueron los últimos despliegues. Si un despliegue falla, dice por qué y puedes corregir la imagen ahí mismo.

Cada cosa tiene su página: **Despliegues** para volver a una versión anterior ([guía](./releases-rollback.md)), **Registro** para lo que escribe la app, **Variables**, **Dominios**, **Volúmenes** y **Ajustes**. Cómo se cambia a una versión nueva está en **Ajustes** → **Más opciones** ([guía](./rolling-updates.md)).

**Guardar y desplegar** aplica el cambio ahora. **Guardar los cambios** lo deja para el siguiente despliegue.

### Variables de entorno

1. **Crear**: proyecto → **Nuevo recurso** (imagen o Git) → **Más opciones** → **Variables de entorno** → **Añadir** → clave y valor → **Desplegar**.
2. **Editar**: app → **Variables** → cambia el valor, o deja `********` para conservarlo → **Guardar y desplegar**. Para borrar una clave, quita su fila.

Los valores se guardan cifrados. Para la API, `********` significa «sin cambios».

- **Importar .env** añade las claves de un fichero al editor. Después, guarda.
- **Mostrar los valores** (solo owner o admin) muestra los valores reales en el editor y lo anota en la auditoría como `workload.env_revealed`. Pide confirmación.

## Consejos

- Haz cambios pequeños en las variables, y no guardes secretos en Git.
- Las variables están **cifradas en la base de datos** (AES-GCM, `NORIX_BUILD_SECRETS_KEY`). El agent recibe el valor real al crear el contenedor. Para cambiar la clave, consulta [Operaciones S7](../../runbooks/S7_OPERATIONS.es.md).
- Antes de quitar un nodo, usa **Vaciar** para mover sus apps. Las que tienen [volúmenes persistentes](./volumes.md) se quedan: al vaciar, Norix solo avisa.
- Al borrar una app, sigue en la lista hasta que su servidor confirma que el contenedor ya no existe: consulta [Desplegar](./deploying.md#delete).
