package db_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

type runtimePools struct{ admin, app, system *pgxpool.Pool }

func openRuntimePools(t *testing.T) (context.Context, runtimePools) {
	t.Helper()
	ownerURL, appURL := os.Getenv("NORIX_TEST_DATABASE_URL"), os.Getenv("NORIX_TEST_APP_DATABASE_URL")
	if ownerURL == "" || appURL == "" {
		t.Skip("NORIX_TEST_DATABASE_URL and NORIX_TEST_APP_DATABASE_URL required")
	}
	ctx := context.Background()
	if err := db.Migrate(ownerURL); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	var pools runtimePools
	var err error
	if pools.admin, err = db.Open(ctx, ownerURL); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.admin.Close)
	if pools.app, err = db.Open(ctx, appURL); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.app.Close)
	if pools.system, err = db.OpenSystem(ctx, ownerURL); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.system.Close)
	return ctx, pools
}

// countProjects has no organization filter on purpose: only RLS can limit it.
func countProjects(t *testing.T, ctx context.Context, pool *pgxpool.Pool, tenant string, ids ...string) int {
	t.Helper()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if tenant != "" {
		if err := db.WithTenant(ctx, tx, tenant); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM projects WHERE id::text = ANY($1)`, ids).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestRuntimePoolsAreLimitedByRLS(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	for name, pool := range map[string]*pgxpool.Pool{db.AppRole: pools.app, db.SystemRole: pools.system} {
		role, bypasses, err := db.RoleBypassesRLS(ctx, pool)
		if err != nil || role != name || bypasses {
			t.Fatalf("role=%q bypasses=%v err=%v, want %q under RLS", role, bypasses, err, name)
		}
	}

	stamp := time.Now().Format("150405.000000") + "@example.com"
	orgA, _ := seedTenant(t, ctx, pools.admin, "Runtime A", "a"+stamp)
	orgB, _ := seedTenant(t, ctx, pools.admin, "Runtime B", "b"+stamp)
	projectA, err := db.CreateProject(ctx, pools.app, orgA, "a", db.AuditActor{})
	if err != nil {
		t.Fatal(err)
	}
	projectB, err := db.CreateProject(ctx, pools.app, orgB, "b", db.AuditActor{})
	if err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		name   string
		pool   *pgxpool.Pool
		tenant string
		want   int
	}{
		{"app without tenant sees nothing", pools.app, "", 0},
		{"app sees its tenant", pools.app, orgA, 1},
		{"system without tenant sees all", pools.system, "", 2},
		{"system is limited once the tenant is set", pools.system, orgB, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := countProjects(t, ctx, test.pool, test.tenant, projectA.ID, projectB.ID); got != test.want {
				t.Fatalf("projects = %d, want %d", got, test.want)
			}
		})
	}
}

// A new table without RLS, or one that the runtime roles cannot read, must fail here.
func TestRuntimeRolesCoverEveryTable(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	noTenant := map[string]bool{"schema_migrations": true, "control_plane_leases": true, "oidc_login_states": true}
	rows, err := pools.admin.Query(ctx, `
		SELECT c.relname, c.relrowsecurity AND c.relforcerowsecurity,
			has_table_privilege('norix_app', c.oid, 'SELECT') AND has_table_privilege('norix_app', c.oid, 'INSERT'),
			has_table_privilege('norix_system', c.oid, 'SELECT') AND has_table_privilege('norix_system', c.oid, 'DELETE'),
			EXISTS (SELECT 1 FROM pg_policy p WHERE p.polrelid = c.oid AND p.polname = 'norix_system_policy')
		FROM pg_class c WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r', 'p')`)
	if err != nil {
		t.Fatal(err)
	}
	var table string
	var rls, app, system, policy bool
	if _, err := pgx.ForEachRow(rows, []any{&table, &rls, &app, &system, &policy}, func() error {
		if table == "schema_migrations" {
			return nil
		}
		if !app || !system {
			t.Errorf("%s: missing grants (app=%v system=%v)", table, app, system)
		}
		if !noTenant[table] && (!rls || !policy) {
			t.Errorf("%s: forced RLS=%v, system policy=%v", table, rls, policy)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// A restored dump has no grants: Migrate must give them back.
func TestRuntimeAccessIsRepaired(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	if _, err := pools.admin.Exec(ctx, `
		REVOKE ALL ON alert_rules FROM norix_app, norix_system;
		DROP POLICY norix_system_policy ON alert_rules`); err != nil {
		t.Fatal(err)
	}
	if _, err := pools.app.Exec(ctx, `SELECT 1 FROM alert_rules`); err == nil {
		t.Fatal("the app role still reads the table: the test does not prove anything")
	}
	if err := db.Migrate(os.Getenv("NORIX_TEST_DATABASE_URL")); err != nil {
		t.Fatal(err)
	}
	for _, pool := range []*pgxpool.Pool{pools.app, pools.system} {
		if _, err := pool.Exec(ctx, `SELECT 1 FROM alert_rules`); err != nil {
			t.Fatal(err)
		}
	}
}

// Callers ignore the error of RecordAudit, so a row blocked by RLS would be lost in silence.
func TestRuntimeAuditIsWritten(t *testing.T) {
	ctx, pools := openRuntimePools(t)
	org, user := seedTenant(t, ctx, pools.admin, "Runtime audit", "audit"+time.Now().Format("150405.000000")+"@example.com")
	if err := db.RecordAudit(ctx, pools.app, org, "shell.open", "node", "n1", db.AuditActor{UserID: user}, nil); err != nil {
		t.Fatal(err)
	}
	events, err := db.ListAuditEvents(ctx, pools.app, org, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("events=%d err=%v, want 1", len(events), err)
	}
}
