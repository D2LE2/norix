# Checklist de seguridad (Stage 0)

🇬🇧 [English](./STAGE0_RC1_CHECKLIST.md)

Lo mínimo antes de poner Norix en una dirección pública (#319). Se ejecuta antes de cada versión candidata. Una fila es `correcto` solo cuando alguien hizo la comprobación. Una fila que falla necesita un issue, y si es crítica detiene la versión.

**Última ejecución:** 2027-01-01, para `v1.0.0` (commit `3de4ab4`). Las anteriores fueron el 2026-12-29 (commit `79432f5`) y el 2026-12-25, para `v1.0.0-rc.1`. *Laboratorio* es un control plane con una base de datos nueva. *CI* es una comprobación que se ejecuta en cada pull request.

| ID | Control | Issue | Cómo comprobarlo | Evidencia | Resultado |
|---|---|---|---|---|---|
| S0-AUTH | La adivinación de contraseñas y códigos está limitada por cuenta y por dirección | #366 | `go test ./internal/api -run 'TestLoginAttempts\|TestAuthAttempts\|TestRateLimiter'` | Laboratorio: intentos 1–5 → 401, 6 y 7 → 429 | correcto |
| S0-BOOT | El primer administrador necesita el token de instalación, y HTTPS o un cliente local | #368 | `CreateInitialAdmin` con curl, desde el servidor y desde su dirección de red | Laboratorio: local sin token → 403. Desde la red sin HTTPS → 400, también con el token. Local con token → creado | correcto |
| S0-INST | Los instaladores y las actualizaciones se detienen sin una firma válida | #378, #540 | `test/smoke/installers.sh`; `norix-agent update` y `norix-control-plane update` con una versión firmada por otro repositorio | CI, y laboratorio el 2026-12-29: la otra firma se rechaza y el binario no cambia; la correcta se instala | correcto |
| S0-DISK | Los secretos del agent son privados | #370 | `cd agent && cargo test` | CI: archivos con modo `0600`, bases de datos en `127.0.0.1` | correcto |
| S0-HMAC | Un webhook de push necesita su propio secreto | #367 | `go test ./internal/api -run 'TestPushWebhook\|TestGitHubWebhook'` | CI: firma incorrecta → 401, revocado → rechazado, uno de antes de la 1.0.0-rc.1 → 410 (#678) | correcto |
| S0-RLS | Una organización no puede leer los datos de otra | #365 | Trabajo de CI *PostgreSQL migrations and RLS*; `select rolsuper, rolbypassrls from pg_roles` | CI y laboratorio: 84 tablas con RLS forzado. `norix_app` no es superusuario y ve 0 proyectos sin organización, cuando hay 1 | correcto |
| S0-SOCK | El control plane no tiene el socket de Docker | #10 | `docker compose -f deploy/norix/docker-compose.prod.yml config`, con el `.env` de la instalación | Solo lo monta el servicio `agent` | correcto |
| S0-SSRF | Norix no se conecta a direcciones privadas por encargo de un usuario | #374, #540 | `go test ./internal/gitssrf`; un canal de notificación a `127.0.0.1`, `169.254.169.254` y `10.0.0.1` | Laboratorio: las tres → 400. CI: una redirección a una dirección privada se rechaza | correcto |
| S0-REPO | Un repositorio no puede leer archivos del servidor ni controlarlo | #147, #374, #540 | `cd agent && cargo test compose_guard` | CI: se rechaza cada opción y cada ruta no permitida | correcto |
| S0-CORS | Otra web no puede leer la API | — | `curl -H 'Origin: https://evil.example'`; `TestWithCORS…` | Laboratorio: la respuesta no lleva `Access-Control-Allow-Origin` | correcto |
| S0-METRICS | Las métricas necesitan una sesión | — | `curl /metrics` | Laboratorio: 401 | correcto |
| S0-LOG | El registro no contiene secretos | #370 | Inicios de sesión fallidos y correctos; después, buscar en el registro la contraseña, la dirección de la base de datos y la clave de cifrado | Laboratorio: 0 coincidencias. El token de la primera cuenta sale a propósito: sirve una vez | correcto |

## Límites que aceptamos en la 1.0

- Los contenedores comparten el kernel del servidor. No uses tus aplicaciones para ejecutar código en el que no confías: para eso están los [sandboxes](../user/es/sandboxes.md), que son beta y usan una micro-VM o gVisor. Sin gVisor, un sandbox también comparte el kernel.
- Con `NORIX_EMBEDDED_RUNTIME=1`, el control plane necesita el socket de Docker y construye en su propio servidor. Está apagado por defecto.
- El agent controla Docker, así que quien controla el agent controla su servidor. Consulta [Socket de Docker](../user/es/docker-socket.md).
- Un proveedor OIDC puede estar en una red privada, porque es donde lo suelen tener las empresas.

Consulta también el [modelo de amenazas](../threat-model-s19.md) y [SECURITY.es.md](../../SECURITY.es.md).
