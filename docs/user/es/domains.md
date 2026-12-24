# Dominios y TLS

> Resumen en español. La guía completa está en [inglés](../domains.md).

**Domains** → hostname → workload. DNS debe apuntar a tu edge/CP. Con Caddy/ACME, el certificado se solicita solo (según la instalación).

## Estado (lista + detalle)

Lista y detalle usan el mismo status de `ListDomains` (normalizado: `pending` → `provisioning` → `active`, o `failed`). En el detalle verás:

- **Fase TLS** — en cola / aplicando edge / certificado ACME / activo / fallido
- **Último error** — solo si la API envía `last_error`
- **Reintentar** — vuelve a encolar el assign; la página hace poll hasta `active` o `failed`

## API de administración de Caddy

Norix cambia las rutas mediante la API de administración de Caddy (puerto 2019). **No tiene autenticación**: quien llegue a ella controla todos los dominios.

- Norix conserva la dirección que Caddy ya usa. Si no hay ninguna configurada, es `localhost:2019`.
- Para fijarla desde Norix, usa `NORIX_CADDY_ADMIN_LISTEN` (por ejemplo `127.0.0.1:2019`) en el agent, o en el control plane si es él quien gestiona Caddy.
- En un contenedor, Caddy debe escuchar en `0.0.0.0:2019` **dentro** del contenedor. Publica el puerto solo en loopback: `127.0.0.1:2019:2019`.
- **Al actualizar desde 1.0.0-beta.5 o anterior**, con Caddy en el host o en la red del host: reinicia Caddy, porque las versiones anteriores dejaban la API abierta en todas las interfaces. Compruébalo con `ss -ltnp | grep 2019`: debe mostrar `127.0.0.1`. Si ejecutas Caddy con `--resume`, define también `NORIX_CADDY_ADMIN_LISTEN`.

Guía completa de TLS en producción: [Production TLS](../production-tls.md) (EN).
