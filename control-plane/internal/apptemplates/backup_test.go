package apptemplates

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Each service comes back from a backup of Norix with its data (#798): test/smoke/catalog-backups.sh has the panel
// and the agent. What backup_services_test.go does in each one is what a person does in its page, when it has a way.

// noData are the services that have nothing to recover.
var noData = map[string]string{
	"rabbitmq": "it has no volume: its queues are lost when its container is replaced, and the guide says it",
}

// backupService is how to use one service. `save` writes a value and `read` returns everything that was saved, by
// the place where the service keeps it: "database", "files" or the name of a volume.
type backupService struct {
	ready string               // A page that only answers when all of it started. Without one, the first page.
	setup func(s *liveService) // Once, as on the first visit.
	login func(s *liveService) // Each time that it starts.
	save  func(s *liveService, value string)
	read  func(s *liveService) map[string]string
}

func TestEveryServiceHasItsBackupTest(t *testing.T) {
	catalog, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{}
	for _, tpl := range catalog {
		known[tpl.ID] = true
		_, tested := backupServices[tpl.ID]
		if _, without := noData[tpl.ID]; tested == without {
			t.Errorf("%s: say in backup_services_test.go how to write and read its data, or in noData why it has none", tpl.ID)
		}
		if _, without := noData[tpl.ID]; without && (len(tpl.Volumes) > 0 || tpl.Database != "") {
			t.Errorf("%s keeps data, and noData says that it does not", tpl.ID)
		}
	}
	for id := range backupServices {
		if !known[id] {
			t.Errorf("%s is not in the catalog", id)
		}
	}
}

type liveService struct {
	*testing.T
	tpl       Template
	id        string // The app.
	container string
	address   string // http://ip:port
	env       map[string]string
	headers   map[string]string
	cookies   map[string]string
	client    *http.Client
	database  string
}

const servicePassword = "Kx7-quiet-harbor-29"

func TestEveryServiceComesBack(t *testing.T) {
	project := os.Getenv("NORIX_CATALOG_PROJECT")
	if project == "" {
		t.Skip("test/smoke/catalog-backups.sh has the panel for this test")
	}
	catalog, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, tpl := range catalog {
		use, ok := backupServices[tpl.ID]
		if !ok {
			continue
		}
		t.Run(tpl.ID, func(t *testing.T) {
			t.Parallel()
			s := &liveService{T: t, tpl: tpl}
			answers := map[string]string{}
			for _, entry := range tpl.Env {
				if entry.Required {
					answers[entry.Key] = servicePassword
				}
			}
			hadImage := exec.Command("docker", "image", "inspect", tpl.Image).Run() == nil
			made := s.rpc("ProjectService/DeployAppTemplate", map[string]any{"templateId": tpl.ID, "projectId": project, "envOverrides": answers, "workloadName": fmt.Sprintf("%s-%d", tpl.ID, time.Now().Unix()%100000)})
			s.id = text(made, "workload", "id")
			if tpl.Database != "" {
				for _, db := range list(s.rpc("DatabaseService/ListManagedDatabases", map[string]any{"projectId": project}), "databases") {
					if text(db, "name") == text(made, "workload", "name")+"-db" {
						s.database = text(db, "id")
					}
				}
			}
			t.Cleanup(func() {
				s.remove()
				if !hadImage {
					_ = exec.Command("docker", "rmi", tpl.Image).Run()
				}
			})
			s.start(use)
			if use.setup != nil {
				use.setup(s)
			}
			if use.login != nil {
				use.login(s)
			}
			use.save(s, "before-the-backup")
			s.check(use, "before-the-backup", "")
			backups := s.backup()
			use.save(s, "after-the-backup")
			s.check(use, "after-the-backup", "")

			s.lose()
			s.restore(backups)
			s.start(use)
			if use.login != nil {
				use.login(s)
			}
			s.check(use, "before-the-backup", "after-the-backup")
			use.save(s, "after-the-restore")
			s.check(use, "after-the-restore", "after-the-backup")
		})
	}
}

// check looks for the value in each place where the service keeps its data.
func (s *liveService) check(use backupService, want, never string) {
	s.Helper()
	found := use.read(s)
	if s.tpl.Database != "" && len(s.tpl.Volumes) > 0 && len(found) < 2 {
		s.Errorf("it has a database and files, and the test only reads %d of them", len(found))
	}
	for place, data := range found {
		if !strings.Contains(data, want) {
			s.Errorf("%s: %q is not there: %.600s", place, want, data)
		}
		if never != "" && strings.Contains(data, never) {
			s.Errorf("%s: %q is there, and it was written after the backup", place, never)
		}
	}
	if s.Failed() {
		logs, _ := exec.Command("docker", "logs", "--tail", "30", s.container).CombinedOutput()
		s.Fatalf("its last lines:\n%s", logs)
	}
}

// start waits until the service answers, as the agent does.
func (s *liveService) start(use backupService) {
	s.Helper()
	s.headers, s.cookies = map[string]string{}, map[string]string{}
	// Some of these servers close a connection that waits, just when the next request goes.
	s.client = &http.Client{Timeout: time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{DisableKeepAlives: true}}
	problem := ""
	for start := time.Now(); ; time.Sleep(time.Second) {
		if time.Since(start) > 10*time.Minute {
			logs, _ := exec.Command("docker", "logs", "--tail", "30", s.container).CombinedOutput()
			about := s.rpc("WorkloadService/ListWorkloads", map[string]any{"projectId": os.Getenv("NORIX_CATALOG_PROJECT")})
			for _, app := range list(about, "workloads") {
				if text(app, "id") == s.id {
					problem += "; the panel says " + text(app, "status") + ": " + text(app, "lastError")
				}
			}
			s.Fatalf("it does not start: %s\n%s", problem, logs)
		}
		out, _ := exec.Command("docker", "ps", "-q", "--no-trunc", "--filter", "label=norix.workload_id="+s.id).Output()
		if s.container = strings.TrimSpace(string(out)); s.container == "" || strings.Contains(s.container, "\n") {
			problem = "its container is not running"
			continue
		}
		var about []struct {
			Config          struct{ Env []string }
			NetworkSettings struct {
				Networks map[string]struct{ IPAddress string }
			}
		}
		out, _ = exec.Command("docker", "inspect", s.container).Output()
		if json.Unmarshal(out, &about) != nil || len(about) != 1 {
			continue
		}
		s.env = map[string]string{}
		for _, entry := range about[0].Config.Env {
			key, value, _ := strings.Cut(entry, "=")
			s.env[key] = value
		}
		for _, network := range about[0].NetworkSettings.Networks {
			s.address = fmt.Sprintf("http://%s:%d", network.IPAddress, s.tpl.ContainerPort)
		}
		if s.tpl.Readiness == "tcp" {
			if s.tpl.ID != "postgres" || exec.Command("docker", "exec", s.container, "pg_isready", "-h", "127.0.0.1").Run() == nil {
				return
			}
			continue
		}
		response, err := (&http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Get(s.address + "/" + strings.TrimPrefix(use.ready, "/"))
		if err != nil {
			problem = err.Error()
			continue
		}
		_ = response.Body.Close()
		if problem = response.Status; response.StatusCode < 500 && (use.ready == "" || response.StatusCode < 400) {
			return
		}
	}
}

// backup saves the database and each volume, while the service runs, as the page of the app does.
func (s *liveService) backup() (volumes map[string]string) {
	s.Helper()
	if s.database != "" {
		s.databaseReady()
		s.rpc("DatabaseService/BackupManagedDatabase", map[string]any{"id": s.database})
		s.operationEnds()
	}
	volumes = map[string]string{}
	for _, volume := range s.tpl.Volumes {
		id := text(s.rpc("WorkloadService/BackupWorkloadVolume", map[string]any{"workloadId": s.id, "volumeName": volume.Name}), "opId")
		s.operation(id)
		volumes[volume.Name] = id
	}
	return volumes
}

// lose is what happens when somebody deletes everything in the server: the containers, the volumes and the database.
func (s *liveService) lose() {
	s.Helper()
	s.stop()
	_ = exec.Command("sh", "-c", "docker ps -aq --filter label=norix.workload_id="+s.id+" | xargs -r docker rm -f").Run()
	for _, volume := range s.tpl.Volumes {
		s.docker("volume", "rm", fmt.Sprintf("norix-wv-%.12s-%s", strings.ReplaceAll(s.id, "-", ""), volume.Name))
	}
	if s.database != "" {
		name := fmt.Sprintf("norix-mdb-%.12s", strings.ReplaceAll(s.database, "-", ""))
		before := s.docker("inspect", "-f", "{{.Id}}", name)
		s.docker("rm", "-f", name)
		s.docker("volume", "rm", name+"-data")
		s.until("the database is made again", func() bool {
			now, err := exec.Command("docker", "inspect", "-f", "{{.Id}}", name).Output()
			return err == nil && strings.TrimSpace(string(now)) != before
		})
		ready := map[string]string{"postgres": `pg_isready -h 127.0.0.1`, "mysql": `MYSQL_PWD="$MYSQL_PASSWORD" mysql -h 127.0.0.1 -u"$MYSQL_USER" "$MYSQL_DATABASE" -e "select 1"`,
			"mariadb": `MYSQL_PWD="$MYSQL_PASSWORD" mariadb -h 127.0.0.1 -u"$MYSQL_USER" "$MYSQL_DATABASE" -e "select 1"`}[s.tpl.Database]
		s.until("the new database answers", func() bool { return exec.Command("docker", "exec", name, "sh", "-c", ready).Run() == nil })
	}
}

func (s *liveService) restore(volumes map[string]string) {
	s.Helper()
	if s.database != "" {
		s.databaseReady()
		s.rpc("DatabaseService/RestoreManagedDatabase", map[string]any{"id": s.database})
		s.operationEnds()
	}
	for _, volume := range s.tpl.Volumes {
		s.operation(text(s.rpc("WorkloadService/RestoreWorkloadVolume", map[string]any{"workloadId": s.id, "volumeName": volume.Name, "backupId": volumes[volume.Name], "confirm": true}), "opId"))
	}
	s.rpc("WorkloadService/Deploy", map[string]any{"workload": map[string]any{"id": s.id}, "containerPort": s.tpl.ContainerPort})
}

func (s *liveService) stop() {
	s.Helper()
	s.rpc("WorkloadService/StopWorkload", map[string]any{"workloadId": s.id})
	s.until("the app stops", func() bool {
		out, err := exec.Command("docker", "ps", "-q", "--filter", "label=norix.workload_id="+s.id).Output()
		return err == nil && len(bytes.TrimSpace(out)) == 0
	})
	time.Sleep(5 * time.Second) // The agent tells the panel.
}

func (s *liveService) remove() {
	_ = exec.Command("sh", "-c", "docker ps -aq --filter label=norix.workload_id="+s.id+" | xargs -r docker stop -t 1").Run()
	s.try("WorkloadService/DeleteWorkload", map[string]any{"id": s.id})
	if s.database != "" {
		s.try("DatabaseService/DeleteManagedDatabase", map[string]any{"id": s.database})
	}
	time.Sleep(10 * time.Second)
	for _, id := range []string{s.id, s.database} {
		if id != "" {
			_ = exec.Command("sh", "-c", fmt.Sprintf("docker volume ls -q --filter name=%.12s | xargs -r docker volume rm", strings.ReplaceAll(id, "-", ""))).Run()
		}
	}
}

func (s *liveService) databaseReady() {
	s.Helper()
	s.until("the panel knows that the database is ready", func() bool {
		return text(s.rpc("DatabaseService/GetManagedDatabase", map[string]any{"id": s.database}), "database", "status") == "ready"
	})
}

func (s *liveService) operationEnds() {
	s.Helper()
	s.until("the operation of the database ends", func() bool {
		last := list(s.rpc("DatabaseService/GetManagedDatabase", map[string]any{"id": s.database}), "operations")
		if len(last) == 0 {
			return false
		}
		if text(last[0], "status") == "failed" {
			s.Fatalf("the %s of the database: %s", text(last[0], "kind"), text(last[0], "error"))
		}
		return text(last[0], "status") == "done"
	})
}

func (s *liveService) operation(id string) {
	s.Helper()
	s.until("the operation of the volume ends", func() bool {
		for _, one := range list(s.rpc("WorkloadService/ListWorkloadVolumeBackups", map[string]any{"workloadId": s.id}), "operations") {
			if text(one, "id") != id {
				continue
			}
			if text(one, "status") == "failed" {
				s.Fatalf("the volume %s: %s", text(one, "volumeName"), text(one, "error"))
			}
			return text(one, "status") == "done"
		}
		return false
	})
}

func (s *liveService) until(what string, done func() bool) {
	s.Helper()
	for start := time.Now(); !done(); time.Sleep(time.Second) {
		if time.Since(start) > 4*time.Minute {
			s.Fatalf("too long: %s", what)
		}
	}
}

func (s *liveService) try(method string, body any) (map[string]any, string) {
	data, _ := json.Marshal(body)
	request, _ := http.NewRequest(http.MethodPost, os.Getenv("NORIX_CP_URL")+"/api/v1."+method, bytes.NewReader(data))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+os.Getenv("NORIX_TOKEN"))
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err.Error()
	}
	defer response.Body.Close()
	out, _ := io.ReadAll(response.Body)
	var answer map[string]any
	if json.Unmarshal(out, &answer) != nil || response.StatusCode != http.StatusOK {
		return nil, fmt.Sprintf("%s: %s", response.Status, out)
	}
	return answer, ""
}

func (s *liveService) rpc(method string, body any) map[string]any {
	s.Helper()
	answer, problem := s.try(method, body)
	if problem != "" {
		s.Fatalf("%s: %s", method, problem)
	}
	return answer
}

func (s *liveService) docker(args ...string) string {
	s.Helper()
	out, err := exec.Command("docker", args...).CombinedOutput()
	if err != nil {
		s.Fatalf("docker %s: %s", strings.Join(args, " "), out)
	}
	return strings.TrimSpace(string(out))
}

// in runs a program inside the service.
func (s *liveService) in(args ...string) string {
	s.Helper()
	return s.docker(append([]string{"exec", s.container}, args...)...)
}

// file is for a volume where only a person puts files: the service has no way to write in it.
func (s *liveService) file(path, value string) {
	s.Helper()
	s.in("sh", "-c", `echo "$1" >>"$0"`, path, value)
}

type form map[string]string

// ask sends JSON, a form, or the bytes as they are, and returns the answer.
func (s *liveService) ask(method, path string, body any) string {
	s.Helper()
	status, out := s.answer(method, path, body)
	if status >= 400 {
		logs, _ := exec.Command("docker", "logs", "--tail", "15", s.container).CombinedOutput()
		s.Fatalf("%s %s: %d %.900s\n%s", method, path, status, out, logs)
	}
	return out
}

func (s *liveService) answer(method, path string, body any) (int, string) {
	s.Helper()
	out, err := s.send(method, path, body)
	if err != nil {
		s.Fatal(err)
	}
	return out.status, out.body
}

type reply struct {
	status int
	body   string
}

func (s *liveService) send(method, path string, body any) (reply, error) {
	var data []byte
	kind := "application/json"
	switch body := body.(type) {
	case nil:
	case []byte:
		data, kind = body, "application/octet-stream"
	case form:
		values := make([]string, 0, len(body))
		for key, value := range body {
			values = append(values, escape(key)+"="+escape(value))
		}
		data, kind = []byte(strings.Join(values, "&")), "application/x-www-form-urlencoded"
	case upload:
		data, kind = body.encode()
	default:
		data, _ = json.Marshal(body)
	}
	request, err := http.NewRequest(method, s.address+path, bytes.NewReader(data))
	if err != nil {
		return reply{}, err
	}
	if body != nil {
		request.Header.Set("Content-Type", kind)
	}
	for key, value := range s.headers {
		request.Header.Set(key, value)
	}
	for name, value := range s.cookies {
		request.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	response, err := s.client.Do(request)
	if err != nil {
		return reply{}, err
	}
	defer response.Body.Close()
	out, err := io.ReadAll(response.Body)
	if err != nil {
		return reply{}, err
	}
	// Also the ones that are only for HTTPS: a person has a domain.
	for _, cookie := range response.Cookies() {
		s.cookies[cookie.Name] = cookie.Value
	}
	return reply{response.StatusCode, string(out)}, nil
}

func (s *liveService) json(method, path string, body any) (answer map[string]any) {
	s.Helper()
	out := s.ask(method, path, body)
	if err := json.Unmarshal([]byte(out), &answer); err != nil {
		s.Fatalf("%s %s: %v: %.300s", method, path, err, out)
	}
	return answer
}

// upload is a form with one file.
type upload struct {
	field, name, content string
	more                 form
}

func (u upload) encode() ([]byte, string) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range u.more {
		_ = writer.WriteField(key, value)
	}
	part, _ := writer.CreateFormFile(u.field, u.name)
	_, _ = part.Write([]byte(u.content))
	_ = writer.Close()
	return body.Bytes(), writer.FormDataContentType()
}

func object(from map[string]any, keys ...string) map[string]any {
	for _, key := range keys {
		from, _ = from[key].(map[string]any)
	}
	return from
}

func text(from map[string]any, keys ...string) string {
	last := len(keys) - 1
	switch value := object(from, keys[:last]...)[keys[last]].(type) {
	case nil:
		return ""
	case float64:
		return fmt.Sprintf("%.0f", value)
	default:
		return fmt.Sprint(value)
	}
}

func list(from map[string]any, keys ...string) (out []map[string]any) {
	last := len(keys) - 1
	all, _ := object(from, keys[:last]...)[keys[last]].([]any)
	for _, one := range all {
		if one, ok := one.(map[string]any); ok {
			out = append(out, one)
		}
	}
	return out
}

func match(t *testing.T, pattern, from string) string {
	t.Helper()
	found := regexp.MustCompile(pattern).FindStringSubmatch(from)
	if len(found) < 2 {
		t.Fatalf("%s is not in: %.900s", pattern, from)
	}
	return found[1]
}
