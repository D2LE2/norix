# ADR-006 — Secure node web shell (agent-backed)

Estado: **accepted** (implemented in [#196](https://github.com/xiron902224/norix/issues/196))  
Issue: [#196](https://github.com/xiron902224/norix/issues/196)

## Contexto

Operators want a **Web shell** tab on the node detail page (Coolify-like UX) without unsafe shortcuts: raw agent URLs in the browser, long-lived secrets in JS bundles, or unauthenticated bridges to the host.

Norix already has:

- Session / PAT auth to the control plane (CP)
- Agent ↔ CP trust via node bearer (+ optional mTLS) — [ADR-004](./ADR-004-agent-auth.md)
- Audit events for mutations

An interactive PTY is a **high-privilege remote code path** on the node host. It must fail closed and be audited before any UI ships.

## Decisión

### v1 shape (to implement after this ADR is accepted)

1. **Browser talks only to the CP** — never opens a socket directly to the agent. Terminal I/O is proxied: `browser ⇄ CP (authenticated WS/stream) ⇄ agent (mTLS/bearer)`.
2. **AuthZ**: require mutator role (`owner` / `admin`); member is deny. Same org/node RLS as other node RPCs.
3. **Session lifecycle**: short-lived shell session id (≤ 30 min idle TTL); explicit close; revoke on logout / PAT revoke / node revoke.
4. **Agent execution**:
   - Default scope: **workload container exec** (`docker exec` into a running Norix workload on that node) when `workload_id` is provided.
   - Host shell (`/bin/bash` on the node) is **opt-in** behind `NORIX_NODE_HOST_SHELL=1` and a second confirmation in the UI; off by default.
   - Allowlisted binaries only; no arbitrary `curl`/`wget` proxy from the agent for “shell helpers”.
5. **No SSRF**: the CP does not fetch operator-supplied URLs; the only upstream is the enrolled agent for that `node_id`.
6. **Audit**: every open / resize / close (and optionally command boundaries) → `audit_events` with `user_id`, `node_id`, `org_id`, client IP, timestamp. Do not log full PTY transcripts by default (PII / secrets risk); opt-in `NORIX_SHELL_AUDIT_IO=1` for regulated envs.
7. **Feature flag**: `NORIX_WEB_SHELL=0` default until GA; UI tab hidden unless enabled.

### Explicitly out of scope for first merge

- Sharing one shell session across multiple browser tabs as a collaborative terminal
- Rootless / firejail hardening beyond Docker/micro-VM isolation already used for workloads
- Recording full session video/playback

## Threat model (STRIDE)

| Amenaza | Superficie | Mitigación |
|---|---|---|
| Spoofing | Stolen session cookie / PAT | Same session store; short shell TTL; re-check auth on WS upgrade |
| Tampering | Forged `node_id` / cross-tenant | RLS + resolve node in org before proxy; agent ignores foreign session tokens |
| Repudiation | “Who ran what?” | Audit open/close (+ optional IO); UI shows actor |
| Information disclosure | Transcripts, secrets in PTY | Default no IO logging; strip Authorization from any error pages |
| Denial of service | Many PTY sessions | Cap concurrent shells per org/node; idle timeout |
| Elevation of privilege | Member → host root | Role gate; host shell off by default; prefer container exec |

**Attacker goals we reject:**

- Anonymous shell via leaked agent URL
- Using the CP as an open HTTP proxy (SSRF) to reach RFC1918 / metadata
- Lateral movement to another org’s node via IDOR on `node_id`

## Alternativas

| Opción | Por qué no (v1) |
|---|---|
| Browser → agent WebSocket direct | Exposes agent ports; harder mTLS from browsers; SSRF/CORS mess |
| SSH bastion from UI | Extra host key / jump-host ops; duplicates agent trust |
| Full host shell only | Too much blast radius for default PaaS UX |

## Consecuencias

- Needs new proto RPCs / WS route (design in implementation PR): e.g. `OpenNodeShell` / bidirectional stream.
- Node detail UI shows a **disabled / “coming soon”** or hidden tab until `NORIX_WEB_SHELL=1` **and** agent build supports the RPC.
- Docs EN/ES must warn: host shell ≈ root on the worker; prefer workload exec.
- UX split ([#220](https://github.com/xiron902224/norix/issues/220)): **Nodes → Shell** = host only (gated); **Application detail → Shell** = workload `docker exec` on the assigned node. Same CP hub and audit `mode`.

## References

- Issue [#196](https://github.com/xiron902224/norix/issues/196)
- [ADR-004 agent auth](./ADR-004-agent-auth.md)
- [threat-model-s19.md](../threat-model-s19.md) (append shell section)
- Kubernetes `kubectl exec` / Coolify terminal patterns (inspiration only — not a clone)
