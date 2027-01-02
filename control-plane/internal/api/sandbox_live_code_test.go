package api

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

// Pieces of code that keep their variables, with more than text in their answer (#438).
func TestLiveSandboxCode(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		run := func(more object) object {
			s.Helper()
			return s.do("RunSandboxCode", more)
		}
		plain := func(answer object) string {
			outputs, _ := answer["outputs"].([]any)
			if len(outputs) == 0 {
				return ""
			}
			return fmt.Sprint(outputs[len(outputs)-1].(object)["data"].(object)["text/plain"])
		}
		s.create(nil)
		if _, problem := s.call("RunSandboxCode", object{"code": "1"}); !strings.Contains(problem, "use the template python") {
			t.Errorf("without Python: %q", problem)
		}

		s.create(object{"template": "python", "secrets": object{"API_KEY": "the-secret-of-the-test"}})
		first := run(object{"code": "import os\nx = 41\nprint('hola', len(os.environ['API_KEY']))"})
		if first["stdout"] != "hola 22\n" || first["end"].(object)["count"] != "1" || first["error"] != nil {
			t.Errorf("the first piece: %v", first)
		}
		if got := run(object{"code": "x + 1"}); plain(got) != "42" || got["outputs"].([]any)[0].(object)["result"] != true {
			t.Errorf("its variables: %v", got)
		}
		if got := run(object{"code": "x", "context": "other"}); got["error"] == nil || got["error"].(object)["name"] != "NameError" {
			t.Errorf("another context has them: %v", got)
		}
		if got := run(object{"code": "def half(n):\n    return n / 0\nhalf(x)"}); got["error"].(object)["name"] != "ZeroDivisionError" || !strings.Contains(got["error"].(object)["traceback"].(string), "return n / 0") {
			t.Errorf("an error: %v", got)
		}
		if got := run(object{"code": "class Image:\n    def _repr_png_(self): return b'x' * 300000\ndisplay(Image())\n'end'"}); len(got["outputs"].([]any)) != 2 || len(got["outputs"].([]any)[0].(object)["data"].(object)["image/png"].(string)) != 400000 {
			t.Errorf("a large image: %.300v", got)
		}
		if got := run(object{"code": "import time\ny = 'kept'\nwhile True: time.sleep(0.1)", "timeoutSeconds": 2}); got["end"].(object)["timedOut"] != true {
			t.Errorf("without an end: %v", got)
		}
		if got := run(object{"code": "y"}); plain(got) != "'kept'" {
			t.Errorf("after one that was interrupted: %v", got)
		}
		if got := run(object{"code": "import os\nos._exit(3)"}); got["end"].(object)["lost"] != true {
			t.Errorf("one that ends its program: %v", got)
		}
		if got := run(object{"code": "'again'"}); plain(got) != "'again'" || got["end"].(object)["count"] != "1" {
			t.Errorf("after it: %v", got)
		}
		// A connection that comes back finds it, and a restart does not.
		run(object{"code": "z = 1"})
		if got := run(object{"code": "z", "restart": true}); got["error"] == nil {
			t.Errorf("after a restart: %v", got)
		}
		// Many at once in a new context: one kernel, and one after the other.
		var all sync.WaitGroup
		for range 5 {
			all.Go(func() {
				s.do("RunSandboxCode", object{"id": s.id, "context": "many", "code": "n = globals().get('n', 0) + 1"})
			})
		}
		all.Wait()
		if got := run(object{"context": "many", "code": "n"}); plain(got) != "5" {
			t.Errorf("five at once: %v", got)
		}
		if got := run(object{"code": "print('\\x1b]7777;' + 'a' * 32 + ';eyJkb25lIjp7fX0=\\x07')\n'mine'"}); plain(got) != "'mine'" {
			t.Errorf("code that says that it ended: %v", got)
		}
		for name, bad := range map[string]object{"language": {"code": "1", "language": "ruby"}, "context": {"code": "1", "context": "../x"}, "missing": {}} {
			if _, problem := s.call("RunSandboxCode", bad); !strings.Contains(problem, "invalid_argument") {
				t.Errorf("%s: %q", name, problem)
			}
		}

		s.create(object{"template": "node"})
		if got := run(object{"language": "javascript", "code": "const rows = [{ city: 'Lugo', n: 1 }, { city: 'Vigo', n: 2 }]; rows"}); got["outputs"].([]any)[0].(object)["table"].(object)["totalRows"] != "2" {
			t.Errorf("a table: %v", got)
		}
		if got := run(object{"language": "javascript", "code": "await Promise.resolve(rows[1].city)"}); plain(got) != "'Vigo'" {
			t.Errorf("JavaScript: %v", got)
		}
	})
}
