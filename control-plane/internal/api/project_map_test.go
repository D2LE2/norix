package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// Which app uses which database, without any value of a variable (#823).
func TestProjectConnections(t *testing.T) {
	f := newAPIFixture(t)
	_, member := f.login(f.org, "member")
	_, stranger := f.login(f.newOrg("second"), "owner")
	project, _ := f.project("shop")
	database := func(name string) (id, host string) {
		t.Helper()
		f.must(f.system.QueryRow(f.ctx, `INSERT INTO managed_databases (organization_id, project_id, environment_id, engine, name, status)
			SELECT organization_id, project_id, id, 'postgres', $2, 'ready' FROM environments WHERE project_id = $1::uuid LIMIT 1 RETURNING id::text`, project, name).Scan(&id))
		return id, db.ManagedDBContainerName(id)
	}
	orders, ordersHost := database("db")
	cache, cacheHost := database("db-2")
	_, alone := database("alone")
	app := func(name string, variables map[string]string) string {
		t.Helper()
		created, err := db.CreateWorkload(f.ctx, f.app, f.org, db.Workload{ProjectID: project, Name: name, ImageOrSource: "nginx:1", Runtime: "container", Environment: variables}, db.AuditActor{})
		f.must(err)
		return created.ID
	}
	both := app("both", map[string]string{"DATABASE_URL": "postgres://norix:top-secret@" + ordersHost + ":5432/db", "CACHE": cacheHost + ":6379"})
	shared := app("shared", nil)
	// Its own value wins over the shared one.
	app("outside", map[string]string{"DB": "postgres://norix:top-secret@" + alone + ".example.com/db", "OTHER": "postgres://x@" + alone + "-2/db"})
	_, err := db.UpsertProjectSharedVariable(f.ctx, f.app, f.org, project, "DB", "postgres://norix:top-secret@"+ordersHost+"/db", true) // for every app
	f.must(err)

	get := func(token, id string) (int, string) {
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.SetPathValue("projectID", id)
		request.Header.Set("Authorization", "Bearer "+token)
		answer := httptest.NewRecorder()
		ProjectConnectionsHandler(f.app, f.system)(answer, request)
		return answer.Code, answer.Body.String()
	}
	code, body := get(member, project)
	var page struct{ Connections []map[string]string }
	if code != http.StatusOK || json.Unmarshal([]byte(body), &page) != nil {
		t.Fatalf("%d %s", code, body)
	}
	found := map[string]bool{}
	for _, item := range page.Connections {
		if len(item) != 2 {
			t.Errorf("more than the two ids: %v", item)
		}
		found[item["app_id"]+" "+item["database_id"]] = true
	}
	if len(page.Connections) != 3 || !found[both+" "+orders] || !found[both+" "+cache] || !found[shared+" "+orders] {
		t.Errorf("connections: %s", body)
	}
	for _, secret := range []string{"top-secret", "postgres", ordersHost, "DATABASE_URL"} {
		if strings.Contains(body, secret) {
			t.Errorf("%q is in the answer: %s", secret, body)
		}
	}
	for what, got := range map[string]func() (int, string){
		"another organization": func() (int, string) { return get(stranger, project) },
		"not an id":            func() (int, string) { return get(member, "x") },
	} {
		if code, body := got(); code != http.StatusNotFound || strings.Contains(body, orders) {
			t.Errorf("%s: %d %s", what, code, body)
		}
	}
	if code, _ := get("", project); code != http.StatusUnauthorized {
		t.Errorf("without a session: %d", code)
	}
}
