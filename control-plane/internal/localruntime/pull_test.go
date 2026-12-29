package localruntime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

func TestNeverChanges(t *testing.T) {
	for image, want := range map[string]bool{
		"nginx:latest": false, "nginx": false, "ghcr.io/acme/web:0a1b2c3d": false, "norix/web:latest": false,
		"nginx@sha256:" + strings.Repeat("a", 64):                  true,
		db.ImageTagFor("My web", "0a1b2c3d-1111-2222-3333-444444"): true,
		"registry.test:5000/norix/web:0a1b2c3d":                    true,
	} {
		if got := neverChanges(image); got != want {
			t.Errorf("%s: %v", image, got)
		}
	}
}

// The registry does not answer: the copy of the server is enough, and without a copy it is an error.
func TestPullWithoutRegistry(t *testing.T) {
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	script := "#!/bin/sh\necho \"$1 $2 $3\" >> " + calls + "\ncase \"$*\" in 'image inspect nginx:latest') exit 0;; esac\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	runtime := &Runtime{engine: EngineDocker}
	if err := runtime.pull(context.Background(), "nginx:latest"); err != nil {
		t.Fatal(err)
	}
	if err := runtime.pull(context.Background(), "other:1"); err == nil {
		t.Fatal("an image that is nowhere has to be an error")
	}
	if got, _ := os.ReadFile(calls); !strings.Contains(string(got), "pull nginx:latest") {
		t.Fatalf("it did not ask the registry:\n%s", got)
	}
}
