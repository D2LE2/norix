# Mapa del dashboard

| Ítem | Uso |
|---|---|
| **Overview** | Resumen del fleet |
| **Projects** | Proyectos y apps |
| **Deployments (Ops)** | Backups, alertas, ops |
| **Databases** | Bases gestionadas |
| **Domains** | Hostnames y TLS |
| **Regions & nodes** | Agents, tokens, cordon/drain, **Update agent** |
| **Runtimes** | Wasm / runtimes |
| **Networks** | Overlay / red |
| **Sandboxes** | Entornos efímeros — [guía](./sandboxes.md) |
| **Previews** | Previews de PR |
| **Observability** | Métricas |
| **Access / Settings** | Equipos y acceso |

La versión bajo el logo es la del **control plane**. La de cada agent está en Nodes.

## Idioma (#65)

En la tarjeta de login o en la barra superior puedes cambiar entre **English** y **Español**. Se guarda en `localStorage` (`norix-locale`). Están traducidos auth, navegación, proyectos, join de nodos y errores frecuentes de deploy; otras pantallas de ops pueden seguir en inglés en esta versión.

## Design system (#173)

El panel migra a [shadcn/ui](https://ui.shadcn.com) (Tailwind CSS v4, `radix-nova`). El modo oscuro sigue con la clase `dark` en `<html>`. Los primitivos nuevos están en `web/src/components/ui/`; el rediseño por página es el epic [#172](https://github.com/xiron902224/norix/issues/172). Ver [`web/README.md`](../../../web/README.md).
