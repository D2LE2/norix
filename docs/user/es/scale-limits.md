# Límites de escala

Topes duros por organización (#45). Los valores por defecto son la escala que soporta Norix 1.0; súbelos con variables de entorno del control plane.

| Recurso | Default | Variable |
|---|---:|---|
| Nodos por organización | 32 | `NORIX_MAX_NODES_PER_ORG` |
| Proyectos por organización | 100 | `NORIX_MAX_PROJECTS_PER_ORG` |
| Workloads por proyecto | 100 | `NORIX_MAX_WORKLOADS_PER_PROJECT` |
| Réplicas por workload | 32 | `NORIX_MAX_REPLICAS` |
| Máximo del autoscaler | 8 | `NORIX_MAX_AUTOSCALER_REPLICAS` (también limitado por `NORIX_MAX_REPLICAS`; consulta `NORIX_AUTOSCALER_MAX`) |

Políticas de autoescalado por aplicación y su pantalla: [autoscaler.md](./autoscaler.md) (#49).

Si pasas un tope, Norix responde con un error `invalid-argument` que nombra la variable. Reinicia el control plane después de cambiar estas variables.

## Qué se prueba

- Pruebas unitarias de `limits.FromEnv`, `CheckReplicas` y el tope del autoscaler.
- La API rechaza un `replica_count` por encima del tope al crear y al actualizar.
- El alta de un nodo se rechaza cuando la organización ya tiene `NORIX_MAX_NODES_PER_ORG`.

La prueba con varios nodos está en CI (#37). Consumo de Norix: [footprint.md](./footprint.md).
