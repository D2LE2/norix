package api

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// What the commands wrote can be seen again, and its secrets cannot (#489).
func TestLiveSandboxRecordings(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		recordings := func() (all []object) {
			s.Helper()
			list, _ := s.do("ListSandboxRecordings", object{"sandboxId": s.id})["recordings"].([]any)
			for _, one := range list {
				all = append(all, one.(object))
			}
			return all
		}
		s.create(nil)
		s.sh("echo nobody records this")
		if all := recordings(); len(all) != 0 {
			t.Fatalf("a recording that nobody asked for: %v", all)
		}

		s.create(object{"record": true, "secrets": object{"API_KEY": "the-secret-of-the-test"}, "env": object{"DB_PASSWORD": "another-hidden-one", "COLOR": "blue-and-green"}})
		if s.do("GetSandbox", object{})["sandbox"].(object)["record"] != true {
			t.Error("its page does not say that it is recorded")
		}
		got := s.exec(nil, "sh", "-c", `echo "first $API_KEY"; printf 'the-secret-'; sleep 1; echo "of-the-test $COLOR"; printf '%s' "$API_KEY" | base64; echo "$DB_PASSWORD" >&2; exit 3 # the-secret-of-the-test`)
		if got.code != 3 || !strings.Contains(got.stdout, "first the-secret-of-the-test") {
			t.Fatalf("the command itself changed: %+v", got)
		}
		var one object
		for start := time.Now(); one == nil || one["state"] != "done"; time.Sleep(300 * time.Millisecond) {
			if time.Since(start) > 30*time.Second {
				t.Fatalf("the recording does not end: %v", recordings())
			}
			if all := recordings(); len(all) > 0 {
				one = all[0]
			}
		}
		if one["exitCode"] != 3.0 || one["cut"] != nil || !strings.Contains(one["command"].(string), "sleep 1") {
			t.Errorf("the recording: %v", one)
		}
		answer := s.do("GetSandboxRecording", object{"id": one["id"]})
		file, err := base64.StdEncoding.DecodeString(answer["data"].(string))
		s.must(err)
		lines := strings.Split(strings.TrimSpace(string(file)), "\n")
		var head struct{ Version, Width, Height int }
		if json.Unmarshal([]byte(lines[0]), &head) != nil || head.Version != 2 || head.Width == 0 {
			t.Errorf("its first line: %s", lines[0])
		}
		shown, last := "", 0.0
		for _, line := range lines[1:] {
			var event []any
			if json.Unmarshal([]byte(line), &event) != nil || len(event) != 3 || event[1] != "o" || event[0].(float64) < last {
				t.Fatalf("an event: %s", line)
			}
			last = event[0].(float64)
			shown += event[2].(string)
		}
		// The two outputs of a command have no order between them.
		if !strings.Contains(shown, "first [hidden]\r\n") || !strings.Contains(shown, "blue-and-green") || strings.Count(shown, "[hidden]") < 4 || last < 1 {
			t.Errorf("what it shows: %q", shown)
		}
		// This half is in the command as it is, and alone it is not a secret.
		half := strings.NewReplacer(`"of-the-test $`, "", `\"of-the-test $`, "")
		all := half.Replace(string(file)) + half.Replace(one["command"].(string))
		for _, secret := range []string{"the-secret-of", "of-the-test", "another-hidden-one", base64.StdEncoding.EncodeToString([]byte("the-secret-of-the-test"))} {
			if strings.Contains(all, secret) {
				t.Errorf("%q is in the recording:\n%s", secret, all)
			}
		}
		// What Norix itself runs inside is not there.
		if code, body := s.file("PUT", "/tmp/a.txt", strings.NewReader("x")); code >= 300 {
			t.Fatalf("%d %s", code, body)
		}
		if all := recordings(); len(all) != 1 {
			t.Errorf("more recordings: %v", all)
		}
		s.do("DeleteSandboxRecording", object{"id": one["id"]})
		if all := recordings(); len(all) != 0 {
			t.Errorf("it stays: %v", all)
		}
	})
}
