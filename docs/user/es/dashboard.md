# Panel

Al iniciar sesión llegas a **Inicio**. El menú de la izquierda cambia según la página: dentro de un proyecto, una aplicación o un servidor, muestra las secciones de ese recurso y un enlace para volver.

| Dónde | Opción | Para qué |
|---|---|---|
| Siempre a la vista | **Inicio** | Resumen: servidores conectados, aplicaciones, uso de memoria y procesador |
| | **Proyectos** | Tus proyectos, entornos y aplicaciones |
| | **Nodos** | Servidores: tokens de join, cordon, drain, **Update agent** |
| | **Dominios** | Nombres, rutas y HTTPS |
| | **Bases de datos** | PostgreSQL, MySQL y Redis gestionados por Norix |
| | **Backups** | Copias de la base de datos del propio Norix |
| Dentro de **Más** | **Servicios** | Aplicaciones ya preparadas: [plantillas](./app-templates.md) |
| | **Previews** | Un despliegue por pull request |
| | **Sandboxes** | Entornos temporales: [guía](./sandboxes.md) |
| | **Runtimes** | Funciones Wasm |
| | **Redes** | Red privada entre servidores |
| | **Observabilidad** | Métricas y alertas |
| Abajo | **Equipo y acceso** | Personas, equipos, SSO y tokens de acceso |
| | **Notificaciones** | Dónde envía cada proyecto sus avisos |

El menú dice en rojo cuántas aplicaciones y dominios fallan, y cuántos servidores están conectados.

Tu cuenta está al final del menú, en todas las páginas: tema, idioma, cerrar sesión y la versión del **control plane**. La versión de cada agent está en **Nodos**.

Para crear una aplicación o una base de datos, usa **Nuevo recurso** en **Inicio**, **Nuevo recurso** dentro de un proyecto, o el buscador.

## Dentro de una aplicación

| Sección | Qué tiene |
|---|---|
| **General** | Estado, dirección, servidor, volúmenes y los nombres de las variables |
| **Despliegues** | Versiones anteriores y **Roll back** |
| **Logs de build** | Salida de los builds desde Git |
| **Terminal** | Una terminal dentro del contenedor, si [está activada](./web-shell.md) |
| **Configuración** | Imagen, puerto, réplicas, estrategia de actualización, probes, volúmenes y webhook |
| **Variables de entorno** | Valores privados y enlaces a los compartidos |

## Idioma

Cambia entre inglés y español en la página de inicio de sesión o en el menú de usuario. El navegador lo recuerda. Algunos textos de los formularios de configuración siguen en inglés ([#317](https://github.com/D2LE2/norix/issues/317)).

## Conviene saber

- **Ctrl+K** (⌘K en macOS) abre el buscador. Encuentra aplicaciones, bases de datos, proyectos, servidores, dominios y páginas, y las secciones de una aplicación: escribe `registros tienda` para ir a los registros de `tienda`. No hace falta poner acentos.
- Lo que borra o sustituye algo siempre pregunta antes.
- No publiques nunca un token de join en una captura.
- Si los gráficos están vacíos, espera unos 10 segundos a los primeros datos del agent.
