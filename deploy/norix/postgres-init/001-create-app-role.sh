#!/bin/bash
set -euo pipefail

psql -v ON_ERROR_STOP=1 --username "${POSTGRES_USER}" --dbname "${POSTGRES_DB}" <<SQL
-- 1. Crear o actualizar el rol de la app (sin herencia para RLS)
DO \$\$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'norix_app') THEN
    CREATE ROLE norix_app LOGIN PASSWORD '${POSTGRES_APP_PASSWORD}' NOINHERIT;
  ELSE
    ALTER ROLE norix_app WITH LOGIN PASSWORD '${POSTGRES_APP_PASSWORD}' NOINHERIT;
  END IF;
END
\$\$;

-- 2. Dar permisos a nivel de base de datos y schema
GRANT CONNECT ON DATABASE ${POSTGRES_DB} TO norix_app;
GRANT USAGE ON SCHEMA public TO norix_app;

-- 3. Dar permisos sobre las tablas que ya existan (ej. schema_migrations)
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO norix_app;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO norix_app;

-- 4. Asegurar que las tablas y secuencias futuras (creadas por migraciones) tengan permisos
ALTER DEFAULT PRIVILEGES FOR ROLE ${POSTGRES_USER} IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO norix_app;
ALTER DEFAULT PRIVILEGES FOR ROLE ${POSTGRES_USER} IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO norix_app;
SQL