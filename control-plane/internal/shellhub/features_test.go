package shellhub

import "testing"

func TestAllowlistedShell(t *testing.T) {
	if got := AllowlistedShell(""); got != "/bin/sh" {
		t.Fatalf("empty → /bin/sh, got %q", got)
	}
	if got := AllowlistedShell("bash"); got != "/bin/bash" {
		t.Fatalf("bash → /bin/bash, got %q", got)
	}
	if got := AllowlistedShell("/bin/zsh"); got != "" {
		t.Fatalf("zsh must be rejected, got %q", got)
	}
}
