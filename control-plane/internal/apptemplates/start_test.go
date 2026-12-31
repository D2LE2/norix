package apptemplates

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Starts every template with Docker, as the agent does, with the database that it asks for, and waits
// until it passes the check of the agent and has its data in its volumes. It downloads many GB, so it only
// runs with NORIX_TEST_TEMPLATES=1: all of them each night, and in a pull request the ones that changed.
func TestEveryTemplateStarts(t *testing.T) {
	if os.Getenv("NORIX_TEST_TEMPLATES") != "1" {
		t.Skip("NORIX_TEST_TEMPLATES=1 required")
	}
	docker := func(args ...string) (string, error) {
		out, err := exec.Command("docker", args...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	network := "norix-template-test-" + strconv.Itoa(os.Getpid())
	if out, err := docker("network", "create", network); err != nil {
		t.Fatalf("network: %s", out)
	}
	t.Cleanup(func() { _, _ = docker("network", "rm", network) })
	catalog, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, tpl := range catalog {
		t.Run(tpl.ID, func(t *testing.T) {
			name := network + "-" + tpl.ID
			var database map[string]string
			if tpl.Database != "" {
				address := map[string]string{"postgres": "postgres://norix:test@%s:5432/app?sslmode=disable", "mysql": "mysql://norix:test@%s:3306/app", "mariadb": "mysql://norix:test@%s:3306/app"}
				images := map[string]string{"postgres": "postgres:16-alpine", "mysql": "mysql:8.4", "mariadb": "mariadb:11.8"}
				server := name + "-db"
				t.Cleanup(func() { _, _ = docker("rm", "-fv", server) })
				if out, err := docker("run", "-d", "--name", server, "--network", network,
					"-e", "POSTGRES_USER=norix", "-e", "POSTGRES_PASSWORD=test", "-e", "POSTGRES_DB=app",
					"-e", "MYSQL_USER=norix", "-e", "MYSQL_PASSWORD=test", "-e", "MYSQL_DATABASE=app", "-e", "MYSQL_ROOT_PASSWORD=test", images[tpl.Database]); err != nil {
					t.Fatalf("database: %s", out)
				}
				var err error
				if database, err = DatabaseValues(fmt.Sprintf(address[tpl.Database], server)); err != nil {
					t.Fatal(err)
				}
			}
			// What a person has to write in the form.
			answers := map[string]string{}
			for _, entry := range tpl.Env {
				if entry.Required {
					answers[entry.Key] = "a-password-for-the-test"
				}
			}
			env, err := tpl.EnvMap(answers, database)
			if err != nil {
				t.Fatal(err)
			}
			hadImage := false
			if _, err := docker("image", "inspect", tpl.Image); err == nil {
				hadImage = true
			}
			port := strconv.Itoa(int(tpl.ContainerPort))
			args := []string{"run", "-d", "--name", name, "--restart", "unless-stopped", "--network", network, "-p", "127.0.0.1::" + port,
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
			start, problem := time.Now(), ""
			client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			for ; ; time.Sleep(time.Second) {
				if time.Since(start) > 4*time.Minute {
					logs, _ := docker("logs", "--tail", "30", name)
					t.Fatalf("%s\n%s", problem, logs)
				}
				address, _ := docker("inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", name)
				target := net.JoinHostPort(address, port)
				if tpl.Readiness == "tcp" {
					conn, err := net.DialTimeout("tcp", target, time.Second)
					if err != nil {
						problem = err.Error()
						continue
					}
					_ = conn.Close()
				} else {
					response, err := client.Get("http://" + target + "/")
					if err != nil {
						problem = err.Error()
						continue
					}
					_ = response.Body.Close()
					if response.StatusCode >= 500 {
						problem = "it answers " + response.Status
						continue
					}
				}
				problem = ""
				for _, volume := range tpl.Volumes {
					// Empty until the person uses it.
					if files, err := docker("exec", name, "ls", "-A", volume.Path); err == nil && files == "" && volume.Name == "data" {
						problem = "nothing in " + volume.Path
					}
				}
				if problem == "" {
					break
				}
			}
			use, _ := docker("stats", "--no-stream", "--format", "{{.MemUsage}}", name)
			restarts, _ := docker("inspect", "-f", "{{.RestartCount}}", name)
			t.Logf("ready in %s, memory %s, restarts %s", time.Since(start).Round(time.Second), use, restarts)
		})
	}
}
