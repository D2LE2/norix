# Acceso y equipos

**Equipo y acceso**: miembros, roles, SSO/OIDC, **SAML** (#55), TOTP, PAT y **cuotas de equipo** (#56). Detalle operador (OIDC + SAML + TOTP): [`AUTH_OIDC_TOTP.es.md`](../../AUTH_OIDC_TOTP.es.md).

**Añadir miembro** enlaza un usuario Norix **ya existente** por correo (`TeamService.AddTeamMember`). No hay email de invitación, lista de invitaciones pendientes ni enlace de aceptación (#202).

## Cuotas de equipo

En **Equipo y acceso**, elige un equipo para ver uso y fijar topes blandos:

| Tope | Cómo se mide | Dónde se aplica |
|---|---|---|
| Max vCPU | `cpu_shares/1024` × réplicas (+ sandboxes) | Create / Update workload, autoscaler al subir |
| Max RAM MB | `memory_limit_mb` × réplicas (+ sandboxes) | igual |
| Max workloads | workloads activos (no `failed` / `deleting`) | CreateWorkload |
| Max replicas | suma de `replica_count` | Create / Update / autoscaler |
| Max sandboxes / previews / disk | medidores existentes | create sandbox / preview / disco |

`0` = ilimitado. Si se supera → Connect `FailedPrecondition` (otros equipos no se ven afectados). Uso vía `TeamService.GetTeamUsage` y en la UI.

Los topes duros de entorno (`NORIX_MAX_*`) siguen aplicando — ver [límites de escala](./scale-limits.md).

## Límites de inicio de sesión

| Qué | Límite |
|---|---|
| Contraseñas o códigos del autenticador fallidos de una cuenta | 5 cada 15 minutos, desde cualquier dirección |
| Inicios de sesión desde una dirección (IPv4, o IPv6 /64) | 30 por minuto |

- Una cuenta bloqueada responde «too many failed attempts», incluso con la contraseña correcta. Las sesiones abiertas y el SSO siguen funcionando. Quien conozca un correo puede bloquear su login con contraseña 15 minutos; si eso es un problema, usa SSO.
- Cada código del autenticador vale una sola vez. Si acabas de usar uno, espera al siguiente.
- Una contraseña incorrecta, un correo desconocido y una cuenta SSO reciben la misma respuesta.
- Los contadores están en la memoria de cada control plane: se reinician con él y, con varias réplicas, cada una cuenta por separado.

**Detrás de un proxy:** pon sus direcciones en `NORIX_TRUSTED_PROXIES` (`10.0.0.5,172.16.0.0/12`). Norix leerá entonces el cliente de `X-Forwarded-For`; sin ello, todos los usuarios comparten el límite del proxy. Un proxy en el mismo host no necesita nada, y el compose de HTTPS del panel ya lo define.

## Tokens de acceso personal (PAT)

1. **Equipo y acceso** → **Tokens de acceso personal**.
2. **Create token** (nombre p.ej. `cli` o `mcp`) → copia el valor `norix_pat_…` (solo una vez).
3. Llama a la API con `Authorization: Bearer <token>`.
4. **Revoke** al terminar; en DB solo hay hash SHA-256.

Heredan el rol del usuario. Expiración opcional vía API (`expires_at`). Auditoría: `user.pat_created` / `user.pat_revoked`. Issue #22.

El mismo PAT sirve para la CLI (`norix login`) y el servidor MCP (`NORIX_TOKEN` / `~/.norix/token`) — ver [Servidor MCP](./mcp.md). Preferir un token dedicado y revocable para clientes AI.
