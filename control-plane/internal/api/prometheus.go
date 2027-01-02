package api

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PrometheusMetricsHandler exposes recent metric_samples as Prometheus text (optional).
// It needs a session or, for a scraper, a personal access token. The organization comes from it:
// org_id is optional and only has to match.
func PrometheusMetricsHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		identity, err := identityFromRequest(request, systemPool)
		if err != nil {
			http.Error(response, "a session or personal access token is required", http.StatusUnauthorized)
			return
		}
		orgID := identity.OrganizationID
		if asked := strings.TrimSpace(request.URL.Query().Get("org_id")); asked != "" && asked != orgID {
			http.Error(response, "org_id is not your organization", http.StatusForbidden)
			return
		}
		samples, err := db.ListMetricSamples(request.Context(), appPool, orgID, "", "", 500)
		if err != nil {
			http.Error(response, "metrics error", http.StatusInternalServerError)
			return
		}
		slo, err := db.GetSLOMetrics(request.Context(), appPool, orgID)
		if err != nil {
			http.Error(response, "metrics error", http.StatusInternalServerError)
			return
		}
		sandboxes, err := db.SandboxesNow(request.Context(), appPool, orgID, "")
		if err != nil {
			http.Error(response, "metrics error", http.StatusInternalServerError)
			return
		}
		models, err := db.SandboxModelTotals(request.Context(), appPool, orgID)
		if err != nil {
			http.Error(response, "metrics error", http.StatusInternalServerError)
			return
		}
		var builder strings.Builder
		writeSamples(&builder, samples)
		writeSLOMetrics(&builder, slo)
		writeSandboxMetrics(&builder, sandboxes)
		writeModelMetrics(&builder, models)
		// These are of the whole panel, not of one organization.
		if requireMutator(identity) == nil {
			requests.write(&builder)
			fmt.Fprintf(&builder, "# TYPE norix_sandbox_copy_starts_total counter\nnorix_sandbox_copy_starts_total{there=\"true\"} %d\nnorix_sandbox_copy_starts_total{there=\"false\"} %d\n", sandboxCopyThere.Load(), sandboxCopyBrought.Load())
		}
		response.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		response.WriteHeader(http.StatusOK)
		_, _ = response.Write([]byte(builder.String()))
	}
}

// writeSamples writes the newest value of each series: Prometheus refuses two of the same.
func writeSamples(out *strings.Builder, newestFirst []db.MetricSample) {
	names := []string{}
	series := map[string][]string{}
	seen := map[string]bool{}
	for _, sample := range newestFirst {
		name := sanitizePromName(sample.Name)
		if key := name + " " + sample.NodeID; seen[key] {
			continue
		} else {
			seen[key] = true
		}
		if series[name] == nil {
			names = append(names, name)
		}
		series[name] = append(series[name], fmt.Sprintf("%s{node_id=\"%s\"} %g\n", name, sample.NodeID, sample.Value))
	}
	slices.Sort(names)
	for _, name := range names {
		fmt.Fprintf(out, "# TYPE %s gauge\n%s", name, strings.Join(series[name], ""))
	}
}

func writeSLOMetrics(out *strings.Builder, slo db.SLOMetrics) {
	fmt.Fprintf(out, "# TYPE norix_nodes gauge\nnorix_nodes{state=\"online\"} %d\nnorix_nodes{state=\"offline\"} %d\n", slo.NodesOnline, slo.NodesOffline)
	out.WriteString("# TYPE norix_deployments gauge\n")
	for _, window := range db.SLOWindows {
		fmt.Fprintf(out, "norix_deployments{result=\"ok\",window=\"%s\"} %d\n", window, slo.Deployed[window])
		fmt.Fprintf(out, "norix_deployments{result=\"failed\",window=\"%s\"} %d\n", window, slo.Failed[window])
	}
	if slo.PanelBackupAge >= 0 {
		fmt.Fprintf(out, "# TYPE norix_panel_backup_age_seconds gauge\nnorix_panel_backup_age_seconds %.0f\n", slo.PanelBackupAge)
	}
}

// writeSandboxMetrics has the series of a sandbox while it runs: they go away with it.
func writeSandboxMetrics(out *strings.Builder, sandboxes []db.SandboxNow) {
	counts := map[[2]string]int{}
	for _, it := range sandboxes {
		counts[[2]string{it.State, it.Tier}]++
	}
	// From a copy or a template: where a node had it, or after it got it.
	keys := slices.SortedFunc(maps.Keys(counts), func(a, b [2]string) int { return strings.Compare(a[0]+a[1], b[0]+b[1]) })
	out.WriteString("# TYPE norix_sandboxes gauge\n")
	for _, key := range keys {
		fmt.Fprintf(out, "norix_sandboxes{state=\"%s\",tier=\"%s\"} %d\n", key[0], key[1], counts[key])
	}
	for _, metric := range []struct {
		name, kind string
		value      func(db.SandboxNow) float64
	}{
		{"norix_sandbox_cpu_seconds_total", "counter", func(s db.SandboxNow) float64 { return float64(s.CPUUs) / 1e6 }},
		{"norix_sandbox_memory_bytes", "gauge", func(s db.SandboxNow) float64 { return float64(s.Memory) }},
		{"norix_sandbox_disk_bytes", "gauge", func(s db.SandboxNow) float64 { return float64(s.Disk) }},
		{"norix_sandbox_sent_bytes_total", "counter", func(s db.SandboxNow) float64 { return float64(s.SentBytes) }},
		{"norix_sandbox_received_bytes_total", "counter", func(s db.SandboxNow) float64 { return float64(s.ReceivedBytes) }},
	} {
		fmt.Fprintf(out, "# TYPE %s %s\n", metric.name, metric.kind)
		for _, it := range sandboxes {
			if it.State == db.SandboxRunning && it.Memory > 0 {
				fmt.Fprintf(out, "%s{sandbox_id=\"%s\",project_id=\"%s\",tier=\"%s\"} %g\n", metric.name, it.ID, it.ProjectID, it.Tier, metric.value(it))
			}
		}
	}
}

// writeModelMetrics has what each model was asked for since it was connected (#486).
func writeModelMetrics(out *strings.Builder, models map[string]db.ModelTokens) {
	if len(models) == 0 {
		return
	}
	ids := slices.Sorted(maps.Keys(models))
	out.WriteString("# TYPE norix_sandbox_model_tokens_total counter\n")
	for _, id := range ids {
		t := models[id]
		fmt.Fprintf(out, "norix_sandbox_model_tokens_total{model_id=\"%[1]s\",kind=\"input\"} %[2]d\nnorix_sandbox_model_tokens_total{model_id=\"%[1]s\",kind=\"cached\"} %[3]d\nnorix_sandbox_model_tokens_total{model_id=\"%[1]s\",kind=\"output\"} %[4]d\n", id, t.Input, t.Cached, t.Output)
	}
	out.WriteString("# TYPE norix_sandbox_model_requests_total counter\n")
	for _, id := range ids {
		fmt.Fprintf(out, "norix_sandbox_model_requests_total{model_id=\"%[1]s\",known=\"true\"} %[2]d\nnorix_sandbox_model_requests_total{model_id=\"%[1]s\",known=\"false\"} %[3]d\n", id, models[id].Requests, models[id].UnknownRequests)
	}
}

func sanitizePromName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "norix_metric"
	}
	startsWithDigit := name[0] >= '0' && name[0] <= '9'
	name = strings.ReplaceAll(name, "-", "_")
	name = strings.ReplaceAll(name, ".", "_")
	name = strings.ReplaceAll(name, " ", "_")
	var b strings.Builder
	for i, ch := range name {
		ok := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' ||
			(i > 0 && ch >= '0' && ch <= '9')
		if ok {
			b.WriteRune(ch)
		} else if i > 0 {
			b.WriteByte('_')
		}
	}
	out := b.String()
	if out == "" || startsWithDigit {
		return "norix_metric"
	}
	return out
}
