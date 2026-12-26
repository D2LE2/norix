# Nodos y agents

Los agents son procesos que corren en tus máquinas: se registran en el control plane, le dicen que siguen vivos y mantienen los contenedores como deben estar.

El estado deseado llega en el heartbeat **y** por long-poll `WatchDesired`, así un despliegue llega en menos de un segundo en vez de esperar hasta `NORIX_HEARTBEAT_SECS`. Ver [Reconcile más rápido](./faster-reconcile.md).

## Unir un nodo

1. **Nodos** → **Crear token de join** (puedes sugerir un nombre)
2. En el worker:

```bash
curl -fsSL https://raw.githubusercontent.com/D2LE2/norix/v1.0.0-rc.1/scripts/install-agent.sh \
  | bash -s -- --version v1.0.0-rc.1 \
      --control-plane 'https://TU_CP' \
      --token 'JOIN_TOKEN'
```

Sin systemd: `--supervise none`.

El instalador comprueba **SHA256SUMS** y la firma de **cosign**, y se detiene si algo falla o no se puede descargar. Si el servidor no tiene `cosign`, descarga una versión fija, comprueba su hash y la borra al terminar. `--skip-cosign` es solo para compilaciones propias.

Volver a instalar o actualizar conserva los ajustes que hayas añadido a `/var/lib/norix-agent/agent.env`.

Si no hay socket de Docker/containerd, `install-agent.sh` imprime un **WARNING** (el enroll sigue); sin runtime este nodo no recibe builds/deploys.

Si el socket **sí** está, el agent lo monta — es potente (≈ root del host con Docker rootful). En Compose de producción el socket no va al control plane; ver [docker-socket](./docker-socket.md).

Credenciales: **Rotate token** / **Revoke token** y mTLS opcional — [Autenticación del agent](./agent-auth.md).

3. Comprueba que aparece **online**, con su nombre, la **versión del agent** y **Docker = sí**.

## Controles

- **Cordon**: no recibe aplicaciones nuevas.
- **Drain**: mueve sus aplicaciones a otros nodos y no recibe nuevas. Cada copia antigua sigue en marcha hasta que la nueva funciona, así que la aplicación no se corta; su dirección cambia, porque lleva la IP y el puerto del nodo. Sin otro nodo, no se para nada. Avisa si hay aplicaciones con [volúmenes persistentes](./volumes.md): sus datos están en ese nodo y no se mueven solos, así que siguen en marcha allí.
- **Rol y zona**: ayudan a decidir dónde va cada aplicación (`worker` / `edge` y etiquetas de zona).

## Actualizar los agents

Usa en los agents la misma versión que en el control plane.

| Vía | Cómo |
|---|---|
| **Panel** | Elige el nodo → **Update agent**. El agent se actualiza solo en el siguiente aviso |
| **CLI en el nodo** | `norix-agent update --version v1.0.0-rc.1` o `install-agent.sh --update --version …` |
| **Comprobación** | `norix-agent check` (no necesita token) |

Más detalle: [`UPDATE_AND_UNINSTALL.es.md`](../../UPDATE_AND_UNINSTALL.es.md).

## Desinstalar un agent

```bash
norix-agent uninstall [--purge]
# o scripts/uninstall-agent.sh
```

## Cuando un nodo se cae

Tras unos 45 segundos sin respuesta, el nodo pasa a `offline` y sus aplicaciones se mueven a otro nodo. Las que tienen [volúmenes persistentes](./volumes.md) no se mueven: sus datos están en ese nodo.

> Cuando el panel arranca, espera 45 segundos antes de dar un nodo por caído: los nodos necesitan tiempo para volver a conectarse.

Los contenedores de un nodo que perdió la conexión pueden seguir funcionando allí. Norix los recuerda y, cuando el nodo vuelve:

1. Espera a que la copia nueva funcione. Si no arranca, no pierdes también la antigua.
2. Elimina la copia antigua. La nueva no se toca.

Si borras la aplicación antes de que el nodo vuelva, sigue en la lista como `deleting` y después `orphaned` hasta que el nodo confirme. Consulta [borrados atascados](../../runbooks/STUCK_DELETING.es.md).

Norix solo elimina las copias que movió él. Nunca elimina un contenedor que no conoce.

## Quitar un worker del fleet (#221)

Revocar el token deja una fila **offline / revoked** en Nodes. Para limpiarla:

1. **Drain** del nodo (AlertDialog) — espera a que sus aplicaciones funcionen en otros nodos. Las que tienen volúmenes **no** se mueven: haz un backup y después páralas.
2. En el host: `norix-agent uninstall [--purge]` (recomendado).
3. Nodes → abrir el nodo → **Revoke token** (si sigue enrollado) → **Eliminar nodo** (owner/admin; AlertDialog).
4. La API responde `FailedPrecondition` si aún hay réplicas/stacks asignados — termina el drain/stop y reintenta.
5. Los members no pueden eliminar nodos. Evento de audit: `node.deleted`.

Para volver a unirlo: **Join token** nuevo.

El nodo local del control plane no se puede eliminar.
