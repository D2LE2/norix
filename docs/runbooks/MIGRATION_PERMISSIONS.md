# Runbook: Database Migrations & Permissions

Español: [MIGRATION_PERMISSIONS.es.md](./MIGRATION_PERMISSIONS.es.md)

Norix uses **Row-Level Security (RLS)** to isolate tenant data. The control plane uses three database roles (#365):

| Role | Connection | Used for | What it sees |
|---|---|---|---|
| Owner (usually `norix`) | `MIGRATION_DATABASE_URL` | Migrations at startup, `pg_dump`, restore | Everything |
| `norix_app` | `DATABASE_URL` | Every RPC and HTTP request | Only the tenant of the transaction. Nothing without a tenant |
| `norix_system` | `MIGRATION_DATABASE_URL`, then `SET ROLE` | Sign-in, finding a session, node or webhook by its token, node enrolment, background loops | Every tenant, but only while no tenant is set |

`norix_app` and `norix_system` have neither `SUPERUSER` nor `BYPASSRLS`. The control plane creates `norix_system` and repairs the grants and policies of both roles after the migrations, on every start and after every restore.

**Limit of this design:** the connections of `norix_system` log in as the owner. RLS protects against a query that forgets its filter. It does not protect against someone who can already run any SQL on that connection, because they can go back to the owner with `RESET ROLE`.

Check the roles:

```sql
SELECT rolname, rolsuper, rolbypassrls FROM pg_roles WHERE rolname LIKE 'norix%';
```

In Docker the owner is the superuser that the Postgres image creates, and this cannot be avoided there. In bare installs it is not a superuser: it has `BYPASSRLS` for `pg_dump` and is a member of `pg_signal_backend` for the restore. Run `get-norix.sh` again to change an existing bare install.

## Common Startup Errors

### 1. `permission denied (Postgres code 42501)`
**Symptom:** The Control Plane crashes on startup during the migration phase.
**Cause:** The role in `MIGRATION_DATABASE_URL` lacks the necessary DDL privileges.
**Fix:** Check your `.env` file. Ensure `MIGRATION_DATABASE_URL` uses the `POSTGRES_USER` (owner) credentials, not the `norix_app` credentials.

### 2. `table does not exist (Postgres code 42P01)`
**Symptom:** The API starts but crashes when querying data.
**Cause:** The database schema is out of sync or migrations were never applied.
**Fix:** Run the migrations manually (see below) or check if `MIGRATION_DATABASE_URL` is correctly pointing to the target database.

### 3. `set up runtime roles: permission denied`
**Symptom:** The Control Plane stops after the migrations.
**Cause:** The owner cannot create roles (common in managed Postgres).
**Fix:** Run once as an administrator: `CREATE ROLE norix_system NOLOGIN; GRANT norix_system TO <owner>;`

### 4. `DATABASE_URL uses a role that ignores row level security`
**Symptom:** The Control Plane starts and logs this error.
**Cause:** `DATABASE_URL` uses the owner or a superuser, so the database does not isolate tenants.
**Fix:** Use `norix_app` in `DATABASE_URL` and keep the owner only in `MIGRATION_DATABASE_URL`.

## Restoring a dump on another server

Dumps contain policies for `norix_system`, so the role must exist first. Start the control plane once against an empty database, or run `CREATE ROLE norix_system NOLOGIN;`, and then restore. The next start repairs the grants.

## Manual Migration

To apply migrations without starting the HTTP server (useful for CI/CD or debugging), run:

```bash
go run ./cmd/server -migrate-only
```
