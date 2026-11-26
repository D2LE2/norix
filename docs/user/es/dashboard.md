# Mapa del dashboard

Tras el login llegas a **Overview**. La barra lateral (shadcn Sidebar, #174) es el mapa principal. Colápsala con el rail o **Ctrl+B** (⌘B en macOS); el estado vive en `localStorage` (`norix-sidebar`).

| Grupo | Ítem (EN / ES) | Uso |
|---|---|---|
| Apps | **Overview** / **Resumen** | Resumen del fleet: proyectos, nodos en línea, actividad reciente |
| Apps | **Projects** / **Proyectos** | Proyectos y apps |
| Apps | **App templates** / **Plantillas** | Catálogo de contenedores listos en un clic — [guía](./app-templates.md) |
| Apps | **Backups** | Dumps del Postgres del control plane, alertas y restore (`/ops`) |
| Infrastructure | **Regions & nodes** / **Regiones y nodos** | Agents, tokens, cordon/drain, **Update agent** |
| Infrastructure | **Databases** / **Bases de datos** | Bases gestionadas |
| Infrastructure | **Domains** / **Dominios** | Hostnames y TLS — lista/detalle comparten status; el detalle muestra fase TLS + reintento en pending (#234) |
| Infrastructure | **Networks** / **Redes** | Overlay / red |
| Platform | **Sandboxes** | Entornos efímeros — [guía](./sandboxes.md) |
| Platform | **Previews** | Previews de PR |
| Platform | **Runtimes** | Wasm / runtimes |
| Platform | **Observability** / **Observabilidad** | Métricas |
| Access / Acceso | **Access** / **Acceso** | Equipos y acceso |
| Access / Acceso | **Settings** / **Ajustes** | Canales de notificación por proyecto (#226; salieron de la página de proyecto) |

Los títulos de grupo **Apps**, **Infrastructure** y **Platform** se muestran en inglés en ambos idiomas.

La barra superior tiene breadcrumbs, **New app**, idioma, tema y menú de usuario. La versión bajo el logo es la del **control plane**. La de cada agent está en Nodes.

## Idioma (#65)

En la tarjeta de login o en la barra superior puedes cambiar entre **English** y **Español**. Se guarda en `localStorage` (`norix-locale`). Están traducidos auth, navegación, proyectos, join de nodos y errores frecuentes de deploy; otras pantallas de ops pueden seguir en inglés en esta versión.

## Navegación y diseño

Salta entre páginas con **Ctrl/Cmd+K** (paleta de comandos). El acento activo del sidebar es verde. Los `<select>` nativos mantienen opciones legibles en modo oscuro.

Los gráficos de CPU/RAM del Overview leen `metric_samples` escritos en cada **Heartbeat** del agente (`node_cpu_usage_percent`, `node_memory_free_mb`). Usan **dos ejes Y** (CPU % a la izquierda, RAM libre GB a la derecha) para que las series se lean bien; una sola muestra se rellena como segmento plano hasta que lleguen más heartbeats. Los medidores en vivo de las tarjetas de nodo vienen de los mismos campos en `nodes`. Si el gráfico está vacío, mantén un agente en línea un ciclo de heartbeat (~10s), o abre **Nodes** si no hay ninguno online.

Todas las páginas de listado siguen el mismo patrón: una cabecera con tarjetas de métricas, una tabla con búsqueda y una página de detalle que se abre desde cada fila. Crear algo (un proyecto, una app, un dominio, un sandbox) abre un diálogo, y las acciones destructivas, como borrar una app, drenar un nodo, hacer rollback o restaurar un backup, siempre piden confirmación antes. La página de **detalle de aplicación** agrupa todo lo relativo a una app en pestañas, empezando por una tarjeta **Resumen** compacta con el endpoint, las métricas clave, la ubicación, la red, el entorno y los volúmenes. Las acciones de copiar (tokens de join, comandos de instalación) muestran un aviso breve de confirmación; no pegues nunca tokens de join en capturas públicas ni en documentación. El historial de cambios de la interfaz está en [`CHANGELOG.md`](../../../CHANGELOG.md), y las notas de implementación en [`web/README.md`](../../../web/README.md).
