package api

import (
	"os"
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

func TestShellJoinQuotes(t *testing.T) {
	got := shellJoin([]string{"echo", "hello world", "it's"})
	if got != `'echo' 'hello world' 'it'"'"'s'` {
		t.Fatalf("got %q", got)
	}
}

func TestMicrovmAvailableRequiresKVMAndAssets(t *testing.T) {
	t.Setenv("NORIX_MICROVM_KERNEL", "")
	t.Setenv("NORIX_MICROVM_ROOTFS", "")
	if microvmAvailable() {
		t.Fatal("expected false without kernel/rootfs")
	}
	_ = os.Getenv // keep import used if Stat fails on /dev/kvm in CI
}
