# Límites de escala

Topes duros por organización (#45). Los valores por defecto son la escala que soporta Norix 1.0; súbelos con variables de entorno del panel.

| Recurso | Default | Variable |
|---|---:|---|
| Nodos por organización | 32 | `NORIX_MAX_NODES_PER_ORG` |
| Proyectos por organización | 100 | `NORIX_MAX_PROJECTS_PER_ORG` |
| Apps por proyecto | 100 | `NORIX_MAX_WORKLOADS_PER_PROJECT` |
| Réplicas por app | 32 | `NORIX_MAX_REPLICAS` |
| Máximo del autoscaler | 8 | `NORIX_MAX_AUTOSCALER_REPLICAS` (también limitado por `NORIX_MAX_REPLICAS`; consulta `NORIX_AUTOSCALER_MAX`) |

Políticas de autoescalado por app y su pantalla: [autoscaler.md](./autoscaler.md) (#49).

Si pasas un tope, Norix responde con un error `invalid-argument` que nombra la variable. Reinicia el panel después de cambiar estas variables.

## Qué se prueba

- Pruebas unitarias de `limits.FromEnv`, `CheckReplicas` y el tope del autoscaler.
- La API rechaza un `replica_count` por encima del tope al crear y al actualizar.
- El alta de un nodo se rechaza cuando la organización ya tiene `NORIX_MAX_NODES_PER_ORG`.
- 32 nodos y 100 apps a la vez, durante una hora, con nodos simulados: [resultados](./footprint.md#100-apps-y-32-nodos) (#679). CI repite tres minutos.

La prueba con varios nodos está en CI (#37). Consumo de Norix: [footprint.md](./footprint.md).
