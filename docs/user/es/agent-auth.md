# Autenticación del agent

## Por defecto: bearer del nodo

Al añadir un nodo, el CP devuelve un **node token**. El agent lo guarda en `node-state.json` y lo envía como `Authorization: Bearer …`.

### Rotar

El nodo → **Ajustes** → **Más opciones** → **Cambiar su clave**. El siguiente aviso entrega el token nuevo; el anterior vale ~15 minutos.

### Revocar

**Retirar el permiso** invalida al momento. Hay que añadirlo otra vez con una **clave para añadir un nodo** nueva.

Revocar deja una fila sin conexión o sin permiso en **Nodos**. Para quitar el nodo de la org después de vaciarlo o parar sus apps, usa **Eliminar nodo** (owner/admin) — ver [Nodos y agents](./nodes-agents.md#quitar-un-nodo-de-norix-221).

## mTLS opcional

1. Certificado cliente del nodo (CA externa).
2. SHA-256 del DER: `openssl x509 -in node.crt -outform DER | sha256sum`.
3. Nodos → pegar fingerprint → **Save client cert**.
4. CP en HTTPS: `NORIX_TLS_CERT`, `NORIX_TLS_KEY`, `NORIX_AGENT_MTLS_CA`.
5. Agent: `NORIX_AGENT_CLIENT_CERT`, `NORIX_AGENT_CLIENT_KEY` y, si hace falta, `NORIX_AGENT_CA_CERT`.
6. Estricto: `NORIX_REQUIRE_AGENT_MTLS=1`.

Diseño: [ADR-004](../../adr/ADR-004-agent-auth.md).
