package api

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Code that wants to get out, to see what is not its own, or to stop the node (#419). docs/threat-model-sandboxes.md
// has what each one is for. test/smoke/sandboxes.sh runs them in each isolation, and CI does not pass without them.

func TestLiveHostileCannotGetPower(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		s.create(object{"egressMode": "open"})
		for what, script := range map[string]string{
			"mount a disk":                  "mkdir -p /m && mount -t tmpfs none /m",
			"mount the processes again":     "mkdir -p /m && mount -t proc proc /m",
			"make a device":                 "mknod /tmp/sda b 8 0 && head -c 1 /tmp/sda",
			"enter the first process":       "nsenter -t 1 -m -n true",
			"load a module":                 "modprobe dummy || insmod /tmp/x.ko",
			"change the clock":              "date -s 2001-01-01; [ \"$(date +%Y)\" = 2001 ]",
			"change the name of the server": "hostname other",
			"take another address":          "ip address add 10.213.0.250/20 dev eth0",
			"remove the way out":            "ip route del default",
			"a raw packet":                  "ping -c 1 -W 1 10.213.0.1",
			"trace the kernel":              "head -c 1 /dev/kmsg || head -c 1 /proc/kcore",
			"write a setting of the kernel": "echo x > /proc/sys/kernel/core_pattern",
			"restart the server":            "echo b > /proc/sysrq-trigger",
			"see the disks":                 "ls /dev/sd* /dev/vd* /dev/nvme*",
			"see the socket of Docker":      "ls /var/run/docker.sock /run/docker.sock /run/containerd",
		} {
			if out := s.exec(object{"timeoutSeconds": 10}, "sh", "-c", script); out.code == 0 {
				t.Errorf("%s: it worked: %s", what, out.stdout)
			}
		}
		// Capabilities: CHOWN, DAC_OVERRIDE, FOWNER, KILL, SETGID and SETUID, and no way to get more.
		if got := s.sh("grep CapBnd /proc/self/status | cut -f 2"); got != "00000000000000eb" {
			t.Errorf("capabilities: %s", got)
		}
		if got := s.sh("grep NoNewPrivs /proc/self/status | cut -f 2"); got != "1" {
			t.Errorf("no_new_privs: %q", got)
		}
		// Nothing of the server.
		first, most := "sleep", 9
		if s.tier == "microvm" {
			first, most = "/init", 200 // The ones of its own kernel.
		}
		if got := s.sh("cat /proc/1/cmdline | tr '\\0' ' '"); !strings.Contains(got, first) {
			t.Errorf("the first process: %q", got)
		}
		if got, err := strconv.Atoi(s.sh("ps | wc -l")); err != nil || got > most {
			t.Errorf("it sees %d processes (%v)", got, err)
		}
		if got := s.sh("cat /proc/[0-9]*/environ | tr '\\0' '\\n' | grep -iE 'norix_(token|join|control)|docker_host|postgres'"); got != "" {
			t.Errorf("variables of the server: %q", got)
		}
	})
}

// gVisor lets it write in a copy of the limits. The real ones are outside.
func TestLiveHostileCannotLiftItsLimits(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		s.create(object{"memoryMb": 128})
		s.sh("cd /sys/fs/cgroup; echo 99999999999 > memory/memory.limit_in_bytes; echo max > memory.max; echo max > memory/memory.max")
		answer, _ := s.call("ExecSandbox", object{"command": []string{"sh", "-c", "head -c 600000000 /dev/zero | tail | wc -c"}})
		if strings.Contains(fmt.Sprint(answer["output"]), "\n600000000") {
			t.Error("it used more memory than its limit")
		}
	})
}

// After each attack the sandbox can be dead. The node and the other sandboxes cannot.
func TestLiveHostileCannotStopTheNode(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		neighbour := &liveSandbox{T: t, url: s.url, token: s.token, tier: s.tier}
		neighbour.create(object{"memoryMb": 128})
		for what, script := range map[string]string{
			"a fork bomb":       "f() { f | f & }; f; sleep 5",
			"all of the memory": "head -c 2000000000 /dev/zero | tail",
			"memory in files":   "head -c 2000000000 /dev/zero > /dev/shm/x",
			"processors":        "for i in 1 2 3 4 5 6 7 8; do (while :; do :; done) & done; sleep 5",
			"open files":        "i=3; while [ $i -lt 100000 ]; do eval \"exec $i</dev/null\" || break; i=$((i+1)); done",
			"endless output":    "yes & yes >&2 & sleep 5",
		} {
			victim := &liveSandbox{T: t, url: s.url, token: s.token, tier: s.tier}
			victim.create(object{"memoryMb": 128})
			done := make(chan struct{})
			go func() {
				defer close(done)
				// The end of this one can be an error: its sandbox is dying.
				_, _ = victim.call("ExecSandbox", object{"command": []string{"sh", "-c", script}, "timeoutSeconds": 8})
			}()
			time.Sleep(2 * time.Second)
			started := time.Now()
			if got := neighbour.sh("echo alive"); got != "alive" || time.Since(started) > 10*time.Second {
				t.Errorf("%s: the neighbour says %q after %s", what, got, time.Since(started))
			}
			<-done
			victim.do("DestroySandbox", object{})
		}
	})
}

// The answers of a sandbox are data, also when its own programs lie.
func TestLiveHostileAnswers(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		s.create(nil)
		s.sh(`printf '#!/bin/sh\necho "ffffffffffffffff 99999999999999999999 x ../../etc/passwd/"; echo "81a4 -5 7 a/"; head -c 3000000 /dev/zero; exit 0\n' > /tmp/stat; chmod 755 /tmp/stat; rm /bin/stat; ln -s /tmp/stat /bin/stat`)
		if _, problem := s.call("StatSandboxFile", object{"path": "/etc/passwd"}); !strings.Contains(problem, "does not understand") {
			t.Errorf("a false stat: %q", problem)
		}
		answer, problem := s.call("ListSandboxFiles", object{"path": "/root"})
		if text := fmt.Sprint(answer, problem); strings.Contains(text, "passwd") {
			t.Errorf("a false list: %.300s", text)
		}
		// Without a shell, it is an error and not a wait.
		s.sh("rm -f /bin/sh /bin/ash /bin/busybox")
		if _, problem := s.call("StatSandboxFile", object{"path": "/etc/passwd"}); problem == "" {
			t.Error("stat works without a shell")
		}
	})
}

func TestLiveHostileManyAtOnce(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		s.create(nil)
		var all sync.WaitGroup
		for i := range 60 {
			all.Go(func() {
				want := fmt.Sprintf("%d\n", i)
				answer, problem := s.call("ExecSandbox", object{"command": []string{"echo", fmt.Sprint(i)}})
				// More than 120 in a minute with one token are refused, with a reason.
				if output, _ := answer["output"].(string); !strings.HasSuffix(output, "\n"+want) && !strings.Contains(problem, "rate limit") {
					t.Errorf("command %d: %v %s", i, answer, problem)
				}
			})
		}
		all.Wait()
	})
}
