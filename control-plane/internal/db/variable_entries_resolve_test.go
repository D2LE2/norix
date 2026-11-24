package db

import "testing"

func TestResolveWorkloadEnvMergeOrder(t *testing.T) {
	org := map[string]string{"A": "org", "B": "org", "ONLY_ORG": "1"}
	team := map[string]string{"B": "team", "ONLY_TEAM": "2"}
	workload := map[string]string{"C": "app", "B": "app"}

	merged := MergeScopedVariables(map[VariableScopeType]map[string]string{
		ScopeOrganization: org,
		ScopeTeam:         team,
	})
	for k, v := range workload {
		merged[k] = v
	}

	if merged["A"] != "org" {
		t.Fatalf("A: got %q", merged["A"])
	}
	if merged["B"] != "app" {
		t.Fatalf("B: workload should win, got %q", merged["B"])
	}
	if merged["ONLY_TEAM"] != "2" {
		t.Fatalf("ONLY_TEAM: got %q", merged["ONLY_TEAM"])
	}
	if merged["C"] != "app" {
		t.Fatalf("C: got %q", merged["C"])
	}
}