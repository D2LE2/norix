# Repositorios Git privados (clave de despliegue)

**English:** [Private Git repositories](../deploy-keys.md)

Norix crea una clave SSH para una app. Tú añades su parte pública al repositorio, y el nodo usa la parte privada solo mientras descarga el código.

Actualiza los agents antes de usarla: uno anterior no usa la clave.

## Una app nueva

1. **Nuevo recurso** → **Repositorio Git**. Pega el enlace y elige en **Quién puede ver el repositorio**: *Es privado*. Norix cambia un enlace `https://` a su forma SSH, la única que usa una clave.
2. Pulsa **Desplegar**. Norix crea la app y muestra su clave. Todavía no construye nada.
3. **Copia** la clave, pulsa **Abrir GitHub** (o **Abrir GitLab**) y añádela allí. En GitHub, deja *Allow write access* sin marcar; en GitLab, deja sin marcar el permiso para escribir. Norix solo necesita leer.
4. Pulsa **Ya la he añadido: desplegar**.

Con **Más tarde** la app se queda sin construir. Su clave está en **Ajustes**, y **Arrancar** la construye cuando hayas añadido la clave.

Si el enlace es `https://` y tiene un puerto, escribe tú el enlace SSH: el puerto de SSH es otro.

## Una app que ya tienes

**Ajustes** → **Repositorio privado**:

| Botón | Qué hace |
|---|---|
| Crear una clave | Crea la clave. Cuando dices que ya la has añadido, el enlace de la app cambia a su forma SSH, y la siguiente construcción usa la clave |
| Cambiar la clave | Crea una nueva. La anterior deja de servir al momento: añade la nueva al repositorio y borra allí la vieja |
| Quitar la clave | La app sigue en marcha, pero no se puede construir otra vez con ese enlace. Borra la clave también en el repositorio |

Una app con Compose tiene la misma tarjeta en sus **Ajustes** cuando su enlace es SSH. El primer despliegue de una privada falla, porque su clave todavía no existe: créala allí, añádela al repositorio y despliega otra vez.

## Con la API

Necesitas un [token de acceso](./access.md) que pueda hacer lo mismo que tú y el id de la app, que está en la dirección de su página. Pon la dirección del repositorio en su forma SSH, crea la clave, añádela al repositorio y despliega:

```bash
curl -fsS -X POST -H "Authorization: Bearer $NORIX_TOKEN" https://panel.example.com/api/apps/<id de la app>/deploy-key
```

La respuesta tiene `public_key`, que empieza por `ssh-ed25519`. `GET` la muestra otra vez, `POST` la cambia y `DELETE` la quita. Para una app con Compose, usa `/api/compose/<id>/deploy-key`.

## Quién puede

Solo un propietario o un administrador puede crear, cambiar o quitar una clave; un miembro solo ve su parte pública. Cada app tiene la suya: GitHub no acepta la misma clave en dos repositorios.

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
