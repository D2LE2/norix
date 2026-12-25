# Entornos de preview

Cada pull request recibe su propia dirección con la aplicación desplegada (#21).

> **Beta.** Usa un solo repositorio por control plane: dos repositorios con un pull request del mismo número usan el mismo nombre de aplicación ([#377](https://github.com/D2LE2/norix/issues/377)).

## Cómo funciona

1. Configura en el control plane la organización, el proyecto y los secretos de GitHub.
2. Añade en GitHub un webhook de eventos `pull_request` hacia `POST /api/webhooks/github`.
3. Al abrir, actualizar o reabrir un PR, Norix crea o actualiza la aplicación `pr-<número>`, construye el último commit y le pone el dominio `pr-<n>.<repo>.preview.localhost`. Si existe `NORIX_GITHUB_TOKEN`, comenta la dirección en el PR.
4. Al cerrar el PR, al caducar o al pulsar **Destruir** en el panel, la preview queda como destruida y su aplicación se borra.

## Variables del control plane

| Variable | Obligatoria | Significado |
|---|---|---|
| `NORIX_GITHUB_WEBHOOK_SECRET` | sí | Secreto HMAC de `X-Hub-Signature-256` |
| `NORIX_PREVIEW_ORG_ID` | sí | UUID de la organización dueña de las previews |
| `NORIX_PREVIEW_PROJECT_ID` | sí | UUID del proyecto donde viven las aplicaciones `pr-*` |
| `NORIX_GITHUB_TOKEN` | para comentar | PAT o token de app con `issues:write` |
| `NORIX_GITHUB_API` | no | Por defecto `https://api.github.com` |
| `NORIX_PREVIEW_TTL_SECONDS` | no | Por defecto `86400` (1 día); máximo 7 días |
| `NORIX_PREVIEW_DOCKERFILE` | no | Por defecto `Dockerfile` |
| `NORIX_PREVIEW_CONTAINER_PORT` | no | Por defecto `80` |

Para direcciones públicas con HTTPS hace falta un DNS comodín para `*.preview.<tu-dominio>` y el proxy Caddy. En un laboratorio local se usa `*.preview.localhost` por el puerto del proxy (`NORIX_EDGE_HTTPS_PORT`).

## Webhook de GitHub

- Payload URL: `https://TU_CP/api/webhooks/github`
- Content type: `application/json`
- Secret: el mismo valor que `NORIX_GITHUB_WEBHOOK_SECRET`
- Eventos: **Pull requests**

La página **Previews** del panel muestra la lista. Las que caducan se destruyen solas; Norix lo revisa cada 30 segundos.
