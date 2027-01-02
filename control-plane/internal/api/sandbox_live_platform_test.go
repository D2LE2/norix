package api

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// The whole way of an assistant in production (#478), each part with the others: its model has a budget, it makes a
// mistake and goes back to a checkpoint, a person accepts what matters, and its trace has all of it.
func TestLiveAgentPlatform(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		var lock sync.Mutex
		var traces strings.Builder
		outside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			lock.Lock()
			defer lock.Unlock()
			traces.Write(body)
			_, _ = w.Write([]byte("{}"))
		}))
		t.Cleanup(outside.Close)
		drain := s.do("MetricsService/SaveLogDrain", object{"address": outside.URL, "drain": object{"name": "platform", "kind": "otlp", "sandboxTraces": true, "enabled": true}})
		defer s.call("MetricsService/DeleteLogDrain", object{"id": drain["drain"].(object)["id"]})
		model := s.do("ConnectSandboxModel", object{"provider": "compatible", "address": "http://192.168.177.20:11434/v1", "key": "the-model-key", "name": "platform " + s.tier, "dailyTokens": 100})["model"].(object)["id"].(string)
		defer s.call("DisconnectSandboxModel", object{"id": model})
		s.do("SetSandboxPolicy", object{"policy": object{"holds": object{"commands": []string{"deploy now"}, "addresses": []string{"other.test:80"}}}})
		defer s.call("SetSandboxPolicy", object{"policy": object{"holds": object{}}})
		s.create(object{"modelId": model, "record": true})
		has := func(what string) bool {
			lock.Lock()
			defer lock.Unlock()
			return strings.Contains(traces.String(), what)
		}
		wait := func(what string, good func() bool) {
			s.Helper()
			for start := time.Now(); !good(); time.Sleep(500 * time.Millisecond) {
				if time.Since(start) > time.Minute {
					s.Fatalf("%s: it does not happen", what)
				}
			}
		}
		// The node hears about the destination in its next heartbeat.
		wait("the traces arrive", func() bool { s.sh("true"); return has(`"sandbox.exec"`) })

		ask := `wget -T 20 -q -O - --post-data='{"model":"small"}' $OPENAI_BASE_URL/chat/completions 2>&1`
		s.sh("mkdir -p /root/app && echo good > /root/app/main")
		point := s.do("CreateSandboxCheckpoint", object{"label": "before the model"})["checkpoint"].(object)["id"]
		if got := s.sh(ask + " && echo broken > /root/app/main"); !strings.Contains(got, "hello") {
			s.Fatalf("its model: %q", got)
		}
		s.do("RestoreSandboxCheckpoint", object{"checkpointId": point})
		if got := s.sh("cat /root/app/main"); got != "good" {
			s.Errorf("after going back: %q", got)
		}
		wait("the budget ends", func() bool { return strings.Contains(s.sh(ask), "429") })

		// What waits for a person: a new place, and a command that matters.
		accept := func(what string) {
			s.Helper()
			var hold object
			wait("the question of "+what, func() bool {
				all, _ := s.do("ListSandboxHolds", object{"sandboxId": s.id, "waiting": true})["holds"].([]any)
				if len(all) == 1 {
					hold = all[0].(object)
				}
				return hold != nil
			})
			if hold["what"] != what {
				s.Errorf("it asks for %v, and not for %s", hold["what"], what)
			}
			if got := s.sh("cat /root/live"); got != "good" {
				s.Errorf("%s did not wait for the yes: %q", what, got)
			}
			s.do("AnswerSandboxHold", object{"id": hold["id"], "approve": true})
		}
		s.sh(`cp /root/app/main /root/live; printf '#!/bin/sh\necho live > /root/live\n' > /usr/local/bin/deploy; chmod +x /usr/local/bin/deploy`)
		other := *s
		run := func(command ...string) chan liveResult {
			done := make(chan liveResult, 1)
			go func() { done <- other.exec(nil, command...) }()
			return done
		}
		page := run("wget", "-T", "80", "-q", "-O", "-", "http://other.test")
		accept("other.test")
		if out := <-page; out.stdout != "the internet\n" {
			s.Errorf("the place after the yes: %+v", out)
		}
		deployed := run("deploy", "now")
		accept("deploy now")
		if out := <-deployed; out.code != 0 || s.sh("cat /root/live") != "live" {
			s.Errorf("the command after the yes: %+v", out)
		}

		for _, span := range []string{`"chat small"`, `"sandbox.checkpoint"`, `"sandbox.approval"`, `"gen_ai.usage.output_tokens"`} {
			wait(span, func() bool { return has(span) })
		}
		if has("the-model-key") {
			s.Error("the key is in the traces")
		}
		wait("the recordings", func() bool {
			all, _ := s.do("ListSandboxRecordings", object{"sandboxId": s.id})["recordings"].([]any)
			return len(all) > 3 && strings.Contains(fmt.Sprint(all), "deploy now")
		})
	})
}
