package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// Who can use it, and on what (#417). test/e2b has the rest, with the SDKs of E2B and real sandboxes.
func TestE2BOnlyReachesItsProject(t *testing.T) {
	f := newAPIFixture(t)
	_, owner := f.login(f.org, "owner")
	_, member := f.login(f.org, "member")
	_, stranger := f.login(f.newOrg("second"), "owner")
	project, _ := f.project("lab")
	other, _ := f.project("other")
	item, err := db.CreateSandbox(f.ctx, f.app, f.org, db.Sandbox{ProjectID: project, Name: "it"})
	f.must(err)
	mux := http.NewServeMux()
	mux.Handle("/e2b/{project}/{rest...}", NewE2BHandler(f.app, f.system))
	ask := func(method, path, token, sandbox, body string) (int, string) {
		request := httptest.NewRequest(method, "/e2b/"+path, strings.NewReader(body))
		request.Header.Set("X-API-Key", token)
		if sandbox != "" {
			request.Header.Set("E2b-Sandbox-Id", sandbox)
			request.Header.Set("Content-Type", "application/json")
		}
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		return response.Code, response.Body.String()
	}
	short := strings.ReplaceAll(item.ID, "-", "")
	for name, it := range map[string]struct {
		token, project string
		code           int
	}{
		"its owner": {owner, project, 200}, "another project": {owner, other, 404}, "another organization": {stranger, project, 404},
		"a member": {member, project, 403}, "nobody": {"", project, 401},
	} {
		if code, body := ask("GET", it.project+"/sandboxes/"+short, it.token, "", ""); code != it.code {
			t.Errorf("%s: %d %s", name, code, body)
		}
		if it.code == 200 {
			continue
		}
		if code, body := ask("DELETE", it.project+"/sandboxes/"+short, it.token, "", ""); code != it.code {
			t.Errorf("%s removes it: %d %s", name, code, body)
		}
		want := it.code
		if want == 404 {
			want = 502 // The SDK reads it as a sandbox that ended.
		}
		if code, body := ask("POST", it.project+"/filesystem.Filesystem/Remove", it.token, short, `{"path":"/root"}`); code != want {
			t.Errorf("%s removes a file: %d %s", name, code, body)
		}
		if code, body := ask("GET", it.project+"/files?path=/etc/passwd", it.token, short, ""); code != want {
			t.Errorf("%s reads a file: %d %s", name, code, body)
		}
	}
	if code, body := ask("GET", project+"/v2/sandboxes", owner, "", ""); code != 200 || !strings.Contains(body, short) {
		t.Errorf("list: %d %s", code, body)
	}
	if code, body := ask("GET", other+"/v2/sandboxes", owner, "", ""); code != 200 || strings.TrimSpace(body) != "[]" {
		t.Errorf("the list of another project: %d %s", code, body)
	}
	for _, path := range []string{"/templates", "/sandboxes/" + short + "/fork", "/v2/sandboxes?metadata=a"} {
		method := "GET"
		if strings.HasSuffix(path, "fork") {
			method = "POST"
		}
		if code, body := ask(method, project+path, owner, "", ""); code != 501 || !strings.Contains(body, "not in Norix") {
			t.Errorf("%s: %d %s", path, code, body)
		}
	}
	if code, body := ask("POST", project+"/v2/sandboxes", owner, "", `{"templateID":"base","network":{"denyOut":["a"]}}`); code != 501 || !strings.Contains(body, "network") {
		t.Errorf("an option that is not there: %d %s", code, body)
	}
}
