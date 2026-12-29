# Aplicación atascada en `deleting` u `orphaned`

[English](./STUCK_DELETING.md)

Norix quita una aplicación de la lista solo cuando su nodo confirma que el contenedor ya no existe. Si sigue ahí, falta alguna confirmación.

| Qué ves | Causa | Qué hacer |
|---|---|---|
| `deleting` unos segundos | Normal | Esperar |
| `deleting` hasta 2 minutos, aplicación con dominio | El proxy no ha confirmado que quitó la ruta | Esperar: a los 2 minutos la purga sigue sin él. Después, revisa Caddy |
| `deleting` con un mensaje de error | Docker se niega a parar o eliminar el contenedor | Corrige la causa en el nodo. El Agent reintenta |
| `deleting`, nodo online, sin error | El Agent no informa | `journalctl -u norix-agent` en el nodo |
| `orphaned` | El nodo está desconectado. También puede ser el nodo donde estaba la aplicación antes de moverse | Ver abajo |

## `orphaned`

El nodo lleva desconectado más de `NORIX_DELETE_ORPHAN_AFTER` (por defecto `5m`, se configura en el control plane).

1. **Si el nodo puede volver, haz que vuelva.** El Agent recibe el borrado pendiente, elimina el contenedor y la fila desaparece. No hace falta nada más.
2. **Si el nodo está perdido**, abre la aplicación y elige **Eliminar de todos modos**, o llama a la API:

   ```bash
   curl -X POST "$NORIX_URL/api/v1.WorkloadService/DeleteWorkload" \
     -H "Authorization: Bearer $NORIX_TOKEN" -H 'Content-Type: application/json' \
     -d '{"id":"<id de la aplicación>","force":true}'
   ```

   La API responde `failed_precondition` si la aplicación no está `orphaned`.

Quitar el nodo de Norix también libera sus borrados pendientes.

## Limpiar después de un borrado forzado

Si el nodo vuelve a encenderse, el contenedor puede arrancar con él. Norix no elimina contenedores que no conoce: tras restaurar una base de datos, eso borraría aplicaciones sanas. Elimínalo a mano, en el nodo:

```bash
docker ps -a --filter label=norix.workload_id=<id de la aplicación>
docker rm -f <contenedor>
```

La auditoría guarda el nodo y el contenedor de cada borrado forzado (`workload.force_deleted`, campo `unconfirmed_containers`).
