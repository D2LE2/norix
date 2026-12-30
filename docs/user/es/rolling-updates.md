# Actualizaciones sin cortes

Cuando despliegas una app que ya está en marcha, Norix arranca el contenedor nuevo antes de parar el antiguo:

1. El contenedor nuevo arranca en un puerto temporal libre.
2. Norix espera a que esté listo: por HTTP, por TCP o con tu propio comando, según las **comprobaciones de salud**.
3. El proxy envía el tráfico del dominio al contenedor nuevo.
4. El contenedor antiguo recibe la señal de parada, termina sus peticiones y se elimina.

Si el contenedor nuevo no arranca o no llega a estar listo, el antiguo sigue funcionando y el despliegue muestra el error.

## Usa un dominio

El puerto en el servidor cambia con cada actualización, porque dos contenedores no pueden usar el mismo. Un [dominio](./domains.md) siempre llega al contenedor correcto.

Si necesitas un puerto fijo, indica un **Puerto host preferido**. En ese caso Norix para el contenedor antiguo antes de arrancar el nuevo, así que hay un corte breve.

## Apps que paran antes de arrancar

| Caso | Motivo |
|---|---|
| `update_strategy` es `recreate` | Lo has elegido tú |
| La app tiene un [volumen persistente](./volumes.md) | Dos contenedores que escriben los mismos datos pueden dañarlos |
| La app tiene un puerto preferido o es un servicio público de un stack de Compose | Dos contenedores no pueden usar el mismo puerto |

El corte dura lo que tarda en arrancar el contenedor nuevo. El proxy retiene las peticiones del dominio hasta 5 segundos antes de responder con un error. Si el contenedor nuevo no arranca, Norix vuelve a arrancar el anterior.

## Varias réplicas

Un dominio reparte su tráfico entre las réplicas listas que están en el mismo servidor que la primera. Las réplicas de otros servidores todavía no reciben tráfico del dominio.

## Ajustes (pestaña Edit)

| Campo | Por defecto | Significado |
|---|---|---|
| `update_strategy` | `rolling` | `rolling` arranca antes de parar; `recreate` para antes de arrancar |
| `max_surge` | `1` | Reserva el puerto temporal. `0` junto con `max_unavailable` `0` cuenta como `1` |
| `max_unavailable` | `0` | Reservado para actualizaciones por grupos. Todavía no tiene efecto |

## Conviene saber

- Con varios servidores, un despliegue puede llevar la app a otro con más sitio, salvo que hayas elegido su servidor en **Ajustes** o tenga un volumen persistente. La copia anterior se para cuando la nueva funciona.
- Durante una actualización, la app ocupa la memoria de dos contenedores.
- Cierra las conexiones cuando tu app reciba `SIGTERM`. Docker espera 10 segundos antes de matar el contenedor.
- Para volver a una versión anterior, consulta [versiones y vuelta atrás](./releases-rollback.md).
