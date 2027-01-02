package api

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// A sandbox goes back to where it was, in its place (#487).
func TestLiveSandboxCheckpoints(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		checkpoint := func(more object) object {
			s.Helper()
			return s.do("CreateSandboxCheckpoint", more)["checkpoint"].(object)
		}
		list := func() (out []object) {
			s.Helper()
			all, _ := s.do("ListSandboxCheckpoints", object{})["checkpoints"].([]any)
			for _, one := range all {
				out = append(out, one.(object))
			}
			return out
		}
		s.create(nil)
		vm := s.tier == "microvm"
		if _, problem := s.call("RestoreSandboxCheckpoint", object{}); !strings.Contains(problem, "has no checkpoint") {
			t.Errorf("without one: %q", problem)
		}
		s.sh("echo one >/root/work; mkdir /root/repo; echo good >/root/repo/main")
		if vm {
			s.sh("(while :; do date +%s >/dev/shm/alive; sleep 1; done) >/dev/null 2>&1 & echo $! >/root/pid")
		}
		address, started := s.sh("hostname -i"), time.Now()
		first := checkpoint(object{"label": "tests", "metadata": object{"tool": "bash"}})
		t.Logf("%s: a checkpoint in %d ms", s.tier, time.Since(started).Milliseconds())
		if first["label"] != "tests" || first["metadata"].(object)["tool"] != "bash" || first["current"] != true || first["parentId"] != nil || (first["memory"] == true) != vm {
			t.Errorf("the first one: %v", first)
		}
		random := s.sh("head -c 16 /dev/urandom | od -An -tx1")

		// It breaks everything, and it goes back.
		s.sh("echo two >/root/work; rm -rf /root/repo; touch /root/more")
		if vm {
			s.sh("kill $(cat /root/pid)")
		}
		program := s.do("StartSandboxProcess", object{"command": []string{"sleep", "1000"}})["process"].(object)["id"]
		started = time.Now()
		if back := s.do("RestoreSandboxCheckpoint", object{})["sandbox"].(object); back["id"] != s.id || back["state"] != "SANDBOX_STATE_RUNNING" {
			t.Errorf("back: %v", back)
		}
		t.Logf("%s: back in %d ms", s.tier, time.Since(started).Milliseconds())
		if got := s.sh("cat /root/work /root/repo/main; ls /root/more 2>/dev/null; true"); got != "one\ngood" {
			t.Errorf("its files: %q", got)
		}
		if got := s.sh("hostname -i"); got != address {
			t.Errorf("another address: %q and %q", address, got)
		}
		if got := s.sh("head -c 16 /dev/urandom | od -An -tx1"); got == random {
			t.Error("the same random numbers again")
		}
		if now := s.number("date +%s"); now < time.Now().Unix()-2 || now > time.Now().Unix()+2 {
			t.Errorf("its clock is %d seconds late", time.Now().Unix()-now)
		}
		if vm {
			time.Sleep(1500 * time.Millisecond)
			if alive := s.number("cat /dev/shm/alive"); alive < time.Now().Unix()-3 {
				t.Errorf("its program does not go on: %d seconds", time.Now().Unix()-alive)
			}
		}
		for _, one := range s.do("ListSandboxProcesses", object{})["processes"].([]any) {
			if it := one.(object); it["id"] == program && it["running"] == true {
				t.Errorf("a program of after goes on: %v", it)
			}
		}
		// Another list does not send it back again.
		s.sh("echo after >/root/work")
		s.do("SetSandboxEgress", object{"egressMode": "restricted"})
		if got := s.sh("cat /root/work"); got != "after" {
			t.Errorf("it went back twice: %q", got)
		}

		// A tree: two ways from the first one.
		left := checkpoint(object{"label": "left", "filesOnly": true})
		s.do("RestoreSandboxCheckpoint", object{"checkpointId": first["id"]})
		s.sh("echo right >/root/work")
		right := checkpoint(object{"label": "right", "filesOnly": true})
		if all := list(); len(all) != 3 || left["parentId"] != first["id"] || right["parentId"] != first["id"] || all[2]["current"] != true || all[1]["current"] == true {
			t.Errorf("the tree: %v", all)
		}
		s.do("RestoreSandboxCheckpoint", object{"checkpointId": left["id"]})
		if got := s.sh("cat /root/work"); got != "after" {
			t.Errorf("the other way: %q", got)
		}
		// Stopped and started, it stays there.
		s.do("StopSandbox", object{})
		s.do("StartSandbox", object{})
		if got := s.sh("cat /root/work"); got != "after" {
			t.Errorf("after a start: %q", got)
		}

		// Others, from a point of before. It stays as it is.
		fork := s.do("ForkSandbox", object{"checkpointId": right["id"], "name": "way"})["sandboxes"].([]any)[0].(object)
		other := s.adopt(fork)
		if got := other.sh("cat /root/work"); got != "right" {
			t.Errorf("the fork: %q", got)
		}
		if got := other.sh("hostname"); got == s.sh("hostname") {
			t.Error("the fork says that it is the other one")
		}
		if _, problem := s.call("ForkSandbox", object{"id": other.id, "checkpointId": right["id"]}); !strings.Contains(problem, "does not exist") {
			t.Errorf("a checkpoint of another sandbox: %q", problem)
		}
		if _, problem := s.call("RestoreSandboxCheckpoint", object{"id": other.id, "checkpointId": right["id"]}); !strings.Contains(problem, "does not exist") {
			t.Errorf("back to the one of another sandbox: %q", problem)
		}
		if copies := fmt.Sprint(s.do("ListSandboxSnapshots", object{"id": ""})); strings.Contains(copies, "checkpoint") {
			t.Errorf("they are in the list of the copies: %s", copies)
		}

		// Without one of the middle, the next ones are after the one before it.
		s.do("DeleteSandboxCheckpoint", object{"id": first["id"]})
		if all := list(); len(all) != 2 || all[0]["parentId"] != nil || all[1]["parentId"] != nil {
			t.Errorf("without the first: %v", all)
		}
		kept := checkpoint(object{"label": "kept", "filesOnly": true, "keep": 2})
		labels := []string{}
		for _, one := range list() {
			labels = append(labels, one["label"].(string))
		}
		if !slices.Equal(labels, []string{"right", "kept"}) || kept["parentId"] != nil {
			t.Errorf("with the last two: %v, %v", labels, kept)
		}
		s.sh("echo worse >/root/work")
		s.do("RestoreSandboxCheckpoint", object{})
		if got := s.sh("cat /root/work"); got != "after" {
			t.Errorf("the last one: %q", got)
		}
	})
}
