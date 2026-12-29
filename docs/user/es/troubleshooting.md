# Solución de problemas

## Tabla rápida

| Síntoma | Causa probable | Qué hacer |
|---|---|---|
| Un despliegue falla con `no online node with Docker or containerd` | Hay agents conectados, pero ninguno tiene Docker | Instala Docker en un worker y reinicia el agent; en Nodos debe decir Docker = sí |
| Un borrado dice que no pudo conectar con el servidor | Corte de red: el cambio pudo hacerse o no | Recarga para ver el estado real e inténtalo de nuevo |
| No se puede borrar un proyecto, un entorno o un nodo | Todavía tiene apps, stacks o bases de datos | Bórralos y espera a que salgan de la lista; en un nodo, vacíalo |
| «Internal error» al desplegar, sin más detalle | Un panel antiguo ocultaba el motivo | Actualiza el panel; mira en **Nodos** que el nodo no esté en pausa ni vaciándose, y que tenga Docker |
| Nodo sin conexión | Proceso parado, URL equivocada, firewall o relojes distintos | `norix-agent check`; logs del agent; permite la conexión del worker al panel. Norix usa la hora de Postgres (#236); sube `NORIX_NODE_STALE_SECS` (45 por defecto) si hace falta |
| No sale la versión en el panel (Vite local) | `/status` no pasa por el proxy | Vite debe reenviar `/status` |
| Agents con versiones distintas | Actualización a medias | La página del nodo → **Actualizar**, o `norix-agent update --version …` |
| El panel vuelve siempre al inicio de sesión | `NORIX_WEB_ORIGIN`, cookies o HTTPS no coinciden | Usa la misma dirección en la URL pública, en CORS y en el navegador |
| `Bind for 0.0.0.0:18xxx failed: port is already allocated` | Un `host_port` antiguo en la base de datos (anterior a #239) o un contenedor `norix-*` huérfano | Actualiza y reinicia el panel: cambia solo los puertos menores de 20000. O vuelve a desplegar la app. Borra con `docker rm -f` los `norix-<id>` que sobren (no los `norix-mn-*`) |
| `port is already allocated` después de reiniciar el agent o el panel | Un agent anterior a #315 lanzó un segundo contenedor | Actualiza el agent: adopta el que ya corre. **No** hagas `docker rm`: perderías los datos escritos dentro. [Runbook](../../runbooks/AGENT_CP_RESTART_ADOPT.es.md) |
| `duplicate containers for this replica: …` | Alguien copió o arrancó un contenedor con la misma etiqueta `norix.replica_id` | Mira cuál necesitas y borra los demás de la lista con `docker rm -f`. Norix sigue con el más reciente y no crea más |
| Puerto preferido rechazado o `already allocated` | Está fuera de 20000–28999 o lo usa otra app (#244) | Déjalo vacío para que Norix elija, o escribe uno libre de ese rango |

## Revisa primero el servidor (#34)

Ejecuta estas comprobaciones antes de instalar. Solo leen, nunca cambian la máquina:

```bash
norix doctor                              # Docker, Compose v2, overlay, puertos 80,443,8080, disco, RAM, KVM
norix doctor --ports 80,443,8080 --domain panel.example.com   # también comprueba el DNS
norix --output json doctor                # informe para programas; sale con error si algo da FAIL
scripts/install.sh preflight              # las mismas comprobaciones, desde el instalador
```

- `FAIL` detiene la instalación. `WARN` no: la RAM, el disco y KVM solo limitan lo que puedes ejecutar.
- Un puerto que usa un contenedor de Norix cuenta como correcto. Por eso puedes volver a ejecutar el instalador.
- `NORIX_SKIP_PREFLIGHT=1` salta las comprobaciones del instalador. Sus puertos por defecto son los que publica `up` en 127.0.0.1 (5432, 14000, 8088, 8443, 2019); cámbialos con `NORIX_PREFLIGHT_PORTS`.

## Fallos del instalador

**Modo Docker (`get-norix.sh`)**

- Falta Docker o Compose → el instalador prueba `get.docker.com`, salvo con `NORIX_SKIP_DOCKER=1`.
- Puerto ocupado → cambia `NORIX_HTTP_PORT` o libera el puerto.
- Errores de clone o de DNS → define `NORIX_REPO` / `NORIX_REF`, o copia el código a la carpeta de instalación.
- El panel se cierra al arrancar después de actualizar → comprueba que `NORIX_BUILD_SECRETS_KEY` tiene 64 caracteres hexadecimales. Solo en local: `NORIX_ALLOW_INSECURE_DEV_SECRETS=1`.

**Modo bare**

- Falla por memoria, openssl o curl → instala antes los paquetes del sistema ([`BARE_INSTALL.es.md`](../../runbooks/BARE_INSTALL.es.md)).
- El SHA256 no coincide → descarga el `SHA256SUMS` del mismo tag; no uses `--skip-verify` en producción.
- No hay systemd (contenedores o laboratorio) → `--supervise none`.

## Alta de un agent

1. Crea un token en **Nodos**.
2. Ejecuta `install-agent.sh` con `--control-plane` y `--token`.
3. Si aparece un **WARNING** porque no hay Docker ni containerd, el alta funciona, pero el nodo no recibe builds ni apps hasta que lo instales ([Nodos](./nodes-agents.md)).
4. Comprueba en el panel que está **conectado**.

```bash
NORIX_CONTROL_PLANE_URL=https://TU_CP norix-agent check
# Logs: journalctl -u norix-agent -f   o   tail -f /var/lib/norix-agent/norix-agent.log
```

**El servidor no llega al panel:** `--control-plane` tiene una dirección que ese servidor no puede usar. Un panel detrás de un router suele mostrar la dirección pública del router. Si los dos servidores están en la misma red privada, cambia **Dirección de este panel** en **Nodos** por la dirección privada y copia otra vez el comando. El instalador comprueba la dirección antes de instalar nada, y el token sigue valiendo.

Fallos habituales: URL equivocada, relojes distintos, un firewall entre el worker y el panel, o un token caducado o ya usado.

## Builds que fallan

| Señal | Comprueba |
|---|---|
| El build no empieza | Hay un nodo conectado con Docker o containerd, y no está en pausa |
| El build empieza y falla | Ruta del Dockerfile; que el **worker** llegue a la URL de Git; los logs del build en el panel |
| Repositorio privado | [Clave de despliegue](./deploy-keys.md) de la app |
| Errores de secretos | `NORIX_BUILD_SECRETS_KEY` debe estar en el panel: cifra los secretos de build **y** las variables |
| Las variables muestran `********` | Es normal: se ocultan en la API y en el panel. Solo el agent recibe el valor real (#8) |

## Webhooks que no llegan

Webhook de despliegue: `POST /hooks/github/{token}`

1. Créalo en el panel: app → **Ajustes** → **Desplegar con cada push**. El panel muestra su último uso.
2. **401**: el webhook se revocó, o el **Secret** de GitHub no es el que mostró Norix. Crea otro.
   **410**: el webhook es de antes de la 1.0.0-rc.1 y ya no funciona. Crea otro y cambia su dirección y su secreto en GitHub.
3. **202** con `ignored`: el push fue a otra rama, o era un tag u otro evento.
4. **500**: falta `NORIX_BUILD_SECRETS_KEY` o cambió. Mira el log del panel.
5. El content type debe ser `application/json`.

El webhook de previews (`/api/webhooks/github`) necesita `NORIX_GITHUB_WEBHOOK_SECRET`; sin él responde 503.

Consulta [Desplegar → Webhook de push](./deploying.md#webhook-de-push-de-github).

## Problemas de DNS y TLS

- El panel abre por HTTP pero las cookies fallan en HTTPS → pon la dirección HTTPS en `NORIX_PUBLIC_URL` y `NORIX_WEB_ORIGIN`.
- Errores de certificado en el panel → termina el TLS en un Caddy o nginx delante de `HTTP_ADDR` ([TLS en producción](./production-tls.md)).
- Una app no tiene certificado → su DNS debe apuntar al servidor del proxy, el proxy debe estar arrancado, y los puertos 80 y 443, abiertos. Espera a que el DNS se propague.
- Certificado de laboratorio (Pebble) → los navegadores no lo aceptan. Usa una autoridad real en producción.

## Falta KVM para micro-VM

El aislamiento con micro-VM es **experimental** (`NORIX_MICROVM_*`). Si una app necesita KVM y ningún nodo lo tiene:

- El error se parece a `unschedulable: microvm_required but no node with KVM`.
- Comprueba que existe `/dev/kvm`, que el agent dice `kvm_level ≥ 1`, y que no estás en una máquina virtual sin virtualización anidada.
- Para contenedores normales, no actives micro-VM.

## Comprobaciones por terminal

```bash
norix-control-plane check
curl -sf http://127.0.0.1:8080/healthz
curl -sf http://127.0.0.1:8080/status | jq .

NORIX_CONTROL_PLANE_URL=https://TU_CP norix-agent check
```

## Tokens de acceso personal: listar por API (#198)

La página **Equipo y acceso** carga primero los equipos y el SSO. Si falla `ListPersonalAccessTokens`, el error sale solo en la tarjeta de tokens.

Para probar el panel directamente, usa el prefijo **`/api`**. Sin él recibes el HTML del panel, no JSON.

```bash
# Una sesión del navegador o un token norix_pat_… válido:
export NORIX_TOKEN='norix_pat_…'   # nunca subas tokens reales

curl -sS 'http://127.0.0.1:8080/api/v1.AuthService/ListPersonalAccessTokens' \
  -H 'content-type: application/json' \
  -H 'connect-protocol-version: 1' \
  -H "authorization: Bearer $NORIX_TOKEN" \
  --data-raw '{}'
```

Lo correcto es un HTTP 200 y un JSON con la lista `tokens`. `401`: falta la sesión o caducó. `403`: tu rol no puede. Si no es JSON: dirección o puerto equivocados, a menudo sin `/api`.

## Pide ayuda

- Issues de GitHub: https://github.com/D2LE2/norix/issues
- Seguridad: [`SECURITY.es.md`](../../../SECURITY.es.md) (solo en privado)
- Estado y madurez: [`ESTADO_Y_PLAN_V1.md`](../../ESTADO_Y_PLAN_V1.md)
