# Runbook: Database Migrations & Permissions

Norix uses **Row-Level Security (RLS)** to isolate tenant data. To achieve this securely, the Control Plane requires two distinct database connection URLs during startup:

1. **`MIGRATION_DATABASE_URL` (Owner):** Used exclusively during startup to run schema migrations (`golang-migrate`). This role must have ownership of the database (typically `POSTGRES_USER`) to create and alter tables.
2. **`DATABASE_URL` (App):** Used by the API and background workers. This role (`norix_app`) has restricted privileges and is subject to RLS policies.

## Common Startup Errors

### 1. `permission denied (Postgres code 42501)`
**Symptom:** The Control Plane crashes on startup during the migration phase.
**Cause:** The role in `MIGRATION_DATABASE_URL` lacks the necessary DDL privileges.
**Fix:** Check your `.env` file. Ensure `MIGRATION_DATABASE_URL` uses the `POSTGRES_USER` (owner) credentials, not the `norix_app` credentials.

### 2. `table does not exist (Postgres code 42P01)`
**Symptom:** The API starts but crashes when querying data.
**Cause:** The database schema is out of sync or migrations were never applied.
**Fix:** Run the migrations manually (see below) or check if `MIGRATION_DATABASE_URL` is correctly pointing to the target database.

## Manual Migration

To apply migrations without starting the HTTP server (useful for CI/CD or debugging), run:

```bash
go run ./cmd/server -migrate-only