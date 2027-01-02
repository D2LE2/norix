# Panel

Al iniciar sesión llegas a **Inicio**. El menú de la izquierda cambia según la página: dentro de un proyecto, una app o un servidor, muestra las secciones de ese recurso y un enlace para volver.

| Dónde | Opción | Para qué |
|---|---|---|
| Arriba | **Inicio** | Tus proyectos y nodos, lo que necesita tu atención y los últimos despliegues |
| | **Proyectos** | Tus proyectos. Cada uno tiene una pestaña por entorno y una sola tabla con sus apps, sus bases de datos y sus apps con Compose |
| | **Bases de datos** | PostgreSQL, MySQL, MariaDB y Redis gestionados por Norix |
| | **Dominios** | Nombres, rutas y HTTPS |
| **Infraestructura** | **Nodos** | Tus servidores: conectar un nodo, ver qué ejecuta, vaciarlo y actualizarlo |
| | **Backups** | Copias de la base de datos del propio Norix |
| | **Redes** | A qué puede llegar cada app en internet, y la conexión entre servidores |
| | **Métricas** | Lo que gastan los nodos y las apps en una hora, un día o 7 días, lo que ha fallado y una búsqueda en los registros |
| **Organización** | **Equipo y acceso** | Personas, equipos, SSO y tokens de acceso |
| | **Avisos** | Dónde escribe Norix cuando algo falla |
| **Herramientas** | **Servicios** | Apps ya preparadas: [plantillas](./app-templates.md) |
| | **Vistas previas** | Una copia temporal de la app por cada pull request: [guía](./previews.md) |
| | **Sandboxes** | Entornos temporales: [guía](./sandboxes.md) |
| | **Funciones Wasm** | Programas pequeños en un archivo: [guía](./wasm.md) |

El menú dice en rojo cuántas apps y dominios fallan, y cuántos nodos están conectados.

Tu cuenta está al final del menú, en todas las páginas: tema, idioma, cerrar sesión y la versión del **panel**. La versión de cada agent está en **Nodos**.

Para crear una app o una base de datos, usa el **+** de un proyecto en **Inicio**, **Nuevo recurso** dentro de un proyecto, o el buscador.

**Proyectos**, **Nodos**, **Dominios** y **Bases de datos** muestran 25 filas en cada página, o las que elijas. A partir de seis filas, una caja busca un texto en toda la lista y no solo en la página.

## Lo que está en marcha

Mientras algo tarda, un círculo gira arriba a la derecha en **todas las páginas**, con el número de tareas. Púlsalo para ver cada una, dónde ocurre y qué hace ahora, y pulsa una tarea para abrir su página. Enseña:

- despliegues, y apps que se están borrando;
- un nodo que se vacía, con las apps que quedan, y cada app que pasa a otro nodo;
- copias y restauraciones, de una base de datos, de un volumen y del panel;
- bases de datos y dominios que acabas de crear.

Se pone verde cuando todo termina. Si algo falla se pone rojo, dice por qué, y sigue rojo hasta que abres esa tarea. Se conservan los fallos de las últimas 24 horas.

Las apps con volúmenes y las bases de datos no salen de un nodo cuando lo vacías, porque sus datos están ahí. La tarea dice cuáles son.

Un programa puede leer la misma lista con `GET /api/tasks` y un token de acceso.

## Métricas

Elige **1 hora**, **1 día** o **7 días**. El periodo va en la dirección, así que puedes enviarla a otra persona. Las horas son las de tu navegador.

**Métricas** tiene una tarjeta por nodo, con su procesador y su memoria: lo que usa ahora, y el máximo con su momento. Pasa el puntero por la línea, o usa las flechas del teclado, para leer cada punto: un minuto, un cuarto de hora o una hora. Si el nodo no respondió, la línea tiene un hueco y una frase dice entre qué horas. Un nodo apagado conserva su línea.

- **Apps que más memoria usan** tiene cinco como mucho, también bases de datos y apps de Compose, con el máximo de cada una. Una app de Compose es la suma de sus servicios. **Poca memoria** significa que llegó al 90 % de su límite o más; en una app de Compose, que le pasó a uno de sus servicios en la última hora. Para ver una y subirle la memoria, ábrela: [Lo que gasta](projects-workloads.md#lo-que-gasta).

- **Lo que ha fallado** reúne los últimos despliegues, nodos y copias automáticas que fallaron en 7 días.
- **Buscar en los registros** busca un texto en todas las apps a la vez. Norix guarda las últimas líneas de cada app.

Después de actualizar a esta versión, la página dice desde cuándo hay datos: antes, Norix no los guardaba.

El panel guarda todas las muestras dos horas, y un resumen por cada cuarto de hora, con su media y su máximo real, 7 días. Con 10 nodos y 100 apps son unos 25 MB en PostgreSQL. Para más tiempo, lee `GET /metrics` con Prometheus, o [envía las métricas fuera](log-drains.md).

Desde un programa: `GET /api/metrics?period=hour`, `day` o `week`.

## Dentro de una app

| Sección | Qué tiene |
|---|---|
| **Resumen** | Dirección, siguientes pasos, el nodo de cada réplica y los últimos despliegues. Si el último falló, por qué y cómo corregirlo |
| **Despliegues** | Cada versión, cómo fue y **Volver a esta versión**. En una app de Git, el registro de la construcción |
| **Registro** | Lo que escribe la app, en directo y con buscador |
| **Variables** | Valores privados y enlaces a los compartidos |
| **Dominios** | Los nombres con los que se abre la app |
| **Volúmenes** | Las carpetas que conservan sus archivos, y sus copias |
| **Terminal** | Una terminal dentro del contenedor, si [está activada](./web-shell.md) |
| **Ajustes** | Imagen o repositorio, puerto, réplicas, memoria, nodo, cómo se comprueba que funciona, webhook y cómo eliminar la app |

## Idioma

Cambia entre inglés y español en la página de inicio de sesión o en el menú de usuario. El navegador lo recuerda.

## Conviene saber

- **Ctrl+K** (⌘K en macOS) abre el buscador. Encuentra apps, bases de datos, proyectos, servidores, dominios y páginas, y las secciones de una app: escribe `registros tienda` para ir a los registros de `tienda`. No hace falta poner acentos.
- Lo que borra o sustituye algo siempre pregunta antes.
- No publiques nunca una clave para añadir un nodo en una captura.
- Si los gráficos están vacíos, espera unos 10 segundos a los primeros datos del agent.
