# Entornos de preview

Cada pull request recibe su propia dirección con la app desplegada (#21).

> **Beta.** Varios repositorios pueden usar el mismo panel. Todas sus previews van al mismo proyecto.

Con una [cuenta conectada](./git-providers.md) de GitHub, GitLab o Gitea no necesitas nada de esto: elige **Crear una preview** en la app. Esta página es para el webhook sin cuenta.

## Cómo funciona

1. Abre **Vistas previas** en el panel. Te da las tres líneas que hay que añadir al panel y la dirección para GitHub.
2. Añade en GitHub un webhook de eventos `pull_request` hacia `POST /api/webhooks/github`.
3. Al abrir, actualizar o reabrir un PR, Norix crea o actualiza la app `pr-<número>-<repositorio>-<código>`, construye el último commit y le pone el dominio `pr-<n>.<repositorio>-<código>.<NORIX_PREVIEW_DOMAIN>`. Si existe `NORIX_GITHUB_TOKEN`, escribe la dirección en un solo comentario del PR. La dirección abre cuando termina la construcción.
4. Al cerrar el PR, al caducar o al pulsar **Borrar** en el panel, la preview queda como destruida y su app se borra.

## Variables del panel

Con Docker van en `/data/norix/source/.env`; sin Docker, en `/etc/norix/control-plane.env`. Reinicia el panel después de cambiarlas.

| Variable | Obligatoria | Significado |
|---|---|---|
| `NORIX_GITHUB_WEBHOOK_SECRET` | sí | Secreto HMAC de `X-Hub-Signature-256` |
| `NORIX_PREVIEW_ORG_ID` | sí | UUID de la organización dueña de las previews |
| `NORIX_PREVIEW_PROJECT_ID` | sí | UUID del proyecto donde viven las apps `pr-*` |
| `NORIX_GITHUB_TOKEN` | para comentar | PAT o token de app con `issues:write` |
| `NORIX_GITHUB_API` | no | Por defecto `https://api.github.com` |
| `NORIX_PREVIEW_DOMAIN` | para que las abran otras personas | El final de todas las direcciones, por ejemplo `preview.example.com`. Por defecto `preview.localhost`, que solo abre en el propio servidor |
| `NORIX_PREVIEW_TTL_SECONDS` | no | Por defecto `86400` (1 día); máximo 7 días |
| `NORIX_PREVIEW_DOCKERFILE` | no | Por defecto `Dockerfile` |
| `NORIX_PREVIEW_CONTAINER_PORT` | no | Por defecto `80` |

Para que las direcciones abran desde internet, define `NORIX_PREVIEW_DOMAIN` y crea el registro DNS `*.preview.example.com`, que apunta al servidor con el proxy. Cada preview pide su propio certificado.

## Qué no recibe una preview

- **Un pull request de otro repositorio (un fork).** Cualquiera puede abrir uno, y su código se ejecutaría en tu servidor, en el proyecto de las previews. Norix responde **202** con `skipped`. Para verlo, alguien del proyecto sube esa rama al repositorio.
- **Una preview que no cabe en los [límites del equipo](./access.md#equipos).** Norix responde **422** con el límite, y GitHub muestra el envío como fallido. Cada preview cuenta como una app con 1 procesador y 512 MB.

Usa un proyecto solo para las previews: comparten su red y sus variables, así que no deben alcanzar las bases de datos de tus apps reales.

## Webhook de GitHub

- Payload URL: `https://TU_CP/api/webhooks/github`
- Content type: `application/json`
- Secret: el mismo valor que `NORIX_GITHUB_WEBHOOK_SECRET`
- Eventos: **Pull requests**

La página **Vistas previas** muestra las que existen, con un enlace al pull request, a la app y a su dirección. Las que caducan se borran solas; Norix lo revisa cada 30 segundos.
