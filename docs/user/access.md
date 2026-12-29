# Access & teams

**Team & access** has three parts: **People** (who can enter), **My account** (your second step and your tokens) and **Organization** (teams, sign-in with the account of your company, shared variables and records).

## Invite a person

1. Open **Team & access** → **People** → **Invite a person**.
2. Write their email and choose what they can do.
3. Copy the link and send it to them. Norix does not send emails, and it shows the link only once.

The person opens the link, chooses a name and a password, and signs in. A link works once and for 7 days. If someone lost it, invite them again: the old link stops working. You can cancel an invitation that nobody used.

The token of the link is after the `#`, so browsers do not send it to the server when they open the page, and it is not in the logs of a proxy. Norix stores only its hash.

| Role | Can |
|---|---|
| Owner | Everything. Nobody can change or remove the owner |
| Administrator | Everything: also invite, remove people and restore the panel |
| Member | See projects, apps and their logs, but not change them |

**Remove** ends the sessions of the person, their access tokens and the invitations that they made at once. Their projects and apps stay. Someone who signs in with the account of your company can enter again: remove them there too.

## Second step to sign in

**My account** → **Turn on**. Add the key to an app that gives codes, and write the code that it shows. To change the phone, Norix first asks for a code of the old one. People who sign in with the account of your company set it up there.

## Teams

A team has its own people, limits and variables. **Organization** → select a team. Only someone who can already enter the panel can be added to a team: with another email, Norix answers that you have to invite them first.

An empty limit means no limit:

| Limit | Metered as | Enforced on |
|---|---|---|
| Processors | `cpu_shares/1024` × copies (+ sandboxes) | Create / Update app, autoscaler scale-up |
| Memory (MB) | `memory_limit_mb` × copies (+ sandboxes) | same |
| Apps | active apps (not `failed` / `deleting`) | Create app |
| Copies | sum of `replica_count` | Create / Update / autoscaler |
| Sandboxes / previews / disk (API only) | existing meters | create sandbox / preview / disk usage |

In the API, `0` means no limit and a negative number is an error. Over-quota returns Connect `FailedPrecondition` and does not change other teams. Query usage via `TeamService.GetTeamUsage` (also shown in the UI).

Hard org/project caps from env (`NORIX_MAX_*`) still apply — see [scale limits](./scale-limits.md).

## Sign-in limits

| What | Limit |
|---|---|
| Failed passwords or authenticator codes of one account | 5 every 15 minutes, from any address |
| Sign-ins from one address (IPv4, or IPv6 /64) | 30 per minute |

- A locked account answers "too many failed attempts", even with the right password. Open sessions and SSO keep working. Anyone who knows an email can lock its password login for 15 minutes; use SSO if that is a problem.
- Each authenticator code works once. If you just used one, wait for the next.
- A wrong password, an unknown email and an SSO account get the same answer.
- The counters are in the memory of each panel: they restart with it, and with several replicas each one counts apart.

**Behind a proxy:** set `NORIX_TRUSTED_PROXIES` to its addresses (`10.0.0.5,172.16.0.0/12`). Norix then reads the client from `X-Forwarded-For`; without it, all users share the limit of the proxy. A proxy on the same host needs nothing, and the panel HTTPS compose file already sets it.

## Personal access tokens

1. Open **Team & access** → **My account**.
2. **Create token**: a name (e.g. `cli` or `mcp`), what it can do and when it expires → copy the `norix_pat_…` value. It is shown once.
3. Call the API with `Authorization: Bearer <token>` (same as a session cookie bearer).
4. **Revoke** when done; hashes are stored, plaintext never again.

| Can | In the API | What it does |
|---|---|---|
| Only look | `"scopes": ["read"]` | Works like a **Member**: sees projects, apps, nodes and logs. It cannot deploy, change, delete, open a terminal, show a secret or create other tokens |
| The same as you | `"scopes": ["*"]`, or nothing | Everything that you can do. The CLI and Terraform need it to deploy |

Before 1.0.0, Norix saved other `scopes` and did not apply them. Those tokens can now only look. Audit: `user.pat_created` / `user.pat_revoked`.

Use the same PAT for the Rust CLI (`norix login`) and the MCP server (`NORIX_TOKEN` / `~/.norix/token`) — see [MCP server](./mcp.md).

Invite collaborators at the **GitHub repo** level separately if they develop Norix itself; platform users only need a Norix login.

A token cannot create other tokens, or change the SSO providers, the two-step sign-in or the place of the backups. Do that in the panel. So a stolen token gives no access after you revoke it.

See [`AUTH_OIDC_TOTP.md`](../AUTH_OIDC_TOTP.md) for operator OIDC, **SAML** (metadata import, ACS, SP cert), and TOTP setup.
