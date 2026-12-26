# Nodos y agents

Los agents son procesos que corren en tus máquinas: se registran en el panel, le dicen que siguen vivos y mantienen los contenedores como deben estar.

Lo que cada nodo debe ejecutar llega en su aviso periódico **y** al momento, con `WatchDesired`, así un despliegue llega en menos de un segundo en vez de esperar hasta `NORIX_HEARTBEAT_SECS`. Ver [Cambios más rápidos](./faster-reconcile.md).

## Unir un nodo

1. **Nodos** → **Conectar un nodo**. La página tiene el comando, con una clave que sirve una vez, durante una hora.
2. Entra en tu servidor como root y pégalo:

```bash
curl -fsSL https://raw.githubusercontent.com/D2LE2/norix/v1.0.0-rc.1/scripts/install-agent.sh \
  | bash -s -- --version v1.0.0-rc.1 \
      --control-plane 'https://TU_CP' \
      --token 'JOIN_TOKEN'
```

Sin systemd: `--supervise none`.

El instalador comprueba **SHA256SUMS** y la firma de **cosign**, y se detiene si algo falla o no se puede descargar. Si el servidor no tiene `cosign`, descarga una versión fija, comprueba su hash y la borra al terminar. `--skip-cosign` es solo para compilaciones propias.

Volver a instalar o actualizar conserva los ajustes que hayas añadido a `/var/lib/norix-agent/agent.env`.

Si no hay socket de Docker/containerd, `install-agent.sh` imprime un **WARNING** (el nodo se añade igual); sin runtime este nodo no recibe construcciones ni despliegues.

Si el socket **sí** está, el agent lo monta — es potente (≈ root del host con Docker rootful). En Compose de producción el socket no va al panel; ver [docker-socket](./docker-socket.md).

3. La página espera y dice cuándo se conecta el servidor y si puede ejecutar apps.

Para dar un nombre al nodo, o usar otra dirección del panel, abre **Más opciones**. Su clave y su certificado están en el nodo → **Ajustes** → **Más opciones** ([Autenticación del agent](./agent-auth.md)).

## La página de un nodo

Dice lo que ejecuta el nodo y, de cada cosa, si se mueve o se queda cuando lo vacías. Si el nodo no responde, dice qué comprobar.

- **Pausar**: no recibe apps nuevas.
- **Vaciar**: mueve sus apps a otros nodos y no recibe nuevas. Cada copia antigua sigue en marcha hasta que la nueva funciona, así que la app no se corta; su dirección cambia, porque lleva la IP y el puerto del nodo. Sin otro nodo, no se para nada. Las apps con [volúmenes persistentes](./volumes.md), las apps con Compose y las bases de datos se quedan, porque sus datos están en el nodo. Norix dice cuáles son antes de que confirmes.
- **Volver a usar**: recibe apps otra vez.
- **Zona** (en **Ajustes**): una app que pide esta zona va primero a este nodo.

## Actualizar los agents

Usa en los agents la misma versión que en el panel.

| Vía | Cómo |
|---|---|
| **Panel** | La página del nodo dice cuándo tiene una versión distinta de la del panel → **Actualizar**. El agent se actualiza solo en unos segundos |
| **CLI en el nodo** | `norix-agent update --version v1.0.0-rc.1` o `install-agent.sh --update --version …` |
| **Comprobación** | `norix-agent check` (no necesita token) |

Más detalle: [`UPDATE_AND_UNINSTALL.es.md`](../../UPDATE_AND_UNINSTALL.es.md).

## Desinstalar un agent

```bash
norix-agent uninstall [--purge]
# o scripts/uninstall-agent.sh
```

## Cuando un nodo se cae

Tras unos 45 segundos sin respuesta, el nodo aparece **sin conexión** y sus apps se mueven a otro nodo. Las que tienen [volúmenes persistentes](./volumes.md) no se mueven: sus datos están en ese nodo.

> Cuando el panel arranca, espera 45 segundos antes de dar un nodo por caído: los nodos necesitan tiempo para volver a conectarse.

Los contenedores de un nodo que perdió la conexión pueden seguir funcionando allí. Norix los recuerda y, cuando el nodo vuelve:

1. Espera a que la copia nueva funcione. Si no arranca, no pierdes también la antigua.
2. Elimina la copia antigua. La nueva no se toca.

Si borras la app antes de que el nodo vuelva, sigue en la lista como `deleting` y después `orphaned` hasta que el nodo confirme. Consulta [borrados atascados](../../runbooks/STUCK_DELETING.es.md).

Norix solo elimina las copias que movió él. Nunca elimina un contenedor que no conoce.

## Quitar un nodo de Norix (#221)

Revocar el token deja una fila **sin conexión o sin permiso** en **Nodos**. Para limpiarla:

1. **Vacía** el nodo y espera a que su página diga que está vacío. Lo que tiene sus datos allí **no** se mueve: haz una copia y después bórralo.
2. En el host: `norix-agent uninstall [--purge]` (recomendado).
3. Abre el nodo → **Ajustes** → **Eliminar nodo** (owner o admin).
4. Mientras el nodo tenga una app, una app de Compose o una base de datos, Norix no lo quita, y el mensaje dice cuáles (`FailedPrecondition` en la API).
   Desde una terminal: `norix nodes drain <nodo>` y después `norix nodes delete <nodo> --yes` ([CLI](./cli.md)).
5. Los members no pueden eliminar nodos. Evento de audit: `node.deleted`.

Para volver a unirlo, usa **Conectar un nodo**.

El nodo local del panel no se puede eliminar.
