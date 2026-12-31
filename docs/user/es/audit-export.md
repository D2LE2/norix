# Enviar la auditoría a otro sistema

> **Beta.** En el panel, la CLI y la API.

Norix escribe quién hizo qué: despliegues, personas, claves, nodos. Los propietarios y administradores la leen en **Auditoría**, en el menú del panel. Puede enviar cada suceso a tu SIEM o a un bucket **según pasa**, de toda la organización: apps, bases de datos, [sandboxes](./sandboxes.md) y personas.

| Tipo | Qué envía | Cuándo |
|---|---|---|
| `webhook` | Líneas JSON con firma | En unos segundos |
| `syslog` | [RFC 5424](https://datatracker.ietf.org/doc/html/rfc5424), siempre con TLS, con el suceso en JSON | En unos segundos |
| `s3` | Ficheros de líneas JSON, `CARPETA/ORGANIZACIÓN/2026/12/31-…jsonl` | Cada 500 sucesos, o 5 minutos después del primero |

## Añadir uno

Pueden hacerlo los propietarios y administradores. Empieza con lo que pasa desde ese momento. En el panel: **Auditoría → Enviar fuera → Añadir destino**. La página dice si cada destino está al día, o cuántos sucesos faltan y por qué, con **Probar otra vez**. Con la CLI:

```bash
norix audit add --name siem --kind webhook --address https://siem.example.com/norix
norix audit add --name splunk --kind syslog --address logs.example.com:6514
norix audit add --name archive --kind s3 --address https://s3.eu-west-1.amazonaws.com \
  --bucket my-audit --prefix norix --access-key-id AKIA… --secret-access-key @aws-key.txt
norix audit ls
```

Antes de guardar un `s3`, Norix escribe, lee y borra allí un fichero pequeño. Las direcciones y las claves se guardan cifradas, y no se vuelven a enseñar.

Lo que ya pasó se puede descargar: `GET /api/ops/audit/export` da los últimos 10 000 sucesos.

## Cuánto se queda

En la base de datos de Norix, para siempre. `NORIX_AUDIT_RETENTION_DAYS=365` en el panel elimina los sucesos más viejos, con un mínimo de 30 días. **Uno que un destino todavía espera no se elimina**, tampoco cuando ese destino está apagado.

Nadie puede cambiar ni eliminar un suceso desde el panel, la API o la CLI: el propio panel solo tiene permiso para leer y añadir. Quien tiene el servidor sí puede. Para una copia que nadie pueda cambiar, ni con el servidor, envíala a un `s3` con **Object Lock** (o las reglas de retención de tu servicio), con una clave que solo pueda escribir, leer y eliminar sin permiso para quitar versiones. Cada archivo se escribe una vez y nunca más.

## Cada suceso

```json
{"schema":"norix.audit.v1","id":4821,"time":"2026-12-31T01:02:03.000004Z","organization_id":"…",
 "action":"workload.deployed","actor":{"id":"…","email":"ana@example.com"},
 "resource":{"type":"workload","id":"…"},"details":{"name":"web"}}
```

- `actor` está vacío cuando Norix lo hizo solo.
- `details` solo tiene textos, y depende de la acción. Nunca tiene el valor de un secreto.
- `schema` solo cambia si cambia algo que un programa podría leer. Pueden aparecer acciones y detalles nuevos en cualquier momento.

Para [OCSF](https://schema.ocsf.io/), es una *API Activity* (clase 6003): `time` → `time`, `action` → `api.operation`, `actor` → `actor.user.uid` y `email_addr`, `resource` → `resources[].type` y `uid`, `id` → `metadata.uid`, `details` → `unmapped`.

La firma de `webhook` es la misma que la de los [logs](./log-drains.md#http-comprueba-la-firma): `norix audit add` enseña su clave una sola vez.

## Si el destino no responde

- **No se pierde nada.** Los sucesos se quedan en la base de datos de Norix, y lo intenta otra vez, hasta cada 10 minutos. Cuando el destino vuelve, llegan en orden. También después de que el panel arranque de nuevo.
- Un suceso puede llegar **más de una vez**, por ejemplo si se perdió la respuesta del destino. Descarta los que tengan un `id` que ya tienes.
- `norix audit ls` dice cuántos esperan y el último problema. Cuando el más antiguo lleva 15 minutos esperando, Norix envía el aviso `export.late` ([avisos](./ops.md#avisos)).
- `norix audit off` también guarda lo que pasa mientras tanto, para cuando lo actives otra vez. `delete` no.
- Syslog no tiene respuesta. Lo que iba de camino cuando se corta una conexión se puede perder. Si lo necesitas todo, usa `webhook` o `s3`.

## Adónde puede enviar

`webhook` necesita `https`. `webhook` y `syslog` no pueden llegar al propio servidor, a redes privadas ni a los metadatos de un proveedor de nube: quien lleva el panel puede permitir una dirección con `NORIX_GIT_SSRF_ALLOWLIST`. Un `s3` puede estar en una red privada, como el [sitio de las copias](./ops.md#dónde-se-guardan), pero no en el propio servidor.

Con la API: `AuditService.ListAuditSinks`, `SaveAuditSink` y `DeleteAuditSink`. Añadir, cambiar y borrar uno también queda en la auditoría.
