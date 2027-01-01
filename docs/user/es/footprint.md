# Huella de recursos

Cuánta memoria, procesador y disco necesita Norix, medido en una máquina real (#43, #542). El objetivo es que el panel, el agent y PostgreSQL juntos queden **por debajo de 500 MiB**, para que Norix quepa en un VPS pequeño y deje el resto a tus apps.

## Resultados medidos

| Medida | Sin apps | 10 apps |
|---|---:|---:|
| panel, memoria | 36,5 MiB | 40,1 MiB |
| Agent, memoria | 9,0 MiB | 10,0 MiB |
| PostgreSQL, memoria | 48,2 MiB | 73,8 MiB |
| **Todo Norix, memoria** | **93,7 MiB** | **123,9 MiB** |
| panel, procesador | 0,5 % de un núcleo | 0,9 % de un núcleo |
| Agent, procesador | 0,0 % de un núcleo | 0,3 % de un núcleo |

| Medida | Resultado |
|---|---:|
| Binario del panel (incluye el panel web) | 37,9 MiB |
| Binario del agent | 8,5 MiB |
| Del despliegue al primer HTTP 200, mediana de 10 | 2,7 s |
| API, listar 10 apps, p50 / p95 | 2,3 / 2,9 ms |
| Peticiones fallidas a una app mientras se mata Norix 6 veces | 0 de 886 |

Máquina: un servidor de la CI de GitHub con un AMD EPYC 7763 (4 núcleos, virtual), 15,6 GiB de memoria, Docker 29.4, el 2027-01-01, con todo lo de la 1.0.0, también las micro-VM, y ningún sandbox en marcha. Antes de los sandboxes y de las funciones para equipos, el 2026-12-25 y en un AMD A9-9410 de 2016 con 2 núcleos, Norix usaba 96,7 MiB con 10 apps, y un despliegue tardaba 3,6 s.

No se incluye la memoria de tus apps, del proxy Caddy ni de los builds. Un build puede usar mucho más que Norix: consulta [Límites de escala](./scale-limits.md).

## 100 apps y 32 nodos

Los [límites de escala](./scale-limits.md) que soporta Norix, con nodos simulados (#679):

| Medida | 10 minutos | Una hora |
|---|---:|---:|
| Panel, memoria máxima | 63,8 MiB | 65,6 MiB |
| PostgreSQL, memoria máxima | 240,5 MiB | 254,6 MiB |
| Memoria del panel, último tercio frente al primero | +2,4 % | +0,3 % |
| Panel, procesador | 17,3 % de un núcleo | 17,0 % de un núcleo |
| PostgreSQL, procesador | 27,9 % de un núcleo | 27,9 % de un núcleo |
| Conexiones a PostgreSQL, como máximo | 19 | 20 |
| Inicio, p50 / p95 / p99 | 6,6 / 10,3 / 13,7 ms | 6,5 / 9,8 / 12,3 ms |
| Proyectos | 2,8 / 4,5 / 7,0 ms | 2,6 / 3,8 / 5,8 ms |
| Un proyecto con sus 100 apps | 10,5 / 14,9 / 17,3 ms | 10,2 / 14,6 / 18,5 ms |
| Una app | 12,3 / 17,8 / 24,1 ms | 11,6 / 18,8 / 24,3 ms |
| Nodos | 6,1 / 9,6 / 16,6 ms | 5,8 / 10,4 / 16,0 ms |
| Señal de un nodo | 27,7 / 50,7 / 61,4 ms | 27,4 / 49,0 / 61,5 ms |
| Todos los nodos de vuelta tras reiniciar el panel | 10,0 s | 10,0 s |
| Apps reiniciadas, y errores | 0 | 0 |

Máquina: Intel Xeon a 2,1 GHz, 4 núcleos, virtual, el 2026-12-31. El código tenía todo lo de la 1.0.0, pero las aplicaciones simuladas no usan las funciones nuevas. El 2026-12-29, antes de esas funciones y en otra máquina a 2,3 GHz, el panel usaba 62,8 MiB y PostgreSQL 229,4 MiB como máximo. El tiempo es el de la API, sin la red ni el navegador. [Cómo repetirlo](./load-tests.md#100-apps-y-32-nodos).

## Apps que duermen sin visitas

Una app que nadie visita [puede apagarse, y encenderse con la siguiente visita](./idle-apps.md) (#362). 20 apps iguales, y una visita a cada una cuando todas dormían:

| Apps | Memoria de las 20, en marcha | Memoria de las 20, dormidas | Primera visita, p50 / p95 | La siguiente, p50 |
|---|---:|---:|---:|---:|
| `nginx:alpine` | 99 MiB | 0 | 214 / 243 ms | 1 ms |
| Un servidor pequeño en Node 24 | 231 MiB | 0 | 365 / 385 ms | 1 ms |

El agent pasó de 9,2 MiB, sin apps, a 13,2 MiB con 40 dormidas. Los contenedores siguen en el disco. El tiempo es el de quien visita desde el mismo servidor, sin dominio: el dominio, la red y tu app añaden el suyo. Estas dos apps están listas al momento. Una que tarda 5 segundos en arrancar hace esperar 5 segundos más a su primera visita.

Máquina: un runner de CI de GitHub con un AMD EPYC 7763 (4 núcleos, virtual), 15,6 GiB de memoria, Docker 29.4, el 2027-01-01. Con 20 visitas, el p95 es la segunda más lenta. No se midió ninguna app en una micro-VM, porque no pueden dormir. Para repetirlo, en una máquina con Docker, Go, Rust y los puertos 80 y 443 libres:

```bash
MEASURE=20 test/smoke/idle-apps.sh
```

## Memoria mientras alguien inicia sesión

Para comprobar una contraseña, Norix usa 64 MiB durante menos de un segundo. Así es difícil adivinar las contraseñas aunque alguien robe la base de datos. Norix comprueba como máximo dos contraseñas a la vez y devuelve la memoria al terminar, así que en ese momento el panel necesita hasta 128 MiB más.

## Mídelo tú

```bash
python3 scripts/benchmark.py            # memoria, procesador, tiempo de despliegue, API y peticiones perdidas
./scripts/measure-footprint.sh          # solo los binarios y un control plane recién arrancado
```

`benchmark.py` necesita Docker, Go y Rust. Arranca un PostgreSQL desechable, usa sus propios puertos y borra solo lo que creó. Tarda unos dos minutos después de compilar.

CI ejecuta los dos en cada pull request. Falla si Norix necesita 500 MiB o más, si una app pierde una petición o si un programa supera uno de estos límites:

| Ajuste | Valor por defecto (MiB) |
|---|---:|
| `NORIX_FOOTPRINT_CP_BIN_MIB` | `45` |
| `NORIX_FOOTPRINT_AGENT_BIN_MIB` | `12` |
| `NORIX_FOOTPRINT_CP_RSS_MIB` | `80` |
| `NORIX_FOOTPRINT_AGENT_RSS_MIB` | `40` |
