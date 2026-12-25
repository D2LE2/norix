# Runbook: migraciones y permisos de la base de datos

English: [MIGRATION_PERMISSIONS.md](./MIGRATION_PERMISSIONS.md)

Norix separa los datos de cada organización con **Row-Level Security (RLS)**. El control plane usa tres roles de base de datos (#365):

| Rol | Conexión | Para qué | Qué ve |
|---|---|---|---|
| Dueño (normalmente `norix`) | `MIGRATION_DATABASE_URL` | Migraciones al arrancar, `pg_dump`, restaurar | Todo |
| `norix_app` | `DATABASE_URL` | Todas las peticiones | Solo la organización de la transacción. Sin organización, nada |
| `norix_system` | `MIGRATION_DATABASE_URL` y después `SET ROLE` | Iniciar sesión, buscar una sesión, un nodo o un webhook por su token, alta de nodos y tareas de fondo | Todas las organizaciones, pero solo mientras no se ha fijado una |

`norix_app` y `norix_system` no tienen `SUPERUSER` ni `BYPASSRLS`. El control plane crea `norix_system` y repara los permisos y las políticas de los dos roles después de las migraciones, en cada arranque y después de cada restauración.

**Límite de este diseño:** las conexiones de `norix_system` entran como el dueño. RLS protege de una consulta que olvida su filtro. No protege de alguien que ya puede ejecutar cualquier SQL en esa conexión, porque puede volver al dueño con `RESET ROLE`.

Comprueba los roles:

```sql
SELECT rolname, rolsuper, rolbypassrls FROM pg_roles WHERE rolname LIKE 'norix%';
```

En Docker, el dueño es el superusuario que crea la imagen de Postgres, y allí no se puede evitar. En una instalación bare no es superusuario: tiene `BYPASSRLS` para `pg_dump` y es miembro de `pg_signal_backend` para restaurar. Para cambiar una instalación bare que ya existe, ejecuta otra vez `get-norix.sh`.

## Errores habituales al arrancar

### 1. `permission denied (Postgres code 42501)`

**Síntoma:** el control plane se cierra durante las migraciones.
**Causa:** el rol de `MIGRATION_DATABASE_URL` no puede cambiar el esquema.
**Solución:** revisa `.env`. `MIGRATION_DATABASE_URL` debe usar las credenciales de `POSTGRES_USER` (el dueño), no las de `norix_app`.

### 2. `table does not exist (Postgres code 42P01)`

**Síntoma:** la API arranca, pero falla al leer datos.
**Causa:** no se aplicaron las migraciones.
**Solución:** aplícalas a mano (más abajo), o comprueba que `MIGRATION_DATABASE_URL` apunta a la base correcta.

### 3. `set up runtime roles: permission denied`

**Síntoma:** el control plane se detiene después de las migraciones.
**Causa:** el dueño no puede crear roles, algo habitual en Postgres gestionados.
**Solución:** ejecuta una vez como administrador: `CREATE ROLE norix_system NOLOGIN; GRANT norix_system TO <dueño>;`

### 4. `DATABASE_URL uses a role that ignores row level security`

**Síntoma:** el control plane arranca y escribe este error en el log.
**Causa:** `DATABASE_URL` usa el dueño o un superusuario, así que la base de datos no separa las organizaciones.
**Solución:** usa `norix_app` en `DATABASE_URL` y deja el dueño solo en `MIGRATION_DATABASE_URL`.

## Restaurar en otro servidor

Las copias contienen políticas para `norix_system`, así que ese rol debe existir antes. Arranca una vez el control plane con una base vacía, o ejecuta `CREATE ROLE norix_system NOLOGIN;`, y después restaura. El siguiente arranque repara los permisos.

## Migrar a mano

Aplica las migraciones sin arrancar el servidor (útil en CI o para investigar):

```bash
go run ./cmd/server -migrate-only
```
