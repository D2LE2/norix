package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

// With a stolen access token, also one that can do everything, nobody gets an access that stays when it is
// revoked (#678).
func TestAnAccessTokenGivesNoOtherAccess(t *testing.T) {
	f := newAPIFixture(t)
	_, admin := f.login(f.org, "admin")
	_, created := f.call(admin, "AuthService/CreatePersonalAccessToken", `{"name":"ci"}`)
	var token struct{ Plaintext string }
	f.must(json.Unmarshal([]byte(created), &token))
	if code, _ := f.call(token.Plaintext, "ProjectService/ListProjects", `{}`); code != http.StatusOK {
		t.Fatalf("the token does not work: %d", code)
	}
	for procedure, body := range map[string]string{
		"AuthService/CreatePersonalAccessToken": `{"name":"another"}`,
		"TeamService/UpsertSSOProvider":         `{"provider":{"name":"x","kind":"oidc"},"clientSecret":"x"}`,
		"TeamService/EnableTOTP":                `{}`,
		"TeamService/VerifyTOTP":                `{"code":"123456"}`,
	} {
		if code, answer := f.call(token.Plaintext, procedure, body); code != http.StatusForbidden || !strings.Contains(answer, "sign in to the panel") {
			t.Errorf("%s = %d %s", procedure, code, answer)
		}
	}

	f.saveProvider("oidc", map[string]any{"issuerUrl": "https://id.example.com", "clientId": "norix"})
	events, err := db.ListAuditEvents(f.ctx, f.app, f.org, 50)
	f.must(err)
	for _, event := range events {
		if event.Action == "sso_provider.changed" {
			return
		}
	}
	t.Error("the change of the provider is not in the audit")
}

// A panel without its database says so, and not that the session ended. The error of the database is only in the log.
func TestTheErrorOfTheDatabaseIsNotShown(t *testing.T) {
	f := newAPIFixture(t)
	_, owner := f.login(f.org, "owner")
	f.system.Close()
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set("Authorization", "Bearer "+owner)
	response := httptest.NewRecorder()
	TasksHandler(f.app, f.system)(response, request)
	if response.Code != http.StatusServiceUnavailable || strings.Contains(response.Body.String(), "pool") {
		t.Fatalf("%d %s", response.Code, response.Body)
	}
}

func TestWhoCanReadARepositoryOnThePanel(t *testing.T) {
	f := newAPIFixture(t)
	_, member := f.login(f.org, "member")
	_, owner := f.login(f.org, "owner")
	const body = `{"gitUrl":"https://127.0.0.1/x"}`
	if code, _ := f.call(member, "WorkloadService/AnalyzeComposeFromGit", body); code != http.StatusForbidden {
		t.Errorf("a member = %d", code)
	}
	for range cap(composeClones) {
		composeClones <- struct{}{}
	}
	if code, _ := f.call(owner, "WorkloadService/AnalyzeComposeFromGit", body); code != http.StatusTooManyRequests {
		t.Errorf("more than the limit = %d", code)
	}
	for range cap(composeClones) {
		<-composeClones
	}
	if code, _ := f.call(owner, "WorkloadService/AnalyzeComposeFromGit", body); code == http.StatusTooManyRequests {
		t.Error("the limit stays")
	}
}
