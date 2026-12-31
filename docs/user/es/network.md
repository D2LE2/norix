# Red y proxy

## Salida a internet de una app

En **Redes**, pulsa **Cambiar** junto a una app y elige a qué puede llegar:

| Opción | A qué puede llegar la app |
|---|---|
| **Todo internet** | A todo. Es lo habitual |
| **Nada** | Solo a las apps y bases de datos de su proyecto |
| **Solo algunas direcciones** | A su proyecto y a las direcciones IP o rangos que escribas. También al DNS |

Una app limitada sigue recibiendo visitas. El cambio tarda unos segundos y la app no se reinicia.

El **estado** dice lo que confirma el nodo: **Limitada** significa que las reglas están puestas. **Sin limitar** dice por qué.

- El nodo necesita el paquete `nftables` y un agente que se ejecute como root, como lo deja el instalador. `NORIX_APPLY_WIREGUARD` no cambia esto.
- Escribe direcciones IP, no nombres: un nombre como `api.example.com` cambia de dirección.
- El límite es para lo que sale del proyecto. La app sigue llegando al servidor donde se ejecuta, y puede que siga consultando nombres.
- Después de reiniciar el servidor, el límite vuelve cuando arranca el agente. Las apps pueden arrancar unos segundos antes.
- En un proyecto con una app limitada, un contenedor nuevo tiene internet cuando el agente lo ve: al momento con Docker, y en unos 5 segundos con otros motores. Cuando un contenedor se para, su permiso no pasa al siguiente que recibe su dirección.
- Funciona con apps en contenedores. Las apps con Compose, las micro-VM y las funciones no se pueden limitar.
- Si en el mismo proyecto hay Compose o una base de datos, una app limitada puede usarlos para llegar a internet si ellos se lo permiten.

## Red privada WireGuard (#48)

> **Beta.** La CI conecta tres agents con WireGuard, cambia una clave y los vuelve a conectar (#348). Están en una sola máquina: servidores de proveedores distintos no se han probado todavía ([#595](https://github.com/D2LE2/norix/issues/595)).

Cada nodo necesita `wireguard-tools` y `nftables`, y el **puerto UDP 51820** abierto para los otros nodos. Se buscan en la IP que el panel ve de cada nodo, así que sus nombres no necesitan DNS. Si el panel no la puede ver (su propio servidor), ese nodo se conecta a los otros por sí mismo.

Los nodos comparten la red `10.88.0.0/16`, con nombres `*.norix.internal`. El panel envía el plan de red a cada agent con sus avisos.

| Modo | Cómo |
|---|---|
| **Activo (por defecto)** | `NORIX_APPLY_WIREGUARD` sin definir, `1` o `true`: los agents ejecutan `wg-quick` si `wg-quick` y `nft` están instalados |
| **Solo escribir** | `NORIX_APPLY_WIREGUARD=0` (o `false`, `off`, `dry-run`): solo se escriben `wg-norix.conf`, `norix.nft` y la copia del DNS |
| **Faltan herramientas** | Sin `wg-quick` o `nft` el nodo no se conecta, y **Redes** lo dice |

El agent guarda la configuración en su propio directorio, y la copia en `/etc/wireguard/wg-norix.conf` para arrancarla: desde la 26.04, Ubuntu solo deja que `wg-quick` lea ese directorio.

El agent reinicia WireGuard solo cuando cambia el plan. Si algo falla al aplicar, el agent **vuelve** a la configuración anterior de WireGuard y de nft, si existe.

### Cambio de claves

`AgentService.RotateNodeWireGuardKeys` (owner o admin) cambia las claves de un nodo y conserva su dirección. Queda registrado como `node.wg_rotate`, y el resto de los nodos de la organización reciben la clave nueva.

### Conexión entre apps

El nombre interno de una app (`ServiceFQDN`) apunta a la dirección de su nodo en la red privada, que está en los `AllowedIPs` de WireGuard. Test: `go test ./internal/network/ -run Connectivity -count=1`. Conexión real, con tres agents: `./test/multinode/smoke.sh`.

## Página Redes

Con dos nodos o más, **Redes** muestra la dirección privada de cada uno, su estado y el último error. Docker separa los proyectos de un nodo: cada uno tiene su propia red.

## Proxy

Caddy termina el TLS y envía el tráfico a las apps. Los agents aplican las rutas en los nodos que hacen de proxy.

Si los enlaces HTTPS salen mal, revisa `NORIX_EDGE_HTTPS_PORT` (por defecto `443`) y los puertos de tu proxy.
