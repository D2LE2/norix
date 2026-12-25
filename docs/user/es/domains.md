# Dominios y TLS

> Resumen en español. La guía completa está en [inglés](../domains.md).

**Domains** → hostname → workload. El DNS debe apuntar al servidor en el que está la app.

## Estado (lista + detalle)

Lista y detalle usan el mismo status de `ListDomains` (normalizado: `pending` → `provisioning` → `active`, o `failed`). En el detalle verás:

- **Fase TLS** — en cola / aplicando edge / certificado ACME / activo / fallido
- **Último error** — solo si la API envía `last_error`
- **Reintentar** — vuelve a encolar el assign; la página hace poll hasta `active` o `failed`

## Cómo funciona

El instalador (modo Docker) arranca un solo proxy, Caddy, para tus apps **y** para el panel. Usa los puertos 80 y 443 del servidor. El agent le envía las rutas.

- **Un nombre público** (`app.example.com`) recibe un certificado de Let's Encrypt. Para eso, su DNS tiene que apuntar al servidor, y los puertos 80 y 443 tienen que estar abiertos a internet. HTTP sin cifrar redirige a HTTPS.
- **Un nombre local** (`app.localhost`, `.local`, `.lan`, `.internal`, `.test`, una dirección IP…) recibe un certificado del propio Caddy. El navegador muestra un aviso.
- Para usar siempre el certificado interno, define `NORIX_FORCE_ACME=0` en `/data/norix/source/.env`.

Si otro programa usa el puerto 80 o el 443 al instalar, Norix no arranca el proxy y te lo dice. Libera el puerto y ejecuta otra vez el instalador.

### Otros servidores

Un dominio tiene que apuntar al servidor en el que está la app. `install-agent.sh` no arranca ningún proxy, así que en cada uno de esos servidores ejecuta:

```bash
docker run -d --name norix-edge --restart unless-stopped --network host \
  -v norix_edge_data:/data -v norix_edge_config:/config \
  caddy:2.8-alpine caddy run --resume
```

## API de administración de Caddy

Norix cambia las rutas mediante la API de administración de Caddy (puerto 2019). **No tiene autenticación**: quien llegue a ella controla todos los dominios.

- Norix conserva la dirección que Caddy ya usa. Si no hay ninguna configurada, es `localhost:2019`.
- Para fijarla desde Norix, usa `NORIX_CADDY_ADMIN_LISTEN` (por ejemplo `127.0.0.1:2019`) en el agent, o en el control plane si es él quien gestiona Caddy.
- El proxy del instalador está en la red del host, así que la API solo está en `localhost`. Si usas tu propio Caddy en una red de Docker, debe escuchar en `0.0.0.0:2019` **dentro** del contenedor. Publica el puerto solo en loopback: `127.0.0.1:2019:2019`.
- **Al actualizar desde 1.0.0-beta.5 o anterior**, con Caddy en el host o en la red del host: reinicia Caddy, porque las versiones anteriores dejaban la API abierta en todas las interfaces. Compruébalo con `ss -ltnp | grep 2019`: debe mostrar `127.0.0.1`. Si ejecutas Caddy con `--resume`, define también `NORIX_CADDY_ADMIN_LISTEN`.

Guía completa de TLS en producción: [Production TLS](../production-tls.md) (EN).
