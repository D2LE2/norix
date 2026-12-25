# TLS en producción

Un solo recorrido: nombre → DNS → certificados → panel con HTTPS → dominios de las aplicaciones. Sirve para las instalaciones **Docker** y **bare**.

El control plane escucha en HTTP sin cifrar (`HTTP_ADDR`). Pon TLS delante: el instalador lo hace con `--panel-domain`, o usa tu propio Caddy o nginx. No publiques el panel en internet por HTTP.

**Primer administrador (#6):** hace falta el [token de instalación](./getting-started.md#1-primer-administrador). Además, Norix solo lo permite desde el propio servidor, por HTTPS (con `X-Forwarded-Proto: https` de un proxy del mismo servidor o de `NORIX_TRUSTED_PROXIES`) o con `NORIX_ALLOW_INSECURE_BOOTSTRAP=1`. Es mejor terminar esta guía, o abrir un túnel SSH, antes de crear la cuenta.

## 1. Elige los nombres

| Nombre | Ejemplo | Para qué |
|---|---|---|
| Panel y API | `norix.example.com` | Dashboard y API Connect |
| Aplicaciones | `*.apps.example.com` o un nombre por aplicación | Dominios de tus aplicaciones |

El instalador escribe estas variables:

```bash
NORIX_PUBLIC_URL=https://norix.example.com
NORIX_WEB_ORIGIN=https://norix.example.com
CORS_ALLOWED_ORIGINS=https://norix.example.com
```

Permitir cualquier origen (`*`) en CORS necesita `NORIX_CORS_ALLOW_WILDCARD=1`. Evítalo en producción.

## 2. DNS

| Registro | Destino |
|---|---|
| `norix.example.com` A/AAAA | Servidor del control plane (o balanceador) |
| Nombres de las aplicaciones, A/AAAA o CNAME | Servidor del proxy (a menudo el mismo VPS) |

Espera a que el DNS se propague antes de pedir certificados.

## 3. Certificados del panel

### Opción A: el instalador (modo Docker)

Apunta el DNS del panel al servidor, abre los puertos **80** y **443** y ejecuta:

```bash
curl -fsSL …/get-norix.sh | bash -s -- \
  --panel-domain norix.example.com \
  --acme-email ops@example.com
```

El panel y las aplicaciones comparten un proxy (Caddy) y reciben sus certificados de Let's Encrypt. También puedes ejecutarlo en un servidor que ya tiene Norix: conserva tus datos y añade el dominio.

Para usar otra autoridad de certificación, pon en `NORIX_ACME_CA` la URL de su directorio. Si su propio certificado es privado, deja el certificado raíz donde el contenedor `edge` pueda leerlo y pon esa ruta en `NORIX_EDGE_CA_FILE`.

### Opción B: tu propio proxy

El control plane escucha solo en local y Caddy o nginx pone el TLS.

```bash
# control-plane.env / Compose
HTTP_ADDR=127.0.0.1:8080   # en modo bare suele ser :8000
NORIX_PUBLIC_URL=https://norix.example.com
NORIX_WEB_ORIGIN=https://norix.example.com
```

Un Caddy mínimo, en Docker o en el servidor:

```caddy
norix.example.com {
  reverse_proxy 127.0.0.1:8080
}
```

El proxy pide el certificado a Let's Encrypt por ACME (HTTP-01 en el puerto 80, o DNS-01).

### Lista para el modo Docker

1. Instala con `get-norix.sh`, mejor con `--panel-domain` y `--acme-email`.
2. Apunta el DNS al servidor y abre los puertos 80 y 443.
3. O pon tu propio Caddy o nginx delante de `NORIX_HTTP_PORT` (por defecto `8000`).
4. Abre `https://norix.example.com`. Los orígenes de cookies y CORS deben ser los de HTTPS.

### Lista para el modo bare

1. Instala con `--mode bare` ([`BARE_INSTALL.es.md`](../../runbooks/BARE_INSTALL.es.md)).
2. Usa `HTTP_ADDR=127.0.0.1:8000`.
3. Caddy o nginx del sistema → ese puerto, con un certificado real.
4. Pon en `NORIX_PUBLIC_URL` y `NORIX_WEB_ORIGIN` la dirección HTTPS.

## 4. Certificados de las aplicaciones

1. Crea el dominio en el panel ([Dominios](./domains.md)) y elige la aplicación.
2. Apunta el DNS de ese nombre al servidor donde corre la aplicación.
3. En modo Docker, el proxy pide el certificado él solo. En modo bare, o en otros servidores, [arranca antes el proxy](./domains.md#otros-servidores).

## 5. Comprueba

```bash
curl -sfI https://norix.example.com/healthz
curl -sf https://norix.example.com/status | jq .
# Navegador: entra por https://… (no http://), con el mismo NORIX_WEB_ORIGIN
```

El dominio de la aplicación debe mostrar un certificado válido y llegar a ella.

## Relacionado

- [Dominios y TLS](./domains.md)
- [Solución de problemas](./troubleshooting.md)
- [Instalación bare](../../runbooks/BARE_INSTALL.es.md)
- [Instalación con 3 nodos](../../runbooks/BETA1_3NODE_INSTALL.md)
