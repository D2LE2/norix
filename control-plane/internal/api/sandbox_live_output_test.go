package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// What the commands write goes outside of Norix (#481), and what Norix itself runs inside does not.
func TestLiveSandboxOutputOutside(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		var lock sync.Mutex
		var lines []map[string]string
		outside := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			lock.Lock()
			defer lock.Unlock()
			for line := range bytes.Lines(body) {
				var one map[string]string
				if err := json.Unmarshal(line, &one); err != nil {
					t.Errorf("%s: %v", line, err)
				}
				lines = append(lines, one)
			}
		}))
		t.Cleanup(outside.Close)
		arrived := func(message string) (found map[string]string) {
			lock.Lock()
			defer lock.Unlock()
			for _, line := range lines {
				if line["message"] == message {
					found = line
				}
			}
			return found
		}
		ask := func(method string, body object) (answer struct{ Drain struct{ ID string } }) {
			t.Helper()
			data, _ := json.Marshal(body)
			response := s.request("POST", "/api/v1.MetricsService/"+method, bytes.NewReader(data))
			defer response.Body.Close()
			text, _ := io.ReadAll(response.Body)
			if response.StatusCode != 200 || json.Unmarshal(text, &answer) != nil {
				t.Fatalf("%s: %s", method, text)
			}
			return answer
		}
		drain := ask("SaveLogDrain", object{"address": outside.URL, "drain": object{"name": "sandboxes", "kind": "http", "sandboxes": true, "enabled": true}}).Drain.ID

		s.create(nil)
		// The node hears about the destination in its next heartbeat.
		for start := time.Now(); arrived("ready") == nil; time.Sleep(time.Second) {
			if time.Since(start) > time.Minute {
				t.Fatal("nothing arrives")
			}
			s.sh("echo ready")
		}
		if code, body := s.file("PUT", "/tmp/private.txt", strings.NewReader("only in a file\n")); code >= 300 {
			t.Fatalf("%d %s", code, body)
		}
		if _, body := s.file("GET", "/tmp/private.txt", nil); string(body) != "only in a file\n" {
			t.Fatalf("the file has %q", body)
		}
		s.do("StartSandboxProcess", object{"command": []string{"sh", "-c", "echo from the background"}})
		s.exec(nil, "sh", "-c", "echo one; echo bad >&2; printf 'without an end'")
		for _, want := range []struct{ message, stream string }{{"one", "stdout"}, {"bad", "stderr"}, {"without an end", "stdout"}, {"from the background", "stdout"}} {
			var line map[string]string
			for start := time.Now(); line == nil && time.Since(start) < 30*time.Second; time.Sleep(200 * time.Millisecond) {
				line = arrived(want.message)
			}
			if line["stream"] != want.stream || line["sandbox_id"] != s.id || line["sandbox"] == "" || line["project"] != "smoke" || line["node"] != "one" {
				t.Errorf("%s: %v", want.message, line)
			}
		}
		if line := arrived("only in a file"); line != nil {
			t.Errorf("a file that a person read went outside: %v", line)
		}
		ask("DeleteLogDrain", object{"id": drain})
	})
}
