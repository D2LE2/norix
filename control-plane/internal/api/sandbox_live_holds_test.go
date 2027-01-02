package api

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// What waits for a person goes on after a yes, and never without one (#490).
func TestLiveSandboxHolds(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		rules := func(holds object) {
			s.Helper()
			s.do("SetSandboxPolicy", object{"policy": object{"holds": holds}})
		}
		rules(object{"addresses": []string{"other.test:80", "*.wild.test"}, "credentials": []string{"allowed.test"}, "commands": []string{"danger *"}})
		defer rules(object{})
		s.create(object{"credentials": []object{{"host": "http://allowed.test", "header": "X-Key", "value": "the-real-key"}}})
		waits := func(what string) object {
			s.Helper()
			for range 40 {
				all, _ := s.do("ListSandboxHolds", object{"sandboxId": s.id, "waiting": true})["holds"].([]any)
				for _, it := range all {
					if hold := it.(object); hold["what"] == what {
						return hold
					}
				}
				time.Sleep(500 * time.Millisecond)
			}
			s.Fatalf("nobody asked for %s", what)
			return nil
		}
		answer := func(what string, yes bool) {
			s.Helper()
			s.do("AnswerSandboxHold", object{"id": waits(what)["id"], "approve": yes})
		}
		// In the background: the answer comes while it waits.
		run := func(command string) func() liveResult {
			done := make(chan liveResult, 1)
			other := *s
			go func() { done <- other.exec(nil, "sh", "-c", command) }()
			return func() liveResult {
				s.Helper()
				select {
				case out := <-done:
					return out
				case <-time.After(90 * time.Second):
					s.Fatalf("%q did not end", command)
					return liveResult{}
				}
			}
		}

		page := run("wget -T 80 -q -O - http://other.test")
		hold := waits("other.test")
		if hold["kind"] != "address" || hold["state"] != "pending" {
			t.Errorf("what it asks: %v", hold)
		}
		if out := s.exec(nil, "sh", "-c", "wget -T 3 -q -O - http://203.0.113.3"); out.code == 0 {
			t.Error("it passed while it waited")
		}
		answer("other.test", true)
		if out := page(); out.stdout != "the internet\n" {
			t.Errorf("the connection did not go on after the yes: %+v", out)
		}
		if out := s.exec(nil, "sh", "-c", "wget -T 3 -q -O - http://other.test:443"); out.code == 0 {
			t.Error("the yes opened another port")
		}
		// A no: it fails at once, now and the next time.
		page = run("wget -T 80 -q -O - http://alone.wild.test")
		answer("alone.wild.test", false)
		if out := page(); out.code == 0 {
			t.Errorf("it passed after a no: %+v", out)
		}

		call := run("wget -T 80 -q -O - --post-data=x http://allowed.test.norix:4180/v1/chat")
		if detail := waits("allowed.test")["detail"]; detail != "POST /v1/chat" {
			t.Errorf("what it does with the key: %v", detail)
		}
		answer("allowed.test", true)
		if out := call(); !strings.HasPrefix(out.stdout, "good") {
			t.Errorf("the key after the yes: %+v", out)
		}
		if got := s.sh("wget -T 5 -q -O - --post-data=x http://allowed.test.norix:4180/v1/chat"); !strings.HasPrefix(got, "good") {
			t.Errorf("the yes is good for an hour: %q", got)
		}

		command := run("echo danger zone")
		answer("sh -c echo danger zone", true)
		if out := command(); out.stdout != "danger zone\n" {
			t.Errorf("a command after the yes: %+v", out)
		}
		refused := make(chan string, 1)
		other := *s
		go func() {
			_, problem := other.call("ExecSandbox", object{"id": s.id, "command": []string{"danger", "again"}})
			refused <- problem
		}()
		answer("danger again", false)
		if got := <-refused; !strings.Contains(got, "APPROVAL_DENIED") {
			t.Errorf("a command after a no: %q", got)
		}
		if all := fmt.Sprint(s.do("ListSandboxHolds", object{"sandboxId": s.id})["holds"]); !strings.Contains(all, "denied") || !strings.Contains(all, "approved") {
			t.Errorf("what it asked: %s", all)
		}
	})
}
