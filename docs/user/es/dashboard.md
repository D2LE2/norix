# Panel

Al iniciar sesión llegas al **Panel**. El menú de la izquierda cambia según la página: dentro de un proyecto, una aplicación o un servidor, muestra las secciones de ese recurso y un enlace para volver.

| Grupo | Opción | Para qué |
|---|---|---|
| | **Panel** | Resumen: servidores conectados, aplicaciones, uso de memoria y procesador |
| | **Proyectos** | Tus proyectos, entornos y aplicaciones |
| Infraestructura | **Nodos** | Servidores: tokens de join, cordon, drain, **Update agent** |
| Infraestructura | **Redes** | Red privada entre servidores |
| Infraestructura | **Dominios** | Nombres, rutas y HTTPS |
| Datos | **Bases de datos** | PostgreSQL, MySQL y Redis gestionados por Norix |
| Datos | **Backups** | Copias de la base de datos del propio Norix |
| Plataforma | **Servicios** | Aplicaciones ya preparadas: [plantillas](./app-templates.md) |
| Plataforma | **Previews** | Un despliegue por pull request |
| Plataforma | **Sandboxes** | Entornos temporales: [guía](./sandboxes.md) |
| Plataforma | **Runtimes** | Funciones Wasm |
| Observar | **Observabilidad** | Métricas |
| Organización | **Equipo y acceso** | Personas, equipos, SSO y tokens de acceso |
| Organización | **Notificaciones** | Dónde envía cada proyecto sus avisos |

La barra superior tiene **Nuevo recurso** y las alertas. El menú de usuario, abajo, tiene el idioma, el tema y cerrar sesión. La versión que sale bajo el logo es la del **control plane**; la de cada agent está en **Nodos**.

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

- **Ctrl+K** (⌘K en macOS) busca páginas, proyectos, aplicaciones y servidores.
- Lo que borra o sustituye algo siempre pregunta antes.
- No publiques nunca un token de join en una captura.
- Si los gráficos están vacíos, espera unos 10 segundos a los primeros datos del agent.
