# Autoscaler (#49)

> **Beta**, desactivado por defecto.

Cambia el número de réplicas de una aplicación según su carga. El control plane **líder** lo revisa cada 10 s si `NORIX_AUTOSCALER=1`.

## Activarlo

```bash
# control plane
export NORIX_AUTOSCALER=1
# valores generales, opcionales
export NORIX_AUTOSCALER_MIN=1
export NORIX_AUTOSCALER_MAX=8          # también limitado por NORIX_MAX_AUTOSCALER_REPLICAS (#45)
export NORIX_AUTOSCALER_CPU_TARGET=70
export NORIX_AUTOSCALER_MEM_TARGET=0   # % de memoria usada del nodo; 0 = desactivado
export NORIX_AUTOSCALER_RPS_TARGET=0
export NORIX_AUTOSCALER_COOLDOWN_MS=30000
# con NORIX_AUTOSCALER_ALL=0, cada aplicación debe pedirlo con NORIX_AUTOSCALE=1
```

## Ajustes de cada aplicación

Son **variables de la aplicación** (con `UpdateWorkload` o en **Configuración** → Autoscaler):

| Variable | Significado |
|---|---|
| `NORIX_AUTOSCALE` | `1` / `0`: activar o excluir |
| `NORIX_AUTOSCALE_MIN` / `_MAX` | Mínimo y máximo de réplicas |
| `NORIX_AUTOSCALE_CPU_TARGET` | Sube cuando la CPU del nodo pasa de este % |
| `NORIX_AUTOSCALE_MEM_TARGET` | Sube cuando la memoria usada del nodo pasa de este % |
| `NORIX_AUTOSCALE_RPS_TARGET` | Sube cuando la métrica `workload_rps` o `workload_http_rps` pasa de este valor |
| `NORIX_AUTOSCALE_COOLDOWN_MS` | Tiempo mínimo entre dos cambios |

## Qué mira

- CPU: `cpu_usage_percent` del nodo asignado, o la métrica `node_cpu_usage_percent`
- Memoria: `(memory_total_mb - memory_free_mb) / memory_total_mb`, o la métrica `node_memory_usage_percent`
- Peticiones por segundo: la última muestra de `workload_rps` o `workload_http_rps` con la etiqueta `workload_id`

## Subir y bajar sin parar

El tiempo mínimo entre cambios evita bajar justo después de subir, y al revés. Test: `go test ./internal/autoscaler/ -count=1` (`TestFlappingBlockedByCooldown`).

## Límites

El máximo no puede pasar de `NORIX_MAX_AUTOSCALER_REPLICAS` ni de `NORIX_MAX_REPLICAS`: consulta [Límites de escala](./scale-limits.md).
