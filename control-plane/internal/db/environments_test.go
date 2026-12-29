package db

import "testing"

func TestNormalizeEnvironmentSlug(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in, want string
	}{
		{"Production", "production"},
		{"  Staging Env ", "staging-env"},
		{"", "environment"},
		{"a__b", "a-b"},
	}
	for _, tc := range cases {
		if got := NormalizeEnvironmentSlug(tc.in); got != tc.want {
			t.Errorf("NormalizeEnvironmentSlug(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestValidateEnvironmentSlug(t *testing.T) {
	t.Parallel()
	if err := validateEnvironmentSlug("production"); err != nil {
		t.Fatalf("production slug: %v", err)
	}
	if err := validateEnvironmentSlug("bad slug"); err == nil {
		t.Fatal("expected error for space in slug")
	}
}
