# Proyectos y workloads

> Resumen en español. La guía completa está en [inglés](../projects-workloads.md).

**Proyecto** = agrupación de apps. **Entorno** = etapa dentro del proyecto (`production`, `staging`, …). **Workload** = aplicación desplegable (imagen, Git, Compose, etc.).

Jerarquía: **Proyecto → Entorno → Aplicación**.

1. **Projects** → crear proyecto (incluye entorno `production` por defecto)
2. Abrir el proyecto → elegir entorno en las pestañas → crear workload  
3. Deploy / logs / dominios desde la ficha del workload; pestaña **Releases** para rollback ([guía](./releases-rollback.md)); **Edit** → update strategy ([rolling](./rolling-updates.md))

### Variables de entorno (dashboard)

1. **Crear** — Projects → **New application** (imagen o git) → **Environment variables** → **Add** → clave/valor (p. ej. `FOO` / `secret`) → Create.
2. **Ver** — Application → **Summary**: keys con valor `********` (nunca plaintext).
3. **Editar** — pestaña **Edit** → cambiar el valor o dejar `********` para conservar el secreto → **Save changes**. Quitar la fila elimina esa key.

Se guardan cifradas en reposo; la API trata `********` como “sin cambio”.

**Import `.env`** — Edit → **Import .env** fusiona claves (luego Save).

**Reveal** — solo owner/admin; carga plaintext y escribe `workload.env_revealed` en auditoría.

- **Nuevo entorno** — botón en la ficha del proyecto; slug derivado del nombre.
- **Borrar entorno** — solo si no quedan aplicaciones (no borres `production` si es el único).

Variables por entorno (mapas distintos staging/prod): pendiente; las env vars siguen siendo por workload.

Antes de retirar un nodo: **drain**. Workloads con [volúmenes persistentes](./volumes.md) quedan fijados al nodo; el drain solo avisa. Los secrets no van en Git.

Las **env del workload se cifran en reposo** (AES-GCM, `NORIX_BUILD_SECRETS_KEY`). API/UI muestran `********`; el agent recibe el valor real al aplicar contenedores. Rotación de key: [S7 operations](../../runbooks/S7_OPERATIONS.md).
