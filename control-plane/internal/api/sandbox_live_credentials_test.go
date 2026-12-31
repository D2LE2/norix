package api

import (
	"strings"
	"testing"
	"time"
)

// A key that the node adds, and that is nowhere inside (#435, #436).
func TestLiveSandboxCredentials(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		s.create(object{"egressMode": "deny", "credentials": []object{{"host": "http://allowed.test", "header": "X-Key", "value": "the-real-key", "allow": []string{"POST /v1/*"}}}})
		ask := func(url, more string) string {
			return s.sh("wget -T 5 -q -O - " + more + " " + url + " 2>&1 | tail -n 1")
		}
		if got := ask("http://allowed.test.norix:4180/v1/chat", "--post-data=hello"); got != "good 5 bytes, for allowed.test:80" && got != "good 5 bytes, for allowed.test" {
			t.Errorf("a call with the key: %q", got)
		}
		// A key of its own does not change it.
		if got := ask("http://allowed.test.norix:4180/v1/chat", "--header='X-Key: mine' --post-data=x"); !strings.HasPrefix(got, "good 1") {
			t.Errorf("with another key: %q", got)
		}
		for name, url := range map[string]string{
			"another path":        "http://allowed.test.norix:4180/v2",
			"a path that goes up": "http://allowed.test.norix:4180/v1/../v2",
			"another API":         "http://other.test.norix:4180/v1/chat",
			"without the node":    "http://allowed.test/v1/chat",
			"the panel":           "http://127.0.0.1:18337/",
		} {
			if got := ask(url, "--post-data=x"); strings.HasPrefix(got, "good") || strings.HasPrefix(got, "bad") {
				t.Errorf("%s: %q", name, got)
			}
		}
		if got := s.sh("wget -T 5 -q -O - http://allowed.test.norix:4180/v1/x 2>&1 | grep -c 403"); got != "1" {
			t.Errorf("another method: %q", got)
		}
		// Nowhere: its variables, its programs, its files and what the panel says of it.
		if got := s.sh("(env; cat /proc/*/environ /proc/*/cmdline /etc/hosts /etc/resolv.conf /run/* /var/run/norix/*; grep -rl the-real /root /tmp /etc /var /opt /srv) 2>/dev/null | grep -c 'the-real[-]key'"); got != "0" {
			t.Errorf("the key is inside: %q", got)
		}
		said := s.do("GetSandbox", object{})["sandbox"].(object)["credentials"].([]any)[0].(object)
		if said["host"] != "http://allowed.test" || said["value"] != nil {
			t.Errorf("the panel says %v", said)
		}

		// Another sandbox cannot use it, and it changes while the sandbox runs.
		other := &liveSandbox{T: s.T, url: s.url, token: s.token, tier: s.tier}
		other.create(object{"egressMode": "open"})
		if got := other.sh("wget -T 5 -q -O - --header='Host: allowed.test.norix' --post-data=x http://$(sed -n 's/nameserver //p' /etc/resolv.conf | head -n 1):4180/v1/chat 2>&1 | tail -n 1"); strings.HasPrefix(got, "good") {
			t.Errorf("another sandbox used the key: %q", got)
		}
		s.do("SetSandboxCredentials", object{"credentials": []object{{"host": "http://allowed.test", "header": "X-Key"}}})
		if got := ask("http://allowed.test.norix:4180/v2", "--post-data=x"); !strings.HasPrefix(got, "good") {
			t.Errorf("without its rules: %q", got)
		}
		// The rest of the internet changes, and the key stays.
		s.do("SetSandboxEgress", object{"egressMode": "deny"})
		if got := ask("http://allowed.test.norix:4180/v2", "--post-data=x"); !strings.HasPrefix(got, "good") {
			t.Errorf("after the internet closed: %q", got)
		}
		s.do("StopSandbox", object{})
		s.do("StartSandbox", object{})
		if got := ask("http://allowed.test.norix:4180/v2", "--post-data=x"); !strings.HasPrefix(got, "good") {
			t.Errorf("after a stop: %q", got)
		}
		s.do("SetSandboxCredentials", object{"credentials": []object{}})
		if got := ask("http://allowed.test.norix:4180/v2", "--post-data=x"); strings.HasPrefix(got, "good") {
			t.Errorf("after it was taken away: %q", got)
		}
		for range 50 {
			if strings.Contains(destinationsOf(s), "allowed.test 80 true") {
				return
			}
			time.Sleep(time.Second)
		}
		t.Errorf("its calls are not in its destinations: %s", destinationsOf(s))
	})
}
