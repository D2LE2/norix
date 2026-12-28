# Volúmenes persistentes

Las apps pueden declarar **volúmenes Docker con nombre**. Los datos viven en el **nodo worker fijado** (no se replican en el clúster).

## Configurar (UI)

Al crear una app, o en la app → **Volúmenes**: **Añadir volumen**, y después un nombre (`data`) y una ruta de montaje (`/var/lib/app`). En **Volúmenes**, elige **Guardar y desplegar** para aplicar el cambio.

Un volumen de solo lectura necesita la API (`read_only: true`); el panel conserva ese valor. Nombres: `[a-zA-Z0-9._-]`, máx. 63. Las rutas de montaje deben ser absolutas y limpias (no `/`).

La misma página tiene una tabla con la última copia de cada volumen, y el motivo si falló. **Hacer copia** hace una [copia](#copias). **Borrar los datos** pide el nombre del volumen y borra el volumen Docker en el nodo. Las dos cosas necesitan una app que ya esté en un nodo.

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

Una copia tiene todos los archivos de un volumen, con su dueño y sus permisos. Con [S3 configurado en el panel](./databases.md#copia-en-s3) va allí por partes, sin dejar una copia en el servidor, hasta 156 GiB. Sin S3 se queda en el servidor, en `volume-backups/` dentro de la carpeta de trabajo del agent (`NORIX_AGENT_WORKDIR`). **Un archivo en el mismo servidor no te protege si pierdes el servidor.**

La app sigue funcionando, así que un archivo que cambia durante la copia puede guardarse a medias. Para una base de datos, usa una [base de datos gestionada](./databases.md): sus copias no tienen ese problema.

El panel hace una copia cuando eliges **Hacer copia** en **Volúmenes**. Lo demás está en la terminal, o en la API:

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

```bash
norix stop --workload-id "$APP"
norix volume restore --workload-id "$APP" --volume data --backup "$BACKUP" --yes   # sustituye los archivos de ahora
norix volume restore --workload-id "$APP" --volume data-old --backup "$BACKUP" --new # para mirarla antes
```

- Para sustituir los archivos, la app tiene que estar parada. Lo guardado después de la copia se pierde, así que haz otra antes si lo necesitas.
- Norix comprueba la suma de verificación antes de cambiar nada. Si el archivo está dañado o falla la descarga, el volumen se queda como estaba. Hace falta espacio libre para las dos copias.
- Con `--new`, la app no cambia. Para usar los archivos, añade a la app un volumen con ese nombre.

### Has perdido el servidor

Los volúmenes de una app no se mueven a otro servidor, pero sus copias en S3 sí. Crea la app otra vez en otro servidor, con los mismos volúmenes. Despliégala una vez, párala y restaura en ella la copia de la app vieja: `--workload-id` es la app nueva, y `--backup` es un id de `norix volume ls` de la vieja. **Hazlo antes de borrar la app vieja**: Norix olvida sus copias con ella, aunque los archivos se quedan en S3.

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
