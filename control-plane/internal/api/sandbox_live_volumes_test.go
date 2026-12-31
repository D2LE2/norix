package api

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// Files that stay when their sandbox ends (#404).
func TestLiveSandboxVolumes(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		project := os.Getenv("NORIX_SANDBOX_PROJECT")
		volume := func(more object) string {
			body := object{"projectId": project, "name": fmt.Sprint("v", time.Now().UnixNano())}
			for key, value := range more {
				body[key] = value
			}
			made := s.do("CreateSandboxVolume", body)["volume"].(object)
			id := made["id"].(string)
			s.Cleanup(func() {
				s.request("POST", "/api/v1.SandboxService/DeleteSandboxVolume", strings.NewReader(`{"id":"`+id+`"}`)).Body.Close()
			})
			if made["state"] != "ready" {
				s.Errorf("volume: %v", made)
			}
			return id
		}
		with := func(id string) object {
			return object{"projectId": project, "name": fmt.Sprint("with-", time.Now().UnixNano()), "volumes": []object{{"volume": id, "path": "/srv/data"}}}
		}
		first := volume(object{"sizeMb": 48, "isolation": tierIsolation[s.tier]})
		s.create(with(first))
		s.sh("echo kept > /srv/data/file; mkdir /srv/data/dir; echo own > /root/file")
		// It ends where its size says, and the sandbox goes on.
		if out := s.sh("dd if=/dev/zero of=/srv/data/big bs=1M count=64 2>&1 | grep -c 'No space'; rm /srv/data/big; echo alive"); out != "1\nalive" {
			t.Errorf("more than its size: %q", out)
		}
		if _, problem := s.call("CreateSandbox", with(first)); !strings.Contains(problem, "is in the sandbox") {
			t.Errorf("two sandboxes: %q", problem)
		}
		if _, problem := s.call("DeleteSandboxVolume", object{"id": first}); !strings.Contains(problem, "is in the sandbox") {
			t.Errorf("delete one in use: %q", problem)
		}
		if _, problem := s.call("CreateSandboxVolume", object{"projectId": project, "name": "busy", "from": first}); !strings.Contains(problem, "is in the sandbox") {
			t.Errorf("copy one in use: %q", problem)
		}
		s.do("StopSandbox", object{})
		s.do("StartSandbox", object{})
		if got := s.sh("cat /srv/data/file /root/file"); got != "kept\nown" {
			t.Errorf("after a stop: %q", got)
		}
		if s.tier == "microvm" {
			if _, problem := s.call("SnapshotSandbox", object{"name": "memory", "memory": true}); !strings.Contains(problem, "volumes") {
				t.Errorf("its memory: %q", problem)
			}
			s.do("PauseSandbox", object{})
			s.do("StartSandbox", object{})
			if got := s.sh("cat /srv/data/file; echo again > /srv/data/paused; cat /srv/data/paused"); got != "kept\nagain" {
				t.Errorf("after a pause: %q", got)
			}
		}
		s.do("DestroySandbox", object{})

		// At once, so the first one can still be ending.
		second := s.adopt(s.do("CreateSandbox", with(first))["sandbox"].(object))
		if got := second.sh("cat /srv/data/file; ls /srv/data | grep -c dir; ls /root"); got != "kept\n1" {
			t.Errorf("in another sandbox: %q", got)
		}
		second.do("DestroySandbox", object{})
		copy := volume(object{"from": first})
		if _, problem := s.call("DeleteSandboxVolume", object{"id": first}); problem != "" {
			t.Fatal(problem)
		}
		third := s.adopt(s.do("CreateSandbox", with(copy))["sandbox"].(object))
		if got := third.sh("cat /srv/data/file"); got != "kept" {
			t.Errorf("the copy: %q", got)
		}
		third.do("DestroySandbox", object{})
		if _, problem := s.call("CreateSandbox", with(first)); !strings.Contains(problem, "has no volume") {
			t.Errorf("a deleted one: %q", problem)
		}
	})
}
