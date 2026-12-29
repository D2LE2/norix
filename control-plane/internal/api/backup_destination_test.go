package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// #484: everybody knows if there is a destination, and only owners and admins see its key or change it.
func TestBackupDestinationRoles(t *testing.T) {
	f := newAPIFixture(t)
	_, owner := f.login(f.org, "owner")
	_, member := f.login(f.org, "member")
	if _, err := f.system.Exec(f.ctx, `INSERT INTO backup_destinations (organization_id, service, endpoint, region, bucket, access_key_id, secret_ciphertext, secret_nonce)
		VALUES ($1::uuid, 'other', 'https://s3.example.com', 'x', 'mine', 'key-id', 'secret', 'dev')`, f.org); err != nil {
		t.Fatal(err)
	}
	handler := BackupDestinationHandler(f.app, f.system)
	call := func(token, method, body string) (int, string) {
		request := httptest.NewRequest(method, "/api/ops/destination", strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+token)
		recorder := httptest.NewRecorder()
		handler(recorder, request)
		answer, _ := io.ReadAll(recorder.Body)
		return recorder.Code, string(answer)
	}
	if status, body := call(owner, "GET", ""); status != http.StatusOK || !strings.Contains(body, `"access_key_id":"key-id"`) || strings.Contains(body, "secret_key") {
		t.Errorf("owner = %d %s", status, body)
	}
	if status, body := call(member, "GET", ""); status != http.StatusOK || !strings.Contains(body, `"bucket":"mine"`) || strings.Contains(body, "key-id") {
		t.Errorf("member = %d %s", status, body)
	}
	for _, method := range []string{"PUT", "POST"} {
		if status, _ := call(member, method, `{}`); status != http.StatusForbidden {
			t.Errorf("%s of a member = %d", method, status)
		}
		if status, _ := call("nobody", method, `{}`); status != http.StatusUnauthorized {
			t.Errorf("%s of nobody = %d", method, status)
		}
	}
	// A stolen access token cannot send the next backups to another place.
	_, created := f.call(owner, "AuthService/CreatePersonalAccessToken", `{"name":"ci"}`)
	var token struct{ Plaintext string }
	f.must(json.Unmarshal([]byte(created), &token))
	if status, body := call(token.Plaintext, "GET", ""); status != http.StatusOK {
		t.Errorf("GET with a token = %d %s", status, body)
	}
	for _, method := range []string{"PUT", "POST"} {
		if status, _ := call(token.Plaintext, method, `{}`); status != http.StatusUnauthorized {
			t.Errorf("%s with a token = %d", method, status)
		}
	}
	if status, body := call(owner, "PUT", `{"service":"other","endpoint":"http://169.254.169.254","bucket":"latest","access_key_id":"a","secret_key":"b"}`); status != http.StatusBadRequest || !strings.Contains(body, "not allowed") {
		t.Errorf("the metadata of a cloud = %d %s", status, body)
	}
}
