# Reinicio del Agent / control plane: adopción y acks (#315)

**English:** [`AGENT_CP_RESTART_ADOPT.md`](./AGENT_CP_RESTART_ADOPT.md)

Reiniciar el Agent o el control plane no reinicia los workloads. Ambos reconstruyen su vista a partir de los contenedores que ya corren y después reconcilian.

## Identidad

| Label del contenedor | Significado |
|---|---|
| `norix.workload_id` | Workload padre. Antes de #315 contenía el id de la réplica. |
| `norix.replica_id` | `workload_replicas.id`. Identidad del reconcile. |
| `norix.spec_hash` | Hash de los argumentos efectivos de `run`: imagen, env, puertos, límites, red, mounts. |
| `norix.generation` | `desired_generation` con la que se creó. Se compara por igualdad, nunca por orden. |

Los contenedores anteriores a #315 no tienen `replica_id` ni `spec_hash`. Se adoptan con la regla antigua (misma generation e imagen), así que actualizar el Agent no los recrea.

## Arranque del Agent

1. Escanea `docker ps -a --filter label=norix.workload_id`.
2. Envía el primer heartbeat con el inventario, un `boot_id` aleatorio y `sequence=1`.
3. Aplica el estado deseado, solo cuando el control plane ha aceptado el paso 2.

Si el escaneo falla o el control plane está caído, el Agent reintenta con backoff y jitter (de 1 s a 30 s) y no toca ningún contenedor. Tras el arranque vuelve a escanear en cada ciclo. Un escaneo fallido significa *desconocido*: ese ciclo no cambia nada.

## Qué decide el Agent

| Deseado | Contenedor | Decisión |
|---|---|---|
| run | no existe | Run |
| run | corriendo, misma spec | Noop |
| run | corriendo, misma spec, **generation nueva** (botón Deploy / Restart) | Reemplazar (rolling o recreate) |
| run | corriendo, otra spec | Reemplazar |
| run | parado, misma spec | **Start**, mismo container id |
| run | parado, otra spec | Recreate |
| mantener (`none`) | corriendo, misma imagen | Noop. Las variables editadas esperan al próximo deploy. |
| mantener (`none`) | parado, misma imagen | Start |
| mantener (`none`) | en bucle de fallos | Reportar `failed` y eliminar |
| stop | cualquiera | Parar y conservar el contenedor |
| delete / drain | cualquiera | Parar, eliminar y verificar con `inspect` |

Nunca se elige `Run` si existe un contenedor de la réplica. Si hay varios, el Agent usa el más reciente que esté corriendo, informa del resto en el error del workload y no crea otro.

## Qué adopta el control plane

Un inventario aceptado actualiza columnas observadas de `workload_replicas` (`container_id`, y `status` de vuelta a `running` si el contenedor de la generation actual está en marcha). Nunca cambia `desired_generation` ni `desired_action`.

Un inventario se descarta, con el aviso `obsolete node inventory ignored`, si su `sequence` no es más reciente para el mismo `boot_id`, o si ese `boot_id` ya fue sustituido por otro proceso del Agent.

## Contrato de ack (lo usa #293)

| Ack | Se envía cuando | Reporte |
|---|---|---|
| `stopped` | Ningún contenedor de la réplica está corriendo | `status=stopped`, `container_id` del contenedor conservado |
| `deleted` | `inspect` dice que el contenedor no existe | `status=stopped`, `container_id` vacío |

- Cada ack lleva el id de réplica y la `observed_generation` atendida. El control plane la compara por igualdad: el ack de un Stop anterior no puede completar un Delete posterior.
- Si el motor se niega a parar o eliminar, el Agent reporta `running` con un mensaje y la petición sigue pendiente.
- La fila se purga solo tras el ack de la generation vigente.
- **Pendiente en #293:** un nodo que nunca responde. Lo acordado es un timeout que termina en un estado visible `orphaned`, que resuelve el operador. Hoy el workload se queda en `deleting`.

## Comprobarlo

```bash
test/smoke/restart-adopt.sh          # 20 reinicios aleatorios contra Docker real
N=50 SEED=7 test/smoke/restart-adopt.sh
```

A mano:

```bash
docker ps --no-trunc --filter label=norix.replica_id --format '{{.ID}} {{.Names}} {{.Status}}'
sudo systemctl restart norix-agent    # o reinicia el control plane
# Después, el mismo ID. En el log del Agent: "boot inventory accepted" y ningún "running new container".
```

## Límites

- `docker rm` o un Recreate pierden la capa writable. Los volúmenes con nombre (`norix-wv-…`) sobreviven. Ver [volúmenes](../user/es/volumes.md).
- Todavía no se limpian los contenedores de workloads borrados mientras el nodo estaba offline.
- El runtime embebido (`NORIX_EMBEDDED_RUNTIME=1`) mantiene su comportamiento anterior: Stop elimina el contenedor.
