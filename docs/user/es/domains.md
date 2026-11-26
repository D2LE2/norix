# Dominios y TLS

> Resumen en español. La guía completa está en [inglés](../domains.md).

**Domains** → hostname → workload. DNS debe apuntar a tu edge/CP. Con Caddy/ACME, el certificado se solicita solo (según la instalación).

## Estado (lista + detalle)

Lista y detalle usan el mismo status de `ListDomains` (normalizado: `pending` → `provisioning` → `active`, o `failed`). En el detalle verás:

- **Fase TLS** — en cola / aplicando edge / certificado ACME / activo / fallido
- **Último error** — solo si la API envía `last_error`
- **Reintentar** — vuelve a encolar el assign; la página hace poll hasta `active` o `failed`

Guía completa de TLS en producción: [Production TLS](../production-tls.md) (EN).
