# Pruebas de carga (k6)

Norix incluye scripts de Grafana [k6](https://grafana.com/docs/k6/latest/) en [`test/load/`](../../../test/load/). Usan la misma API HTTP **Connect JSON** que el panel y la CLI (`POST /api/v1.Service/Method` con `Content-Type: application/json` y `Connect-Protocol-Version: 1`).

## Scripts

| Script | Qué usa | Cuándo ejecutarlo |
|---|---|---|
| [`k6-smoke.js`](../../../test/load/k6-smoke.js) | Solo `GET /healthz` | En CI o como comprobación rápida |
| [`k6-api.js`](../../../test/load/k6-api.js) | Inicio de sesión, `CreateProject`, `CreateWorkload` e intento de `Deploy`, `ListProjects`, y lecturas simultáneas que imitan a muchos agents | En un laboratorio con un panel real (`NORIX_LOAD_FULL=1`) |

### Agents simulados

`AgentService/Heartbeat` necesita el **token de un nodo** dado de alta con `EnrollNode`. El script **no** da de alta cientos de agents falsos, porque llenarían el inventario y necesitarían tokens. Para nodos simulados, mira [100 apps y 32 nodos](#100-apps-y-32-nodos). Aquí, el escenario `heartbeat_fanout` lanza muchas peticiones a la vez:

1. `GET /healthz`: la misma comprobación ligera que usan los agents y las sondas.
2. `ListProjects` con sesión: la misma lectura que hace el panel.

Para probar avisos reales, da de alta un agent y mira las métricas del panel mientras cambias su intervalo. Consulta [Nodos y agents](./nodes-agents.md).

## Instalar k6

```bash
# Ejemplo para Debian y Ubuntu. Otros sistemas: https://grafana.com/docs/k6/latest/set-up/install-k6/
sudo gpg -k
sudo gpg --no-default-keyring --keyring /usr/share/keyrings/k6-archive-keyring.gpg \
  --keyserver hkp://keyserver.ubuntu.com:80 --recv-keys C5AD17C747E3415A3642D57D77C6C491D6AC1D69
echo "deb [signed-by=/usr/share/keyrings/k6-archive-keyring.gpg] https://dl.k6.io/deb stable main" \
  | sudo tee /etc/apt/sources.list.d/k6.list
sudo apt-get update && sudo apt-get install k6
```

## Prueba rápida (sin Norix completo)

CI usa un servidor mínimo (`test/load/mock-healthz.py`), así que no necesita PostgreSQL ni el panel:

```bash
python3 test/load/mock-healthz.py &   # escucha en :8080
k6 run -e NORIX_API=http://127.0.0.1:8080 test/load/k6-smoke.js
```

Contra un panel real:

```bash
curl -sf http://127.0.0.1:8080/healthz   # debe responder ok
k6 run -e NORIX_API=http://127.0.0.1:8080 test/load/k6-smoke.js
```

## Prueba completa de la API (manual)

Necesitas PostgreSQL y el panel en `:8080` (consulta [CONTRIBUTING](../../../CONTRIBUTING.es.md)). Usa mejor una organización **nueva**, o las credenciales de una que ya exista.

```bash
export NORIX_API=http://127.0.0.1:8080
export NORIX_LOAD_FULL=1
# Base de datos nueva (sin administrador todavía):
export NORIX_LOAD_EMAIL="load-$(date +%s)@example.com"
export NORIX_LOAD_PASSWORD='load-test-password-change-me'
# O una que ya está configurada:
# export NORIX_LOAD_EXISTING_EMAIL=owner@example.com
# export NORIX_LOAD_EXISTING_PASSWORD='…'
# export NORIX_LOAD_TOKEN=…   # opcional: usa esta sesión

k6 run test/load/k6-api.js
```

Ajustes opcionales:

| Variable | Por defecto | Significado |
|---|---|---|
| `NORIX_LOAD_DURATION` | `30s` | Duración de cada escenario |
| `NORIX_LOAD_HEALTH_VUS` | `10` | Usuarios virtuales de `/healthz` |
| `NORIX_LOAD_READ_VUS` | `5` | Usuarios virtuales de `ListProjects` |
| `NORIX_LOAD_DEPLOY_RATE` | `2` | Apps creadas por segundo |
| `NORIX_LOAD_HB_VUS` | `25` | Máximo de agents simulados |

`Deploy` sin un agent conectado suele responder con un error de Connect (HTTP 4xx o 5xx). El script lo acepta: mide la API, no el despliegue.

## CI

El trabajo **k6 health smoke** de GitHub Actions (`.github/workflows/ci.yml`):

1. Instala k6.
2. Arranca `mock-healthz.py`.
3. Ejecuta `k6-smoke.js`.

La prueba completa `k6-api.js` es **manual**, porque necesita base de datos y sesión. No la actives en cada pull request sin un entorno propio para ella.

## 100 apps y 32 nodos

`internal/loadtest` arranca un panel y un PostgreSQL reales, 32 nodos simulados que envían lo mismo que un agent, 100 apps en un proyecto y 8 pestañas del panel abiertas. Mide las páginas y después reinicia el panel con todos los nodos conectados. Necesita Docker y Go, y borra solo lo que creó.

```bash
cd control-plane
go run ./internal/loadtest                       # diez minutos
go run ./internal/loadtest -duration 1h -check   # una hora; falla si no se cumple un objetivo
```

Los objetivos: el panel y PostgreSQL, con un agent, por debajo de 500 MiB; p95 de las páginas por debajo de 200 ms; ningún error; todos los nodos de vuelta en menos de un minuto tras reiniciar el panel, y ninguna app reiniciada. CI hace tres minutos en cada pull request, y acepta el triple del objetivo en tiempo porque sus máquinas son compartidas.

Los nodos son simulados: no arrancan contenedores. Resultados: [Huella de recursos](./footprint.md#100-apps-y-32-nodos).

## Resultados medidos

El 2026-12-25, contra un panel y un PostgreSQL reales en la misma máquina que k6: AMD A9-9410 (2 núcleos, 2016), 7,2 GiB de memoria, Debian 13, k6 1.4. Ajustes por defecto.

| Medida | `k6-smoke.js` | `k6-api.js` |
|---|---:|---:|
| Peticiones | 150 | 18.059 (426 por segundo) |
| Tiempo de respuesta, mediana | 1,2 ms | 2,4 ms |
| Tiempo de respuesta, p95 | 4,4 ms | 13,2 ms |
| `ListProjects`, p95 | — | 19 ms |
| Comprobaciones fallidas | 0 | 2 de 18.548 |

Las 2 comprobaciones fallidas son una app que no se creó: el script crea y despliega, 120 cambios en 30 segundos, y Norix acepta 120 cambios por minuto de una sesión. Al terminar, el panel usaba 39 MiB de memoria.

## Sandboxes

`test/load/sandboxes.py` crea sandboxes en un nodo, ejecuta comandos y mueve archivos a través del panel, como hacen los SDK. El 2026-12-29, con el panel, PostgreSQL, el agent y el cliente en la misma máquina: 4 procesadores de un Intel Xeon a 2,30 GHz, 16 GB de memoria, gVisor 20261229.0, 20 sandboxes.

| Medida | Resultado |
|---|---:|
| Crear uno, con su imagen ya descargada, mediana y p95 | 393 y 712 ms |
| Un comando, uno detrás de otro, mediana y p95 | 17 y 19 ms |
| Un comando, 20 a la vez, mediana y p95 | 136 y 218 ms |
| Comandos por segundo | 139 |
| Escribir y leer un archivo de 200 MiB | 257 y 310 MiB/s |
| Memoria del panel: antes, con 20 sandboxes, con 100 comandos abiertos | 33, 36 y 43 MiB |
| Memoria del agent, en los mismos momentos | 6, 6 y 10 MiB |
| Memoria de un sandbox en gVisor que no hace nada | unos 25 MiB |

Entre dos servidores reales, a cada comando se suma el tiempo de la red, y los archivos van a la velocidad del más lento.

### Muchos a la vez en micro-VM

Cada cambio crea 50 sandboxes desde una plantilla en un nodo con 4 procesadores y 16 GB, con 10 clientes a la vez, y ejecuta un comando en cada uno. Dos clases de máquina virtual de GitHub, el 2027-01-02:

| Medida | En Azure, una vez | En Amazon, 7 veces en 6 máquinas |
|---|---:|---:|
| Crear los 50 | 8,3 s | de 5,9 a 6,6 s |
| Un comando en cada uno de los 50 | 0,5 s | de 0,4 a 0,5 s |
| Memoria de cada uno, sin hacer nada | 5 MiB | 6 MiB |
| Arrancar uno solo, desde cero, la mitad de las veces | 329 ms | de 296 a 328 ms |
| Lo mismo, desde una plantilla | 227 ms | de 153 a 175 ms |

Antes de las plantillas y de los que ya están listos, cada arranque era desde cero. Antes del 2027-01-02, una micro-VM que no hacía nada despertaba al servidor todo el tiempo (#834), y las mismas 6 máquinas de Amazon tardaban entre 9 y 92 s en crear las 50. Estas micro-VM están dentro de otra máquina virtual. En las de Amazon, Norix deja cada micro-VM siempre en el mismo procesador, porque una que se mueve puede terminar sola (#802). Todavía no se ha medido ningún servidor real.

## Relacionado

- Pruebas de navegador: [`web/e2e/`](../../../web/e2e/) · [web/README.md](../../../web/README.md)
- API: servicios Connect en `/api/v1.*`
- Cómo pensar las pruebas de carga: [SRE workbook](https://sre.google/workbook/table-of-contents/)
