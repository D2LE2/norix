# Security Policy

**Español:** [`SECURITY.es.md`](SECURITY.es.md)

## Reporting

Report vulnerabilities **privately** to the maintainers. Do not open public issues for active exploits.

The preferred channel is GitHub private vulnerability reporting: open a draft advisory at <https://github.com/D2LE2/norix/security/advisories/new>. Only the maintainers can see the report. Please include the affected version (`GET /status` or the release tag), the component (control plane, agent, CLI, web, installer), reproduction steps, and the impact you observed.

## Supported versions

| Version | Supported |
|---|---|
| 1.0.0-rc.x | Yes: fixes go in the next candidate |
| 1.0.0-beta.x | No: [update](docs/UPGRADE.md) |
| 1.0.x (GA) | Yes, once released |
| < 1.0 / alpha | Best effort |

## Workload environment variables

`workloads.env_vars` are stored as an AES-256-GCM envelope (`NORIX_BUILD_SECRETS_KEY`). List/get API responses mask values (`********`). Plaintext is decrypted only when building desired state for agents/local runtime. Legacy plaintext rows are re-encrypted at control-plane startup. The client secret of an SSO provider is encrypted the same way, and the API never returns it.

## First-admin bootstrap

`CreateInitialAdmin` always requires the one-time **installation token**, printed by the installer and in the control plane log until the first admin exists. It also requires a **loopback** client, **HTTPS** (`X-Forwarded-Proto` from a proxy on the same host or in `NORIX_TRUSTED_PROXIES`), or explicit `NORIX_ALLOW_INSECURE_BOOTSTRAP=1`. Docker one-click sets the opt-in for published ports; remove it after TLS. See [getting started](docs/user/getting-started.md) / [ES](docs/user/es/getting-started.md).

## Installer / release integrity

The installers, **Update agent**, `norix-agent update` and `norix-control-plane update` verify **SHA256SUMS** and the Sigstore **cosign** signature before they install a binary. They stop when the signature is missing or was made by another repository. `NORIX_SKIP_COSIGN=1` / `--skip-cosign` turns it off, only for your own builds.

Manual download → verify → run: see [README](README.md#verify-release-binaries-download--verify--run) / [README.es.md](README.es.md#verificar-binarios-del-release-bajar--verificar--ejecutar).

## Agent credentials

Node bearers can be **rotated** (next heartbeat) or **revoked** from the dashboard. Optional mTLS binds a client-cert SHA-256 per node (`NORIX_TLS_*`, `NORIX_AGENT_MTLS_CA`, agent `NORIX_AGENT_CLIENT_*`). See [ADR-004](docs/adr/ADR-004-agent-auth.md) and [agent-auth.md](docs/user/agent-auth.md).

## Docker socket

Mounting `/var/run/docker.sock` into a container is effectively host root on a rootful daemon. Production Compose mounts the socket on the **agent** only — not the control plane. Opt-in embedded runtime (`NORIX_EMBEDDED_RUNTIME=1`) is documented in [docker-socket.md](docs/user/docker-socket.md) / [ES](docs/user/es/docker-socket.md). Optional hardening: socket proxy, rootless Engine.

## Repositories

A repository can use only its own files, and a Compose stack cannot ask for access to the server. See [Compose stacks](docs/user/compose-stacks.md#what-a-stack-cannot-ask-for) / [ES](docs/user/es/compose-stacks.md). The code of the repository still runs: a container shares the kernel of the server, so do not use Norix to run code that you do not trust.

## Release checklist

Before each release candidate we run the [Stage 0 checklist](docs/runbooks/STAGE0_RC1_CHECKLIST.md) / [ES](docs/runbooks/STAGE0_RC1_CHECKLIST.es.md).

## Secrets

Never commit `.env`, join tokens, or `NORIX_BUILD_SECRETS_KEY`. Rotate join tokens after use.
