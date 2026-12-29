package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestSanitizePromName(t *testing.T) {
	cases := map[string]string{
		"node.cpu-usage": "node_cpu_usage",
		"":               "norix_metric",
		"9bad":           "norix_metric",
		"ok_name":        "ok_name",
		"a b":            "a_b",
	}
	for in, want := range cases {
		if got := sanitizePromName(in); got != want {
			t.Fatalf("%q → %q, want %q", in, got, want)
		}
	}
}

// Prometheus refuses an answer with the same series twice.
func TestSamplesHaveOneValuePerSeries(t *testing.T) {
	var out strings.Builder
	writeSamples(&out, []db.MetricSample{
		{Name: "cpu", NodeID: "a", Value: 3}, {Name: "memory", NodeID: "a", Value: 9},
		{Name: "cpu", NodeID: "b", Value: 5}, {Name: "cpu", NodeID: "a", Value: 1},
	})
	want := "# TYPE cpu gauge\ncpu{node_id=\"a\"} 3\ncpu{node_id=\"b\"} 5\n# TYPE memory gauge\nmemory{node_id=\"a\"} 9\n"
	if out.String() != want {
		t.Fatalf("got:\n%s", out.String())
	}
}

func TestRequestMetrics(t *testing.T) {
	requests = requestStats{}
	mux := http.NewServeMux()
	for path, status := range map[string]int{"/api/ok": 200, "/api/no": 404, "/hooks/bad": 503, "/api/v1.AgentService/WatchDesired": 200, "/assets/app.js": 200} {
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
	}
	mux.HandleFunc("/api/panic", func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
	server := httptest.NewServer(WithRequestMetrics(mux))
	defer server.Close()
	// Go sends a request again when a connection that it reuses closes.
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	for _, path := range []string{"/api/ok", "/api/ok", "/api/no", "/hooks/bad", "/api/v1.AgentService/WatchDesired", "/assets/app.js", "/api/panic"} {
		if response, err := client.Get(server.URL + path); err == nil {
			_ = response.Body.Close()
		}
	}
	var out strings.Builder
	requests.write(&out)
	for _, want := range []string{
		`norix_http_requests_total{code="2xx"} 2`, `norix_http_requests_total{code="4xx"} 1`, `norix_http_requests_total{code="5xx"} 2`,
		`norix_http_request_duration_seconds_bucket{le="1"} 5`, `norix_http_request_duration_seconds_count 5`,
	} {
		if !strings.Contains(out.String(), want+"\n") {
			t.Errorf("no %q in:\n%s", want, out.String())
		}
	}

	// Every metric of the alerts exists (#480).
	writeSLOMetrics(&out, db.SLOMetrics{})
	rules, err := os.ReadFile("../../../deploy/prometheus/slo-rules.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range regexp.MustCompile(`\bnorix_[a-z_]+`).FindAllString(string(rules), -1) {
		if !strings.Contains(out.String(), name) {
			t.Errorf("the alerts use %s, which /metrics does not have", name)
		}
	}
}

func TestMetricsOfTheWholePanelAreForAdmins(t *testing.T) {
	f := newAPIFixture(t)
	_, owner := f.login(f.org, "owner")
	_, member := f.login(f.org, "member")
	_, err := f.system.Exec(f.ctx, `INSERT INTO backups (organization_id, filename, size_bytes, status, message, created_by)
		VALUES ($1::uuid, 'a.sql', 1, 'completed', '', 'x')`, f.org)
	f.must(err)
	read := func(token string) string {
		request := httptest.NewRequest(http.MethodGet, "/metrics", nil)
		request.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		PrometheusMetricsHandler(f.app, f.system)(response, request)
		return response.Body.String()
	}
	if got := read(owner); !strings.Contains(got, "norix_http_requests_total") || !strings.Contains(got, "norix_panel_backup_age_seconds 0\n") || !strings.Contains(got, `norix_nodes{state="online"} 0`) {
		t.Errorf("owner: %s", got)
	}
	if got := read(member); strings.Contains(got, "norix_http_requests_total") || !strings.Contains(got, "norix_deployments") {
		t.Errorf("member: %s", got)
	}
}
