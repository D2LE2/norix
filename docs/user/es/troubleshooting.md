# Solución de problemas

> Resumen en español. La guía completa está en [inglés](../troubleshooting.md).

| Síntoma | Qué hacer |
|---|---|
| Deploy / `no online node with Docker or containerd` | Docker en un worker + agent online |
| Un borrado dice que no pudo conectar con el servidor | El cambio pudo hacerse o no: recarga para ver el estado real e inténtalo de nuevo |
| No se puede borrar un proyecto, entorno o nodo | Todavía tiene aplicaciones, stacks o bases de datos. Bórralos y espera a que salgan de la lista; en un nodo, usa drain |
| Agent offline | `norix-agent check`; URL del CP; firewall; skew de reloj CP↔DB (`last_seen_at` usa `NOW()` de Postgres, #236; `NORIX_NODE_STALE_SECS`) |
| Installer / CP no arranca | `NORIX_BUILD_SECRETS_KEY` (64 hex) o docs de bare/docker |
| Env muestra `********` | Normal (#8): cifrado en reposo; el agent recibe el valor al aplicar |
| Webhook 401 | El webhook se revocó, o el **Secret** de GitHub no es el que mostró Norix. Crea otro en la aplicación → **Configuración** → **Desplegar con cada push** |
| Webhook 202 `ignored` | El push fue a otra rama, o era un tag u otro evento |
| TLS / login loop | `NORIX_PUBLIC_URL` / `NORIX_WEB_ORIGIN` en HTTPS ([TLS prod](./production-tls.md)) |
| Micro-VM / KVM | Experimental; hace falta `/dev/kvm` en el nodo |
| Versiones de agent distintas | **Update agent** o `norix-agent update` |
| Badge de versión vacío (Vite local) | Proxy `/status` |
| Antes de instalar | `norix doctor` o `scripts/install.sh preflight` (#34) |
| `Bind for 0.0.0.0:18xxx … port is already allocated` | La causa es un `host_port` antiguo guardado en la base de datos (anterior a #239) o un contenedor `norix-*` huérfano. Actualiza y reinicia el control plane (#239/#243): el estado deseado migra automáticamente los puertos inferiores a 20000 al rango nuevo. También puedes hacer Redeploy. Elimina los contenedores sobrantes `norix-<id>` con `docker rm -f` (no toques los `norix-mn-*`). |
| `port is already allocated` tras reiniciar el agent o el control plane | Un agent anterior a #315 lanzó un segundo contenedor. Actualiza el agent: adopta el que ya corre. **No** hagas `docker rm`: perderías su capa writable. [Runbook](../../runbooks/AGENT_CP_RESTART_ADOPT.es.md) |
| Error del workload `duplicate containers for this replica: …` | Hay más de un contenedor con el mismo label `norix.replica_id`. Comprueba cuál necesitas y elimina con `docker rm -f` los que aparecen en el mensaje. Norix sigue usando el más reciente en marcha y no crea más. |
| Puerto host preferido rechazado / `already allocated` | El puerto está fuera del rango 20000–28999 o ya está ocupado (#244). Déjalo vacío para que se asigne automáticamente, o elige un puerto libre dentro del rango en Crear, Editar o Deploy. |

```bash
norix-control-plane check
curl -sf http://127.0.0.1:8080/status | jq .
NORIX_CONTROL_PLANE_URL=https://TU_CP norix-agent check
```

## PAT — listar por API (#198)

La UI carga equipos/SSO aunque falle el listado de PAT. Para probar el CP, usa el prefijo **`/api`** (como el proxy de Vite); sin `/api` obtienes HTML del SPA.

```bash
export NORIX_TOKEN='norix_pat_…'   # no pegues tokens reales en issues/docs

curl -sS 'http://127.0.0.1:8080/api/v1.AuthService/ListPersonalAccessTokens' \
  -H 'content-type: application/json' \
  -H 'connect-protocol-version: 1' \
  -H "authorization: Bearer $NORIX_TOKEN" \
  --data-raw '{}'
```

Issues: https://github.com/D2LE2/norix/issues · Seguridad: [`SECURITY.md`](../../../SECURITY.md)
