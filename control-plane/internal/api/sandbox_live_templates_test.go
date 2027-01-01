package api

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// Templates (#424) and sandboxes that are ready before somebody asks (#402, #425).
func TestLiveSandboxTemplates(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		project := os.Getenv("NORIX_SANDBOX_PROJECT")
		name := fmt.Sprint("t", time.Now().UnixNano())
		vm := s.tier == "microvm"
		build := func(more object) (state, message, log string) {
			s.Helper()
			body := object{"projectId": project, "name": name, "isolation": tierIsolation[s.tier], "memoryMb": 192, "diskMb": 256, "env": object{"COLOR": "green"}, "egressMode": "deny"}
			for key, value := range more {
				body[key] = value
			}
			id := s.do("BuildSandboxTemplate", body)["template"].(object)["id"]
			for range 240 {
				now := s.do("GetSandboxTemplate", object{"id": id})["template"].(object)
				message, _ = now["message"].(string)
				log, _ = now["log"].(string)
				if state = now["state"].(string); state != "building" {
					return state, message, log
				}
				time.Sleep(500 * time.Millisecond)
			}
			return state, message, log
		}
		from := func(template string, more object) *liveSandbox {
			s.Helper()
			body := object{"projectId": project, "name": fmt.Sprint("from-", time.Now().UnixNano()), "template": template}
			for key, value := range more {
				body[key] = value
			}
			return s.adopt(s.do("CreateSandbox", body)["sandbox"].(object))
		}

		if state, message, log := build(object{"steps": []string{"echo hello; mkdir /opt/app", "echo sad >&2; exit 3", "echo never"}}); state != "failed" || !strings.Contains(message, "command 2 ended with the code 3") || !strings.Contains(log, "hello") || !strings.Contains(log, "sad") || strings.Contains(log, "never") {
			t.Errorf("a build that fails: %s %q %q", state, message, log)
		}
		if _, problem := s.call("CreateSandbox", object{"projectId": project, "name": "early", "template": name}); !strings.Contains(problem, "no template") {
			t.Errorf("from one that failed: %q", problem)
		}
		first := object{"steps": []string{"mkdir /opt/app; echo one > /opt/app/version"}}
		if vm {
			first["startCommand"] = "sh -c 'while :; do cat /proc/uptime > /dev/shm/alive; sleep 0.1; done'"
			first["readyCommand"] = "test -s /dev/shm/alive"
		} else if state, message, _ := build(object{"startCommand": "sleep 100"}); state != "failed" || !strings.Contains(message, "micro-VM") {
			t.Errorf("a program in a container: %s %q", state, message)
		}
		if state, message, log := build(first); state != "ready" {
			t.Fatalf("build: %s %q %q", state, message, log)
		}
		one := from(name, object{"secrets": object{"KEY": "s3cret"}})
		if got := one.sh("cat /opt/app/version; echo $COLOR $KEY"); got != "one\ngreen s3cret" {
			t.Errorf("from the template: %q", got)
		}
		if vm {
			if got := one.sh("a=$(cat /dev/shm/alive); sleep 1; [ \"$a\" != \"$(cat /dev/shm/alive)\" ] && echo goes on"); got != "goes on" {
				t.Errorf("its program: %q", got)
			}
		}
		one.do("DestroySandbox", object{})
		if state, message, _ := build(object{"base": name, "steps": []string{"echo two > /opt/app/version"}}); state != "ready" {
			t.Fatalf("a version from another: %s %q", state, message)
		}
		versions := []any{}
		for _, it := range s.do("ListSandboxTemplates", object{"projectId": project})["templates"].([]any) {
			if it.(object)["name"] == name {
				versions = append(versions, it.(object)["version"])
			}
		}
		if len(versions) < 2 {
			t.Errorf("versions: %v", versions)
		}
		last, before := fmt.Sprint(name, "@", versions[0]), fmt.Sprint(name, "@", versions[1])
		if got := from(name, nil).sh("cat /opt/app/version") + from(before, nil).sh("cat /opt/app/version"); got != "twoone" {
			t.Errorf("the last one and the one before: %q", got)
		}

		// One that is ready.
		pool := func(size int) {
			s.do("SetSandboxPool", object{"pool": object{"projectId": project, "template": name, "size": size}})
		}
		state := func() object {
			for _, it := range s.list("ListSandboxPools", "pools") {
				if it["template"] == name {
					return it
				}
			}
			return nil
		}
		until := func(what string, ready func() bool) {
			t.Helper()
			for range 120 {
				if ready() {
					return
				}
				time.Sleep(500 * time.Millisecond)
			}
			t.Fatalf("%s: %v", what, state())
		}
		pool(1)
		until("a sandbox that is ready", func() bool { return state()["ready"] == 1.0 })
		if _, problem := s.call("DeleteSandboxTemplate", object{"projectId": project, "name": name}); !strings.Contains(problem, "kept ready") {
			t.Errorf("delete a template in use: %q", problem)
		}
		for _, it := range s.list("ListSandboxes", "sandboxes") {
			if strings.HasPrefix(it["name"].(string), "ready-") {
				t.Errorf("a person sees %v", it["name"])
			}
		}
		started := time.Now()
		taken := from(name, object{"secrets": object{"KEY": "mine"}, "egressAllow": []string{"allowed.test:80"}})
		t.Logf("one that was ready took %d ms", time.Since(started).Milliseconds())
		if got := taken.sh("cat /opt/app/version; echo $COLOR $KEY; wget -T 5 -q -O - http://allowed.test"); !strings.HasPrefix(got, "two\ngreen mine\nthe internet") {
			t.Errorf("one that was ready: %q", got)
		}
		if state()["hits"] != "1" {
			t.Errorf("pool: %v", state())
		}
		until("another one in its place", func() bool { return state()["ready"] == 1.0 })
		pool(0)
		if state() != nil {
			t.Errorf("a pool of 0: %v", state())
		}
		s.do("DeleteSandboxTemplate", object{"projectId": project, "name": name})
		if _, problem := s.call("CreateSandbox", object{"projectId": project, "name": "late", "template": last}); !strings.Contains(problem, "no template") {
			t.Errorf("from a deleted one: %q", problem)
		}
		if got := taken.sh("cat /opt/app/version"); got != "two" {
			t.Errorf("without its template: %q", got)
		}
	})
}

func (s *liveSandbox) list(method, key string) (out []object) {
	s.Helper()
	all, _ := s.do(method, object{"projectId": os.Getenv("NORIX_SANDBOX_PROJECT")})[key].([]any)
	for _, it := range all {
		out = append(out, it.(object))
	}
	return out
}
