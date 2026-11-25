# Plantillas de apps

Las **plantillas de apps** son YAML embebidos en el plano de control. El panel las lista y permite desplegar un **workload contenedor** en un proyecto y entorno.

## Catálogo MVP

| Plantilla | Imagen | Notas |
|---|---|---|
| Redis 7 | `redis:7-alpine` | `REDIS_PASSWORD` opcional; para Redis gestionado usa **Bases de datos** |
| PostgreSQL 16 (imagen) | `postgres:16-alpine` | Solo imagen; datos efímeros salvo volúmenes — mejor **Bases de datos** para Postgres gestionado |
| Uptime Kuma | `louislam/uptime-kuma:1` | UI de monitorización en el puerto 3001 |

Más plantillas (Plausible, n8n, etc.) se esperan como good-first issues aparte.

## Desplegar desde la UI

1. Abre **Plantillas** en la barra lateral o **Proyectos → Ver plantillas**
2. Elige **proyecto** y **entorno**
3. Pulsa **Desplegar** en una tarjeta
4. Completa variables **secretas** si las pide (en la API del catálogo van enmascaradas como `********`)
5. Redirige al detalle del workload; el deploy se encola si hay un agente enrollado

## API

`ProjectService.ListAppTemplates` — metadatos con secretos enmascarados.

`ProjectService.DeployAppTemplate` — crea el workload con el mismo helper de BD que **Create workload** y llama a **Deploy** cuando hay runtime.

## Formato (operadores)

Ficheros en `control-plane/internal/apptemplates/templates/*.yaml`, cargados con `go:embed`. Campos: `id`, `name`, `category`, `description`, `image`, `container_port`, `cpu_shares`, `memory_limit_mb`, `default_workload_name`, `env[]` y `notes` opcional.