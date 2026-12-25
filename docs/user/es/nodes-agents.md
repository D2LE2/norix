# Nodos y agents

> Resumen en español. La guía completa está en [inglés](../nodes-agents.md).

El estado deseado llega en el heartbeat **y** por long-poll `WatchDesired`, así el deploy converge en ~ms–1s en vez de esperar hasta `NORIX_HEARTBEAT_SECS`. Ver [Reconcile más rápido](./faster-reconcile.md).

## Unir un nodo

1. **Regions & nodes** → join token  
2. En el worker:

```bash
curl -fsSL https://raw.githubusercontent.com/D2LE2/norix/v1.0.0-beta.5/scripts/install-agent.sh \
  | bash -s -- --version v1.0.0-beta.5 \
      --control-plane 'https://TU_CP' \
      --token 'JOIN_TOKEN'
```

Sin systemd: `--supervise none`.

El instalador comprueba **SHA256SUMS** y la firma de **cosign**, y se detiene si algo falla o no se puede descargar. Si el servidor no tiene `cosign`, descarga una versión fija, comprueba su hash y la borra al terminar. `--skip-cosign` es solo para compilaciones propias.

Volver a instalar o actualizar conserva los ajustes que hayas añadido a `/var/lib/norix-agent/agent.env`.

Si no hay socket de Docker/containerd, `install-agent.sh` imprime un **WARNING** (el enroll sigue); sin runtime este nodo no recibe builds/deploys.

Si el socket **sí** está, el agent lo monta — es potente (≈ root del host con Docker rootful). En Compose de producción el socket no va al control plane; ver [docker-socket](./docker-socket.md).

Credenciales: **Rotate token** / **Revoke token** y mTLS opcional — [Autenticación del agent](./agent-auth.md).

## Controles

Cordon · Drain · role/zone.

## Actualizar

- UI → **Update agent**  
- `norix-agent check` (sin token)  
- `norix-agent update --version v1.0.0-beta.5`  

Ver [`UPDATE_AND_UNINSTALL.md`](../../UPDATE_AND_UNINSTALL.md).

## Cuando un nodo se cae

Tras unos 45 segundos sin respuesta, el nodo pasa a `offline` y sus aplicaciones se mueven a otro nodo. Las que tienen [volúmenes persistentes](./volumes.md) no se mueven: sus datos están en ese nodo.

Los contenedores de un nodo que perdió la conexión pueden seguir funcionando allí. Norix los recuerda y, cuando el nodo vuelve:

1. Espera a que la copia nueva funcione. Si no arranca, no pierdes también la antigua.
2. Elimina la copia antigua. La nueva no se toca.

Si borras la aplicación antes de que el nodo vuelva, sigue en la lista como `deleting` y después `orphaned` hasta que el nodo confirme. Consulta [borrados atascados](../../runbooks/STUCK_DELETING.es.md).

Norix solo elimina las copias que movió él. Nunca elimina un contenedor que no conoce.

## Quitar un worker del fleet (#221)

Revocar el token deja una fila **offline / revoked** en Nodes. Para limpiarla:

1. **Drain** del nodo (AlertDialog) — espera a que los workloads se reubiquen o paren. Los volúmenes stateful **no** se mueven solos; para o haz backup antes.
2. En el host: `norix-agent uninstall [--purge]` (recomendado).
3. Nodes → abrir el nodo → **Revoke token** (si sigue enrollado) → **Eliminar nodo** (owner/admin; AlertDialog).
4. La API responde `FailedPrecondition` si aún hay réplicas/stacks asignados — termina el drain/stop y reintenta.
5. Los members no pueden eliminar nodos. Evento de audit: `node.deleted`.

Para volver a unirlo: **Join token** nuevo.

## Quitar un worker de la UI (#221)

1. **Drain** del nodo y espera a que los workloads paren o se muevan.
2. Opcional: **Revoke token** para que el agent no vuelva a conectar.
3. En el host: `norix-agent uninstall`.
4. **Eliminar nodo** (owner/admin) en el detalle — borra la fila. Bloqueado si aún hay workloads/stacks asignados.

El nodo local del control plane no se puede eliminar.
