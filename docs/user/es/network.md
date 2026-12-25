# Red y proxy

## Red privada WireGuard (#48)

> **Beta.** CI todavía no prueba la conexión entre servidores reales ([#348](https://github.com/D2LE2/norix/issues/348)).

Los nodos comparten la red `10.88.0.0/16`, con nombres `*.norix.internal`. El control plane envía el plan de red a cada agent con sus avisos.

| Modo | Cómo |
|---|---|
| **Activo (por defecto)** | `NORIX_APPLY_WIREGUARD` sin definir, `1` o `true`: los agents ejecutan `wg-quick` y `nft` si están instalados |
| **Solo escribir** | `NORIX_APPLY_WIREGUARD=0` (o `false`, `off`, `dry-run`): solo se escriben `wg-norix.conf`, `norix.nft` y la copia del DNS |
| **Faltan herramientas** | Sin `wg-quick` o `nft` no se aplica nada; los ficheros se escriben igual |

Si algo falla al aplicar, el agent **vuelve** a la configuración anterior de WireGuard y de nft, si existe.

### Cambio de claves

`AgentService.RotateNodeWireGuardKeys` (owner o admin) cambia las claves de un nodo y conserva su dirección. Queda registrado como `node.wg_rotate`, y el resto de los nodos de la organización reciben la clave nueva.

### Conexión entre aplicaciones

El nombre interno de una aplicación (`ServiceFQDN`) apunta a la dirección de su nodo en la red privada, que está en los `AllowedIPs` de WireGuard. Test: `go test ./internal/network/ -run Connectivity -count=1`. Laboratorio: `./test/mesh/connectivity.sh`.

## Página Red

La página **Red** del panel muestra el estado (`GetNetworkStatus`), también si se aplica o solo se escribe (`apply_enabled`).

## Proxy

Caddy termina el TLS y envía el tráfico a las aplicaciones. Los agents aplican las rutas en los nodos que hacen de proxy.

Si los enlaces HTTPS salen mal, revisa `NORIX_EDGE_HTTPS_PORT` (por defecto `443`; en Vite local, `VITE_EDGE_HTTPS_PORT`) y los puertos de tu proxy.
