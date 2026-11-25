# Mapa del dashboard

Tras el login llegas a **Overview**. La barra lateral (shadcn Sidebar, #174) es el mapa principal. Colápsala con el rail o **Ctrl+B** (⌘B en macOS); el estado vive en `localStorage` (`norix-sidebar`).

| Grupo | Ítem | Uso |
|---|---|---|
| Apps | **Overview** | Resumen del fleet |
| Apps | **Projects** | Proyectos y apps |
| Apps | **Deployments (Ops)** | Backups, alertas, ops |
| Infrastructure | **Nodes** | Agents, tokens, cordon/drain, **Update agent** |
| Infrastructure | **Databases** | Bases gestionadas |
| Infrastructure | **Domains** | Hostnames y TLS — lista/detalle comparten status; el detalle muestra fase TLS + reintento en pending (#234) |
| Infrastructure | **Networks** | Overlay / red |
| Platform | **Sandboxes** | Entornos efímeros — [guía](./sandboxes.md) |
| Platform | **Previews** | Previews de PR |
| Platform | **Runtimes** | Wasm / runtimes |
| Platform | **Observability** | Métricas |
| Access | **Access** | Equipos y acceso |
| Access | **Settings** | Canales de notificación por proyecto (#226; salieron de la página de proyecto) |

La barra superior tiene breadcrumbs, **New app**, idioma, tema y menú de usuario. La versión bajo el logo es la del **control plane**. La de cada agent está en Nodes.

## Idioma (#65)

En la tarjeta de login o en la barra superior puedes cambiar entre **English** y **Español**. Se guarda en `localStorage` (`norix-locale`). Están traducidos auth, navegación, proyectos, join de nodos y errores frecuentes de deploy; otras pantallas de ops pueden seguir en inglés en esta versión.

## Design system (#173–#183)

Salta entre páginas con **Ctrl/Cmd+K** (paleta de comandos). El acento activo del sidebar es verde. Los `<select>` nativos mantienen opciones legibles en modo oscuro.


Los gráficos de CPU/RAM del Overview leen `metric_samples` escritos en cada **Heartbeat** del agente (`node_cpu_usage_percent`, `node_memory_free_mb`). Usan **dos ejes Y** (CPU % a la izquierda, RAM libre GB a la derecha) para que las series se lean bien; una sola muestra se rellena como segmento plano hasta que lleguen más heartbeats. Los medidores en vivo de las tarjetas de nodo vienen de los mismos campos en `nodes`. Si el gráfico está vacío, mantén un agente en línea un ciclo de heartbeat (~10s), o abre **Nodes** si no hay ninguno online.

El panel usa [shadcn/ui](https://ui.shadcn.com) (Tailwind CSS v4, `radix-nova`) con **verde Norix** como `--primary` (CTAs y focus alineados al accent del sidebar; epic [#267](https://github.com/D2LE2/norix/issues/267)). El modo oscuro sigue con la clase `dark` en `<html>`. Los primitivos están en `web/src/components/ui/`; la migración por página se rastreó en [#172](https://github.com/D2LE2/norix/issues/172). Login / crear administrador usan Card + Field + Alert (#175). Overview usa métricas en Card, skeletons y empty states (#176). **Proyectos** usa Table + Badge de estado, Dialog de creación y Empty con CTA (#177); listas grandes usan búsqueda en cliente por ahora (paginación más adelante). Las pantallas de **detalle de proyecto** y **aplicación** reutilizan tabla de workloads, Dialogs de creación, Tabs en la app y **AlertDialog** para acciones destructivas (borrar app/volumen, rollback, revelar secretos) (#178). En **detalle de aplicación → Resumen** (#229 / epic [#267](https://github.com/D2LE2/norix/issues/267)), una sola tarjeta densa muestra endpoint, franja de seis métricas y secciones de ubicación / red / env / volúmenes (densidad *inspirada* en Coolify, marca Norix). **Nodes** (#179 / #203 / #221) usa **tarjetas densas** del fleet (punto de estado, medidores CPU/RAM, badge de schedule, workloads) con Open / Cordon y **AlertDialog** para Drain — densidad de operador *inspirada* en Coolify, no un clon. **Dialog** de join token, **Alert** de fleet/Docker, rotate / revoke en detalle, y toasts **Sonner** al copiar token o comando de instalación — no pegues tokens de join en capturas públicas ni en documentación. Las **páginas ops** (#180) — Databases, Domains, Network, Sandboxes, Previews, Wasm, Observability, Operations y Teams/Access — comparten cabecera, rejilla de métricas en **Card**, **Table** (con **Card** lateral de detalle cuando aplica), **Dialog** de creación, **Alert** de error y **AlertDialog** en acciones destructivas (quitar dominio, destruir sandbox/preview, restaurar backup, revocar PAT). En Domains se mantienen los textos del E2E: **Add domain**, **Assign domain**, y etiquetas **Project** / **Target application** / **Domain**. Sandboxes, Previews, Network (policies/nodes) y backups de Ops también usan rutas list→detail (#213); el detalle de Teams llegó con #202. Ver [`web/README.md`](../../../web/README.md).
