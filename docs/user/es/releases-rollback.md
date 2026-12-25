# Historial de versiones y vuelta atrás

Norix guarda una copia de cada versión de una aplicación: la primera y una más por cada despliegue. La copia tiene la imagen, las variables, el puerto y los límites de procesador y memoria. No tiene las probes, los volúmenes ni el número de réplicas.

Cuando falla una actualización, la página de la aplicación dice si la versión anterior sigue funcionando y tiene un botón que abre esta lista.

## En el panel

1. Abre la aplicación → **Despliegues**. La versión más nueva está arriba, con la marca **latest**.
2. Elige una versión anterior → **Roll back** → confirma.

Norix despliega otra vez esa versión, con la misma [actualización sin corte](./rolling-updates.md). Los valores de las variables nunca se muestran, pero también vuelven.

> - Volver atrás no deshace cambios en tus datos. Si la versión nueva cambió las tablas de una base de datos, restaura una [copia](./databases.md#backups).
> - Usa una etiqueta distinta o un digest (`@sha256:…`) para cada versión. Si reutilizas una etiqueta como `latest`, puede que la imagen antigua ya no exista.

## API

- `WorkloadService.ListWorkloadReleases`: el historial. `limit` es opcional.
- `WorkloadService.RollbackWorkload`: `workload_id` y `release_id`. Necesita el rol owner o admin.

## Ajustes del control plane

| Variable | Por defecto | Significado |
|---|---|---|
| `NORIX_RELEASE_RETENTION` | `10` | Versiones que se guardan de cada aplicación, de 1 a 100. Las más antiguas se borran |
| `NORIX_AUTO_ROLLBACK` | desactivado | Con `1`, un despliegue que falla vuelve solo a la versión anterior. Lo hace una vez: si falla la vuelta atrás, no empieza otra |
