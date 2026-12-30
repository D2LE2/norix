# Modo alojado

Con el modo alojado, el panel **no ejecuta nada de los usuarios en su propio servidor**: ni apps, ni construcciones, ni bases de datos, ni apps de Compose, ni sandboxes. Todo va a los nodos que conectes.

Úsalo cuando el panel está en un servidor y las apps en otros, o cuando administras el panel para otras personas. Así el código de una app nunca comparte servidor con la base de datos y las claves de Norix.

Está apagado por defecto. Con un solo servidor, déjalo apagado: el panel y las apps tienen que estar en el mismo.

## Activarlo

Con Docker, ejecuta otra vez el instalador con `--hosted`. También sirve para una instalación nueva:

```bash
curl -fsSL https://d2le2.github.io/norix/install.sh | sudo bash -s -- --hosted
```

El instalador escribe `NORIX_HOSTED_MODE=1` en el archivo de ajustes, quita el agent de este servidor y añade `docker-compose.hosted.yml`. Las siguientes actualizaciones lo conservan. Si arrancas Compose a mano, añade también ese archivo:

```bash
cd /data/norix/source
sudo docker compose --env-file .env -f deploy/norix/docker-compose.prod.yml \
  -f deploy/norix/docker-compose.hosted.yml up -d
```

Si el panel tiene su propio dominio, `docker-compose.panel-tls.yml` va antes de `docker-compose.hosted.yml`.

Sin Docker, escribe `NORIX_HOSTED_MODE=1` en `/etc/norix/control-plane.env` y ejecuta `sudo systemctl restart norix-control-plane`.

Después, [conecta un nodo](./nodes-agents.md) desde otro servidor. **No instales un agent en el servidor del panel**: Norix conoce el de su instalador, pero no puede saber que otro está en el mismo servidor.

## Si este servidor ya tiene apps

Muévelas antes, o se quedan sin Norix:

1. Conecta el otro nodo.
2. En **Nodos**, abre el nodo de este servidor y vacíalo. Las apps sin datos se mueven. Una base de datos, o una app con un volumen, no: haz una copia y restáurala en el otro nodo.
3. Activa el modo alojado.

Si todavía queda algo, el panel lo dice en **Inicio** y en su log, y **no lo borra**. Los contenedores siguen en marcha, pero Norix ya no los vigila, y el proxy de este servidor solo sirve el panel, así que sus dominios se cierran.

Para volver atrás, pon `NORIX_HOSTED_MODE=0` en el archivo de ajustes y ejecuta otra vez el instalador. El nodo de este servidor vuelve en pausa: ábrelo en **Nodos** y elige **Volver a usar**.

## Qué ejecuta el panel

| | Modo alojado apagado | Modo alojado activado |
|---|---|---|
| Apps, bases de datos, apps de Compose, funciones | En los nodos. El instalador convierte este servidor en uno | Solo en otros nodos |
| Construcciones, y copias de los repositorios para construir | En los nodos | Solo en otros nodos |
| **Ver sus servicios**, antes de desplegar un archivo Compose | El panel copia el repositorio y lee el archivo | Se rechaza. Puedes desplegar sin verlos |
| Sandboxes | En el Docker del panel, si tiene acceso | Se rechazan, hasta que puedan correr en los nodos ([v1.1.0](https://github.com/D2LE2/norix/milestone/4)) |
| `NORIX_EMBEDDED_RUNTIME` | El panel arranca contenedores él mismo | Se ignora |
| Terminal web | En el nodo. El panel solo pasa el texto | Igual |
| Webhooks de push y previews de pull requests | El panel lee el mensaje y pide la construcción a un nodo. No ejecuta código | Igual |
| Copias del panel | `pg_dump` y `psql`, sobre su propia base de datos | Igual. No necesitan acceso a Docker |
| Copias de las bases de datos | En el nodo de la base de datos | Igual |
| Actualizaciones de Norix | El comando que un administrador escribe en el servidor | Igual |

## Comprobarlo

```bash
curl -s http://127.0.0.1:8000/status | grep -o '"hosted":[a-z]*'   # "hosted":true
docker ps --filter name=norix-agent                                  # nada
```

## Relacionado

- [El socket de Docker](./docker-socket.md)
- [Nodos y agents](./nodes-agents.md)
