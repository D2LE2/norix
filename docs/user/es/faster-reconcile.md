# Cambios más rápidos (#44)

Antes, un cambio solo llegaba al nodo con el aviso periódico del agent (cada **10 s** por defecto). Después de desplegar o parar una aplicación, podías esperar todo ese tiempo.

## Cómo funciona

El agent abre `WatchDesired`, una petición que espera respuesta, además de sus avisos:

1. El control plane responde en cuanto cambia lo que ese nodo debe ejecutar, o al cabo de unos 25 s.
2. Las acciones que cambian algo (crear, actualizar o borrar aplicaciones, y las de Compose) despiertan a los agents que esperan.
3. Si se corta la conexión, el agent lo intenta de nuevo, cada vez con más espera. Una huella del estado evita aplicar dos veces lo mismo.

## Tiempo de espera aproximado

| Vía | Espera típica después de un cambio |
|---|---|
| Solo avisos (antes) | 0–10 s (`NORIX_HEARTBEAT_SECS`) |
| `WatchDesired` (ahora) | De decenas de milisegundos a 1 s en una red local sana |

Para medirlo, despliega y busca `watch desired` en los logs del agent. Compara la hora de la respuesta de la API con la del contenedor en marcha.

## Configuración

| Variable | Dónde | Por defecto | Significado |
|---|---|---|---|
| `NORIX_HEARTBEAT_SECS` | agent | `10` | Avisos de que el nodo sigue vivo y de lo que puede hacer |
| `NORIX_WATCH_DESIRED` | agent | activo | Con `0` o `false` se usan solo los avisos |
| `NORIX_WATCH_TIMEOUT_SECS` | agent | `25` (máximo `30`) | Cuánto espera cada petición; el control plane aplica el mismo rango |
| Límite de espera | control plane | el de la petición, 25 s | Máximo en el servidor |

Los avisos siguen siendo necesarios para saber si el nodo está vivo. `WatchDesired` solo hace que los cambios lleguen antes.
