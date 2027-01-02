# Dominios y TLS

## Añadir un dominio

1. Abre **Dominios** → **Añadir un dominio**, o la app → **Dominios**
2. Elige la app y escribe el nombre. Puedes pegar una dirección completa
3. Crea el registro DNS que muestra la página, donde compraste el dominio. La página lo comprueba sola

## Lo que necesita un dominio

La página de un dominio tiene cuatro pasos. Cuando uno falla, dice qué hacer:

- **El DNS apunta a tu nodo**: si no, el registro que hay que crear (tipo, nombre y valor). Un servicio como Cloudflare delante da otra dirección: es normal si el certificado está bien
- **El nodo recibe las visitas**: si no tiene proxy, el comando para arrancarlo
- **Certificado HTTPS**: el panel abre el dominio en su nodo. Si el puerto 443 no responde, abre los puertos 80 y 443 en el firewall
- **La app está en marcha**

La lista muestra lo primero que falta por hacer. El panel sabe la dirección de su propio servidor por `NORIX_PUBLIC_URL`. Sin ella, la página pide la IP pública del nodo.

Un dominio abre una sola app. Para pasarlo a otra, quítalo de la primera. Si el nombre lo tiene un [puerto de un sandbox](./sandboxes.md#puertos), o uno que `*.example.com` incluye, Norix dice qué sandbox es: cierra antes ese puerto. Una app no puede tener la dirección del panel.

**Quitar un dominio** lo cierra cuando el proxy lo confirma, normalmente en unos segundos. Los otros dominios de la app y el panel siguen abiertos. El registro DNS es tuyo: bórralo donde compraste el dominio.

## Demostrar que un dominio es tuyo

Desactivado por defecto: basta con que el DNS del dominio apunte a tu nodo. Actívalo si en tu panel trabaja gente que no se conoce. Sin esto, alguien podría usar un nombre que otra persona dejó olvidado en el DNS.

El propietario lo cambia al final de **Dominios**, o con `norix domain-proof on`. Entonces un dominio nuevo necesita dos registros:

1. El de siempre, que lleva las visitas a tu nodo
2. Un registro `TXT` que se llama `_norix.<dominio>`, con el valor `norix-verify=<código>` que enseña la página

Mientras el código no está, el dominio dice **Falta el código**: no abre, y Norix no pide su certificado. Norix lo mira cuando abres **Dominios** o ejecutas `norix domains`, y con **Comprobar otra vez**. El DNS puede tardar unos minutos.

- Cuando `example.com` está demostrado, sus subdominios no necesitan código
- Una vez demostrado, se queda así: un fallo del DNS no lo cierra
- Los dominios que abren cuando lo activas siguen igual. Cuando lo desactivas, los que esperan abren también
- Un nombre local, como `app.localhost`, no necesita código
- Los [puertos de los sandboxes](./sandboxes.md#puertos) y las previews también lo necesitan. Una app de Compose no guarda un nombre sin su código: el mensaje dice qué registro crear
- El código es de tu organización y de ese dominio. No es un secreto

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

El panel te avisa si un dominio está en un servidor sin proxy. Si la app tiene una copia que funciona en otro servidor con proxy, Norix pasa el dominio a ese servidor. El DNS también tiene que apuntar a él: Norix no puede cambiarlo.

## API de administración de Caddy

Norix cambia las rutas mediante la API de administración de Caddy (puerto 2019). **No tiene autenticación**: quien llegue a ella controla todos los dominios.

- Norix conserva la dirección que Caddy ya usa. Si no hay ninguna configurada, es `localhost:2019`.
- Para fijarla desde Norix, usa `NORIX_CADDY_ADMIN_LISTEN` (por ejemplo `127.0.0.1:2019`) en el agent, o en el panel si es él quien gestiona Caddy.
- El proxy del instalador está en la red del host, así que la API solo está en `localhost`. Si usas tu propio Caddy en una red de Docker, debe escuchar en `0.0.0.0:2019` **dentro** del contenedor. Publica el puerto solo en loopback: `127.0.0.1:2019:2019`.
- **Al actualizar desde 1.0.0-beta.5 o anterior**, con Caddy en el host o en la red del host: reinicia Caddy, porque las versiones anteriores dejaban la API abierta en todas las interfaces. Compruébalo con `ss -ltnp | grep 2019`: debe mostrar `127.0.0.1`. Si ejecutas Caddy con `--resume`, define también `NORIX_CADDY_ADMIN_LISTEN`.

## Consejos

- Si el panel está detrás de TLS, ábrelo con la dirección pública que mostró el instalador (`NORIX_PUBLIC_URL`).
- Después de cambiar una ruta, espera unos segundos a que se aplique. Mira la fase de TLS en el detalle, no solo el campo de error.
- Instalación completa con HTTPS: [TLS en producción](./production-tls.md).
