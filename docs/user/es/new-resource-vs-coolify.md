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
| Servicios listos para usar | 7, y la CI arranca cada uno todas las noches | Una [biblioteca mucho mayor](https://coolify.io/docs/services/introduction) |
| Repositorios privados | Una [cuenta conectada](./git-providers.md) de GitHub, GitLab o Gitea, o una [clave de despliegue](./deploy-keys.md) por app ([#328](https://github.com/D2LE2/norix/issues/328)) | [Clave de despliegue o GitHub App](https://coolify.io/docs/applications/ci-cd/github/setup-app) |

## Por qué hay pocos servicios

Cada servicio del catálogo tiene una versión fija, pide sus contraseñas, guarda sus datos en un volumen y arranca todas las noches en la CI. Una lista larga sin eso prometería más de lo que podemos comprobar. Para cualquier otro programa, usa su imagen o su archivo de Compose: **Nuevo recurso** acepta los dos. Los nuevos llegan por grupos ([#329](https://github.com/D2LE2/norix/issues/329)), y puedes [añadir uno](./app-templates.md#añadir-una-plantilla).

## Cuál elegir

- **Coolify**, si quieres un catálogo grande, o un proyecto con años de uso y una comunidad grande.
- **Norix**, si tienes varios servidores y quieres que elija dónde va cada app y las mueva cuando uno se cae, o si varios equipos comparten el panel y es la propia base de datos la que debe separar sus datos.

Algunas partes de Norix están en beta. La [tabla de lo que está listo](../../../VISION.md#3-honest-status-feature-maturity) dice el estado de cada parte, y la [comparación completa](../../../VISION.md#4-how-we-compare-nov-2026) incluye otros productos. Las dos están en inglés.

## Nombres

Coolify es un nombre de sus dueños. Norix es otro proyecto: no tiene relación con ellos, y no usa su código ni su diseño.
