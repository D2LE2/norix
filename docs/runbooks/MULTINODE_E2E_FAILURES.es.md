# Cuando falla la prueba con varios servidores

[English](./MULTINODE_E2E_FAILURES.md)

El trabajo de CI **Multi-node E2E (#37)** no se puede saltar, y el control plane no se compila si falla. Tiene dos partes:

| Script | Qué comprueba |
|---|---|
| `test/smoke/node-returns.sh` | Una aplicación cambia de servidor cuando el suyo se cae, y la copia antigua se borra cuando ese servidor vuelve |
| `test/multinode/smoke.sh` | Dos réplicas arrancan en dos servidores. Uno se vacía, otro se apaga de golpe, y las dos réplicas acaban en el tercero |

Si una comprobación falla, el registro termina con `error:`, el estado de las réplicas y las últimas líneas de cada programa. Empieza por ahí.

| Mensaje | Causa habitual | Dónde mirar |
|---|---|---|
| `expected online nodes named agent-1…` | El agent no arranca (`GLIBC_… not found`) o su token no es válido | Registro de los agents. La imagen debe tener la misma glibc que la máquina que compila el agent, o una más nueva |
| `agent-1 does not reach agent-2` | WireGuard no arrancó, o los nodos no se han saludado (handshake) | `nodes.network_last_error`, y `docker exec norix-mn-agent-1 wg show` con `NORIX_MN_KEEP=1` |
| `Deploy` | El planificador no encuentra servidor | El error dice por qué. Mira `scheduler.go` y la memoria de la máquina |
| `two replicas on two servers: got '2 1'` | Las dos fueron al mismo servidor | La puntuación en `scheduler.Score` |
| `two replicas on two servers: got '0 0'` | El agent no pudo crear los contenedores | Registro de los agents: casi siempre, la descarga de la imagen |
| `timed out waiting for node … offline` | El control plane no detecta que un agent murió | `internal/ops/alerts.go` |
| `both replicas on agent-3` | Una réplica se quedó en un servidor que no funciona | `RescheduleOrphanReplicas` en `schedule.go` y la tabla `replica_leftovers` |
| `Could not resolve host`, `toomanyrequests` | La red o el registro de imágenes | Ejecuta el trabajo otra vez. Si se repite, no es la red |

## Ejecutarla en tu máquina

```bash
test/multinode/smoke.sh
NORIX_MN_KEEP=1 test/multinode/smoke.sh   # lo deja todo en marcha, para mirarlo
```

Usa el puerto 18080 y solo borra los contenedores que crea. Todos los agents usan el Docker de tu máquina, así que esta prueba no muestra los problemas entre dos máquinas reales: para eso, usa [`BETA1_3NODE_INSTALL.md`](./BETA1_3NODE_INSTALL.md).
