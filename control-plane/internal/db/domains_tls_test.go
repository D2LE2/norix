package db

import "testing"

func TestChooseTLSMode(t *testing.T) {
	t.Setenv("NORIX_ACME_CA", "")
	for _, tc := range []struct{ host, requested, force, want string }{
		{"app.example.com", "", "", "acme"},
		{"app.example.com", "internal", "", "internal"},
		{"app.example.com", "", "0", "internal"},
		{"app.localhost", "", "1", "internal"},
		{"app.local", "", "", "internal"},
		{"norix.lan", "", "", "internal"},
		{"10.0.0.5", "", "", "internal"},
		{"server", "", "", "internal"},
	} {
		t.Setenv("NORIX_FORCE_ACME", tc.force)
		if got := ChooseTLSMode(tc.host, tc.requested); got != tc.want {
			t.Errorf("%+v = %q", tc, got)
		}
	}
}
