package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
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

func TestWaitWorkloadGone(t *testing.T) {
	for _, test := range []struct {
		name    string
		answers []string
		wantErr bool
	}{
		{"confirmed", []string{"deleting", "deleting", ""}, false},
		{"node offline", []string{"deleting", "orphaned"}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				status := test.answers[min(calls, len(test.answers)-1)]
				calls++
				w.Header().Set("Content-Type", "application/json")
				if status == "" {
					_, _ = w.Write([]byte(`{}`))
					return
				}
				_, _ = w.Write([]byte(`{"workloads":[{"id":"w1","name":"web","status":"` + status + `"}]}`))
			}))
			defer server.Close()
			c, err := New(server.URL, "token")
			if err != nil {
				t.Fatal(err)
			}
			err = c.WaitWorkloadGone(context.Background(), "p1", "w1", time.Millisecond)
			if (err != nil) != test.wantErr || calls != len(test.answers) {
				t.Fatalf("err = %v after %d calls", err, calls)
			}
		})
	}
}

func TestCreateWorkloadReadsInt64AsString(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"workload":{"id":"w1","memoryLimitMb":"256"}}`))
	}))
	defer srv.Close()
	c, err := New(srv.URL, "t")
	if err != nil {
		t.Fatal(err)
	}
	workload, err := c.CreateWorkload(context.Background(), Workload{MemoryLimitMB: 256})
	if err != nil || workload.MemoryLimitMB != 256 {
		t.Fatalf("memory = %d, err = %v", workload.MemoryLimitMB, err)
	}
}
