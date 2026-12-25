# Threat model (S19) — STRIDE corto

| Amenaza | Superficie | Mitigación v1 |
|---|---|---|
| Spoofing | Join tokens, sesiones | Tokens de un uso; sesión opaca hasheada; rotar join tokens |
| Tampering | Desired state / edge config | Solo CP escribe; Caddy load + health rollback |
| Repudiation | Mutaciones | audit_events con actor |
| Information disclosure | Logs/API errors | No filtrar SQL; secretos AES; RLS |
| Denial of service | Login/bootstrap | Rate limit; lockout path |
| Elevation of privilege | RBAC | requireMutator; roles owner/admin/member |

## Repositorios y descargas (#374, #540)

| Amenaza | Mitigación |
|---|---|
| Un repositorio lee archivos del servidor (rutas, enlaces simbólicos, `env_file`, `include`) | Solo se aceptan rutas dentro del checkout, comprobadas antes de ejecutar Compose |
| Un stack Compose pide el control del servidor (`privileged`, `devices`, red o procesos del host, volúmenes de otros) | `agent/src/compose_guard.rs` revisa el modelo resuelto; `NORIX_COMPOSE_ALLOW_HOST_ACCESS=1` lo desactiva en un servidor |
| Una redirección o un DNS que cambia llega a la red privada | El cliente HTTP comprueba la IP en cada conexión (webhooks, SAML, OIDC). Git solo usa HTTPS y SSH |
| Una actualización trae un binario de otra persona | Firma cosign obligatoria en instaladores, agent y control plane |

**Riesgos que aceptamos en v1:** los contenedores comparten el kernel del servidor. Con `NORIX_EMBEDDED_RUNTIME=1`, el build se hace en la máquina del control plane. Un proveedor OIDC puede estar en la red privada, porque es lo normal en empresas; nunca en la propia máquina ni en la dirección de metadatos de la nube.

Pentest checklist: RLS cross-tenant, path traversal en logs, SSRF en webhooks, privilege escalation en team invites.

## Docker socket (`/var/run/docker.sock`) — #10

**Amenaza:** montar el socket de Docker en un contenedor otorga el poder del daemon (en instalación rootful ≈ root del host): crear contenedores privilegiados, montar `/`, etc.

**Trade-off Norix:**

| Diseño | Blast radius | UX one-box |
|---|---|---|
| Socket en **control-plane** (legacy embedded runtime) | Compromiso del panel/API → host | Simple, peor seguridad |
| Socket solo en **agent** (default Compose) | Compromiso del agent → host; CP sin socket | Un servicio más + join token |
| Socket proxy / rootless | Reduce o acota impacto; no elimina necesidad de API amplia para builds | Ops extra |

**Mitigación v1:** Compose de producción **no** monta el socket en el control-plane; el servicio `agent` sí. `NORIX_EMBEDDED_RUNTIME=1` + override `docker-compose.embedded-runtime.yml` es opt-in documentado. Installer advierte y enlaza [`docs/user/docker-socket.md`](./user/docker-socket.md).

**Fuera de alcance v1:** exigir proxy en el path default (el agent necesita create/build/start). Rootless y proxy quedan documentados como hardening opcional.

## Node web shell (#196) — ADR-006

Interactive PTY from the dashboard is **not enabled by default**. Design gate: [`docs/adr/ADR-006-node-web-shell.md`](./adr/ADR-006-node-web-shell.md).

| Amenaza | Mitigación v1 (planned) |
|---|---|
| Browser → agent direct | Forbidden; CP proxies only |
| SSRF via shell helpers | No arbitrary upstream fetch; allowlisted agent only |
| Host root via UI | Host shell opt-in (`NORIX_NODE_HOST_SHELL`); default = workload `docker exec` |
| Silent abuse | Audit open/close; short session TTL; `owner`/`admin` only |
| Feature surprise | `NORIX_WEB_SHELL=0` until GA |

Pentest extras when implementing: cross-org `node_id`, expired shell session reuse, concurrent session caps.
