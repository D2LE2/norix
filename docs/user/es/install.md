# Instalar Norix

Norix tiene dos partes. El **panel** es el panel y la API. El **agent** está en cada servidor que ejecuta tus apps. Un mismo servidor puede tener los dos.

## Qué necesitas

- Un servidor Linux (amd64 o arm64) con acceso root. Lo mejor es un Ubuntu o Debian normal.
- Unos 2 GB de memoria y 10 GB de disco libre. Los builds necesitan más.
- El puerto `8000` libre para el panel, y el `80` y el `443` para tus apps.
- Un dominio, si quieres HTTPS.

> Esta es una versión candidata. Pruébala en un servidor nuevo, no en uno que ya tenga algo importante.

## Elige cómo instalarlo

| | Con Docker | Sin Docker (bare) |
|---|---|---|
| Qué se ejecuta | Panel, Postgres y agent, en contenedores | El panel como servicio del sistema y el Postgres de tu distribución |
| Ejecuta apps | Sí, en el mismo servidor | Cuando [añadas un servidor](./nodes-agents.md) con Docker |
| Sin apps en este servidor | Añade `--hosted`: [modo alojado](./hosted-mode.md) | Es lo normal, hasta que añadas un agent. Para asegurarlo: [modo alojado](./hosted-mode.md) |
| Necesita | Docker. Si falta, lo pone el instalador | systemd |

## Instalar con Docker

```bash
curl -fsSL https://d2le2.github.io/norix/install.sh | sudo bash
```

La primera vez construye las imágenes en tu servidor, así que tarda varios minutos.

Con dominio y HTTPS para el panel (el registro DNS ya debe apuntar al servidor):

```bash
curl -fsSL https://d2le2.github.io/norix/install.sh \
  | sudo bash -s -- --panel-domain norix.example.com --acme-email tu@example.com
```

## Instalar sin Docker

```bash
curl -fsSL https://d2le2.github.io/norix/install.sh | sudo bash -s -- --mode bare
```

Descarga el programa de la release y comprueba su suma SHA256 y su firma antes de ejecutarlo. En un contenedor o una máquina sin systemd, añade `--supervise none`.

## Qué hace el instalador

1. Copia el código de la versión en `/data/norix/source`.
2. Crea las contraseñas y la clave de cifrado. Con Docker están en `/data/norix/source/.env`; sin Docker, en `/etc/norix/control-plane.env`. **Guarda una copia de ese fichero en otro sitio**: sin él no podrás volver a leer tus secretos.
3. Arranca Postgres y el panel, y espera a que el panel responda.
4. Muestra la dirección del panel y el **código de instalación**.

Puedes ejecutar el mismo comando otra vez. Conserva tu configuración.

## Cambiar un ajuste

Escribe la variable en el fichero de configuración y vuelve a arrancar Norix:

```bash
# Docker: /data/norix/source/.env
cd /data/norix/source
sudo docker compose --env-file .env -f deploy/norix/docker-compose.prod.yml up -d

# Sin Docker: /etc/norix/control-plane.env
sudo systemctl restart norix-control-plane
```

Si el panel tiene dominio propio, añade `-f deploy/norix/docker-compose.panel-tls.yml` después del primer fichero `-f`.

Con Docker, el mismo fichero tiene los ajustes del agente de este servidor. Un ajuste que es la ruta de un fichero, como `NORIX_TLS_CERT`, necesita además ese fichero dentro del contenedor.

## Comprueba que funciona

```bash
curl -sf http://127.0.0.1:8000/healthz
```

Después abre la dirección que mostró el instalador y crea el primer administrador con el código de instalación: [primeros pasos](./getting-started.md).

Si todavía no tienes HTTPS, abre el panel por un túnel, para que tu contraseña no viaje sin cifrar:

```bash
ssh -L 8000:127.0.0.1:8000 usuario@TU_SERVIDOR
# y abre http://127.0.0.1:8000
```

## Lee antes el script

El script es [`get-norix.sh`](../../../scripts/get-norix.sh). La copia de la web es el mismo fichero, con la versión de la última release. Para verlo antes de ejecutarlo:

```bash
curl -fsSL https://d2le2.github.io/norix/install.sh -o install.sh
less install.sh
sudo bash install.sh
```

Para instalar otra versión, usa `sudo NORIX_REF=v1.0.0 bash install.sh`, con la etiqueta que quieras.

## Siguiente

- [Primeros pasos](./getting-started.md): crea el administrador y despliega una app.
- [Añadir servidores](./nodes-agents.md).
- [HTTPS para el panel](./production-tls.md).
- [Actualizar y desinstalar](../../UPDATE_AND_UNINSTALL.md).
