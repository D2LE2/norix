package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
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

// With micro-VMs configured, the command used to be ignored and reported as a success (#340).
func TestSandboxCommandAlwaysRuns(t *testing.T) {
	dir := t.TempDir()
	for name, script := range map[string]string{
		"docker":           "#!/bin/sh\n[ \"$1\" = run ] || exit 1\nshift $(($# - 2))\nexec \"$@\"\n",
		"cloud-hypervisor": "#!/bin/sh\necho booted\n",
		"kernel":           "",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("NORIX_MICROVM_KERNEL", filepath.Join(dir, "kernel"))
	t.Setenv("NORIX_MICROVM_ROOTFS", filepath.Join(dir, "kernel"))
	item := db.Sandbox{ID: "99999999-8888-7777-6666-555555555555"}
	out, code, runtime, err := execSandboxCommand(t.Context(), item, []string{"echo", "hello"}, time.Minute)
	if err != nil || code != 0 || runtime != "container" || strings.TrimSpace(out) != "hello" {
		t.Fatalf("%q, code %d, runtime %s, %v", out, code, runtime, err)
	}
}
