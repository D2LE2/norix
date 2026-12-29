package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Runtime database roles (#365). Neither has SUPERUSER or BYPASSRLS, so RLS always applies.
//
//   - AppRole serves every RPC and HTTP handler that knows its tenant. Without WithTenant it
//     sees no rows.
//   - SystemRole is for work that starts before the tenant is known (find a session, a node or a
//     webhook by its token hash; sign in) or that covers all tenants (leader loops). It sees every
//     row only while no tenant is set: after WithTenant it is limited like AppRole.
const (
	AppRole    = "norix_app"
	SystemRole = "norix_system"
)

// ensureRuntimeAccess creates the system role and gives both roles their grants and policies.
// It runs after the migrations and not inside one, because a restored backup carries no grants
// (pg_dump --no-acl) and because new tables must be covered without anybody remembering it.
func ensureRuntimeAccess(ctx context.Context, databaseURL string) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("connect to set up runtime roles: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx))

	if _, err := conn.Exec(ctx, runtimeAccessSQL); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "42501" {
			return fmt.Errorf("set up runtime roles: %w.\n"+
				"Hint: as a database administrator run once: CREATE ROLE %s NOLOGIN; GRANT %s TO <user in MIGRATION_DATABASE_URL>;", err, SystemRole, SystemRole)
		}
		return fmt.Errorf("set up runtime roles: %w", err)
	}
	return nil
}

// One DO block is one transaction. The advisory lock is for two control planes starting at once.
const runtimeAccessSQL = `
DO $$
DECLARE
	item record;
	runtime_role text;
BEGIN
	PERFORM pg_advisory_xact_lock(hashtext('norix_runtime_access'));

	IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'norix_system') THEN
		BEGIN
			CREATE ROLE norix_system NOLOGIN NOSUPERUSER NOBYPASSRLS NOINHERIT;
		EXCEPTION WHEN duplicate_object OR unique_violation THEN
			NULL; -- another database of the same server created it just now
		END;
	END IF;
	IF NOT pg_has_role(current_user, 'norix_system', 'MEMBER') THEN
		EXECUTE format('GRANT norix_system TO %I', current_user);
	END IF;

	FOREACH runtime_role IN ARRAY ARRAY['norix_app', 'norix_system'] LOOP
		CONTINUE WHEN NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = runtime_role);
		EXECUTE format('GRANT USAGE ON SCHEMA public TO %I', runtime_role);
		EXECUTE format('GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO %I', runtime_role);
		FOR item IN
			SELECT c.relname FROM pg_class c
			WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r', 'p') AND c.relname <> 'schema_migrations'
		LOOP
			IF runtime_role = 'norix_app' AND item.relname IN ('audit_events', 'usage_records') THEN
				EXECUTE format('GRANT SELECT, INSERT ON public.%I TO norix_app', item.relname);
			ELSE
				EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON public.%I TO %I', item.relname, runtime_role);
			END IF;
		END LOOP;
	END LOOP;

	FOR item IN
		SELECT c.oid, c.relname FROM pg_class c
		WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r', 'p') AND c.relrowsecurity
			AND NOT EXISTS (SELECT 1 FROM pg_policy p WHERE p.polrelid = c.oid AND p.polname = 'norix_system_policy')
	LOOP
		EXECUTE format(
			'CREATE POLICY norix_system_policy ON public.%I TO norix_system '
			'USING (NULLIF(current_setting(''app.current_tenant_id'', true), '''') IS NULL) '
			'WITH CHECK (NULLIF(current_setting(''app.current_tenant_id'', true), '''') IS NULL)', item.relname);
	END LOOP;
END
$$;`

// OpenSystem opens a pool that runs as SystemRole. The login user only needs to be a member of it,
// so its own privileges (superuser in the Docker image) are not used at runtime.
func OpenSystem(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	return open(ctx, databaseURL, func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, "SET ROLE "+SystemRole)
		return err
	})
}

// RoleBypassesRLS says if the role of the pool ignores row level security.
func RoleBypassesRLS(ctx context.Context, pool *pgxpool.Pool) (role string, bypasses bool, err error) {
	err = pool.QueryRow(ctx, `SELECT rolname, rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&role, &bypasses)
	return role, bypasses, err
}
