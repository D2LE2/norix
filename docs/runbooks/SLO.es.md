# Objetivos de servicio del panel

[English](./SLO.md)

Un objetivo dice cómo de bien tiene que funcionar Norix antes de que alguien tenga que mirar. Estos son los que proponemos para una instalación. Cámbialos si necesitas otros, y cambia las reglas con ellos.

Las apps no dependen del panel: si se cae, siguen respondiendo. Estos objetivos son sobre gestionarlas.

| Qué medimos | Objetivo | Ventana | Métrica |
|---|---|---|---|
| Peticiones a la API que no fallan por culpa del panel (5xx) | 99,5 % | 30 días | `norix_http_requests_total` |
| Peticiones a la API que tardan menos de un segundo | 99 % | 30 días | `norix_http_request_duration_seconds` |
| Despliegues que funcionan | 95 % | 6 horas | `norix_deployments` |
| Nodos conectados | 99,5 % | 30 días | `norix_nodes` |
| Edad de la última copia del panel | menos de 26 horas | ahora | `norix_panel_backup_age_seconds` |

## Activar las alertas

1. Crea un [token de acceso personal](../user/es/access.md) que solo pueda mirar, con una cuenta de rol **owner** o **admin**. Las peticiones a la API son de todo el panel, así que los miembros no las reciben.
2. Añade esto a tu Prometheus. El trabajo se tiene que llamar `norix`:

   ```yaml
   rule_files: [slo-rules.yml]
   scrape_configs:
     - job_name: norix
       scheme: https
       metrics_path: /metrics
       authorization: { credentials_file: /etc/prometheus/norix-token }
       static_configs: [{ targets: ["panel.example.com"] }]
   ```

3. Copia [`deploy/prometheus/slo-rules.yml`](../../deploy/prometheus/slo-rules.yml) a su lado.

`severity: page` necesita a alguien ahora. `severity: ticket` puede esperar a mañana. Los dos primeros objetivos usan la velocidad de los errores: 14,4 veces demasiado rápido gasta los errores de un mes en dos días, y 6 veces, en cinco días. CI rompe cada objetivo a propósito y comprueba que salta su alerta.

Prometheus tiene que estar en otro servidor. Si está en el del panel, se cae con él.

## Disponibilidad de la API

Fórmula: `1 - peticiones con 5xx / todas las peticiones`. Alertas: `NorixPanelDown`, `NorixApiErrorsFast`, `NorixApiErrorsSlow`.

1. Abre `/healthz`. Si no responde, mira el panel: `docker logs --tail 100 norix-control-plane-1` o `journalctl -u norix-control-plane -n 100`.
2. Si el panel dice que no llega a la base de datos, mira PostgreSQL y el espacio libre: `df -h`.
3. Si empezó después de actualizar, vuelve atrás: [`UPGRADE.es.md`](../UPGRADE.es.md).
4. Si el servidor se ha perdido: [`DISASTER_RECOVERY.es.md`](./DISASTER_RECOVERY.es.md).

## Velocidad de la API

Fórmula: `peticiones de menos de 1 segundo / todas las peticiones`. Las conexiones que se quedan abiertas, como los logs y las terminales, no cuentan. Alertas: `NorixApiSlowFast`, `NorixApiSlowSlow`.

1. Mira el procesador, la memoria y el disco del servidor: `docker stats --no-stream`, `df -h`. La causa normal es un build en el mismo servidor.
2. Busca consultas lentas: `select now()-query_start, left(query,80) from pg_stat_activity where state='active' order by 1 desc;`

## Despliegues que funcionan

Fórmula: `despliegues que acabaron bien / despliegues que acabaron`. Alerta: `NorixDeploymentsFail`, con 3 fallos o más, para que una app con un error no despierte a nadie.

1. Abre las apps que han fallado y lee su error. Si es el mismo en todas, el problema no está en las apps.
2. Si no se puede descargar la imagen, mira el registro y la red del nodo.
3. Si todas están en un nodo, mira su Docker y su disco, y evita que vayan más apps allí: `norix nodes cordon NODO`.

## Nodos conectados

Fórmula: `nodos conectados / todos los nodos`. Alertas: `NorixNodeOffline`, `NorixNodesUnstable`.

1. En el nodo: `journalctl -u norix-agent -n 100` o `docker logs --tail 100 norix-agent-1`.
2. Comprueba que el nodo llega al panel: `curl -fsS https://panel.example.com/healthz`.
3. Si el nodo no vuelve, sus apps se mueven a otro, menos las que tienen datos en él: [`AGENT_CP_RESTART_ADOPT.es.md`](./AGENT_CP_RESTART_ADOPT.es.md).

## Copia del panel

Fórmula: el tiempo desde la última copia que **Backups** hizo sin error. Alerta: `NorixPanelBackupOld`.

Norix no hace esta copia por su cuenta. Haz una en **Backups** y descárgala, o usa la copia diaria de [`DISASTER_RECOVERY.es.md`](./DISASTER_RECOVERY.es.md#cada-día). Norix no puede ver esa copia: si la usas, quita esta alerta y vigila el archivo que llega al otro servidor.
