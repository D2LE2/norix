# Se ha perdido el servidor del panel

[English](./DISASTER_RECOVERY.md)

Cómo volver a tener el panel en un servidor nuevo, con una copia. Mientras tanto, las apps de los demás nodos siguen funcionando, y Norix no las reinicia.

| | Objetivo | Por qué |
|---|---|---|
| **Lo que puedes perder** (RPO) | 24 horas | Lo que cambió en el panel desde la última copia. Con la copia diaria de abajo |
| **Lo que se tarda** (RTO) | 1 hora | Con un servidor nuevo listo, estos dos archivos y esta página. El simulacro mide solo la parte de Norix: segundos |

No devuelve lo que solo estaba en el servidor perdido: sus apps con volúmenes, y sus bases de datos sin copia en otro sitio. Para esas, elige [un sitio fuera para las copias](../user/es/ops.md#dónde-se-guardan) y activa las automáticas.

## Cada día

Necesitas dos archivos, y **ninguno puede estar solo en el servidor del panel**:

1. **El archivo de ajustes**: `/data/norix/source/.env` con Docker, `/etc/norix/control-plane.env` sin él. Tiene `NORIX_BUILD_SECRETS_KEY`: sin esa clave nadie puede leer las variables y contraseñas de la copia. Cambia poco, así que basta una copia en un gestor de contraseñas.
2. **Una copia del panel.** Norix no la hace por su cuenta. **Crear una copia** en **Backups** también la guarda [fuera](../user/es/ops.md#dónde-se-guardan), si elegiste un sitio: entonces cógela del bucket, en `norix/managed/panel/`. También puedes descargarla, o dejar que otro servidor la recoja cada día. Con Docker, en el crontab de ese servidor:

   ```bash
   0 3 * * * f=/backups/norix-$(date +\%F).sql; ssh root@panel.example.com 'docker exec norix-postgres-1 pg_dump -U norix --no-owner --no-acl norix' > $f.part && mv $f.part $f
   ```

Una copia tiene los datos de todos los usuarios. Guárdala donde solo tú puedas leerla y cambiarla, y lejos del archivo de ajustes: la restauración ejecuta lo que dice el archivo. El panel no usa un archivo del bucket que alguien ha cambiado, pero en un servidor nuevo solo tú puedes saber que es el bueno.

## Recuperar el panel

1. **Asegúrate de que el servidor viejo no vuelve.** Apágalo. Dos paneles con los mismos nodos les dan órdenes distintas.
2. En el servidor nuevo, pon el archivo de ajustes en su sitio e instala la misma versión que tenías:

   ```bash
   install -D -m 600 saved.env /data/norix/source/.env      # con Docker
   install -D -m 600 saved.env /etc/norix/control-plane.env # sin Docker

   curl -fsSL https://d2le2.github.io/norix/install.sh -o install.sh
   NORIX_REF=v1.0.0 bash install.sh --mode docker         # o --mode bare
   ```

   El panel arranca vacío. **No crees una cuenta.**
3. Restaura la copia. Con Docker:

   ```bash
   docker stop norix-control-plane-1
   cd /data/norix/source
   docker compose --env-file .env -f deploy/norix/docker-compose.prod.yml \
     run --rm -v /root/panel.sql:/restore/panel.sql:ro control-plane restore /restore/panel.sql
   docker start norix-control-plane-1
   ```

   Sin Docker:

   ```bash
   systemctl stop norix-control-plane
   (set -a; . /etc/norix/control-plane.env; norix-control-plane restore /root/panel.sql)
   systemctl start norix-control-plane
   ```

   Si la base de datos ya tiene un panel con datos, se para y no cambia nada. `--force` lo sustituye.
4. **Lleva la dirección del panel al servidor nuevo** en tu DNS. Los nodos lo buscan en la dirección que tenían. Si usabas una dirección IP y ha cambiado, cambia `NORIX_CONTROL_PLANE_URL` en cada nodo y reinicia su agent.
5. Entra con tu cuenta de siempre. En **Nodos**, cada uno se conecta solo, con las credenciales que ya tenía. No hay que añadirlos otra vez.

## Terminar

1. **Las apps más nuevas que la copia** siguen funcionando, pero el panel no las conoce, y conservan su puerto. En cada nodo, busca los contenedores que no están en el panel:

   ```bash
   docker ps --filter label=norix.workload_id --format '{{.CreatedAt}}  {{.Names}}  {{.Image}}  {{.Label "norix.workload_id"}}'
   ```

   Crea otra vez la app en el panel y después borra el contenedor viejo con `docker rm -f`. Si una app nueva dice `port is already allocated`, es por esto.
2. **El servidor perdido sigue en Nodos**, desconectado. En un minuto, más o menos, sus apps sin datos van solas a los demás nodos. Lo que tenía allí sus datos no se mueve: créalo otra vez desde su propia copia y borra el viejo. Después [quita el nodo](../user/es/nodes-agents.md).
3. Si el servidor nuevo también ejecuta apps, es un nodo nuevo, porque el token del archivo de ajustes ya se usó. Añade un nodo en el panel, escribe su token en `NORIX_JOIN_TOKEN` del `.env` y ejecuta otra vez el instalador.
4. Despliega una app que tenga una variable secreta. Si funciona, la clave es la buena.
5. Haz una copia y sácala del servidor.

## Practicarlo

Si no la has restaurado nunca, no tienes copia. Hazlo dos veces al año, en un servidor libre y sin el paso 4, para que tus nodos no lo vean.

Los mismos pasos se ejecutan en CI, con dos servidores, tres apps y una base de datos:

```bash
test/smoke/disaster-recovery.sh
```

Borra el panel, su PostgreSQL y sus copias, y falla si una app se reinicia, si faltan datos o una variable, o si tarda más de dos minutos. Los pasos con el instalador y Docker están en `test/smoke/install-domains.sh`.

## El simulacro de 2026-12

- **Qué**: el 2026-12-28 destruimos a propósito el panel, PostgreSQL y las copias locales de una instalación de prueba. Una máquina, con un segundo servidor en un contenedor que tiene su propio Docker. **No** se ha hecho todavía en servidores reales de un proveedor: es parte de la última comprobación antes de 1.0.0.
- **Afectados**: nadie. Las apps respondieron todo el tiempo y no se reinició ningún contenedor.
- **Datos perdidos**: una app, creada después de la copia. La base de datos, las variables y las cuentas estaban completas.

| Tiempo desde el fallo | Qué |
|---|---|
| 0 s | Panel, PostgreSQL y copias borrados |
| 3,2 s | Comprobamos que las apps siguen respondiendo |
| 4,7 s | PostgreSQL nuevo |
| 6,3 s | Copia restaurada |
| 7,3 s | El panel responde |
| 7,4 s | Los dos servidores están conectados |
| 7,5 s | Apps y base de datos como antes |

**Qué fue bien**: los nodos volvieron solos y no hubo que desplegar nada otra vez.

**Qué no**, y qué ha cambiado:

| Qué encontramos | Cambio |
|---|---|
| En un servidor nuevo no había manera de restaurar: el panel solo restaura copias que están en su propia lista | El comando `norix-control-plane restore` |
| Una app más nueva que la copia conserva su puerto, y otra nueva falló con `port is already allocated` | El primer paso de [Terminar](#terminar). Norix no borra contenedores que no conoce, porque pueden ser de una persona |
| Norix no hace las copias del panel por su cuenta, ni las saca del servidor | La copia diaria de esta página, y una alerta cuando la última es vieja |
