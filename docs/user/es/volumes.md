# Volúmenes persistentes

Las apps pueden declarar **volúmenes Docker con nombre**. Los datos viven en el **nodo worker fijado** (no se replican en el clúster).

## Configurar (UI)

Al crear una app, o en la app → **Volúmenes**: **Añadir volumen**, y después un nombre (`data`) y una ruta de montaje (`/var/lib/app`). En **Volúmenes**, elige **Guardar y desplegar** para aplicar el cambio.

Un volumen de solo lectura necesita la API (`read_only: true`); el panel conserva ese valor. Nombres: `[a-zA-Z0-9._-]`, máx. 63. Las rutas de montaje deben ser absolutas y limpias (no `/`).

La misma página tiene una tabla con la última copia de cada volumen, el motivo si falló, y cuándo fue la última buena. **Hacer copia** hace una [copia](#copias), y **Ver las copias** las abre. **Borrar los datos** pide el nombre del volumen y borra el volumen Docker en el nodo. Las dos cosas necesitan una app que ya esté en un nodo.

## Comportamiento

| Tema | Límite |
|---|---|
| Placement | El scheduler **fija** todas las réplicas con volúmenes al primer nodo elegido |
| Vaciar el nodo | Avisa con los nombres stateful; los datos **no** se mueven solos |
| Reprogramación | Las réplicas stateful **no** se reasignan si el nodo desaparece |
| Copia | En S3, o en un archivo de ese nodo: mira [Copias](#copias) |
| Borrar app | **No** borra volúmenes Docker — usa **Delete** explícito del volumen |
| Rolling updates | Prefiere **recreate** con montajes R/W (el surge puede compartir el mismo volumen) |

Patrón de nombre Docker: `norix-wv-<12hex>-<logical>`.

## Copias

Una copia tiene todos los archivos de un volumen, con su dueño y sus permisos. Con [un sitio fuera](./ops.md#dónde-se-guardan) va allí por partes, sin dejar una copia en el servidor, hasta 156 GiB. Sin él se queda en el servidor, en `volume-backups/` dentro de la carpeta de trabajo del agent (`NORIX_AGENT_WORKDIR`). **Un archivo en el mismo servidor no te protege si pierdes el servidor.**

**Una app con hasta 1 GB en el volumen se detiene un momento** mientras sus archivos se copian dentro del servidor, normalmente menos de tres segundos. Así la copia es de un solo instante, también si la app guarda ahí una base de datos, como SQLite. Sus visitas esperan, y sigue sola. Hace falta disco libre para el doble del volumen.

Con más de 1 GB, o sin ese espacio, la app sigue en marcha, y un archivo que cambie durante la copia puede quedar a medio escribir. Para la app antes de la copia, o guarda sus datos en una [base de datos gestionada](./databases.md): sus copias no tienen ese problema.

En el menú de la app, **Copias** dice qué volúmenes se copian y cuándo, y tiene la lista con dónde está cada una: **Hacer una copia ahora** guarda todos los volúmenes, y **Cambiar el horario** la hace automática, para todos o para los que elijas. Los miembros solo miran.

En la terminal, o con la API:

```bash
norix volume ls --workload-id "$APP"                                              # copias, restauraciones y horarios
norix volume backup --workload-id "$APP" --volume data
norix volume schedule --workload-id "$APP" --volume data --cron "0 3 * * *" --keep 7  # cada día a las 3:00 UTC
norix volume schedule --workload-id "$APP" --volume data --off
norix volume delete-backup --workload-id "$APP" --backup "$BACKUP" --yes
```

- `--keep` dice cuántas copias automáticas se quedan (de 1 a 100, 7 si no dices nada). Las más viejas se borran después de la siguiente copia buena. Una copia que falla nunca borra una buena, y las que haces a mano se quedan hasta que las borras.
- Cuando falla una copia automática, Norix envía el aviso `backup.failed` ([avisos](./ops.md)).
- Una copia o restauración a la vez en cada app.

### Restaurar

Elige **Restaurar** junto a una copia, y dónde:

- **En su sitio.** Norix para la app, guarda una copia de lo que hay ahora, pone los archivos y vuelve a iniciar la app. Si esa primera copia falla, no se cambia nada. El círculo de tareas muestra cada paso.
- **En un volumen nuevo**, para mirarlos antes. La app no cambia. Para ver los archivos, añade a la app un volumen con ese nombre.

```bash
norix volume restore --workload-id "$APP" --volume data --backup "$BACKUP" --stop-app --yes   # en su sitio
norix volume restore --workload-id "$APP" --volume data-old --backup "$BACKUP" --new # para mirarla antes
```

- Sin `--stop-app`, la app ya tiene que estar parada, y Norix no guarda lo que hay ahora.
- Norix comprueba la suma de verificación antes de cambiar nada. Si el archivo está dañado o falla la descarga, el volumen se queda como estaba. Hace falta espacio libre para las dos copias.
- Una app que estaba parada sigue parada.

### Has perdido el servidor

Los volúmenes de una app no se mueven a otro servidor, pero sus copias de fuera sí. Esto solo está en la terminal o con la API. Crea la app otra vez en otro servidor, con los mismos volúmenes. Despliégala una vez, párala y restaura en ella la copia de la app vieja: `--workload-id` es la app nueva, y `--backup` es un id de `norix volume ls` de la vieja. **Hazlo antes de borrar la app vieja**: Norix olvida sus copias con ella, aunque los archivos se quedan en S3.

Los servidores necesitan la misma versión del agent que el panel.

## Qué sobrevive

| | Reinicio del agent / panel | Stop + Start | Restart, spec nueva o `docker rm` | Borrar app |
|---|---|---|---|---|
| Volumen con nombre (`norix-wv-…`) | Se conserva | Se conserva | Se conserva | Se conserva |
| Archivos escritos en otro sitio del contenedor | Se conservan | Se conservan si la spec no cambió | **Se pierden** | **Se pierden** |

## Ops

1. Prefiere **replica_count = 1** para estado escribible.
2. Haz una copia antes de vaciar o reemplazar el nodo.
3. Ver también [Updates rolling](./rolling-updates.md) y [Nodos y agents](./nodes-agents.md).
