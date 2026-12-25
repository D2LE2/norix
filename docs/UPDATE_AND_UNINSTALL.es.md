# Actualizar y desinstalar

English: [UPDATE_AND_UNINSTALL.md](./UPDATE_AND_UNINSTALL.md)

Los ejemplos usan **`v1.0.0-beta.5`**. Escribe la versión que quieras.

## Dónde ver la versión

| Qué | De dónde sale |
|---|---|
| Control plane | `GET /status` → `version` (también en el menú del panel) |
| Agent | `capabilities.agentVersion` de cada aviso (página **Nodos**) |
| Versión instalada | `install-state.json` / `NORIX_VERSION` / `NORIX_AGENT_VERSION` |

## Pasos

```text
1. Copia de seguridad de Postgres
2. Actualiza el control plane → comprueba /status
3. En el panel, Update agent en cada worker, o norix-agent update en cada nodo
4. Comprueba en Nodos que todos tienen la misma versión
5. Prueba: despliega una aplicación
```

### 1. Copia de seguridad

```bash
# instalación bare
sudo -u postgres pg_dump norix > "/var/lib/norix/backups/norix-$(date +%F).sql"
# o desde el panel: Backups
```

### 2. Control plane

**Desde el binario** (igual que el agent):

```bash
norix-control-plane check
norix-control-plane update --version v1.0.0-beta.5
norix-control-plane uninstall [--purge] [--purge-db]
```

**Bare** (el instalador se puede repetir):

```bash
curl -fsSL https://raw.githubusercontent.com/D2LE2/norix/v1.0.0-beta.5/scripts/get-norix.sh \
  | NORIX_REF=v1.0.0-beta.5 bash -s -- --mode bare --supervise none   # laboratorio
# En un VPS con systemd, quita --supervise none
```

**Docker Compose:**

```bash
./scripts/install.sh upgrade --version v1.0.0-beta.5
```

Comprueba:

```bash
norix-control-plane check
curl -sf http://127.0.0.1:8000/status   # o tu dirección pública
# → "version": "1.0.0-beta.5"
```

### 3. Agents

**A. Desde el panel (mejor si tienes varios)**
Nodos → elige el worker → **Update agent**. El agent lo hace en su siguiente aviso.

**B. En el nodo:**

```bash
# Usa el agent.env y el node-state que ya existen; no hace falta otro token:
curl -fsSL https://raw.githubusercontent.com/D2LE2/norix/v1.0.0-beta.5/scripts/install-agent.sh \
  | bash -s -- --update --version v1.0.0-beta.5 --supervise auto

# O con el propio binario:
norix-agent check
norix-agent update --version v1.0.0-beta.5
norix-agent uninstall [--purge]
```

Todas las vías descargan la versión, comprueban SHA256SUMS y la firma de cosign, y cambian el binario. Si el servidor no tiene `cosign`, descargan una versión fija (unos 100 MB) y la borran al terminar. **Update agent** descarga en segundo plano, así que el nodo sigue online; si falla, espera 30 minutos antes de intentarlo otra vez. Para tus propias compilaciones, que no tienen firma, usa `NORIX_SKIP_COSIGN=1`. Después guardan la versión y reinician con systemd o nohup.

### 4. Comprueba

- Nodos: todos online y con la versión del control plane.
- Despliega una aplicación de prueba. Los workers deben tener Docker.

## Desinstalar

### Agent

```bash
curl -fsSL https://raw.githubusercontent.com/D2LE2/norix/main/scripts/uninstall-agent.sh | bash
# o: norix-agent uninstall
# borrar también sus datos:  … | bash -s -- --purge
# y los contenedores de tus aplicaciones: … | bash -s -- --purge --purge-workloads
```

### Control plane

```bash
# bare
curl -fsSL https://raw.githubusercontent.com/D2LE2/norix/main/scripts/uninstall-norix.sh \
  | bash -s -- --mode bare
# borrar datos y ajustes:  … --purge
# y también la base de datos y sus roles: … --purge --purge-db

# docker compose
./scripts/install.sh uninstall          # conserva los volúmenes
NORIX_PURGE=1 ./scripts/install.sh uninstall
```

`--purge` no se puede deshacer. Haz antes una copia de seguridad.

## Volver a la versión anterior

1. Restaura la copia de la base de datos.
2. Ejecuta el instalador del control plane con el tag anterior.
3. `install-agent.sh --update --version <tag-anterior>` en cada worker.
