package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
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

// fakeServer answers each procedure with the next of its answers, and keeps the requests.
func fakeServer(t *testing.T, answers map[string][]string) (*Client, map[string][]string) {
	t.Helper()
	requests := map[string][]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := path.Base(r.URL.Path)
		body, _ := io.ReadAll(r.Body)
		list := answers[name]
		if len(list) == 0 {
			t.Errorf("unexpected call to %s", name)
			return
		}
		answer := list[min(len(requests[name]), len(list)-1)]
		requests[name] = append(requests[name], string(body))
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(server.Close)
	c, err := New(server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	return c, requests
}

func listed(status string, desired, observed int) string {
	return fmt.Sprintf(`{"workloads":[{"id":"w1","status":%q,"desiredGeneration":"%d","observedGeneration":"%d","lastError":"boom"}]}`, status, desired, observed)
}

func TestDeployWaitsUntilItRuns(t *testing.T) {
	c, requests := fakeServer(t, map[string][]string{
		"Deploy": {`{}`},
		// The first answer is still the previous version.
		"ListWorkloads": {listed("running", 2, 1), listed("deploying", 2, 1), listed("running", 2, 2)},
	})
	w, err := c.Deploy(t.Context(), Workload{ID: "w1", SourceKind: "image", ContainerPort: 80}, time.Millisecond)
	if err != nil || w.Status != "running" || len(requests["ListWorkloads"]) != 3 {
		t.Fatalf("%+v %v after %d polls", w, err, len(requests["ListWorkloads"]))
	}
}

func TestDeployReportsFailures(t *testing.T) {
	c, _ := fakeServer(t, map[string][]string{"Deploy": {`{}`}, "ListWorkloads": {listed("failed", 2, 2)}})
	if _, err := c.Deploy(t.Context(), Workload{ID: "w1"}, time.Millisecond); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v", err)
	}
	c, _ = fakeServer(t, map[string][]string{
		"DeployFromGit": {`{"buildId":"b2"}`},
		"ListBuilds":    {`{"builds":[{"id":"b2","status":"running"},{"id":"b1","status":"succeeded"}]}`, `{"builds":[{"id":"b2","status":"failed","lastError":"no Dockerfile"}]}`},
	})
	if _, err := c.Deploy(t.Context(), Workload{ID: "w1", SourceKind: "git"}, time.Millisecond); err == nil || !strings.Contains(err.Error(), "no Dockerfile") {
		t.Fatalf("err = %v", err)
	}
}

// The API replaces the whole workload: an update must not remove a volume and then deploy.
func TestUpdateKeepsOtherSettings(t *testing.T) {
	c, requests := fakeServer(t, map[string][]string{
		"ListWorkloads":  {`{"workloads":[{"id":"w1","imageOrSource":"nginx:1","memoryLimitMb":"512","volumeMounts":[{"name":"data"}],"probeSpecJson":"{}","envVars":{"TOKEN":"********"}}]}`},
		"UpdateWorkload": {`{"workload":{"id":"w1"}}`},
	})
	if _, err := c.UpdateWorkload(t.Context(), Workload{ID: "w1", ImageOrSource: "nginx:2", MemoryLimitMB: 256}); err != nil {
		t.Fatal(err)
	}
	sent := requests["UpdateWorkload"][0]
	for _, want := range []string{`"volumeMounts":[{"name":"data"}]`, `"probeSpecJson":"{}"`, `"imageOrSource":"nginx:2"`, `"memoryLimitMb":"256"`, `"envVars":{"TOKEN":"********"}`} {
		if !strings.Contains(sent, want) {
			t.Errorf("%s is not in %s", want, sent)
		}
	}
}

func TestUpdateReplacesTheVariables(t *testing.T) {
	c, requests := fakeServer(t, map[string][]string{
		"ListWorkloads":  {`{"workloads":[{"id":"w1","envVars":{"OLD":"********"}}]}`},
		"UpdateWorkload": {`{"workload":{"id":"w1"}}`},
	})
	for _, vars := range []map[string]string{{"NEW": "1"}, {}} {
		if _, err := c.UpdateWorkload(t.Context(), Workload{ID: "w1", EnvVars: vars}); err != nil {
			t.Fatal(err)
		}
	}
	for i, want := range []string{`"envVars":{"NEW":"1"}`, `"envVars":{}`} {
		if sent := requests["UpdateWorkload"][i]; !strings.Contains(sent, want) {
			t.Errorf("%s is not in %s", want, sent)
		}
	}
}
