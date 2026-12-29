# Acceso y equipos

**Equipo y acceso** tiene tres partes: **Personas** (quién puede entrar), **Mi cuenta** (tu segundo paso y tus tokens) y **Organización** (equipos, entrada con la cuenta de tu empresa, variables compartidas y registros). Detalle para operadores (OIDC, SAML y TOTP): [`AUTH_OIDC_TOTP.es.md`](../../AUTH_OIDC_TOTP.es.md).

## Invitar a una persona

1. Abre **Equipo y acceso** → **Personas** → **Invitar a una persona**.
2. Escribe su correo y elige qué puede hacer.
3. Copia el enlace y envíaselo. Norix no envía correos y muestra el enlace una sola vez.

La persona abre el enlace, elige un nombre y una contraseña, y entra. El enlace sirve una vez y durante 7 días. Si alguien lo perdió, invítale otra vez: el enlace anterior deja de funcionar. Puedes cancelar una invitación que nadie ha usado.

El token del enlace va después del `#`: el navegador no lo envía al servidor al abrir la página, y no queda en los logs de un proxy. Norix guarda solo su hash.

| Rol | Puede |
|---|---|
| Propietario | Todo. Nadie puede cambiarlo ni quitarlo |
| Administrador | Todo: también invitar, quitar personas y restaurar el panel |
| Miembro | Ver los proyectos, las apps y sus logs, pero no cambiarlos |

**Quitar** cierra al momento las sesiones de la persona y anula sus tokens y las invitaciones que hizo. Sus proyectos y apps se quedan. Quien entra con la cuenta de tu empresa puede volver a entrar: quítalo también allí.

## Segundo paso para entrar

**Mi cuenta** → **Activar**. Añade la clave a una app que dé códigos y escribe el código que muestra. Para cambiar de teléfono, Norix pide antes un código del anterior. Quien entra con la cuenta de tu empresa lo configura allí.

## Equipos

Un equipo tiene sus personas, sus límites y sus variables. **Organización** → elige un equipo. Solo se puede añadir a alguien que ya puede entrar en el panel: con otro correo, Norix responde que primero hay que invitarle.

Un límite vacío significa sin límite:

| Límite | Cómo se mide | Dónde se aplica |
|---|---|---|
| Procesadores | `cpu_shares/1024` × copias (+ sandboxes) | Crear / actualizar app, autoscaler al subir |
| Memoria (MB) | `memory_limit_mb` × copias (+ sandboxes) | igual |
| Apps | apps activas (no `failed` / `deleting`) | Crear app |
| Copias en marcha | suma de `replica_count` | Crear / actualizar / autoscaler |
| Sandboxes / previews / disco (solo API) | medidores existentes | crear sandbox / preview / disco |

En la API, `0` significa sin límite y un número negativo es un error. Si se supera → Connect `FailedPrecondition` (otros equipos no se ven afectados). Uso vía `TeamService.GetTeamUsage` y en la UI.

Los topes duros de entorno (`NORIX_MAX_*`) siguen aplicando — ver [límites de escala](./scale-limits.md).

## Límites de inicio de sesión

| Qué | Límite |
|---|---|
| Contraseñas o códigos del autenticador fallidos de una cuenta | 5 cada 15 minutos, desde cualquier dirección |
| Inicios de sesión desde una dirección (IPv4, o IPv6 /64) | 30 por minuto |

- Una cuenta bloqueada responde «too many failed attempts», incluso con la contraseña correcta. Las sesiones abiertas y el SSO siguen funcionando. Quien conozca un correo puede bloquear su login con contraseña 15 minutos; si eso es un problema, usa SSO.
- Cada código del autenticador vale una sola vez. Si acabas de usar uno, espera al siguiente.
- Una contraseña incorrecta, un correo desconocido y una cuenta SSO reciben la misma respuesta.
- Los contadores están en la memoria de cada panel: se reinician con él y, con varias réplicas, cada una cuenta por separado.

**Detrás de un proxy:** pon sus direcciones en `NORIX_TRUSTED_PROXIES` (`10.0.0.5,172.16.0.0/12`). Norix leerá entonces el cliente de `X-Forwarded-For`; sin ello, todos los usuarios comparten el límite del proxy. Un proxy en el mismo host no necesita nada, y el compose de HTTPS del panel ya lo define.

## Tokens de acceso personal (PAT)

1. **Equipo y acceso** → **Mi cuenta**.
2. **Crear token**: un nombre (p. ej. `cli` o `mcp`), qué puede hacer y cuándo caduca → copia el valor `norix_pat_…`. Se muestra una sola vez.
3. Llama a la API con `Authorization: Bearer <token>`.
4. **Revocar** al terminar; en DB solo hay hash SHA-256.

| Puede | En la API | Qué hace |
|---|---|---|
| Solo mirar | `"scopes": ["read"]` | Funciona como un **Miembro**: ve los proyectos, las apps, los nodos y los logs. No puede desplegar, cambiar, borrar, abrir una terminal, mostrar un secreto ni crear otros tokens |
| Lo mismo que tú | `"scopes": ["*"]`, o nada | Todo lo que puedes hacer tú. La CLI y Terraform lo necesitan para desplegar |

Antes de la 1.0.0, Norix guardaba otros `scopes` y no los aplicaba. Esos tokens ahora solo pueden mirar. Auditoría: `user.pat_created` / `user.pat_revoked`. Issue #22.

Un token no puede crear otros tokens, ni cambiar los proveedores de SSO, la verificación en dos pasos o el sitio de las copias. Hazlo en el panel. Así, un token robado no da acceso después de revocarlo.

El mismo PAT sirve para la CLI (`norix login`) y el servidor MCP (`NORIX_TOKEN` / `~/.norix/token`) — ver [Servidor MCP](./mcp.md).
