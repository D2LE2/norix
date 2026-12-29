# Runbook S7: backups, alertas y actualizaciones

English: [S7_OPERATIONS.md](./S7_OPERATIONS.md)

## Hacer un backup

```bash
./scripts/backup-postgres.sh
# o en el panel: Backups
```

Los ficheros quedan en `NORIX_BACKUP_DIR` (con el script, `~/.norix/backups`; con la API, una carpeta temporal si no la defines).

## Restaurar

```bash
./scripts/restore-postgres.sh ~/.norix/backups/norix-YYYYMMDD-HHMMSS.sql
```

El panel aplica la copia con `psql -v ON_ERROR_STOP=1`. Prueba antes en una base de datos que no sea la de producción.

## Cambiar los secretos

1. Cambia las contraseñas de Postgres en el `.env` de Compose, y la de `norix_app`.
2. Cambia `NORIX_BUILD_SECRETS_KEY` con cuidado. Cifra los **secretos de build**, el **TOTP**, **WireGuard**, las **conexiones de las bases gestionadas**, las **variables de las aplicaciones** (#8), las **variables de los stacks de Compose** y los **destinos de las notificaciones** (#27):
   - Avisa de que habrá una ventana de mantenimiento.
   - Guarda la clave antigua hasta volver a escribir todo con la nueva.
   - En la práctica: pon la clave nueva → escribe de nuevo en el panel las variables, los secretos y los destinos → comprueba que se despliega → descarta la clave antigua.
   - Si pierdes la clave, lo cifrado no se puede leer. Es así a propósito (ADR-003).
3. Si alguien pudo ver las credenciales de un nodo, crea tokens de join nuevos.
4. Reinicia el control plane y los agents.

## Actualizar

```bash
./scripts/install.sh upgrade
# compilar los binarios
make build && make agent
# reinicia el control plane y los agents
```

## Alertas

Con `NORIX_ALERT_WEBHOOK_URL` recibes un JSON por cada alerta de la plataforma:

- `node.down`: un agent lleva más de 45 s sin avisar
- `backup.failed`: ha fallado un backup automático de una base de datos gestionada
- `deploy.failed`: una aplicación pasó a `failed`

En el panel, el icono **Alertas** de la barra superior.

Para avisos de un proyecto (webhook, Slack, Discord o email) con reintentos, usa **Notificaciones** en el menú (#27). El email necesita `NORIX_SMTP_ADDR` y `NORIX_SMTP_FROM`. Los webhooks usan la misma lista permitida que Git (`NORIX_GIT_SSRF_ALLOWLIST`).
