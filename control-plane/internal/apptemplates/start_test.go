package apptemplates

import (
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Starts every template with Docker, as the agent does, and waits for its port. It downloads
// around 2 GB, so it only runs with NORIX_TEST_TEMPLATES=1 (nightly in CI).
func TestEveryTemplateStarts(t *testing.T) {
	if os.Getenv("NORIX_TEST_TEMPLATES") != "1" {
		t.Skip("NORIX_TEST_TEMPLATES=1 required")
	}
	docker := func(args ...string) (string, error) {
		out, err := exec.Command("docker", args...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	const network, database = "norix-template-test", "norix-template-test-db"
	if out, err := docker("network", "create", network); err != nil {
		t.Fatalf("network: %s", out)
	}
	t.Cleanup(func() {
		_, _ = docker("rm", "-fv", database)
		_, _ = docker("network", "rm", network)
	})
	if out, err := docker("run", "-d", "--name", database, "--network", network, "-e", "POSTGRES_PASSWORD=test", "postgres:16-alpine"); err != nil {
		t.Fatalf("database: %s", out)
	}

	catalog, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, tpl := range catalog {
		t.Run(tpl.ID, func(t *testing.T) {
			// What a person has to write in the form.
			answers := map[string]string{}
			for _, entry := range tpl.Env {
				if entry.Required {
					answers[entry.Key] = "a-password-for-the-test"
				}
				if entry.Key == "DATABASE_URL" {
					answers[entry.Key] = "postgresql://postgres:test@" + database + ":5432/postgres"
				}
			}
			env, err := tpl.EnvMap(answers)
			if err != nil {
				t.Fatal(err)
			}
			name := "norix-template-test-" + tpl.ID
			hadImage := false
			if _, err := docker("image", "inspect", tpl.Image); err == nil {
				hadImage = true
			}
			port := strconv.Itoa(int(tpl.ContainerPort))
			args := []string{"run", "-d", "--name", name, "--network", network, "-p", "127.0.0.1::" + port,
				"--memory", strconv.FormatInt(tpl.MemoryLimitMB, 10) + "m", "--cpu-shares", strconv.Itoa(int(tpl.CPUShares))}
			for key, value := range env {
				args = append(args, "-e", key+"="+value)
			}
			for _, volume := range tpl.Volumes {
				args = append(args, "-v", name+"-"+volume.Name+":"+volume.Path)
			}
			t.Cleanup(func() {
				_, _ = docker("rm", "-fv", name)
				for _, volume := range tpl.Volumes {
					_, _ = docker("volume", "rm", name+"-"+volume.Name)
				}
				if !hadImage {
					_, _ = docker("rmi", tpl.Image)
				}
			})
			if out, err := docker(append(args, tpl.Image)...); err != nil {
				t.Fatalf("start: %s", out)
			}
			// Docker accepts a connection before the application does: look from inside its network.
			deadline := time.Now().Add(3 * time.Minute)
			for {
				state, _ := docker("inspect", "-f", "{{.State.Running}} {{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", name)
				running, address, _ := strings.Cut(state, " ")
				if running == "true" && address != "" {
					if conn, err := net.DialTimeout("tcp", net.JoinHostPort(address, port), time.Second); err == nil {
						_ = conn.Close()
						return
					}
				}
				if running == "false" || time.Now().After(deadline) {
					logs, _ := docker("logs", "--tail", "20", name)
					t.Fatalf("not listening on %s (running: %s)\n%s", port, running, logs)
				}
				time.Sleep(time.Second)
			}
		})
	}
}
