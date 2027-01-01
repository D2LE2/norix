package api

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// What the panel says of a sandbox that works (#406, #409, #412, #444).
func TestLiveSandboxActivity(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		s.do("SetSandboxLimits", object{"limits": object{"mode": "watch", "connections": 1000, "destinations": 30}})
		s.create(object{"egressAllow": []string{"allowed.test:80"}})
		s.exec(nil, "sh", "-c", "wget -T 3 -q -O - http://allowed.test; wget -T 3 -q -O - http://not-allowed.test; nc -w 2 203.0.113.3 81 </dev/null; exit 4")
		// A scan, and some work for the processor.
		s.exec(nil, "sh", "-c", "for i in $(seq 1 60); do nc -w 1 203.0.113.3 $((9000+i)) </dev/null; done; i=0; while [ $i -lt 300000 ]; do i=$((i+1)); done")

		until := func(what string, ready func() bool) {
			t.Helper()
			for range 50 {
				if ready() {
					return
				}
				time.Sleep(time.Second)
			}
			t.Errorf("%s did not come: %s", what, s.do("ListSandboxDestinations", object{}))
		}
		destinations := func() string { return destinationsOf(s) }
		until("where it went", func() bool {
			all := destinations()
			return strings.Contains(all, "allowed.test 80 true\n") && strings.Contains(all, "not-allowed.test <nil> <nil>\n") && strings.Contains(all, "203.0.113.3 81 <nil>\n")
		})
		events := func() string {
			lines := []string{}
			for _, it := range s.do("ListSandboxEvents", object{})["events"].([]any) {
				lines = append(lines, fmt.Sprint(it.(object)["kind"], " ", it.(object)["detail"]))
			}
			return strings.Join(lines, "\n")
		}
		until("the scan", func() bool { return strings.Contains(events(), "signal scan: it tried") })
		if all := events(); !strings.Contains(all, "running") || !strings.Contains(all, "command sh: exit 4") {
			t.Errorf("events: %s", all)
		}
		until("what it uses", func() bool {
			now := s.do("GetSandboxMetrics", object{})["metrics"].(object)
			memory, _ := now["memoryBytes"].(string)
			sent, _ := now["sentBytes"].(string)
			return memory != "" && sent != ""
		})
		until("what it used", func() bool {
			usage, _ := s.do("ListSandboxUsage", object{"projectId": os.Getenv("NORIX_SANDBOX_PROJECT"), "by": "sandbox"})["usage"].([]any)
			for _, it := range usage {
				one := it.(object)
				if one["sandboxId"] == s.id {
					cpu, _ := one["cpuSeconds"].(float64)
					running, _ := one["runningSeconds"].(float64)
					return cpu > 0.05 && running > 10
				}
			}
			return false
		})

		// With a limit, more connections at once than it can have are refused.
		s.do("SetSandboxLimits", object{"limits": object{"mode": "limit", "connections": 3}})
		s.do("SetSandboxEgress", object{"egressMode": "open"})
		time.Sleep(40 * time.Second) // The next list of the panel, and the next look of the node.
		many := s.sh("for i in 1 2 3 4 5 6 7 8; do (sleep 5 | nc -w 3 203.0.113.3 80 >/dev/null 2>&1 && echo open) & sleep 0.2; done; wait")
		if open := strings.Count(many, "open"); open > 4 {
			t.Errorf("%d connections at once, and the limit is 3", open)
		}
		s.do("SetSandboxLimits", object{"limits": object{"mode": "watch", "connections": 1000, "destinations": 300}})
	})
}

func destinationsOf(s *liveSandbox) string {
	lines := []string{}
	list, _ := s.do("ListSandboxDestinations", object{})["destinations"].([]any)
	for _, it := range list {
		one := it.(object)
		lines = append(lines, fmt.Sprint(one["to"], " ", one["port"], " ", one["allowed"]))
	}
	return strings.Join(lines, "\n") + "\n"
}
