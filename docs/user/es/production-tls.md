# TLS en producción

> Resumen en español. La guía completa está en [inglés](../production-tls.md).

**Bootstrap del primer admin (#6):** con el [código de instalación](./getting-started.md#1-primer-admin), y solo por loopback, HTTPS (`X-Forwarded-Proto: https` de un proxy en el mismo host o en `NORIX_TRUSTED_PROXIES`) o `NORIX_ALLOW_INSECURE_BOOTSTRAP=1`. Preferible terminar TLS (esta guía) o un túnel SSH antes de crear el owner.

Resumen:

1. Elige `norix.ejemplo.com` (panel) y hostnames de apps.
2. DNS A/AAAA → VPS / edge; abre **:80** y **:443**.
3. Instalador con panel HTTPS (#26):
   `get-norix.sh --panel-domain norix.ejemplo.com --acme-email ops@ejemplo.com`
   El panel y las apps comparten un solo proxy (Caddy). También puedes ejecutarlo en un servidor que ya tiene Norix: conserva tus datos y añade el dominio.
4. O pon tu propio Caddy/nginx delante del CP (`HTTP_ADDR=127.0.0.1:…`).
5. Alinea `NORIX_PUBLIC_URL` / `NORIX_WEB_ORIGIN` / CORS con `https://…`.
6. Dominios de las apps: [Dominios y TLS](./domains.md).

Verifica: `curl -sfI https://norix.ejemplo.com/healthz`.
