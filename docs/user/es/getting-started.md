# Primeros pasos

Para el camino completo desde un servidor vacío, sigue el [recorrido](./walkthrough.md).

Norix ya debe estar instalado y accesible en el navegador (p. ej. `http://TU_IP:8000`).

## 1. Primer administrador

En una instalación nueva el panel te pide crear el **primer administrador**. Esa cuenta es la dueña de la primera organización.

Necesitas el **token de instalación**, para que nadie se quede con la cuenta antes que tú. El instalador lo muestra al terminar. También está en el log del control plane hasta que exista el primer admin:

```bash
# Docker (en la carpeta de la instalación)
docker compose --env-file .env -f deploy/norix/docker-compose.prod.yml logs control-plane | grep bootstrap_token
# Bare
journalctl -u norix-control-plane | grep bootstrap_token
```

El token es obligatorio siempre. Además, el bootstrap solo funciona por **HTTPS** (proxy de confianza) o desde **loopback** (`http://127.0.0.1:…`). Por HTTP público la API rechaza la creación salvo `NORIX_ALLOW_INSECURE_BOOTSTRAP=1` (labs / Docker one-click; quítalo tras TLS).

```bash
# Túnel SSH y luego abre http://127.0.0.1:8000
ssh -L 8000:127.0.0.1:8000 user@TU_HOST
```

O TLS delante del panel — [TLS en producción](./production-tls.md).

Si ya hay cuenta: **Login** (email/password u OIDC si está configurado).

## 2. Comprueba el control plane

- En el menú: abre tu cuenta, abajo del todo, para ver la versión (sale de `/status`)
- O con: `curl -sf https://TU_CP/status` → `"status":"operational"`

## 3. Añade un worker (si necesitas contenedores)

Para construir desde Git y desplegar imágenes hace falta al menos un nodo **online** con **Docker** (o containerd) y un **agent**. La instalación con Docker ya incluye uno.

1. Abre **Nodos**
2. **Crear token de join**
3. En el worker, ejecuta el comando que muestra el panel (detalle en [Nodos y agents](./nodes-agents.md))
4. Espera a que esté **online** y con **Docker = sí**

Sin un nodo así, un despliegue se queda pendiente o dice que no hay dónde ponerlo.

## 4. Crea un proyecto y despliega

1. **Proyectos** → **Nuevo proyecto**
2. **Nuevo recurso** → **Imagen Docker** (por ejemplo `nginx:alpine`) o **Repositorio Git público**
3. **Crear**, y espera a que diga `running`
4. Abre la dirección que te da Norix, o añade un [dominio](./domains.md)

Más detalle: [Proyectos y aplicaciones](./projects-workloads.md) · [Desplegar](./deploying.md)

## 5. Siguientes pasos

- Un nombre con HTTPS → [Dominios](./domains.md)
- Una base de datos → [Bases de datos](./databases.md)
- Copias de seguridad → [Operaciones](./ops.md)
- Agents al día → [Actualizar](../../UPDATE_AND_UNINSTALL.es.md)
