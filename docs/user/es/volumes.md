# Volúmenes persistentes

Las apps pueden declarar **volúmenes Docker con nombre**. Los datos viven en el **nodo worker fijado** (no se replican en el clúster).

## Configurar (UI)

Al crear una app, o en la app → **Volúmenes**: **Añadir volumen**, y después un nombre (`data`) y una ruta de montaje (`/var/lib/app`). En **Volúmenes**, elige **Guardar y desplegar** para aplicar el cambio.

Un volumen de solo lectura necesita la API (`read_only: true`); el panel conserva ese valor. Nombres: `[a-zA-Z0-9._-]`, máx. 63. Las rutas de montaje deben ser absolutas y limpias (no `/`).

La misma página tiene una tabla con la última copia de cada volumen, y el motivo si falló. **Hacer copia** guarda una copia en el nodo. **Borrar los datos** pide el nombre del volumen y borra el volumen Docker en el nodo. Las dos cosas necesitan una app que ya esté en un nodo.

## Comportamiento

| Tema | Límite |
|---|---|
| Placement | El scheduler **fija** todas las réplicas con volúmenes al primer nodo elegido |
| Vaciar el nodo | Avisa con los nombres stateful; los datos **no** se mueven solos |
| Reprogramación | Las réplicas stateful **no** se reasignan si el nodo desaparece |
| Copia | El agent escribe un tar en `/var/lib/norix/volume-backups` en ese nodo |
| Borrar app | **No** borra volúmenes Docker — usa **Delete** explícito del volumen |
| Rolling updates | Prefiere **recreate** con montajes R/W (el surge puede compartir el mismo volumen) |

Patrón de nombre Docker: `norix-wv-<12hex>-<logical>`.

## Qué sobrevive

| | Reinicio del agent / panel | Stop + Start | Restart, spec nueva o `docker rm` | Borrar app |
|---|---|---|---|---|
| Volumen con nombre (`norix-wv-…`) | Se conserva | Se conserva | Se conserva | Se conserva |
| Archivos escritos en otro sitio del contenedor | Se conservan | Se conservan si la spec no cambió | **Se pierden** | **Se pierden** |

## Ops

1. Prefiere **replica_count = 1** para estado escribible.
2. Haz una copia antes de vaciar o reemplazar el nodo.
3. Ver también [Updates rolling](./rolling-updates.md) y [Nodos y agents](./nodes-agents.md).
