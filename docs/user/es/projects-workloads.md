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

### Lista y mapa

Debajo de los entornos, elige **Lista** o **Mapa**. El mapa une los dominios, las apps y las bases de datos del entorno, con el estado de cada uno, y cada caja lleva a su página. En un teléfono, cada app es una cadena con su dominio encima y su base de datos debajo.

- Una línea une una app y una base de datos cuando la app guarda la dirección de la base de datos en una variable, también en una compartida. Norix compara el nombre completo del servidor. Los valores nunca salen del panel.
- Una línea roja discontinua es un dominio que no abre, y su caja dice por qué.
- Una base de datos que no usa ninguna app lo dice. Las apps de Compose y las tareas programadas también salen, sin líneas a una base de datos.
- El mapa solo enseña. Para unir una app y una base de datos, usa [Conectar a una app](databases.md#conectar-una-app).

Desde un programa: `GET /api/projects/<id>/connections` devuelve los pares de identificadores.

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

### Lo que gasta

El resumen de una app y de una base de datos tiene **Consumo**: el procesador, como parte de su servidor, y la memoria, durante la última hora. Pon el puntero sobre un gráfico, o usa las flechas del teclado, para ver cada minuto. Los mismos números están en una tabla.

- Con varias réplicas se ve la que más gasta.
- La memoria es la de `docker stats`: no cuentan los archivos que el sistema puede soltar.
- Un minuto sin datos es un hueco en la línea, y no un cero. Una app parada o dormida no tiene gráfico.
- Con el 90 % de su memoria o más, la página dice **Le queda poca memoria**. Un propietario o un administrador puede pulsar **Subir la memoria**: la app se despliega con el límite nuevo. La ventana dice cuánta memoria del servidor queda sin reservar.
- Lo que no tiene límite, como una [base de datos](databases.md#su-memoria) hasta que le pones uno, se compara con la memoria de su servidor y no tiene aviso.

Los datos llegan un minuto después de que la app arranque, más o menos, y se guardan dos horas. Si la página dice que un servidor todavía no los envía, [actualiza su agente](nodes-agents.md#actualizar-los-agents). Una app de Compose enseña [la suma de sus servicios, y cada uno](compose-stacks.md#lo-que-gasta).

Desde un programa, con un token: `GET /api/apps/<id>/usage`, `GET /api/databases/<id>/usage` y `GET /api/compose/<id>/usage`. La memoria va en bytes.

## Consejos

- Haz cambios pequeños en las variables, y no guardes secretos en Git.
- Las variables están **cifradas en la base de datos** (AES-GCM, `NORIX_BUILD_SECRETS_KEY`). El agent recibe el valor real al crear el contenedor. Para cambiar la clave, consulta [Operaciones S7](../../runbooks/S7_OPERATIONS.es.md).
- Antes de quitar un nodo, usa **Vaciar** para mover sus apps. Las que tienen [volúmenes persistentes](./volumes.md) se quedan: al vaciar, Norix solo avisa.
- Al borrar una app, sigue en la lista hasta que su servidor confirma que el contenedor ya no existe: consulta [Desplegar](./deploying.md#delete).
