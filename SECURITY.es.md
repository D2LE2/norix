# Política de seguridad

**English:** [`SECURITY.md`](SECURITY.md)

## Avisar de una vulnerabilidad

Avisa **en privado** a quienes mantienen Norix. No abras un issue público si el fallo se puede aprovechar.

El mejor canal es el aviso privado de GitHub: abre un borrador en <https://github.com/D2LE2/norix/security/advisories/new>. Solo lo ven quienes mantienen el proyecto. Incluye la versión afectada (`GET /status` o la etiqueta de la release), el componente (control plane, agent, CLI, web o instalador), los pasos para reproducirlo y el daño que has visto.

## Versiones con soporte

| Versión | Soporte |
|---|---|
| 1.0.0-rc.x | Sí: los arreglos salen en la siguiente candidata |
| 1.0.0-beta.x | No: [actualiza](docs/UPGRADE.es.md) |
| 1.0.x (final) | Sí, cuando se publique |
| < 1.0 / alpha | Lo que se pueda |

## Variables de entorno de las aplicaciones

`workloads.env_vars` se guarda cifrado con AES-256-GCM (`NORIX_BUILD_SECRETS_KEY`). La API devuelve los valores ocultos (`********`). Solo se descifran al preparar lo que debe ejecutar un agent o el runtime local. Las filas antiguas sin cifrar se cifran al arrancar el control plane. El secreto de cliente de un proveedor SSO se cifra igual, y la API nunca lo devuelve.

## Primer administrador

`CreateInitialAdmin` pide siempre el **token de instalación**, de un solo uso. Lo muestra el instalador y está en el log del control plane hasta que existe el primer administrador. Además, la petición debe venir de **loopback** o por **HTTPS** (`X-Forwarded-Proto` de un proxy del mismo host o de `NORIX_TRUSTED_PROXIES`), salvo que se permita con `NORIX_ALLOW_INSECURE_BOOTSTRAP=1`. La instalación con Docker activa ese permiso para los puertos publicados: quítalo cuando tengas TLS. Ver [primeros pasos](docs/user/es/getting-started.md).

## Integridad de los instaladores y las releases

Los instaladores, **Actualizar agent**, `norix-agent update` y `norix-control-plane update` comprueban **SHA256SUMS** y la firma **cosign** de Sigstore antes de instalar un programa. Se detienen si falta la firma o si la hizo otro repositorio. `NORIX_SKIP_COSIGN=1` / `--skip-cosign` lo desactiva, y es solo para tus propias compilaciones.

Para bajar, comprobar y ejecutar a mano: [README.es.md](README.es.md#verificar-binarios-del-release-bajar--verificar--ejecutar).

## Credenciales del agent

El token de un nodo se puede **rotar** (cambia en el siguiente heartbeat) o **revocar** desde el panel. Con mTLS, que es opcional, cada nodo queda unido al SHA-256 de su certificado de cliente (`NORIX_TLS_*`, `NORIX_AGENT_MTLS_CA` y, en el agent, `NORIX_AGENT_CLIENT_*`). Ver [ADR-004](docs/adr/ADR-004-agent-auth.md) y [autenticación del agent](docs/user/es/agent-auth.md).

## Socket de Docker

Montar `/var/run/docker.sock` en un contenedor equivale a darle root en el host, si Docker corre como root. El Compose de producción lo monta solo en el **agent**, no en el control plane. El runtime embebido es opcional (`NORIX_EMBEDDED_RUNTIME=1`) y está explicado en [docker-socket.md](docs/user/es/docker-socket.md). Para endurecerlo más: un proxy del socket o Docker sin root.

## Repositorios

Un repositorio solo puede usar sus propios ficheros, y un stack de Compose no puede pedir acceso al servidor. Ver [stacks de Compose](docs/user/es/compose-stacks.md). El código del repositorio sí se ejecuta: un contenedor comparte el kernel del servidor, así que no uses Norix para ejecutar código en el que no confías.

## Lista de comprobación de cada release

Antes de cada candidata pasamos la [lista Stage 0](docs/runbooks/STAGE0_RC1_CHECKLIST.es.md).

## Secretos

No subas nunca `.env`, tokens de join ni `NORIX_BUILD_SECRETS_KEY`. Rota los tokens de join después de usarlos.
