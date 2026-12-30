package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
)

// A backup holds the whole database, so a member must not create, read or restore one.
// The backup id does not exist: an allowed role gets past the check and then fails to find it.
func TestOpsEndpointsAuthorization(t *testing.T) {
	ownerURL, appURL := os.Getenv("NORIX_TEST_DATABASE_URL"), os.Getenv("NORIX_TEST_APP_DATABASE_URL")
	if ownerURL == "" || appURL == "" {
		t.Skip("NORIX_TEST_DATABASE_URL and NORIX_TEST_APP_DATABASE_URL required")
	}
	ctx := context.Background()
	if err := db.Migrate(ownerURL); err != nil {
		t.Fatal(err)
	}
	appPool, err := db.Open(ctx, appURL)
	if err != nil {
		t.Fatal(err)
	}
	defer appPool.Close()
	systemPool, err := db.OpenSystem(ctx, ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer systemPool.Close()

	stamp := time.Now().Format("150405.000000")
	newOrg := func(name string) (id string) {
		t.Helper()
		if err := systemPool.QueryRow(ctx, `INSERT INTO organizations (name, slug) VALUES ($1, $2) RETURNING id::text`, name, name+stamp).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	login := func(org, role string) string {
		t.Helper()
		token, hash, err := auth.NewSessionToken()
		if err != nil {
			t.Fatal(err)
		}
		var user string
		if err := systemPool.QueryRow(ctx, `
			INSERT INTO users (organization_id, email, email_normalized, name, role, password_hash)
			VALUES ($1::uuid, $2, $2, $3, $3, 'x') RETURNING id::text`, org, role+stamp+"@example.com", role).Scan(&user); err != nil {
			t.Fatal(err)
		}
		if err := db.CreateSession(ctx, systemPool, org, user, hash, time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		return token
	}
	org, other := newOrg("ops"), newOrg("other")
	tokens := map[string]string{"none": "", "member": login(org, "member"), "admin": login(org, "admin"), "owner": login(org, "owner")}

	const backup = "/api/ops/backups/00000000-0000-0000-0000-000000000000"
	mux := http.NewServeMux()
	mux.HandleFunc("/api/ops/backups", OpsBackupsHandler(appPool, systemPool))
	mux.HandleFunc("/api/ops/backups/{backupID}/download", OpsBackupDownloadHandler(appPool, systemPool))
	mux.HandleFunc("/api/ops/backups/{backupID}/restore", OpsRestoreHandler(appPool, systemPool))
	mux.HandleFunc("/api/ops/logs/ingest", OpsLogsIngestHandler(appPool, systemPool))
	mux.HandleFunc("/api/ops/audit/export", OpsAuditExportHandler(appPool, systemPool))
	mux.HandleFunc("/api/ops/usage/export", OpsUsageExportHandler(appPool, systemPool))
	mux.HandleFunc("/metrics", PrometheusMetricsHandler(appPool, systemPool))
	do := func(who, method, path string) int {
		request := httptest.NewRequest(method, path, strings.NewReader("{}"))
		if tokens[who] != "" {
			request.Header.Set("Authorization", "Bearer "+tokens[who])
		}
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		return response.Code
	}

	for _, test := range []struct {
		who, method, path string
		want              int
	}{
		{"none", "POST", "/api/ops/backups", 401},
		{"member", "POST", "/api/ops/backups", 403},
		{"member", "GET", backup + "/download", 403},
		{"member", "POST", backup + "/restore", 403},
		{"member", "POST", "/api/ops/logs/ingest", 403},
		{"member", "GET", "/api/ops/backups", 200},
		{"member", "GET", "/api/ops/audit/export", 403},
		{"member", "GET", "/api/ops/usage/export", 403},
		{"admin", "GET", "/api/ops/audit/export", 200},
		{"admin", "GET", "/api/ops/usage/export", 200},
		{"admin", "GET", backup + "/download", 404},
		{"owner", "GET", backup + "/download", 404},
		{"owner", "POST", backup + "/restore", 400},
		{"owner", "POST", "/api/ops/logs/ingest", 400},
		{"none", "GET", "/metrics?org_id=" + org, 401},
		{"member", "GET", "/metrics", 200},
		{"member", "GET", "/metrics?org_id=" + org, 200},
		{"owner", "GET", "/metrics?org_id=" + other, 403},
	} {
		if got := do(test.who, test.method, test.path); got != test.want {
			t.Errorf("%s %s %s = %d, want %d", test.who, test.method, test.path, got, test.want)
		}
	}
}
