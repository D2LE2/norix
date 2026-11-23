# Access & teams

**Access / Settings** manages who can use the organization:

- team members and roles (owner / admin / member as exposed in UI). **Add member** links an **existing** Norix user by email (`TeamService.AddTeamMember`); there is no invite email, pending invite list, or accept link yet (#202 follow-up).
- SSO / OIDC and **SAML** (#55) providers when configured
- TOTP for accounts when enabled
- **Personal access tokens (PAT)** (#22) for CLI / API / MCP
- **Team quotas & usage** (#56)

## Team quotas

On **Teams / Access**, select a team to view live usage and set soft caps:

| Cap | Metered as | Enforced on |
|---|---|---|
| Max vCPU | `cpu_shares/1024` × replicas (+ sandboxes) | Create / Update workload, autoscaler scale-up |
| Max RAM MB | `memory_limit_mb` × replicas (+ sandboxes) | same |
| Max workloads | active workloads (not `failed` / `deleting`) | CreateWorkload |
| Max replicas | sum of `replica_count` | Create / Update / autoscaler |
| Max sandboxes / previews / disk | existing meters | create sandbox / preview / disk usage |

`0` means unlimited. Over-quota returns Connect `FailedPrecondition` and does not change other teams. Query usage via `TeamService.GetTeamUsage` (also shown in the UI).

Hard org/project caps from env (`NORIX_MAX_*`) still apply — see [scale limits](./scale-limits.md).

## Personal access tokens

1. Open **Teams / Access** → **Personal access tokens**.
2. **Create token** (name e.g. `cli` or `mcp`) → copy the `norix_pat_…` value once.
3. Call the API with `Authorization: Bearer <token>` (same as a session cookie bearer).
4. **Revoke** when done; hashes are stored, plaintext never again.

Tokens inherit your user role. Optional expiry via API `expires_at` (RFC3339). Audit: `user.pat_created` / `user.pat_revoked`.

Use the same PAT for the Rust CLI (`norix login`) and the MCP server (`NORIX_TOKEN` / `~/.norix/token`) — see [MCP server](./mcp.md). Prefer a dedicated, revocable token for AI clients.

Invite collaborators at the **GitHub repo** level separately if they develop Norix itself; platform users only need a Norix login.

See [`AUTH_OIDC_TOTP.md`](../AUTH_OIDC_TOTP.md) for operator OIDC, **SAML** (metadata import, ACS, SP cert), and TOTP setup.
