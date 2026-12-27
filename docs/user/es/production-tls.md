# TLS en producción

Un solo recorrido: nombre → DNS → certificados → panel con HTTPS → dominios de las apps. Sirve para las instalaciones **Docker** y **bare**.

El panel escucha en HTTP sin cifrar (`HTTP_ADDR`). Pon TLS delante: el instalador lo hace con `--panel-domain`, o usa tu propio Caddy o nginx. No publiques el panel en internet por HTTP.

**Primer administrador (#6):** hace falta el [token de instalación](./getting-started.md#1-primer-administrador). Además, Norix solo lo permite desde el propio servidor, por HTTPS (con `X-Forwarded-Proto: https` de un proxy del mismo servidor o de `NORIX_TRUSTED_PROXIES`) o con `NORIX_ALLOW_INSECURE_BOOTSTRAP=1`. Es mejor terminar esta guía, o abrir un túnel SSH, antes de crear la cuenta.

## 1. Elige los nombres

| Nombre | Ejemplo | Para qué |
|---|---|---|
| Panel y API | `norix.example.com` | Dashboard y API Connect |
| Apps | `*.apps.example.com` o un nombre por app | Dominios de tus apps |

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
| `norix.example.com` A/AAAA | Servidor del panel (o balanceador) |
| Nombres de las apps, A/AAAA o CNAME | Servidor del proxy (a menudo el mismo VPS) |

Espera a que el DNS se propague antes de pedir certificados.

## 3. Certificados del panel

### Opción A: el instalador (modo Docker)

Apunta el DNS del panel al servidor, abre los puertos **80** y **443** y ejecuta:

```bash
curl -fsSL …/get-norix.sh | bash -s -- \
  --panel-domain norix.example.com \
  --acme-email ops@example.com
```

El panel y las apps comparten un proxy (Caddy) y reciben sus certificados de Let's Encrypt. También puedes ejecutarlo en un servidor que ya tiene Norix: conserva tus datos y añade el dominio.

Para usar otra autoridad de certificación, pon en `NORIX_ACME_CA` la URL de su directorio. Si su propio certificado es privado, deja el certificado raíz donde el contenedor `edge` pueda leerlo y pon esa ruta en `NORIX_EDGE_CA_FILE`.

### Opción B: tu propio proxy

El panel escucha solo en local y Caddy o nginx pone el TLS.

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

## 4. Certificados de las apps

1. Crea el dominio en el panel ([Dominios](./domains.md)) y elige la app.
2. Apunta el DNS de ese nombre al servidor donde corre la app.
3. En modo Docker, el proxy pide el certificado él solo. En modo bare, o en otros servidores, [arranca antes el proxy](./domains.md#otros-servidores).

## 5. Comprueba

```bash
curl -sfI https://norix.example.com/healthz
curl -sf https://norix.example.com/status | jq .
# Navegador: entra por https://… (no http://), con el mismo NORIX_WEB_ORIGIN
```

El dominio de la app debe mostrar un certificado válido y llegar a ella.

## 6. Qué está probado

| | CI | A mano |
|---|---|---|
| El instalador abre el panel y una app con HTTPS, también después de reiniciar el proxy | Con una autoridad de prueba (Pebble) | — |
| Añadir y quitar un dominio sin cerrar los demás | Sí | — |
| Un certificado real de Let's Encrypt, sus límites y su renovación (la hace Caddy) | No | [#595](https://github.com/D2LE2/norix/issues/595) |

Por eso HTTPS está en **Beta** hasta que se haga esa prueba.

## Relacionado

- [Dominios y TLS](./domains.md)
- [Solución de problemas](./troubleshooting.md)
- [Instalación bare](../../runbooks/BARE_INSTALL.es.md)
- [Instalación con 3 nodos](../../runbooks/BETA1_3NODE_INSTALL.md)
