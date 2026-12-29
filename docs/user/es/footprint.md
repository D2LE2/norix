# Huella de recursos

Cuánta memoria, procesador y disco necesita Norix, medido en una máquina real (#43, #542). El objetivo es que el panel, el agent y PostgreSQL juntos queden **por debajo de 500 MiB**, para que Norix quepa en un VPS pequeño y deje el resto a tus apps.

## Resultados medidos

| Medida | Sin apps | 10 apps |
|---|---:|---:|
| panel, memoria | 30,5 MiB | 33,7 MiB |
| Agent, memoria | 6,8 MiB | 7,7 MiB |
| PostgreSQL, memoria | 37,8 MiB | 55,3 MiB |
| **Todo Norix, memoria** | **75,1 MiB** | **96,7 MiB** |
| panel, procesador | 0,7 % de un núcleo | 2,3 % de un núcleo |
| Agent, procesador | 0,1 % de un núcleo | 0,2 % de un núcleo |

| Medida | Resultado |
|---|---:|
| Binario del panel (incluye el panel web) | 31,2 MiB |
| Binario del agent | 5,8 MiB |
| Del despliegue al primer HTTP 200, mediana de 10 | 3,6 s |
| API, listar 10 apps, p50 / p95 | 3,6 / 6,7 ms |
| Peticiones fallidas a una app mientras se mata Norix 6 veces | 0 de 927 |

Máquina: AMD A9-9410 (2 núcleos, 2016), 7,2 GiB de memoria, Debian 13, Docker 29.7, el 2026-12-25. Un servidor más nuevo da mejores tiempos.

No se incluye la memoria de tus apps, del proxy Caddy ni de los builds. Un build puede usar mucho más que Norix: consulta [Límites de escala](./scale-limits.md).

## 100 apps y 32 nodos

Los [límites de escala](./scale-limits.md) que soporta Norix, con nodos simulados (#679):

| Medida | 10 minutos | Una hora |
|---|---:|---:|
| Panel, memoria máxima | 61,9 MiB | 62,8 MiB |
| PostgreSQL, memoria máxima | 229,4 MiB | 226,3 MiB |
| Memoria del panel, último tercio frente al primero | +2,9 % | -0,7 % |
| Panel, procesador | 12,4 % de un núcleo | 13,3 % de un núcleo |
| PostgreSQL, procesador | 20,2 % de un núcleo | 22,9 % de un núcleo |
| Conexiones a PostgreSQL, como máximo | 19 | 19 |
| Inicio, p50 / p95 / p99 | 5,0 / 7,2 / 7,9 ms | 5,0 / 13,7 / 25,7 ms |
| Proyectos | 1,7 / 2,5 / 4,4 ms | 2,2 / 6,2 / 10,8 ms |
| Un proyecto con sus 100 apps | 9,1 / 12,1 / 14,6 ms | 10,2 / 24,0 / 37,0 ms |
| Una app | 9,7 / 14,5 / 20,6 ms | 12,0 / 32,8 / 53,4 ms |
| Nodos | 4,0 / 8,8 / 14,8 ms | 5,1 / 14,1 / 26,3 ms |
| Señal de un nodo | 19,7 / 32,7 / 44,5 ms | 25,5 / 59,8 / 101,1 ms |
| Todos los nodos de vuelta tras reiniciar el panel | 9,9 s | 9,4 s |
| Apps reiniciadas, y errores | 0 | 0 |

Máquina: Intel Xeon a 2,3 GHz, 4 núcleos, virtual, el 2026-12-29. Durante la hora, la máquina también compilaba otras cosas, así que sus tiempos son los peores. El tiempo es de la API, sin la red ni el navegador. [Cómo repetirlo](./load-tests.md#100-apps-y-32-nodos).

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
