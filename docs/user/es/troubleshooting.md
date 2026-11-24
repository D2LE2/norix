# Solución de problemas

Guía completa (EN): [`../troubleshooting.md`](../troubleshooting.md).

| Síntoma | Qué hacer |
|---|---|
| Deploy / `no online node with Docker or containerd` | Docker en un worker + agent online |
| Agent offline | `norix-agent check`; URL del CP; firewall; skew de reloj CP↔DB (`last_seen_at` usa `NOW()` de Postgres, #236; `NORIX_NODE_STALE_SECS`) |
| Installer / CP no arranca | `NORIX_BUILD_SECRETS_KEY` (64 hex) o docs de bare/docker |
| Env muestra `********` | Normal (#8): cifrado en reposo; el agent recibe el valor al aplicar |
| Webhook 401 | Secret de GitHub = token del path; firma HMAC |
| TLS / login loop | `NORIX_PUBLIC_URL` / `NORIX_WEB_ORIGIN` en HTTPS ([TLS prod](./production-tls.md)) |
| Micro-VM / KVM | Experimental; hace falta `/dev/kvm` en el nodo |
| Versiones de agent distintas | **Update agent** o `norix-agent update` |
| Badge de versión vacío (Vite local) | Proxy `/status` |
| Antes de instalar | `norix doctor` o `scripts/install.sh preflight` (#34) |
| `Bind for 0.0.0.0:18xxx … port is already allocated` | `host_port` viejo en DB (pre-#239) o contenedor `norix-*` huérfano | Actualiza+reinicia el CP (#239/#243): desired migra puertos &lt;20000. O Redeploy. `docker rm -f` leftovers `norix-<id>` (no `norix-mn-*`). |
| Puerto host preferido rechazado / `already allocated` | Fuera de 20000–28999 u ocupado (#244) | Déjalo vacío (auto) o elige un puerto libre en el rango en Crear/Editar/Deploy. |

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

Issues: https://github.com/xiron902224/norix/issues · Seguridad: [`SECURITY.md`](../../../SECURITY.md)
