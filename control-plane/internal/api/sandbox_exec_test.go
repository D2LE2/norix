package api

import (
	"testing"
	"time"
)

func TestSandboxExecTimeoutDefaults(t *testing.T) {
	t.Setenv("NORIX_SANDBOX_EXEC_TIMEOUT", "")
	if got := sandboxExecTimeout(0); got != 60*time.Second {
		t.Fatalf("default: got %v", got)
	}
	if got := sandboxExecTimeout(30); got != 30*time.Second {
		t.Fatalf("explicit: got %v", got)
	}
	if got := sandboxExecTimeout(9999); got != 600*time.Second {
		t.Fatalf("cap: got %v", got)
	}
}

func TestSandboxExecTimeoutFromEnv(t *testing.T) {
	t.Setenv("NORIX_SANDBOX_EXEC_TIMEOUT", "45")
	if got := sandboxExecTimeout(0); got != 45*time.Second {
		t.Fatalf("env seconds: got %v", got)
	}
	t.Setenv("NORIX_SANDBOX_EXEC_TIMEOUT", "90s")
	if got := sandboxExecTimeout(0); got != 90*time.Second {
		t.Fatalf("env duration: got %v", got)
	}
}
