# Huella de recursos

Cuánta memoria, procesador y disco necesita Norix, medido en una máquina real (#43, #542). El objetivo es que el control plane, el agent y PostgreSQL juntos queden **por debajo de 500 MiB**, para que Norix quepa en un VPS pequeño y deje el resto a tus aplicaciones.

## Resultados medidos

| Medida | Sin aplicaciones | 10 aplicaciones |
|---|---:|---:|
| Control plane, memoria | 30,5 MiB | 33,7 MiB |
| Agent, memoria | 6,8 MiB | 7,7 MiB |
| PostgreSQL, memoria | 37,8 MiB | 55,3 MiB |
| **Todo Norix, memoria** | **75,1 MiB** | **96,7 MiB** |
| Control plane, procesador | 0,7 % de un núcleo | 2,3 % de un núcleo |
| Agent, procesador | 0,1 % de un núcleo | 0,2 % de un núcleo |

| Medida | Resultado |
|---|---:|
| Binario del control plane (incluye el panel web) | 31,2 MiB |
| Binario del agent | 5,8 MiB |
| Del despliegue al primer HTTP 200, mediana de 10 | 3,6 s |
| API, listar 10 aplicaciones, p50 / p95 | 3,6 / 6,7 ms |
| Peticiones fallidas a una aplicación mientras se mata Norix 6 veces | 0 de 927 |

Máquina: AMD A9-9410 (2 núcleos, 2016), 7,2 GiB de memoria, Debian 13, Docker 29.7, el 2026-12-25. Un servidor más nuevo da mejores tiempos.

No se incluye la memoria de tus aplicaciones, del proxy Caddy ni de los builds. Un build puede usar mucho más que Norix: consulta [Límites de escala](./scale-limits.md).

## Memoria mientras alguien inicia sesión

Para comprobar una contraseña, Norix usa 64 MiB durante menos de un segundo. Así es difícil adivinar las contraseñas aunque alguien robe la base de datos. Norix comprueba como máximo dos contraseñas a la vez y devuelve la memoria al terminar, así que en ese momento el control plane necesita hasta 128 MiB más.

## Mídelo tú

```bash
python3 scripts/benchmark.py            # memoria, procesador, tiempo de despliegue, API y peticiones perdidas
./scripts/measure-footprint.sh          # solo los binarios y un control plane recién arrancado
```

`benchmark.py` necesita Docker, Go y Rust. Arranca un PostgreSQL desechable, usa sus propios puertos y borra solo lo que creó. Tarda unos dos minutos después de compilar.

CI ejecuta los dos en cada pull request. Falla si Norix necesita 500 MiB o más, si una aplicación pierde una petición o si un programa supera uno de estos límites:

| Ajuste | Valor por defecto (MiB) |
|---|---:|
| `NORIX_FOOTPRINT_CP_BIN_MIB` | `45` |
| `NORIX_FOOTPRINT_AGENT_BIN_MIB` | `12` |
| `NORIX_FOOTPRINT_CP_RSS_MIB` | `80` |
| `NORIX_FOOTPRINT_AGENT_RSS_MIB` | `40` |
