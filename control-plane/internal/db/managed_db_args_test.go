package db

import (
	"strings"
	"testing"
)

// Every local user can read the arguments of a process (#370).
func TestManagedDBPasswordIsNotInTheCommand(t *testing.T) {
	for _, engine := range []string{"postgres", "mysql", "mariadb", "redis"} {
		_, env, cmd, _, _, err := engineRuntimeSpec(engine, "app", "s3cret-password")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.Join(cmd, " "), "s3cret-password") {
			t.Errorf("%s: the password is in the command: %q", engine, cmd)
		}
		found := false
		for _, value := range env {
			found = found || value == "s3cret-password"
		}
		if !found {
			t.Errorf("%s: the container does not get the password", engine)
		}
	}
}
