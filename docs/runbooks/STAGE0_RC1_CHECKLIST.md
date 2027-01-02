# Stage 0 security checklist

🇪🇸 [Español](./STAGE0_RC1_CHECKLIST.es.md)

The minimum before you put Norix on a public address (#319). Run it before each release candidate. A row is `pass` only when someone ran the check. A row that fails needs an issue, and a critical one stops the release.

**Last run:** 2027-01-02, for `v1.0.0` (commit `e4db90c`). The ones before were on 2027-01-01 (commit `3de4ab4`), on 2026-12-29 (commit `79432f5`) and on 2026-12-25, for `v1.0.0-rc.1`. *Lab* is a control plane with a new database. *CI* is a check that runs on every pull request.

| ID | Control | Issue | How to check it | Evidence | Result |
|---|---|---|---|---|---|
| S0-AUTH | Password and code guessing is limited per account and per address | #366 | `go test ./internal/api -run 'TestLoginAttempts\|TestAuthAttempts\|TestRateLimiter'` | Lab: attempts 1–5 → 401, 6 and 7 → 429 | pass |
| S0-BOOT | The first administrator needs the installation token, and HTTPS or a local client | #368 | `CreateInitialAdmin` with curl, from the server and from its network address | Lab: local without token → 403. From the network without HTTPS → 400, also with the token. Local with token → created | pass |
| S0-INST | Installers and updates stop without a valid signature | #378, #540 | `test/smoke/installers.sh`; `norix-agent update` and `norix-control-plane update` with a release signed by another repository | CI, and lab on 2026-12-29: the other signature is refused and the binary does not change; the right one is installed | pass |
| S0-DISK | Secrets of the agent are private | #370 | `cd agent && cargo test` | CI: files with mode `0600`, databases on `127.0.0.1` | pass |
| S0-HMAC | A push webhook needs its own secret | #367 | `go test ./internal/api -run 'TestPushWebhook\|TestGitHubWebhook'` | CI: wrong signature → 401, revoked → refused, one from before 1.0.0-rc.1 → 410 (#678) | pass |
| S0-RLS | One organization cannot read the data of another | #365 | CI job *PostgreSQL migrations and RLS*; `select rolsuper, rolbypassrls from pg_roles` | CI and lab: 87 tables with forced RLS. `norix_app` is not superuser and sees 0 projects without an organization, when there is 1 | pass |
| S0-SOCK | The control plane has no Docker socket | #10 | `docker compose -f deploy/norix/docker-compose.prod.yml config`, with the `.env` of the installation | Only the `agent` service mounts it | pass |
| S0-SSRF | Norix does not connect to private addresses for a user | #374, #540 | `go test ./internal/gitssrf`; a notification channel to `127.0.0.1`, `169.254.169.254` and `10.0.0.1` | Lab: the three → 400. CI: a redirect to a private address is refused | pass |
| S0-REPO | A repository cannot read files of the server or control it | #147, #374, #540 | `cd agent && cargo test compose_guard` | CI: each option and path that is not allowed is refused | pass |
| S0-CORS | Another website cannot read the API | — | `curl -H 'Origin: https://evil.example'`; `TestWithCORS…` | Lab: no `Access-Control-Allow-Origin` in the answer | pass |
| S0-METRICS | Metrics need a session | — | `curl /metrics` | Lab: 401 | pass |
| S0-LOG | The log has no secrets | #370 | Failed and correct sign-ins, then search the password, the database address and the encryption key in the log | Lab: 0 matches. The token of the first account is there on purpose: it works once | pass |

## Limits that we accept in 1.0

- Containers share the kernel of the server. Do not use your apps to run code that you do not trust: for that there are the [sandboxes](../user/sandboxes.md), which are beta and use a micro-VM or gVisor. Without gVisor, a sandbox shares the kernel too.
- With `NORIX_EMBEDDED_RUNTIME=1`, the control plane needs the Docker socket and builds on its own server. It is off by default.
- The agent controls Docker, so who controls the agent controls its server. See [Docker socket](../user/docker-socket.md).
- An OIDC provider can be on a private network, because companies usually have it there.

See also the [threat model](../threat-model-s19.md) and [SECURITY.md](../../SECURITY.md).
