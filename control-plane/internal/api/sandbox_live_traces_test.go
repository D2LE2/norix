package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type liveSpan struct {
	TraceID, SpanID, ParentSpanID, Name string
	Status                              struct{ Message string }
	Attributes                          []struct {
		Key   string
		Value map[string]any
	}
	resource string
}

func (s liveSpan) get(key string) string {
	for _, one := range s.Attributes {
		for _, value := range one.Value {
			if one.Key == key {
				return fmt.Sprint(value)
			}
		}
	}
	return ""
}

// What a sandbox did, in the trace of who ran it, and without the command, the key or the words of the model (#489).
func TestLiveSandboxTraces(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		var lock sync.Mutex
		var spans []liveSpan
		var all strings.Builder
		outside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				ResourceSpans []struct {
					Resource   json.RawMessage
					ScopeSpans []struct{ Spans []liveSpan }
				}
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.URL.Path != "/v1/traces" {
				t.Errorf("%s: %v", r.URL.Path, err)
			}
			lock.Lock()
			defer lock.Unlock()
			for _, resource := range body.ResourceSpans {
				for _, scope := range resource.ScopeSpans {
					for _, span := range scope.Spans {
						span.resource = string(resource.Resource)
						spans = append(spans, span)
						fmt.Fprintf(&all, "%+v\n", span)
					}
				}
			}
			_, _ = w.Write([]byte("{}"))
		}))
		t.Cleanup(outside.Close)
		find := func(what string, is func(liveSpan) bool) (found liveSpan) {
			t.Helper()
			for start := time.Now(); time.Since(start) < 30*time.Second; time.Sleep(200 * time.Millisecond) {
				lock.Lock()
				for _, span := range spans {
					if is(span) {
						found = span
					}
				}
				lock.Unlock()
				if found.Name != "" {
					return found
				}
			}
			lock.Lock()
			defer lock.Unlock()
			t.Fatalf("no span of %s in:\n%s", what, all.String())
			return found
		}
		drain := s.do("MetricsService/SaveLogDrain", object{"address": outside.URL, "drain": object{"name": "traces", "kind": "otlp", "sandboxTraces": true, "enabled": true}})
		defer s.call("MetricsService/DeleteLogDrain", object{"id": drain["drain"].(object)["id"]})
		made := s.do("ConnectSandboxModel", object{"provider": "compatible", "address": "http://192.168.177.20:11434/v1", "key": "the-model-key", "name": "traces " + s.tier})
		model := made["model"].(object)["id"].(string)
		defer s.call("DisconnectSandboxModel", object{"id": model})
		s.create(object{"egressMode": "deny", "modelId": model})

		const trace, parent = "0af7651916cd43dd8448eb211c80319c", "b7ad6b7169203331"
		s.trace = "00-" + trace + "-" + parent + "-01"
		// The node hears about the destination in its next heartbeat.
		for start := time.Now(); ; time.Sleep(time.Second) {
			s.sh("true")
			lock.Lock()
			some := len(spans)
			lock.Unlock()
			if some > 0 {
				break
			}
			if time.Since(start) > time.Minute {
				t.Fatal("nothing arrives")
			}
		}
		got := s.exec(nil, "sh", "-c", `echo $TRACEPARENT; wget -T 20 -q -O - --post-data='{"model":"small","messages":"a-private-question"}' $OPENAI_BASE_URL/chat/completions; wget -T 5 -q -O - http://blocked.wild.test/; exit 3`)
		s.trace = ""
		if got.code != 3 {
			t.Fatalf("the command: %+v", got)
		}
		command := find("the command", func(span liveSpan) bool { return span.Name == "sandbox.exec" && span.get("process.exit.code") == "3" })
		if command.TraceID != trace || command.ParentSpanID != parent || command.Status.Message == "" || command.get("process.executable.name") != "sh" ||
			!strings.Contains(command.resource, s.id) || !strings.Contains(got.stdout, "00-"+trace+"-"+command.SpanID+"-01") {
			t.Errorf("the command: %+v\n%s", command, got.stdout)
		}
		chat := find("the model", func(span liveSpan) bool { return span.Name == "chat small" })
		if chat.TraceID != trace || chat.ParentSpanID != command.SpanID || chat.get("gen_ai.usage.input_tokens") == "" || chat.get("gen_ai.usage.output_tokens") != "20" || chat.get("gen_ai.request.model") != "small" {
			t.Errorf("the model: %+v", chat)
		}
		egress := find("the blocked place", func(span liveSpan) bool { return span.get("server.address") == "blocked.wild.test" })
		if egress.Name != "egress.request" || egress.TraceID != trace || egress.get("norix.egress.allowed") != "false" {
			t.Errorf("the blocked place: %+v", egress)
		}
		// Without one, the trace is the one of the sandbox, always the same.
		s.sh("exit 0")
		own := find("the sandbox", func(span liveSpan) bool { return span.Name == "sandbox.exec" && span.TraceID != trace })
		if own.ParentSpanID == "" {
			t.Errorf("its own trace: %+v", own)
		}
		lock.Lock()
		defer lock.Unlock()
		for _, private := range []string{"the-model-key", "a-private-question", "wget", "hello"} {
			if strings.Contains(all.String(), private) {
				t.Errorf("%q is in the traces", private)
			}
		}
	})
}
