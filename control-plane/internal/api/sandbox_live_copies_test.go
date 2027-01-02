package api

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// Copies, pause and fork, in a real node (test/smoke/sandboxes.sh). What each isolation cannot do is an error that
// says it.

// from makes a sandbox from a copy.
func (s *liveSandbox) from(copy string, more object) *liveSandbox {
	s.Helper()
	body := object{"projectId": os.Getenv("NORIX_SANDBOX_PROJECT"), "name": fmt.Sprint("copy-", time.Now().UnixNano()), "snapshotId": copy}
	for key, value := range more {
		body[key] = value
	}
	sandbox := s.do("CreateSandbox", body)["sandbox"].(object)
	return s.adopt(sandbox)
}

// adopt destroys at the end a sandbox that something else made.
func (s *liveSandbox) adopt(sandbox object) *liveSandbox {
	s.Helper()
	other := &liveSandbox{T: s.T, url: s.url, token: s.token, tier: s.tier, id: sandbox["id"].(string)}
	other.destroyAtTheEnd()
	if sandbox["state"] != "SANDBOX_STATE_RUNNING" || sandbox["tier"] != s.tier {
		s.Fatalf("made: %v", sandbox)
	}
	return other
}

func TestLiveSandboxSnapshot(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		s.create(object{"env": object{"COLOR": "blue"}, "secrets": object{"KEY": "s3cret"}})
		s.sh("echo first > /root/file; mkdir /srv/data; echo x > /srv/data/y; rm /etc/motd")
		if _, problem := s.call("SnapshotSandbox", object{"name": "with memory", "memory": true}); !strings.Contains(problem, "copy") || problem == "" {
			t.Errorf("the memory of one with secrets: %q", problem)
		}
		made := s.do("SnapshotSandbox", object{"name": fmt.Sprint("base-", time.Now().UnixNano())})["snapshot"].(object)
		copy := made["id"].(string)
		if made["state"] != "ready" || made["sizeBytes"] == "0" || made["sizeBytes"] == nil {
			t.Errorf("copy: %v", made)
		}
		s.sh("echo second > /root/file")

		other := s.from(copy, nil)
		if got := other.sh("cat /root/file /srv/data/y; ls /etc/motd 2>&1 | grep -c 'No such'; echo $COLOR$KEY"); got != "first\nx\n1\nblue" {
			t.Errorf("from the copy: %q", got)
		}
		other.sh("echo third > /root/file")
		if got := s.sh("cat /root/file"); got != "second" {
			t.Errorf("the first one changed: %q", got)
		}
		// It stays after its copy and after its origin, also when it stops.
		s.do("DestroySandbox", object{})
		if _, problem := s.call("DeleteSandboxSnapshot", object{"id": copy}); problem != "" {
			t.Error(problem)
		}
		other.do("StopSandbox", object{})
		other.do("StartSandbox", object{})
		if got := other.sh("cat /root/file"); got != "third" {
			t.Errorf("without its copy: %q", got)
		}
		if _, problem := s.call("CreateSandbox", object{"projectId": os.Getenv("NORIX_SANDBOX_PROJECT"), "name": "late", "snapshotId": copy}); !strings.Contains(problem, "does not exist") {
			t.Errorf("from a deleted copy: %q", problem)
		}
	})
}

const counter = `i=0; while :; do i=$((i+1)); echo $i > /dev/shm/count; sleep 0.05; done`

func TestLiveSandboxPause(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		s.create(object{"secrets": object{"KEY": "s3cret"}})
		if s.tier != "microvm" {
			if _, problem := s.call("PauseSandbox", object{}); !strings.Contains(problem, "only a sandbox in a micro-VM") {
				t.Errorf("pause: %q", problem)
			}
			return
		}
		process := s.do("StartSandboxProcess", object{"command": []string{"sh", "-c", counter}})["process"].(object)["id"].(string)
		time.Sleep(time.Second)
		before := s.number("cat /dev/shm/count")
		address := s.sh("hostname -i")
		// A terminal with a name is where it was too (#443).
		terminal := func(say, want string) {
			t.Helper()
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			conn, _, err := websocket.Dial(ctx, s.url+"/api/sandboxes/"+s.id+"/terminal", &websocket.DialOptions{Subprotocols: []string{"norix-terminal", "bearer." + s.token}})
			s.must(err)
			defer conn.CloseNow()
			s.must(conn.Write(ctx, websocket.MessageText, []byte(`{"columns":80,"rows":24,"session":"work"}`)))
			s.must(conn.Write(ctx, websocket.MessageBinary, []byte(say)))
			for seen := ""; !strings.Contains(seen, want); {
				_, data, err := conn.Read(ctx)
				if err != nil {
					t.Fatalf("%v, without %q in %q", err, want, seen)
				}
				seen += string(data)
			}
		}
		terminal("word=kept; echo a$((40+2))\n", "a42")
		if paused := s.do("PauseSandbox", object{})["sandbox"].(object); paused["state"] != "SANDBOX_STATE_PAUSED" {
			t.Fatalf("paused: %v", paused)
		}
		if _, problem := s.call("ExecSandbox", object{"command": []string{"true"}}); !strings.Contains(problem, "paused") {
			t.Errorf("a command in a paused one: %q", problem)
		}
		time.Sleep(3 * time.Second)
		s.do("StartSandbox", object{})
		after := s.number("cat /dev/shm/count")
		// It went on, and not while it was paused: that would be 60 more.
		if after < before || after > before+45 {
			t.Errorf("the program counted from %d to %d", before, after)
		}
		if got := s.sh("hostname -i"); got != address {
			t.Errorf("another address: %s and %s", address, got)
		}
		terminal("echo $word-$((40+3))\n", "kept-43")
		if now := s.number("date +%s"); now < time.Now().Unix()-2 || now > time.Now().Unix()+2 {
			t.Errorf("its clock is %d seconds late", time.Now().Unix()-now)
		}
		// The program is still the one of its list.
		s.do("SignalSandboxProcess", object{"processId": process, "signal": "KILL"})
		if _, _, code := s.follow(process, nil); code != 137 {
			t.Errorf("the program after a pause: %d", code)
		}
		// Twice, and from paused to stopped.
		s.do("PauseSandbox", object{})
		s.do("PauseSandbox", object{})
		s.do("StopSandbox", object{})
		s.do("StartSandbox", object{})
		if got := s.sh("ls /dev/shm"); got != "" {
			t.Errorf("a stopped one keeps its memory: %q", got)
		}
	})
}

// What the hypervisor writes counts as its memory: one that was full ended in the middle of its copy.
func TestLiveSandboxFullMemory(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		if s.tier != "microvm" {
			t.Skip("only a micro-VM keeps its memory")
		}
		s.create(object{"memoryMb": 512})
		s.sh("head -c 210M /dev/urandom >/dev/shm/one; for n in 1 2 3; do head -c 180M /dev/urandom >/root/disk; cat /root/disk >/dev/null; done")
		before := s.sh("md5sum /dev/shm/one")
		for range 3 {
			s.do("PauseSandbox", object{})
			s.do("StartSandbox", object{})
			if after := s.sh("md5sum /dev/shm/one"); after != before {
				t.Fatalf("its memory: %q, and it was %q", after, before)
			}
		}
	})
}

func (s *liveSandbox) number(script string) (n int64) {
	s.Helper()
	text := s.sh(script)
	if _, err := fmt.Sscan(text, &n); err != nil {
		s.Fatalf("%s: %q", script, text)
	}
	return n
}

// Two copies of the same memory are two different computers (#426).
func TestLiveSandboxFork(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		s.create(object{"egressAllow": []string{"allowed.test:80"}})
		s.sh("echo 0123456789abcdef0123456789abcdef > /etc/machine-id; mkdir -p /etc/ssh; echo key > /etc/ssh/ssh_host_rsa_key; echo base > /root/file")
		files := s.tier != "microvm"
		if files {
			if _, problem := s.call("ForkSandbox", object{"count": 2}); !strings.Contains(problem, "copy its files") {
				t.Errorf("with its memory: %q", problem)
			}
		} else {
			s.do("StartSandboxProcess", object{"command": []string{"sh", "-c", counter}})
			time.Sleep(time.Second)
		}
		var forks []*liveSandbox
		for _, sandbox := range s.do("ForkSandbox", object{"count": 2, "name": fmt.Sprint("fork-", time.Now().UnixNano()), "filesOnly": files})["sandboxes"].([]any) {
			forks = append(forks, s.adopt(sandbox.(object)))
		}
		if len(forks) != 2 {
			t.Fatalf("%d forks", len(forks))
		}
		all := append(forks, s)
		seen := map[string]bool{}
		for _, what := range []string{"hostname", "hostname -i", "ip link show eth0 | grep ether", "head -c 32 /dev/urandom | base64", "cat /etc/machine-id", "cat /proc/sys/kernel/random/boot_id"} {
			if files && (strings.Contains(what, "machine-id") || strings.Contains(what, "boot_id")) {
				continue // A container has the kernel of the node, and its files are the same.
			}
			for _, one := range all {
				got := one.sh(what)
				if got == "" || seen[got] {
					t.Errorf("%s: %q is not only of one", what, got)
				}
				seen[got] = true
			}
		}
		if !files {
			for _, fork := range forks {
				if got := fork.sh("ls /etc/ssh"); got != "" {
					t.Errorf("a fork has the keys of its origin: %s", got)
				}
				// The program goes on in each one.
				first := fork.number("cat /dev/shm/count")
				time.Sleep(300 * time.Millisecond)
				if second := fork.number("cat /dev/shm/count"); first == 0 || second <= first {
					t.Errorf("the program of a fork: %d and %d", first, second)
				}
			}
		}
		// What one writes, the others do not see.
		forks[0].sh("echo mine > /root/file")
		for _, one := range []*liveSandbox{forks[1], s} {
			if got := one.sh("cat /root/file"); got != "base" {
				t.Errorf("another one sees %q", got)
			}
		}
		// All of them have the network with its rules, and do not reach each other.
		for _, one := range all {
			if out := one.exec(nil, "wget", "-T", "3", "-q", "-O", "-", "http://allowed.test"); out.stdout != "the internet\n" {
				t.Errorf("the network of a fork: %+v", out)
			}
			if out := one.exec(nil, "wget", "-T", "3", "-q", "-O", "-", "http://other.test"); out.code == 0 {
				t.Error("a fork reaches more than its origin")
			}
		}
		if copies := fmt.Sprint(s.do("ListSandboxSnapshots", object{})); strings.Contains(copies, "fork of") {
			t.Errorf("the copy of a fork is in the list: %s", copies)
		}
	})
}

// Two sandboxes from the same copy of a memory, one after the other: they start where it was.
func TestLiveSandboxFromMemory(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		if s.tier != "microvm" {
			s.Skip("only a micro-VM has a memory to copy")
		}
		s.create(nil)
		s.do("StartSandboxProcess", object{"command": []string{"sh", "-c", "echo ready > /dev/shm/ready; exec sleep 3600"}})
		s.sh("while [ ! -e /dev/shm/ready ]; do sleep 0.05; done")
		copy := s.do("SnapshotSandbox", object{"name": fmt.Sprint("warm-", time.Now().UnixNano()), "memory": true})["snapshot"].(object)["id"].(string)
		defer s.call("DeleteSandboxSnapshot", object{"id": copy})
		if got := s.sh("cat /dev/shm/ready"); got != "ready" {
			t.Errorf("the origin after its copy: %q", got)
		}
		if _, problem := s.call("CreateSandbox", object{"projectId": os.Getenv("NORIX_SANDBOX_PROJECT"), "name": "larger", "snapshotId": copy, "memoryMb": 512}); !strings.Contains(problem, "the size that it had") {
			t.Errorf("another size: %q", problem)
		}
		for range 2 {
			one := s.from(copy, object{"secrets": object{"KEY": "only mine"}})
			if got := one.sh("cat /dev/shm/ready; ps | grep -c '[s]leep 3600'; echo $KEY"); got != "ready\n1\nonly mine" {
				t.Errorf("from the memory: %q", got)
			}
		}
		// A volume that its memory does not know about: what is written there stays.
		volume := s.do("CreateSandboxVolume", object{"projectId": os.Getenv("NORIX_SANDBOX_PROJECT"), "name": fmt.Sprint("v", time.Now().UnixNano()), "sizeMb": 32, "isolation": tierIsolation[s.tier]})["volume"].(object)["id"]
		with := object{"volumes": []object{{"volume": volume, "path": "/srv/data"}}}
		one := s.from(copy, with)
		one.sh("echo kept > /srv/data/file; sync")
		one.do("PauseSandbox", object{})
		one.do("StartSandbox", object{})
		if got := one.sh("cat /srv/data/file; echo more >> /srv/data/file; sync; grep -c ' /srv/data ' /proc/mounts"); got != "kept\n1" {
			t.Errorf("a volume after a pause: %q", got)
		}
		one.do("DestroySandbox", object{})
		two := s.from(copy, with)
		if got := two.sh("cat /srv/data/file"); got != "kept\nmore" {
			t.Errorf("a volume in another sandbox: %q", got)
		}
		two.do("DestroySandbox", object{})
		s.do("DeleteSandboxVolume", object{"id": volume})
	})
}
