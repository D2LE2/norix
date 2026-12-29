# Desplegar

## Requisitos

- Al menos un nodo **conectado** con Docker o containerd
- Una app creada en un proyecto

Si ningún nodo tiene Docker, el despliegue falla con `no online node with Docker or containerd`. Instala Docker en un worker y comprueba que el agent lo detecta: consulta [Nodos](./nodes-agents.md).

## Desplegar una imagen

1. Abre la app
2. Escribe la imagen (por ejemplo `nginx:alpine`)
3. **Desplegar**
4. Espera a que el estado sea `running`; si tarda, mira los logs

## Parar y reiniciar

- **Parar** conserva la app y el contenedor parado en el nodo. **Arrancar** arranca ese mismo contenedor si no cambiaron la imagen, las variables, los puertos ni los mounts; si cambiaron, crea uno nuevo.
- **Reiniciar** y **Desplegar** despliegan otra vez (generation + 1). El agent reemplaza el contenedor.
- Reiniciar el agent o el panel no toca los contenedores en marcha ([runbook](../../runbooks/AGENT_CP_RESTART_ADOPT.es.md)).
- Una app parada sigue parada, y conserva su dominio, aunque se caiga su nodo.
- **Pause** no está. Parar sin borrar la fila es **Parar**.

## Delete

**Delete** tiene dos fases. La app sigue en la lista hasta que su contenedor ya no existe de verdad:

| Estado | Significado |
|---|---|
| `deleting` | El nodo está quitando el contenedor y el proxy, la ruta. Mientras tanto no se puede desplegar, editar ni volver a otra versión. |
| (no aparece) | El nodo confirmó. El borrado está completo. |
| `orphaned` | El nodo lleva más de 5 minutos desconectado y nadie puede confirmar. Si vuelve, el borrado termina solo. |

Una app `orphaned` ofrece **Eliminar de todos modos**. El contenedor puede seguir en ese nodo: ver el [runbook](../../runbooks/STUCK_DELETING.es.md).

Los [volúmenes con nombre](./volumes.md) se conservan. Un proyecto solo se puede borrar cuando no tiene apps, stacks ni bases de datos.

## Desplegar desde Git

1. Escribe la URL de Git y una rama, una etiqueta o un commit. Si no existe, la construcción falla y lo dice. Sin nada, Norix usa `main`, o la rama por defecto del repositorio
2. Escribe la ruta del Dockerfile si no es la normal
3. **Deploy from Git**: un nodo con Docker construye la imagen y después Norix la despliega

La compilación usa solo ficheros del repositorio. Norix rechaza con `path outside repository`:

- una ruta de Dockerfile o de Compose absoluta, con `..`, o que sea un enlace simbólico a otro sitio;
- un servicio de Compose cuya carpeta o secreto de compilación esté fuera del repositorio.

La dirección debe usar HTTPS o SSH. La copia temporal se borra al terminar la compilación, también si falla.

### Railpack (sin Dockerfile)

Si el repositorio **no** tiene Dockerfile, Containerfile ni fichero de Compose, Norix usa **[Railpack](https://railpack.com/)** cuando encuentra:

| Fichero | Se detecta como |
|---|---|
| `package.json` | Node.js |
| `go.mod` | Go |
| `pyproject.toml` / `requirements.txt` / `Pipfile` | Python |
| `index.html` | Sitio estático |

El agent instalado con Docker ya lo incluye. En otros nodos hace falta `railpack` en el `PATH` y BuildKit (`BUILDKIT_HOST`, o Norix arranca un contenedor `norix-buildkit`):

```bash
curl -sSL https://railpack.com/install.sh | sh
```

Ejemplos: [`examples/`](../../../examples/).

### Direcciones de Git permitidas (SSRF)

Por defecto solo se permiten direcciones `https://`, `ssh://` y `git@host:path`. Se rechazan `http://`/`file://`/`git://` y hosts que resuelvan a loopback, RFC1918, link-local, CGNAT o ULA (SSRF). Para Git privado en lab:

```bash
export NORIX_GIT_SSRF_ALLOWLIST=git.interno.example,10.10.0.0/16
```

Defínela en el panel **y** en el agent. Permitir un nombre no permite los esquemas rechazados (`http://`, etc.).

### Concurrencia y límites de builds (#24)

Los builds corren en paralelo en cada nodo, hasta `NORIX_BUILD_CONCURRENCY` (por defecto `2`, entre 1 y 8), tanto en el agente como en el runtime embebido. Un build por encima del límite espera y muestra `queued` en la app → **Despliegues**, con una línea de log como `queued: 2 of 2 build slots busy`.

| Variable | Por defecto | Efecto |
|---|---|---|
| `NORIX_BUILD_CONCURRENCY` | `2` | Builds que corren a la vez en un nodo |
| `NORIX_BUILD_TIMEOUT_SECS` | `3600` | Límite de tiempo real por build (60–21600). Al vencer, el build falla y se matan sus procesos git/docker |
| `NORIX_BUILDKIT_CPUS` / `NORIX_BUILDKIT_MEMORY` | sin definir | Límites de CPU y memoria (por ejemplo `2` y `4g`) para el contenedor BuildKit compartido de Railpack. Se aplican cuando Norix arranca ese contenedor |

`docker build` corre en el daemon de Docker y estas variables no lo limitan. Para esa vía usa los límites propios de Docker.

## Webhook de push de GitHub

Norix puede construir y desplegar una app después de cada push a su rama.

1. En el panel, abre la app → **Ajustes** → **Desplegar con cada push** → **Crear webhook**. Necesitas el rol owner o admin.
2. Copia la **URL de destino** y el **secreto**. Norix no vuelve a mostrar el secreto.
3. En GitHub → repositorio → **Settings → Webhooks → Add webhook**, pega ambos. Content type: `application/json`. Evento: solo `push`.

- Solo un push a la rama de la app lanza un build. Los push a otras ramas, los tags y los demás eventos reciben **202** y no hacen nada.
- Las peticiones sin una firma válida (`X-Hub-Signature-256`) reciben **401**.
- Para cambiar el secreto, crea un webhook nuevo, actualiza GitHub y revoca el anterior.
- `NORIX_BUILD_SECRETS_KEY` cifra los secretos. Si cambia, crea los webhooks de nuevo.

**Los webhooks de versiones anteriores a 1.0.0-rc.1 no funcionan desde la 1.0.0.** Usaban como secreto el token de su dirección, así que quien viera la dirección (por ejemplo, en el log de un proxy) podía lanzar construcciones. Un push recibe la respuesta `410` con esta explicación, y la app los marca como **No funciona**. Crea uno nuevo, cambia la dirección y el secreto en GitHub, y revoca el antiguo.

| API (Bearer de sesión, owner o admin) | |
|---|---|
| `GET /api/webhooks/workloads/{workloadID}` | Lista, con el último uso. Nunca muestra secretos |
| `POST /api/webhooks/workloads/{workloadID}` | Crea. Devuelve `webhook_url` y `secret` |
| `DELETE /api/webhooks/workloads/{workloadID}/{id}` | Revoca |

## Stacks Compose

Un `docker-compose.yml` de Git corre como una unidad con `docker compose up` en un agente, con volúmenes, comandos, healthchecks y jobs de una sola ejecución. Ver [Stacks Compose](./compose-stacks.md).

## Después de desplegar

- Entra por la IP del nodo y el puerto publicado, o
- Añade un [dominio](./domains.md) con HTTPS
