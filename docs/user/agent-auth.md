# Agent authentication

## Default: node bearer token

When a node is added, the panel returns a **node token**. The agent stores it in `node-state.json` and sends `Authorization: Bearer …` on check-in and reports.

### Rotate (UI / API)

The node → **Settings** → **More options** → **Change its key**. The next successful check-in returns a new token; the agent overwrites local state. The previous token works for ~15 minutes.

### Revoke

**Remove the permission** invalidates the bearer immediately. Add it again with a fresh **key to add a node**.

Revoke leaves a not connected/revoked row in the Nodes list. To remove the node from the org after emptying it or stopping its apps, use **Remove node** (owner/admin) — see [Nodes & agents](./nodes-agents.md#remove-a-worker-from-norix-221).

## Optional mTLS

1. Issue a client certificate for the node (external CA).
2. Compute SHA-256 of the DER cert (`openssl x509 -in node.crt -outform DER | sha256sum`).
3. Nodes → paste fingerprint → **Save client cert**.
4. Panel HTTPS: `NORIX_TLS_CERT`, `NORIX_TLS_KEY`, `NORIX_AGENT_MTLS_CA` (CA PEM that signed node certs).
5. Agent: `NORIX_AGENT_CLIENT_CERT`, `NORIX_AGENT_CLIENT_KEY`, optional `NORIX_AGENT_CA_CERT`.
6. Strict mode: `NORIX_REQUIRE_AGENT_MTLS=1`.

Design: [ADR-004](../adr/ADR-004-agent-auth.md). Español: [es/agent-auth.md](./es/agent-auth.md).
