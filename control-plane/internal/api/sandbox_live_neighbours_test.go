package api

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// One sandbox that takes all that it can, and another one that has to work as before (#433).
func TestLiveSandboxNeighbours(t *testing.T) {
	if _, err := os.Stat("/sys/fs/cgroup/cgroup.controllers"); err != nil {
		t.Skip("this server has cgroup v1, which does not count nor limit the same")
	}
	eachTier(t, func(s *liveSandbox) {
		s.create(nil)
		loud := &liveSandbox{T: s.T, url: s.url, token: s.token, tier: s.tier}
		loud.create(nil)
		work := func() time.Duration {
			started := time.Now()
			s.sh("i=0; while [ $i -lt 400000 ]; do i=$((i+1)); done")
			return time.Since(started)
		}
		alone := min(work(), work())
		loud.do("StartSandboxProcess", object{"command": []string{"sh", "-c", "for i in 1 2 3 4 5 6 7 8; do while :; do :; done & done; wait"}})
		time.Sleep(time.Second)
		with := min(work(), work())
		t.Logf("%s: %d ms alone, and %d ms with a loud neighbour", s.tier, alone.Milliseconds(), with.Milliseconds())
		if with > 3*alone {
			t.Errorf("a neighbour makes it slow: from %s to %s", alone, with)
		}

		metric := func(one *liveSandbox, name string) float64 {
			value := one.do("GetSandboxMetrics", object{})["metrics"].(object)[name]
			if text, ok := value.(string); ok {
				value, _ = strconv.ParseFloat(text, 64)
			}
			number, _ := value.(float64)
			return number
		}
		until := func(what string, ready func() bool) {
			t.Helper()
			for range 60 {
				if ready() {
					return
				}
				time.Sleep(time.Second)
			}
			t.Errorf("%s: %v", what, loud.do("GetSandboxMetrics", object{}))
		}
		// It has one processor, and eight programs that want all of them.
		until("its processor is full", func() bool { return metric(loud, "cpuPercent") > 60 })
		if used := metric(loud, "cpuPercent"); used > 120 {
			t.Errorf("it used %.0f%% of its processor", used)
		}

		// The server gets the memory again when a program leaves it.
		const megabyte = 1 << 20
		before := metric(s, "memoryBytes")
		s.sh("head -c 50000000 /dev/urandom > /dev/shm/full")
		until("its memory", func() bool { return metric(s, "memoryBytes") > before+35*megabyte })
		full := metric(s, "memoryBytes")
		s.sh("rm /dev/shm/full")
		until("its memory comes back", func() bool { return metric(s, "memoryBytes") < full-35*megabyte })

		// A program that writes without end does not end its sandbox: what waits for the disk is not its memory.
		s.sh("touch /dev/shm/before")
		s.exec(object{"timeoutSeconds": 120}, "sh", "-c", "for i in 1 2 3 4 5 6; do dd if=/dev/zero of=/root/big bs=1M count=180; done; sync; rm /root/big")
		if got := s.sh("ls /dev/shm/before"); got != "/dev/shm/before" {
			t.Errorf("it ended, and started again, after many writes: %q", got)
		}

		speed, _ := strconv.Atoi(os.Getenv("NORIX_SANDBOX_DISK_MBPS"))
		if speed == 0 {
			t.Fatal("NORIX_SANDBOX_DISK_MBPS is missing: test/smoke/sandboxes.sh has it")
		}
		// Until it is on the disk, and as a program sees it: what the cache of the sandbox has does not count.
		started := time.Now()
		out := s.exec(nil, "sh", "-c", "dd if=/dev/zero of=/root/big bs=1M count=180 && sync && wc -c < /root/big; rm /root/big")
		wrote := strings.TrimSpace(out.stdout)
		took := time.Since(started)
		// The first second can go at any speed.
		least := time.Duration(180/speed-1) * time.Second
		if t.Logf("%s: %s bytes in %s, with a limit of %d MB in a second", s.tier, wrote, took, speed); wrote != "188743680" || took < least*8/10 || took > 5*least {
			t.Errorf("%q bytes in %s, with a limit of %d MB in a second: %+v\n%s", wrote, took, speed, out, s.sh("df -m /root; free -m; dmesg | tail -30"))
		}
	})
}
