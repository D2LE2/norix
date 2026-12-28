# Runtime Wasm (#47)

> **Experimental.** No ejecutes código en el que no confías: una función puede abrir conexiones a su servidor y a tu red.

Registra funciones Wasm en la página **Funciones Wasm** del panel. El panel envía el plan a los agents en cada aviso. Los agents descargan los ficheros `.wasm` y los ejecutan con **Wasmtime**, con límites de cómputo (*fuel*) y de memoria.

## De dónde sale el fichero

| `image_ref` | Qué hace |
|---|---|
| Ruta local o `http(s)://…/*.wasm` | Copia o `curl` |
| Referencia OCI | `oras pull` y busca el `.wasm`; si no, `docker create` y `docker cp` de rutas conocidas; si no, busca `*.wasm` en `docker export` |

Si no se consigue el fichero, la función queda en `failed`.

## Límites y servicio

- Fuel: `fuel_limit` (por defecto 1e8)
- Memoria: `memory_limit_mb` (por defecto 128)
- Puerto: `listen_port` fijo entre **19000 y 19999**, calculado con el id de la función; nombre del tipo `*.wasm.norix.internal`

`wasmtime serve` arranca solo si está instalado. Para desactivarlo, pon `NORIX_WASM_SERVE=0` en el agent.

**Instala Wasmtime en el nodo**, en el `PATH` del agent. La CI prueba la versión **48.0.9**, que tiene soporte durante dos años ([versiones](https://github.com/bytecodealliance/wasmtime/releases)). La imagen del agent para Docker no lo trae. La función tiene que ser un componente que responda HTTP (`wasi:http/proxy`): [`examples/hello-wasm`](../../../examples/hello-wasm/) es uno pequeño.

## Si se para

El agent mira el proceso cada pocos segundos. Si se ha parado, lo arranca otra vez al momento. Si se sigue parando, espera 10 segundos, 20, 40… y como mucho 5 minutos. Mientras tanto la función aparece como **No responde**, y el log del agent tiene el error de Wasmtime. Tras un minuto funcionando, la cuenta empieza de cero.

## Estados

| Estado | Significado |
|---|---|
| Pendiente | Ningún nodo ha dicho todavía que tiene el archivo |
| En marcha | `wasmtime` responde las visitas |
| No responde | El nodo tiene el archivo, pero `wasmtime` no está instalado en él, todavía está arrancando o se ha parado |
| Fallido | El nodo no pudo conseguir el archivo |

**Borrar** quita la función y su dirección. Con su próximo plan, los nodos paran su proceso y borran su archivo. Un nodo con un agent anterior a 1.0.0 conserva el proceso hasta que el agent se reinicia.

## Proxy

El plan del proxy incluye el nombre de cada función hacia `http://<EdgeUpstreamHost>:<listen_port>`, así que Caddy lleva el tráfico HTTP al servidor WASI.

## Pruebas

```bash
cd agent && cargo test wasm
# Con un Wasmtime de verdad, como la CI:
(cd examples/hello-wasm && cargo build --release --target wasm32-wasip2)
cd agent && NORIX_TEST_WASM=$PWD/../examples/hello-wasm/target/wasm32-wasip2/release/hello_wasm.wasm \
  cargo test real_wasmtime -- --ignored
cd control-plane && go test ./internal/db/ -run Wasm -count=1
```
