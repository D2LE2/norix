# Repositorios Git privados (clave de despliegue)

**English:** [Private Git repositories](../deploy-keys.md)

Norix crea una clave SSH para una app. Tú añades su parte pública al repositorio, y el nodo usa la parte privada solo mientras descarga el código.

> El panel no tiene todavía un botón para esto: usa la API. Actualiza también los agents, porque uno anterior no usa la clave.

## Cómo se usa

Necesitas un [token de acceso](./access.md) que pueda hacer lo mismo que tú y el id de la app, que está en la dirección de su página.

1. Pon en la app la dirección del repositorio en su forma SSH: `git@github.com:org/repo.git`. Con una dirección `https://` Norix no usa la clave.
2. Crea la clave:

   ```bash
   curl -fsS -X POST -H "Authorization: Bearer $NORIX_TOKEN" https://panel.example.com/api/apps/<id de la app>/deploy-key
   ```

   La respuesta tiene `public_key`, que empieza por `ssh-ed25519`.
3. Añádela al repositorio. En GitHub: **Settings** → **Deploy keys** → **Add deploy key**. **No** marques *Allow write access*: Norix solo lee.
4. Despliega la app.

Para una app con Compose, usa `/api/compose/<id>/deploy-key`.

| Petición | Qué hace |
|---|---|
| `GET` | Muestra otra vez la parte pública |
| `POST` | Crea una clave nueva. La anterior deja de servir al momento: añade la nueva al repositorio y borra allí la vieja |
| `DELETE` | Quita la clave |

Solo un propietario o un administrador puede crear o quitar una clave. Cada app tiene la suya: GitHub no acepta la misma clave en dos repositorios.

## Qué servidores

El nodo solo se conecta a un servidor cuya identidad conoce:

| Servidor | Huella de su clave |
|---|---|
| `github.com` | `SHA256:+DiY3wvvV6TuJJhbpZisF/zLDA0zPMSvHdkr4UvCOqU` |
| `gitlab.com` | `SHA256:eUXGGm1YGsMAS7vkcx6JOJdOGHPem5gQp4taiCfCLB8` |

Para otro, por ejemplo tu propio GitLab, añade su línea al archivo `known_hosts` de la carpeta del agent, en cada nodo que construye. Esa carpeta es `/var/lib/norix-agent`, si no cambiaste `NORIX_AGENT_WORKDIR`; con Docker, está dentro del contenedor del agent.

```bash
ssh-keyscan -t ed25519 git.example.com > linea      # quién dice ser el servidor
ssh-keygen -lf linea                                # compáralo con lo que te dé su administrador
```

Un servidor en una red privada necesita también `NORIX_GIT_SSRF_ALLOWLIST`.

## Dónde está la clave

- En la base de datos de Norix, cifrada con `NORIX_BUILD_SECRETS_KEY`. Ninguna respuesta de la API y ningún log tiene la parte privada.
- En el nodo que construye, en un archivo que solo puede leer el agent. Se borra antes de que se ejecute el código del repositorio.

## Si falla

| El log de la construcción dice | Qué hacer |
|---|---|
| `Permission denied (publickey)` | La parte pública no está en el repositorio, o creaste una clave nueva después de añadirla |
| `Host key verification failed` | El nodo no conoce el servidor: consulta [Qué servidores](#qué-servidores) |
| `could not get main` | La clave funciona, y la rama no existe |
| `an app with a deploy key needs a node with the agent` | El panel construye por sí mismo. Conecta un [nodo](./nodes-agents.md) |

**Ver sus servicios**, en una app con Compose, se ejecuta en el panel y no usa la clave. Despliégala directamente.
