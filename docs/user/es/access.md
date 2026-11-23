# Acceso y equipos

**Access / Settings**: miembros, roles, SSO/OIDC, **SAML** (#55), TOTP, PAT y **cuotas de equipo** (#56). Detalle operador (OIDC + SAML + TOTP): [`AUTH_OIDC_TOTP.md`](../../AUTH_OIDC_TOTP.md).

**Añadir miembro** enlaza un usuario Norix **ya existente** por correo (`TeamService.AddTeamMember`). No hay email de invitación, lista de invitaciones pendientes ni enlace de aceptación (#202).

## Cuotas de equipo

En **Teams / Access**, elige un equipo para ver uso y fijar topes blandos:

| Tope | Cómo se mide | Dónde se aplica |
|---|---|---|
| Max vCPU | `cpu_shares/1024` × réplicas (+ sandboxes) | Create / Update workload, autoscaler al subir |
| Max RAM MB | `memory_limit_mb` × réplicas (+ sandboxes) | igual |
| Max workloads | workloads activos (no `failed` / `deleting`) | CreateWorkload |
| Max replicas | suma de `replica_count` | Create / Update / autoscaler |
| Max sandboxes / previews / disk | medidores existentes | create sandbox / preview / disco |

`0` = ilimitado. Si se supera → Connect `FailedPrecondition` (otros equipos no se ven afectados). Uso vía `TeamService.GetTeamUsage` y en la UI.

Los topes duros de entorno (`NORIX_MAX_*`) siguen aplicando — ver [límites de escala](./scale-limits.md).

## Tokens de acceso personal (PAT)

1. **Teams / Access** → **Personal access tokens**.
2. **Create token** (nombre p.ej. `cli` o `mcp`) → copia el valor `norix_pat_…` (solo una vez).
3. Llama a la API con `Authorization: Bearer <token>`.
4. **Revoke** al terminar; en DB solo hay hash SHA-256.

Heredan el rol del usuario. Expiración opcional vía API (`expires_at`). Auditoría: `user.pat_created` / `user.pat_revoked`. Issue #22.

El mismo PAT sirve para la CLI (`norix login`) y el servidor MCP (`NORIX_TOKEN` / `~/.norix/token`) — ver [Servidor MCP](./mcp.md). Preferir un token dedicado y revocable para clientes AI.
