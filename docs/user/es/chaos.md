# Pruebas de caos

Scripts que provocan fallos, para un laboratorio o para CI cada noche. Describen **qué debe pasar** y comprueban lo que se puede comprobar en un solo servidor con Docker (la misma limitación que la [prueba con varios nodos](../../../test/multinode/README.md): los agents comparten `docker.sock`).

| Escenario | Script | Cómo se provoca |
|---|---|---|
| Se cae el agent | `test/chaos/agent-crash.sh` | `docker kill` de su contenedor |
| Se reinicia el control plane | `test/chaos/control-plane-restart.sh` | Reinicio con Compose |
| Se reinicia la base de datos | `test/chaos/db-restart.sh` | Reinicio de Postgres con Compose |
| Se corta la red | `test/chaos/network-partition.sh` | `docker network disconnect` |

Para ejecutarlos todos:

```bash
./test/chaos/run-all.sh
```

Cada noche: `.github/workflows/chaos-nightly.yml` (`schedule` y `workflow_dispatch`).

## Qué debe pasar

### Se cae el agent

1. Dejan de llegar avisos.
2. En unos 45–90 s el nodo pasa a **`offline`**.
3. Sus réplicas pueden ir a otros workers online que no estén en cordon (`RescheduleAllOrphans`).
4. Los demás agents siguen avisando.

**Comprobado en CI:** el agent parado pasa a `offline` y al menos otro nodo sigue `online`.

### Se reinicia el control plane

1. `/healthz` falla mientras el proceso está parado.
2. Después vuelve a responder 200. Las migraciones no se repiten.
3. Las sesiones siguen valiendo, porque están en la base de datos, y los agents se conectan de nuevo.
4. El estado deseado se lee de Postgres: no hay que dar de alta otra vez los nodos.

**Comprobado en CI:** `/healthz` se recupera y vuelven los agents de antes en unos 3 minutos.

### Se reinicia Postgres

1. Durante el corte fallan las llamadas que necesitan la base de datos; `/healthz` también puede fallar.
2. Cuando Postgres está sano, el control plane vuelve a responder. Si se quedó con conexiones rotas, **reinicia su contenedor**.
3. Los agents insisten hasta volver a `online`.

**Comprobado en CI:** reinicio de Postgres → (reinicio opcional del control plane) → `/healthz` y al menos un agent online.

> El **cambio de servidor con Patroni** se prueba aparte: [`POSTGRES_HA_FAILOVER.es.md`](../../runbooks/POSTGRES_HA_FAILOVER.es.md) y `./test/patroni/failover.sh` (#52).

### Se corta la red

1. El agent se desconecta de la red de Compose, más sencillo y seguro que usar `iptables` en CI.
2. Sus avisos no llegan y el nodo pasa a **`offline`**.
3. Al volver la red, si el proceso sigue vivo, vuelve a **`online`**.

**Comprobado en CI:** `offline` durante el corte y `online` después.

## Limitaciones

- No prueba varios servidores reales ni un corte de WireGuard.
- No sustituye a las [pruebas de carga](./load-tests.md) ni a las de navegador.
- Con un solo socket de Docker, los «nodos» están separados en teoría, no físicamente.

## Relacionado

- Prueba con varios nodos: `test/multinode/smoke.sh` (#37)
- [Operaciones](./ops.md) · [Nodos y agents](./nodes-agents.md)
