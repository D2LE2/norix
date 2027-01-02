# Nuevo recurso: Norix y Coolify

**English:** [New resource: Norix and Coolify](../new-resource-vs-coolify.md)

Si conoces Coolify, crear algo en Norix te resultará familiar. Esta página dice en qué se parecen, qué es distinto a propósito y qué no tiene Norix todavía. Comprobado con la [documentación de Coolify](https://coolify.io/docs) en diciembre de 2026: su producto cambia, así que mírala antes de decidir.

## En qué se parecen

En los dos abres un proyecto, creas un recurso, eliges qué es, rellenas un formulario y lo despliegas. Los grupos son los mismos: tu código o una imagen, una base de datos, o un servicio listo para usar.

## En qué son distintos

| | Norix | Coolify |
|---|---|---|
| Inicio | Una caja: pegas un enlace o una imagen y Norix sabe qué es. O eliges de la lista | Eliges de la lista |
| Dónde se ejecuta | Norix elige un nodo con sitio. Puedes elegir uno | Eliges el servidor y el destino |
| El formulario | Dos o tres respuestas; el resto está en **Más opciones** | Consulta sus guías |
| Base de datos | PostgreSQL, MySQL, MariaDB y Redis. Desde el panel, con una copia cada día si no eliges otro horario | [Más motores](https://coolify.io/docs/databases/choose-a-database) |
| Servicios listos para usar | 25, y la CI arranca cada uno todas las noches | Una [biblioteca mucho mayor](https://coolify.io/docs/services/introduction) |
| Repositorios privados | Una [cuenta conectada](./git-providers.md) de GitHub, GitLab o Gitea, o una [clave de despliegue](./deploy-keys.md) por app ([#328](https://github.com/D2LE2/norix/issues/328)) | [Clave de despliegue o GitHub App](https://coolify.io/docs/applications/ci-cd/github/setup-app) |

## Apps que nadie visita

Lo que decía la documentación pública de cada uno el 2027-01-01. «No documentado» quiere decir que no lo encontramos ahí, y no que sea imposible. No hemos medido los demás.

| | Norix | Coolify | Dokploy | OpenShip |
|---|---|---|---|---|
| Una app se apaga sin visitas, y se enciende con la siguiente | [Sí](./idle-apps.md), en beta | No documentado en sus páginas sobre [escalar](https://coolify.io/docs/core/infrastructure/scaling/overview) y [ajustes de una app](https://coolify.io/docs/applications/configuration/advanced) | No documentado en sus páginas sobre [apps](https://docs.dokploy.com/docs/core/applications) y [sus ajustes avanzados](https://docs.dokploy.com/docs/core/applications/advanced) | [Sí](https://openship.io/docs/guides/sleep-mode-resources) |
| Si no eliges nada | La app está siempre en marcha | | | La app duerme |
| Cuánto tiempo sin visitas | Lo eliges, de 1 minuto a 24 horas | | | No documentado |
| Qué apps | En un contenedor, con una réplica y sin volumen | | | Las que tienen un proceso, como un servidor o una API |

Lo que tarda Norix en despertar una app, y la memoria que deja libre: [medido](./footprint.md#apps-que-duermen-sin-visitas). Si una app nunca puede hacer esperar a una visita, déjala siempre en marcha, en cualquiera de ellos.

## Por qué hay pocos servicios

Cada servicio del catálogo tiene una versión fija, pide sus contraseñas, guarda sus datos en un volumen y arranca todas las noches en la CI. Una lista larga sin eso prometería más de lo que podemos comprobar. Para cualquier otro programa, usa su imagen o su archivo de Compose: **Nuevo recurso** acepta los dos. Los nuevos llegan por grupos ([#329](https://github.com/D2LE2/norix/issues/329)), y puedes [añadir uno](./app-templates.md#añadir-una-plantilla).

## Cuál elegir

- **Coolify**, si quieres un catálogo grande, o un proyecto con años de uso y una comunidad grande.
- **Norix**, si tienes varios servidores y quieres que elija dónde va cada app y las mueva cuando uno se cae, o si varios equipos comparten el panel y es la propia base de datos la que debe separar sus datos.

Algunas partes de Norix están en beta. La [tabla de lo que está listo](../../../VISION.md#3-honest-status-feature-maturity) dice el estado de cada parte, y la [comparación completa](../../../VISION.md#4-how-we-compare-nov-2026) incluye otros productos. Las dos están en inglés.

## Nombres

Coolify es un nombre de sus dueños. Norix es otro proyecto: no tiene relación con ellos, y no usa su código ni su diseño.
