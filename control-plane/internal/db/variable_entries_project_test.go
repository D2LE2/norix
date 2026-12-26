package db

import "testing"

func TestProjectEnvironmentMergePrecedence(t *testing.T) {
	project := map[string]string{"SHARED": "project", "ONLY_PROJECT": "yes"}
	env := map[string]string{"SHARED": "environment", "ONLY_ENV": "yes"}
	merged := MergeScopedVariables(map[VariableScopeType]map[string]string{
		ScopeProject:     project,
		ScopeEnvironment: env,
	})
	if merged["SHARED"] != "environment" {
		t.Fatalf("environment should override project on collision, got %q", merged["SHARED"])
	}
	if merged["ONLY_PROJECT"] != "yes" || merged["ONLY_ENV"] != "yes" {
		t.Fatalf("unexpected merge: %#v", merged)
	}
}
