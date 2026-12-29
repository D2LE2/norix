package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	pgPort = "55441"
	cpPort = "18340"
	email  = "load@norix.test"
	url    = "http://127.0.0.1:" + cpPort
)

// lab is a disposable PostgreSQL and a panel.
type lab struct {
	pg, work, bin, key string
	panel              *exec.Cmd
	client             *http.Client
	token, project     string
	password           string
	apps               []string
}

func newLab() (*lab, error) {
	work, err := os.MkdirTemp("", "norix-load-")
	if err != nil {
		return nil, err
	}
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	l := &lab{pg: fmt.Sprintf("norix-load-pg-%d", os.Getpid()), work: work, bin: os.Getenv("NORIX_CP_BIN"), key: hex.EncodeToString(key), password: rand.Text(), client: newClient()}
	if l.bin == "" {
		l.bin = filepath.Join(work, "panel")
		build := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", l.bin, "./cmd/server")
		build.Stderr = os.Stderr
		if err := build.Run(); err != nil {
			l.close()
			return nil, fmt.Errorf("build the panel, from control-plane/: %w", err)
		}
	}
	l.bin, err = filepath.Abs(l.bin)
	return l, err
}

func newClient() *http.Client {
	return &http.Client{Timeout: 60 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: 8}}
}

func (l *lab) close() {
	l.stopPanel()
	_ = exec.Command("docker", "rm", "-fv", l.pg).Run()
	if keep := os.Getenv("NORIX_LOAD_LOG"); keep != "" {
		_ = os.Rename(filepath.Join(l.work, "panel.log"), keep)
	}
	_ = os.RemoveAll(l.work)
}

func (l *lab) sql(query string) (string, error) {
	out, err := exec.Command("docker", "exec", l.pg, "psql", "-h", "127.0.0.1", "-U", "norix", "-d", "norix", "-Atqc", query).Output()
	return strings.TrimSpace(string(out)), err
}

func waitFor(what string, limit time.Duration, check func() bool) error {
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if check() {
			return nil
		}
	}
	return fmt.Errorf("timed out waiting for %s", what)
}

func (l *lab) start() error {
	if out, err := exec.Command("docker", "run", "-d", "--name", l.pg, "-e", "POSTGRES_DB=norix", "-e", "POSTGRES_USER=norix", "-e", "POSTGRES_PASSWORD=load",
		"-p", "127.0.0.1:"+pgPort+":5432", "postgres:16-alpine", "-c", "shared_preload_libraries=pg_stat_statements").CombinedOutput(); err != nil {
		return fmt.Errorf("PostgreSQL: %s", out)
	}
	if err := waitFor("PostgreSQL", time.Minute, func() bool { _, err := l.sql("select 1"); return err == nil }); err != nil {
		return err
	}
	if _, err := l.sql("CREATE ROLE norix_app LOGIN PASSWORD 'load'; CREATE EXTENSION pg_stat_statements"); err != nil {
		return err
	}
	return l.startPanel()
}

func (l *lab) startPanel() error {
	logs, err := os.OpenFile(filepath.Join(l.work, "panel.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer logs.Close()
	database := "@127.0.0.1:" + pgPort + "/norix?sslmode=disable"
	l.panel = exec.Command(l.bin)
	// From an empty directory: the panel reads the .env of the current one.
	l.panel.Dir, l.panel.Stdout, l.panel.Stderr = l.work, logs, logs
	l.panel.Env = []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + l.work,
		"DATABASE_URL=postgres://norix_app:load" + database, "MIGRATION_DATABASE_URL=postgres://norix:load" + database,
		"HTTP_ADDR=127.0.0.1:" + cpPort, "NORIX_BUILD_SECRETS_KEY=" + l.key, "NORIX_BACKUP_DIR=" + filepath.Join(l.work, "backups"),
		// Leave the network and the proxy of this machine alone.
		"NORIX_REGISTRY=none", "NORIX_APPLY_WIREGUARD=0", "NORIX_CADDY_ADMIN_URL=http://127.0.0.1:1", "NORIX_SANDBOX_WARM_POOL_SIZE=0",
	}
	if err := l.panel.Start(); err != nil {
		return err
	}
	return waitFor("the panel", time.Minute, func() bool {
		answer, err := l.client.Get(url + "/healthz")
		if err == nil {
			answer.Body.Close()
		}
		return err == nil && answer.StatusCode == http.StatusOK
	})
}

func (l *lab) stopPanel() {
	if l.panel != nil && l.panel.Process != nil {
		_ = l.panel.Process.Signal(os.Interrupt)
		done := make(chan struct{})
		go func() { _ = l.panel.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			_ = l.panel.Process.Kill()
			<-done
		}
		l.panel = nil
	}
}

func (l *lab) restartPanel() error {
	l.stopPanel()
	return l.startPanel()
}

// call sends one request. Without a body it is a GET.
func call(client *http.Client, token, path string, in, out any) error {
	method, body := http.MethodGet, io.Reader(nil)
	if in != nil {
		text, err := json.Marshal(in)
		if err != nil {
			return err
		}
		method, body = http.MethodPost, bytes.NewReader(text)
	}
	request, err := http.NewRequest(method, url+path, body)
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	answer, err := client.Do(request)
	if err != nil {
		return err
	}
	defer answer.Body.Close()
	text, err := io.ReadAll(answer.Body)
	if err != nil {
		return err
	}
	if answer.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d %.200s", answer.StatusCode, text)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(text, out)
}

type object = map[string]any

func (l *lab) rpc(method string, in, out any) error {
	if err := call(l.client, l.token, "/api/v1."+method, in, out); err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	return nil
}

func (l *lab) signUp() error {
	key, _ := hex.DecodeString(l.key)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("norix first admin"))
	var session struct{ Token string }
	if err := l.rpc("AuthService/CreateInitialAdmin", object{
		"organizationName": "load", "adminName": "Load", "adminEmail": email,
		"adminPassword": l.password, "bootstrapToken": hex.EncodeToString(mac.Sum(nil))[:32],
	}, &session); err != nil {
		return err
	}
	l.token = session.Token
	var made struct{ Project struct{ ID string } }
	err := l.rpc("ProjectService/CreateProject", object{"name": "load"}, &made)
	l.project = made.Project.ID
	return err
}

func (l *lab) deploy(count int) error {
	// The panel limits the changes of each session to 120 for each minute.
	first := l.token
	defer func() { l.token = first }()
	for i := range count {
		if i%50 == 0 {
			var session struct{ Token string }
			if err := l.rpc("AuthService/Login", object{"email": email, "password": l.password}, &session); err != nil {
				return err
			}
			l.token = session.Token
		}
		app := object{
			"projectId": l.project, "name": fmt.Sprintf("app-%03d", i), "imageOrSource": "nginx:alpine", "runtime": "RUNTIME_TYPE_CONTAINER",
			"memoryLimitMb": 128, "containerPort": 80, "replicaCount": 1, "envVars": object{"LOG_LEVEL": "info", "DATABASE_URL": "postgres://app:secret@db:5432/app"},
		}
		var made struct{ Workload struct{ ID string } }
		if err := l.rpc("WorkloadService/CreateWorkload", object{"workload": app}, &made); err != nil {
			return err
		}
		l.apps = append(l.apps, made.Workload.ID)
		if err := l.rpc("WorkloadService/Deploy", object{"workload": object{"id": made.Workload.ID}, "containerPort": 80}, nil); err != nil {
			return err
		}
	}
	return nil
}

func (l *lab) waitRunning(count int, limit time.Duration) error {
	return waitFor("every app", limit, func() bool {
		running, err := l.sql("select count(*) from workloads where status = 'running'")
		return err == nil && running == strconv.Itoa(count)
	})
}

func (l *lab) generations() map[string]string {
	out := map[string]string{}
	rows, _ := l.sql("select id || ' ' || desired_generation from workloads")
	for row := range strings.Lines(rows) {
		id, generation, _ := strings.Cut(strings.TrimSpace(row), " ")
		out[id] = generation
	}
	return out
}

// watch looks at the processes every five seconds.
func (l *lab) watch(duration time.Duration) (panel, database usage, connections int, growth float64) {
	pid := strconv.Itoa(l.panel.Process.Pid)
	panelBefore, databaseBefore, begin := panelCPU(pid), l.databaseCPU(), time.Now()
	var memory []float64
	for time.Since(begin) < duration {
		time.Sleep(5 * time.Second)
		memory = append(memory, panelMemory(pid))
		panel.MemoryMiB = max(panel.MemoryMiB, memory[len(memory)-1])
		// Without the page cache, which the kernel gives back when something needs it.
		database.MemoryMiB = max(database.MemoryMiB, l.databaseMemory())
		if text, err := l.sql("select count(*) from pg_stat_activity where usename in ('norix', 'norix_app') and pid <> pg_backend_pid()"); err == nil {
			count, _ := strconv.Atoi(text)
			connections = max(connections, count)
		}
	}
	spent := time.Since(begin).Seconds()
	panel.CPUPercent = (panelCPU(pid) - panelBefore) / spent * 100
	database.CPUPercent = (l.databaseCPU() - databaseBefore) / spent * 100
	third := max(1, len(memory)/3)
	return panel, database, connections, mean(memory[len(memory)-third:]) / mean(memory[:third])
}

func mean(values []float64) (sum float64) {
	for _, value := range values {
		sum += value
	}
	return sum / float64(len(values))
}

func (l *lab) cgroup(file string) string {
	out, _ := exec.Command("docker", "exec", l.pg, "cat", "/sys/fs/cgroup/"+file).Output()
	return string(out)
}

func (l *lab) databaseMemory() float64 {
	if text := l.cgroup("memory.stat"); text != "" {
		return (field(text, "anon") + field(text, "shmem")) / (1 << 20)
	}
	text := l.cgroup("memory/memory.stat") // The first version of cgroups.
	return (field(text, "total_rss") + field(text, "total_shmem")) / (1 << 20)
}

// databaseCPU is in seconds.
func (l *lab) databaseCPU() float64 {
	if text := l.cgroup("cpu.stat"); strings.Contains(text, "usage_usec") {
		return field(text, "usage_usec") / 1e6
	}
	nanoseconds, _ := strconv.ParseFloat(strings.TrimSpace(l.cgroup("cpuacct/cpuacct.usage")), 64)
	return nanoseconds / 1e9
}

// field finds "name 123" in the text of the kernel.
func field(text, name string) float64 {
	for line := range strings.Lines(text) {
		if parts := strings.Fields(line); len(parts) > 1 && parts[0] == name {
			value, _ := strconv.ParseFloat(parts[1], 64)
			return value
		}
	}
	return 0
}

func panelMemory(pid string) float64 {
	text, _ := os.ReadFile("/proc/" + pid + "/status")
	return field(string(text), "VmRSS:") / 1024
}

func panelCPU(pid string) float64 {
	text, _ := os.ReadFile("/proc/" + pid + "/stat")
	_, rest, _ := strings.Cut(string(text), ") ")
	parts := strings.Fields(rest)
	if len(parts) < 13 {
		return 0
	}
	user, _ := strconv.ParseFloat(parts[11], 64)
	system, _ := strconv.ParseFloat(parts[12], 64)
	return (user + system) / 100 // Linux counts in hundredths of a second.
}

func machine() string {
	name := "unknown processor"
	text, _ := os.ReadFile("/proc/cpuinfo")
	for line := range strings.Lines(string(text)) {
		if key, value, found := strings.Cut(line, ":"); found && strings.TrimSpace(key) == "model name" {
			name = strings.TrimSpace(value)
			break
		}
	}
	return fmt.Sprintf("%s, %d cores", name, runtime.NumCPU())
}
