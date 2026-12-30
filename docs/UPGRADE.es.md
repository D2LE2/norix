# Guía de actualización (N-1 → N)

[English](./UPGRADE.md) · Comandos de cada modo de instalación y cómo desinstalar: [`UPDATE_AND_UNINSTALL.es.md`](./UPDATE_AND_UNINSTALL.es.md).

Norix se prueba actualizando desde la **versión publicada anterior**. Si la tuya es más antigua, actualiza de versión en versión.

## Pasos

1. **Lee el [CHANGELOG](../CHANGELOG.md)**, sobre todo lo marcado como **Behaviour change** (cambio de comportamiento).
2. **Haz una copia de seguridad** en **Backups**, o con `scripts/backup-postgres.sh`, y guárdala en otra máquina. Guarda también `NORIX_BUILD_SECRETS_KEY`: sin ella no se pueden leer las variables de tus aplicaciones.
3. **Actualiza el control plane** con el mismo comando con el que lo instalaste. Conserva tu configuración y tus datos. Tus aplicaciones siguen funcionando.
4. **Compruébalo**:

   ```bash
   curl -fsS "$NORIX_URL/healthz"
   curl -fsS "$NORIX_URL/status"   # "status":"operational" y la versión nueva
   ```

5. **Actualiza los agents** en **Nodos → Actualizar agent**, o en cada servidor con `install-agent.sh --update --version vX.Y.Z`.
6. **Despliega una aplicación** y abre un dominio con HTTPS.

## A la 1.0.0

- **Los webhooks de push de antes de la 1.0.0-rc.1 dejan de funcionar.** Antes de actualizar, mira **Desplegar con cada push** en los ajustes de cada app: los marcados como **Inseguro** son antiguos. Crea uno nuevo, cambia la dirección y el secreto en GitHub, y revoca el antiguo. Después de actualizar se marcan como **No funciona**, y GitHub recibe la respuesta `410`. Mira [Desplegar](./user/es/deploying.md).

## Si algo falla

| Qué ves | Qué hacer |
|---|---|
| `permission denied` o `must be owner` durante la migración | [`MIGRATION_PERMISSIONS.es.md`](./runbooks/MIGRATION_PERMISSIONS.es.md) |
| `Dirty database version` | La migración se quedó a medias. Restaura la copia y actualiza de nuevo |
| `/status` muestra la versión anterior | El proceso anterior sigue en marcha. Reinicia el control plane |
| Un agent sigue en la versión anterior | Mira [`troubleshooting.md`](./user/es/troubleshooting.md) |

## Volver atrás

La versión anterior no conoce el esquema nuevo de la base de datos, así que **no basta con cambiar el binario**:

1. Para el control plane.
2. Restaura la copia del paso 2.
3. Instala la versión anterior con `NORIX_REF=<etiqueta anterior>`.
4. Pon los agents en la versión anterior.

Se pierde lo que cambiaste después de la copia. Los contenedores de tus aplicaciones no se borran.

## Cómo se prueba

El trabajo de CI **Upgrade smoke (N-1 → N)** ejecuta [`scripts/ci-upgrade-smoke.sh`](../scripts/ci-upgrade-smoke.sh) con cada cambio, y el control plane no se compila si falla:

1. Busca la última versión publicada y descarga su control plane.
2. Lo arranca y crea una cuenta de administración y una aplicación con una variable.
3. Arranca la versión actual con la misma base de datos.
4. Comprueba el esquema, `/status` y su versión, la sesión abierta, la contraseña, la aplicación y el valor de la variable.

Puedes ejecutarlo en tu máquina. Necesita Docker, Go, `jq` y `curl`:

```bash
scripts/ci-upgrade-smoke.sh
NORIX_UPGRADE_FROM=v1.0.0-beta.5 scripts/ci-upgrade-smoke.sh
```
