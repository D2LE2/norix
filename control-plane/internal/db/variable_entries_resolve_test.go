package db

import (
	"testing"
)

func TestResolveWorkloadEnvMergeOrder(t *testing.T) {
	org := map[string]string{"A": "org", "B": "org", "ONLY_ORG": "1"}
	team := map[string]string{"B": "team", "ONLY_TEAM": "2"}
	project := map[string]string{"B": "project", "ONLY_PROJECT": "3"}
	environment := map[string]string{"B": "env", "ONLY_ENV": "4"}
	appStore := map[string]string{"B": "appstore", "ONLY_APP": "5"}
	refs := map[string]string{"B": "ref", "ONLY_REF": "6"}
	workload := map[string]string{"C": "app", "B": "app"}

	merged := MergeScopedVariables(map[VariableScopeType]map[string]string{
		ScopeOrganization: org,
		ScopeTeam:         team,
		ScopeProject:      project,
		ScopeEnvironment:  environment,
		ScopeApplication:  appStore,
	})
	for k, v := range refs {
		merged[k] = v
	}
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
	if merged["ONLY_PROJECT"] != "3" {
		t.Fatalf("ONLY_PROJECT: got %q", merged["ONLY_PROJECT"])
	}
	if merged["ONLY_ENV"] != "4" {
		t.Fatalf("ONLY_ENV: got %q", merged["ONLY_ENV"])
	}
	if merged["ONLY_APP"] != "5" {
		t.Fatalf("ONLY_APP: got %q", merged["ONLY_APP"])
	}
	if merged["ONLY_REF"] != "6" {
		t.Fatalf("ONLY_REF: got %q", merged["ONLY_REF"])
	}
	if merged["C"] != "app" {
		t.Fatalf("C: got %q", merged["C"])
	}
}

func TestMergeWithStrictConflict(t *testing.T) {
	t.Setenv("NORIX_ENV_STRICT", "1")
	base := map[string]string{"API_URL": "https://a"}
	_, err := mergeWithStrict(base, map[string]string{"API_URL": "https://b"}, "refs")
	if err == nil {
		t.Fatal("expected conflict error")
	}
}

func TestMergeWithStrictSameValueOK(t *testing.T) {
	t.Setenv("NORIX_ENV_STRICT", "1")
	base := map[string]string{"API_URL": "https://a"}
	got, err := mergeWithStrict(base, map[string]string{"API_URL": "https://a"}, "refs")
	if err != nil {
		t.Fatalf("same value should not conflict: %v", err)
	}
	if got["API_URL"] != "https://a" {
		t.Fatalf("got %q", got["API_URL"])
	}
}

func TestMergeWithStrictDisabled(t *testing.T) {
	t.Setenv("NORIX_ENV_STRICT", "0")
	base := map[string]string{"API_URL": "https://a"}
	got, err := mergeWithStrict(base, map[string]string{"API_URL": "https://b"}, "refs")
	if err != nil {
		t.Fatalf("non-strict should allow overwrite: %v", err)
	}
	if got["API_URL"] != "https://b" {
		t.Fatalf("got %q", got["API_URL"])
	}
}
