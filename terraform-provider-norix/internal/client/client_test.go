package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCallBearerAndPath(t *testing.T) {
	var gotPath, gotAuth, gotProto string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotProto = r.Header.Get("Connect-Protocol-Version")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"project": map[string]any{"id": "p1", "name": "demo", "organizationId": "o1"},
		})
	}))
	defer srv.Close()

	c, err := New(srv.URL, "norix_pat_test")
	if err != nil {
		t.Fatal(err)
	}
	proj, err := c.CreateProject(context.Background(), "demo")
	if err != nil {
		t.Fatal(err)
	}
	if proj.ID != "p1" || proj.Name != "demo" {
		t.Fatalf("project=%+v", proj)
	}
	if gotPath != "/api/v1.ProjectService/CreateProject" {
		t.Fatalf("path=%s", gotPath)
	}
	if gotAuth != "Bearer norix_pat_test" {
		t.Fatalf("auth=%s", gotAuth)
	}
	if gotProto != "1" {
		t.Fatalf("proto=%s", gotProto)
	}
	if gotBody["name"] != "demo" {
		t.Fatalf("body=%v", gotBody)
	}
}

func TestNewRequiresToken(t *testing.T) {
	if _, err := New("http://127.0.0.1:8080", ""); err == nil {
		t.Fatal("expected error")
	}
}
