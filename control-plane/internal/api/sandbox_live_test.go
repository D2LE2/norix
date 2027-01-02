package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// liveSandbox talks with a panel that has a real node (test/smoke/sandboxes.sh). The same tests run in each
// isolation: what a person can do must not depend on it (#395).
type liveSandbox struct {
	*testing.T
	url, token, tier, id string
	trace                string // the traceparent of its commands
}

type object = map[string]any

func (s *liveSandbox) must(err error) {
	s.Helper()
	if err != nil {
		s.Fatal(err)
	}
}

func (s *liveSandbox) request(method, path string, body io.Reader) *http.Response {
	s.Helper()
	request, err := http.NewRequestWithContext(s.Context(), method, s.url+path, body)
	s.must(err)
	request.Header.Set("Authorization", "Bearer "+s.token)
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	s.must(err)
	return response
}

// call returns the answer, or "code: message".
func (s *liveSandbox) call(method string, body object) (answer object, problem string) {
	s.Helper()
	if _, given := body["id"]; !given && method != "CreateSandbox" && method != "CreateSandboxBatch" && method != "CreateSandboxTrigger" && method != "CreateSandboxSession" && method != "ListSandboxes" {
		body["id"] = s.id
	}
	data, _ := json.Marshal(body)
	if !strings.Contains(method, "/") {
		method = "SandboxService/" + method
	}
	for range 40 {
		response := s.request("POST", "/api/v1."+method, bytes.NewReader(data))
		answer = nil
		s.must(json.NewDecoder(response.Body).Decode(&answer))
		response.Body.Close()
		if response.StatusCode == 200 {
			return answer, ""
		}
		problem = fmt.Sprint(answer["code"], ": ", answer["message"])
		if !strings.Contains(problem, "token rate limit") {
			break
		}
		time.Sleep(2 * time.Second) // These tests ask more than 120 times in a minute.
	}
	return answer, problem
}

func (s *liveSandbox) do(method string, body object) object {
	s.Helper()
	answer, problem := s.call(method, body)
	if problem != "" {
		s.Fatalf("%s: %s", method, problem)
	}
	return answer
}

type liveResult struct {
	stdout, stderr string
	size, code     int
	timedOut       bool
}

// exec runs a command with StreamExecSandbox, as the SDKs do.
func (s *liveSandbox) exec(more object, command ...string) (out liveResult) {
	s.Helper()
	body := object{"id": s.id, "command": command}
	maps.Copy(body, more)
	data, _ := json.Marshal(body)
	frame := append(binary.BigEndian.AppendUint32([]byte{0}, uint32(len(data))), data...)
	request, err := http.NewRequestWithContext(s.Context(), "POST", s.url+"/api/v1.SandboxService/StreamExecSandbox", bytes.NewReader(frame))
	s.must(err)
	request.Header.Set("Authorization", "Bearer "+s.token)
	request.Header.Set("Content-Type", "application/connect+json")
	if s.trace != "" {
		request.Header.Set("traceparent", s.trace)
	}
	response, err := http.DefaultClient.Do(request)
	s.must(err)
	defer response.Body.Close()
	for {
		var head [5]byte
		if _, err := io.ReadFull(response.Body, head[:]); err != nil {
			s.Fatalf("%v: the stream has no end: %v", command, err)
		}
		message := make([]byte, binary.BigEndian.Uint32(head[1:]))
		_, err := io.ReadFull(response.Body, message)
		s.must(err)
		var event struct {
			Stdout, Stderr []byte
			Exit           *struct {
				Code     int
				TimedOut bool
			}
			Error *struct{ Message string }
		}
		s.must(json.Unmarshal(message, &event))
		if head[0]&2 != 0 {
			if event.Error != nil {
				s.Fatalf("%v: %s", command, event.Error.Message)
			}
			return out
		}
		out.size += len(event.Stdout)
		if len(out.stdout) < 1<<16 {
			out.stdout += string(event.Stdout)
		}
		out.stderr += string(event.Stderr)
		if event.Exit != nil {
			out.code, out.timedOut = event.Exit.Code, event.Exit.TimedOut
		}
	}
}

func (s *liveSandbox) sh(script string) string {
	s.Helper()
	out := s.exec(nil, "sh", "-c", script)
	return strings.TrimSpace(out.stdout)
}

func (s *liveSandbox) file(method, path string, body io.Reader) (int, []byte) {
	s.Helper()
	response := s.request(method, "/api/sandboxes/"+s.id+"/files?path="+url.QueryEscape(path), body)
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	s.must(err)
	return response.StatusCode, data
}

var tierIsolation = map[string]string{"container": "allow-container", "gvisor": "require-gvisor", "microvm": "require-microvm"}

func (s *liveSandbox) create(more object) {
	s.Helper()
	body := object{"projectId": os.Getenv("NORIX_SANDBOX_PROJECT"), "name": fmt.Sprint("live-", time.Now().UnixNano()), "memoryMb": 256, "isolation": tierIsolation[s.tier]}
	maps.Copy(body, more)
	sandbox := s.do("CreateSandbox", body)["sandbox"].(object)
	s.id = sandbox["id"].(string)
	s.destroyAtTheEnd()
	if sandbox["state"] != "SANDBOX_STATE_RUNNING" || s.tier != "container" && sandbox["tier"] != s.tier {
		s.Fatalf("created: %v", sandbox)
	}
	s.tier = sandbox["tier"].(string)
}

func (s *liveSandbox) destroyAtTheEnd() { s.atTheEnd("DestroySandbox", s.id) }

// atTheEnd is for a method with only an id. The context of the test ended by then.
func (s *liveSandbox) atTheEnd(method, id string) { s.callAtTheEnd(method, object{"id": id}) }

func (s *liveSandbox) callAtTheEnd(method string, body object) {
	s.Cleanup(func() {
		data, _ := json.Marshal(body)
		request, _ := http.NewRequest("POST", s.url+"/api/v1.SandboxService/"+method, bytes.NewReader(data))
		request.Header.Set("Authorization", "Bearer "+s.token)
		request.Header.Set("Content-Type", "application/json")
		if response, err := http.DefaultClient.Do(request); err == nil {
			response.Body.Close()
		}
	})
}

// eachTier runs a test in every isolation of the node.
func eachTier(t *testing.T, test func(s *liveSandbox)) {
	base := os.Getenv("NORIX_SANDBOX_URL")
	if base == "" {
		t.Skip("NORIX_SANDBOX_URL required: run test/smoke/sandboxes.sh")
	}
	for tier := range strings.FieldsSeq(os.Getenv("NORIX_SANDBOX_TIERS")) {
		t.Run(tier, func(t *testing.T) {
			// "allow-container" gives the best one that there is: the weak one needs a node without the others.
			if tier == "container" && os.Getenv("NORIX_SANDBOX_TIERS") != "container" {
				t.Skip("this node has a better one, and Norix always takes the best one")
			}
			test(&liveSandbox{T: t, url: base, token: os.Getenv("NORIX_TOKEN"), tier: tier})
		})
	}
}

func TestLiveSandboxCommands(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		s.create(object{"env": object{"COLOR": "blue sky"}})
		out := s.exec(object{"env": object{"SIZE": "7\nlines"}, "cwd": "/tmp", "stdin": []byte("typed")}, "sh", "-c", `echo "$COLOR $SIZE $(pwd) $(cat)"; echo bad >&2; exit 5`)
		if out.stdout != "blue sky 7\nlines /tmp typed\n" || out.stderr != "bad\n" || out.code != 5 {
			t.Errorf("%+v", out)
		}
		// Names that would change a program of the server if it got them.
		if out := s.exec(object{"env": object{"DOCKER_HOST": "tcp://127.0.0.1:1", "PATH": "/bin:/usr/bin", "DOCKER_CONFIG": "/none"}}, "sh", "-c", "echo $DOCKER_HOST"); out.stdout != "tcp://127.0.0.1:1\n" {
			t.Errorf("a variable of the engine: %+v", out)
		}
		if out := s.exec(nil, "/no/such/program"); out.code != 126 && out.code != 127 {
			t.Errorf("a program that does not exist: %+v", out)
		}
		started := time.Now()
		out = s.exec(object{"timeoutSeconds": 2}, "sh", "-c", "sleep 1234 & echo first; sleep 1234")
		if !out.timedOut || out.code != 124 || out.stdout != "first\n" || time.Since(started) > 15*time.Second {
			t.Errorf("a limit of 2 seconds: %+v after %s", out, time.Since(started))
		}
		if left := s.sh("ps | grep -c 'sleep 123[4]'"); left != "0" {
			t.Errorf("%s programs are still running after the limit", left)
		}
		if out := s.exec(nil, "sh", "-c", "head -c 50000000 /dev/zero"); out.size != 50000000 {
			t.Errorf("50 MB of output are %d bytes", out.size)
		}
		old := s.do("ExecSandbox", object{"command": []string{"echo", "hello"}})
		if !strings.HasSuffix(old["output"].(string), "\nhello\n") || old["runtime"] != s.tier {
			t.Errorf("as 1.0.0: %v", old)
		}
	})
}

func TestLiveSandboxStopsWhenTheClientLeaves(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		s.create(nil)
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		data, _ := json.Marshal(object{"id": s.id, "command": []string{"sleep", "4321"}})
		request, _ := http.NewRequestWithContext(ctx, "POST", s.url+"/api/v1.SandboxService/StreamExecSandbox", bytes.NewReader(append(binary.BigEndian.AppendUint32([]byte{0}, uint32(len(data))), data...)))
		request.Header.Set("Authorization", "Bearer "+s.token)
		request.Header.Set("Content-Type", "application/connect+json")
		if response, err := http.DefaultClient.Do(request); err == nil {
			_, _ = io.Copy(io.Discard, response.Body)
			response.Body.Close()
		}
		for range 20 {
			if s.sh("ps | grep -c 'sleep 432[1]'") == "0" {
				return
			}
			time.Sleep(500 * time.Millisecond)
		}
		t.Error("the command is still running")
	})
}

// follow returns the output of a program in the background and its exit code, or -1 while it runs.
func (s *liveSandbox) follow(process string, more object) (output string, at string, code int) {
	s.Helper()
	body := object{"id": s.id, "processId": process}
	maps.Copy(body, more)
	data, _ := json.Marshal(body)
	request, _ := http.NewRequestWithContext(s.Context(), "POST", s.url+"/api/v1.SandboxService/FollowSandboxProcess",
		bytes.NewReader(append(binary.BigEndian.AppendUint32([]byte{0}, uint32(len(data))), data...)))
	request.Header.Set("Authorization", "Bearer "+s.token)
	request.Header.Set("Content-Type", "application/connect+json")
	response, err := http.DefaultClient.Do(request)
	s.must(err)
	defer response.Body.Close()
	code = -1
	for {
		var head [5]byte
		_, err := io.ReadFull(response.Body, head[:])
		s.must(err)
		message := make([]byte, binary.BigEndian.Uint32(head[1:]))
		_, err = io.ReadFull(response.Body, message)
		s.must(err)
		var event struct {
			At     string
			Output []byte
			Exit   *struct{ Code int }
			Error  *struct{ Message string }
		}
		s.must(json.Unmarshal(message, &event))
		if event.Error != nil {
			s.Fatalf("follow: %s", event.Error.Message)
		}
		if head[0]&2 != 0 {
			return output, at, code
		}
		output += string(event.Output)
		if event.At != "" {
			at = event.At
		}
		if event.Exit != nil {
			code = event.Exit.Code
		}
	}
}

func TestLiveSandboxProcesses(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		s.create(nil)
		start := func(script string) string {
			t.Helper()
			process := s.do("StartSandboxProcess", object{"command": []string{"sh", "-c", script}, "env": object{"COLOR": "blue"}, "cwd": "/tmp"})["process"].(object)
			if process["running"] != true || process["id"] == "" {
				t.Errorf("started: %v", process)
			}
			return process["id"].(string)
		}
		list := func() map[string]object {
			all := map[string]object{}
			processes, _ := s.do("ListSandboxProcesses", object{})["processes"].([]any)
			for _, it := range processes {
				all[it.(object)["id"].(string)] = it.(object)
			}
			return all
		}
		server := start(`trap 'echo bye; exit 3' TERM; echo "$COLOR in $(pwd)" >&2; while :; do sleep 0.1; done`)
		short := start("sleep 1; echo done; exit 7")
		if len(list()) != 2 {
			t.Errorf("processes: %v", list())
		}
		// Nobody was looking.
		for range 50 {
			if list()[short]["running"] != true {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if output, _, code := s.follow(short, nil); output != "done\n" || code != 7 {
			t.Errorf("a result: %q %d", output, code)
		}
		if output, _, code := s.follow(short, object{"from": 5}); output != "" || code != 7 {
			t.Errorf("again, from its end: %q %d", output, code)
		}
		if output, _, code := s.follow(server, object{"noWait": true}); output != "blue in /tmp\n" || code != -1 {
			t.Errorf("without waiting: %q %d", output, code)
		}
		s.do("SignalSandboxProcess", object{"processId": server})
		if output, _, code := s.follow(server, object{"from": 13}); !strings.Contains(output, "bye\n") || strings.Contains(output, "blue") || code != 3 {
			t.Errorf("after a signal: %q %d", output, code)
		}
		if got := s.sh("ps | grep -c '[s]leep 0.1'"); got != "0" {
			t.Errorf("%s programs of it are left", got)
		}
		// Only the last part stays, and it says where it starts.
		long := start("yes 1234567 | head -c 1000000; exec sleep 60")
		for range 50 {
			if fmt.Sprint(list()[long]["outputBytes"]) == "1000000" {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		output, at, _ := s.follow(long, object{"noWait": true})
		if from, _ := strconv.Atoi(at); from == 0 || from+len(output) != 1000000 {
			t.Errorf("a long output: %d bytes at %s", len(output), at)
		}
		s.do("SignalSandboxProcess", object{"processId": long, "signal": "KILL"})
		if _, _, code := s.follow(long, nil); code != 137 {
			t.Errorf("killed: %d", code)
		}
		for name, bad := range map[string]object{"signal": {"processId": long, "signal": "STOP"}, "process": {"processId": "none"}} {
			if _, problem := s.call("SignalSandboxProcess", bad); problem == "" {
				t.Errorf("a wrong %s works", name)
			}
		}
	})
}

func TestLiveSandboxFiles(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		s.create(nil)
		big := make([]byte, 40<<20)
		_, _ = rand.Read(big)
		name := "/root/new dir/a 'file'\nof two lines"
		if code, body := s.file("PUT", name, bytes.NewReader(big)); code != 204 {
			t.Fatalf("write: %d %s", code, body)
		}
		if code, back := s.file("GET", name, nil); code != 200 || sha256.Sum256(back) != sha256.Sum256(big) {
			t.Errorf("read: %d, %d bytes", code, len(back))
		}
		if code, body := s.file("PUT", "/root/new dir/-empty", nil); code != 204 {
			t.Errorf("an empty file: %d %s", code, body)
		}
		if code, body := s.file("GET", "/root/new dir/-empty", nil); code != 200 || len(body) != 0 {
			t.Errorf("an empty file: %d %s", code, body)
		}
		s.do("MakeSandboxDir", object{"path": "/root/new dir/.hidden/deep"})
		s.sh(`ln -s -- -empty '/root/new dir/link'; chmod 600 '/root/new dir/-empty'`)
		var names []string
		for _, item := range s.do("ListSandboxFiles", object{"path": "/root/new dir"})["files"].([]any) {
			file := item.(object)
			names = append(names, fmt.Sprintf("%s|%v|%v", strings.TrimPrefix(file["path"].(string), "/root/new dir/"), file["directory"], file["sizeBytes"]))
		}
		for _, want := range []string{"a 'file'\nof two lines|<nil>|41943040", ".hidden|true|", "-empty|<nil>|<nil>", "link|<nil>|"} {
			if !strings.Contains(strings.Join(names, "\x00")+"\x00", want) {
				t.Errorf("%q is not in %q", want, names)
			}
		}
		if len(names) != 4 {
			t.Errorf("files: %q", names)
		}
		if files := s.do("ListSandboxFiles", object{"path": "/root/new dir/.hidden/deep"})["files"]; files != nil {
			t.Errorf("an empty directory: %v", files)
		}
		if file := s.do("StatSandboxFile", object{"path": "/root/new dir/link"})["file"].(object); file["link"] != "-empty" {
			t.Errorf("link: %v", file)
		}
		if file := s.do("StatSandboxFile", object{"path": "/root/new dir/-empty"})["file"].(object); uint32(file["mode"].(float64))&0o777 != 0o600 {
			t.Errorf("mode: %v", file)
		}
		// What cannot be done says why, and changes nothing.
		for _, bad := range []struct {
			method, path, want string
		}{
			{"StatSandboxFile", "/no/such", "does not exist"},
			{"ListSandboxFiles", "/no/such", "does not exist"},
			{"DeleteSandboxFile", "/no/such", "does not exist"},
			{"DeleteSandboxFile", "/root/new dir", "not empty"},
			{"MakeSandboxDir", "relative", "must start with /"},
			{"MakeSandboxDir", "/etc/passwd/x", "/etc/passwd"},
		} {
			if _, problem := s.call(bad.method, object{"path": bad.path}); !strings.Contains(problem, bad.want) {
				t.Errorf("%s %s: %q", bad.method, bad.path, problem)
			}
		}
		if code, body := s.file("GET", "/root", nil); code != 409 || !strings.Contains(string(body), "it is a directory") {
			t.Errorf("a directory: %d %s", code, body)
		}
		if code, body := s.file("GET", "/nothing", nil); code != 409 || !strings.Contains(string(body), "does not exist") {
			t.Errorf("a file that does not exist: %d %s", code, body)
		}
		s.sh("ln -s /dev/zero '/root/new dir/endless'")
		if code, body := s.file("GET", "/root/new dir/endless", nil); code != 409 || !strings.Contains(string(body), "not a normal file") {
			t.Errorf("a file that never ends: %d %s", code, body)
		}
		response := s.request("PUT", "/api/sandboxes/"+s.id+"/files?new=1&path="+url.QueryEscape("/root/new dir/-empty"), strings.NewReader("x"))
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != 409 || !strings.Contains(string(body), "already exists") {
			t.Errorf("new=1 on a file: %d %s", response.StatusCode, body)
		}
		s.do("DeleteSandboxFile", object{"path": "/root/new dir", "recursive": true})
		if left := s.sh("ls -A /root"); left != "" {
			t.Errorf("left: %q", left)
		}

		// A file that does not arrive complete does not replace the one before.
		s.file("PUT", "/root/kept", strings.NewReader("before"))
		reader, writer := io.Pipe()
		ctx, cancel := context.WithCancel(t.Context())
		request, _ := http.NewRequestWithContext(ctx, "PUT", s.url+"/api/sandboxes/"+s.id+"/files?path=/root/kept", reader)
		request.Header.Set("Authorization", "Bearer "+s.token)
		go func() {
			_, _ = writer.Write(big[:1<<20])
			time.Sleep(time.Second)
			cancel()
			_ = writer.CloseWithError(io.ErrClosedPipe)
		}()
		if response, err := http.DefaultClient.Do(request); err == nil {
			t.Errorf("a cut write = %d", response.StatusCode)
		}
		got := ""
		for range 20 {
			if got = s.sh("ls -A /root; cat /root/kept"); got == "kept\nbefore" {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		if got != "kept\nbefore" {
			t.Errorf("after a cut write: %q", got)
		}
	})
}

// The panel removes the ones that it prepares, and their names are its own.
// A micro-VM that does nothing lets the processor of the server sleep (#834). With a command running it always did, so
// the two looks are two commands.
func TestLiveSandboxIdle(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		if s.tier != "microvm" {
			return
		}
		s.create(nil)
		const seconds = 10
		switches := func() int64 { return s.number("awk '/^ctxt/ {print $2}' /proc/stat") }
		before := switches()
		time.Sleep(seconds * time.Second)
		if each := (switches() - before) / seconds; each > 40 {
			t.Errorf("its programs changed %d times a second, and nobody asked for anything", each)
		} else {
			t.Logf("%d changes a second", each)
		}
	})
}

func TestLiveSandboxReservedName(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		if _, problem := s.call("CreateSandbox", object{"projectId": os.Getenv("NORIX_SANDBOX_PROJECT"), "name": "warm-cache"}); !strings.Contains(problem, "warm-") {
			t.Errorf("a reserved name: %q", problem)
		}
	})
}

func TestLiveSandboxStopAndStart(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		s.create(object{"ttlSeconds": 600})
		s.sh("echo kept > /root/file")
		if got := s.do("StopSandbox", object{})["sandbox"].(object)["state"]; got != "SANDBOX_STATE_STOPPED" {
			t.Fatalf("stopped: %v", got)
		}
		s.do("StopSandbox", object{}) // Twice is the same.
		if _, problem := s.call("ExecSandbox", object{"command": []string{"true"}}); !strings.Contains(problem, "is not running") {
			t.Errorf("a command in a stopped sandbox: %q", problem)
		}
		s.do("StartSandbox", object{})
		if got := s.sh("cat /root/file"); got != "kept" {
			t.Errorf("after a stop: %q", got)
		}
		before := s.do("GetSandbox", object{})["sandbox"].(object)["expiresAt"].(string)
		if after := s.do("ExtendSandbox", object{"ttlSeconds": 5000})["sandbox"].(object)["expiresAt"].(string); after <= before {
			t.Errorf("more time: %s, before %s", after, before)
		}
		// It ends by itself.
		s.do("ExtendSandbox", object{"ttlSeconds": 1})
		time.Sleep(1500 * time.Millisecond)
		if _, problem := s.call("ExecSandbox", object{"command": []string{"true"}}); !strings.Contains(problem, "is not running") {
			t.Errorf("a command after its time: %q", problem)
		}
	})
}

func TestLiveSandboxTerminal(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		s.create(object{"record": true, "secrets": object{"API_KEY": "the-secret-of-the-test"}})
		conn, _, err := websocket.Dial(t.Context(), s.url+"/api/sandboxes/"+s.id+"/terminal", &websocket.DialOptions{Subprotocols: []string{"norix-terminal", "bearer." + s.token}})
		s.must(err)
		defer conn.CloseNow()
		say := func(kind websocket.MessageType, text string) { s.must(conn.Write(t.Context(), kind, []byte(text))) }
		var seen string
		until := func(want string) {
			t.Helper()
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			for !strings.Contains(seen, want) {
				_, data, err := conn.Read(ctx)
				if err != nil {
					t.Fatalf("%v, without %q in %q", err, want, seen)
				}
				seen += string(data)
			}
		}
		say(websocket.MessageText, `{"columns":101,"rows":33}`)
		until("#")
		say(websocket.MessageBinary, "stty size; tty\n")
		until("33 101")
		until("/dev/pts/")
		say(websocket.MessageText, `{"columns":77,"rows":22}`)
		time.Sleep(300 * time.Millisecond)
		say(websocket.MessageBinary, "stty size\n")
		until("22 77")
		say(websocket.MessageBinary, "sleep 1111\n")
		time.Sleep(300 * time.Millisecond)
		say(websocket.MessageBinary, "\x03")
		say(websocket.MessageBinary, "echo a$((40+2)) $API_KEY\n")
		until("a42")
		say(websocket.MessageBinary, "exit 3\n")
		until(`{"exit":3}`)
		// What it showed is saved, with its sizes and without the secret (#489).
		for start := time.Now(); ; time.Sleep(300 * time.Millisecond) {
			list, _ := s.do("ListSandboxRecordings", object{"sandboxId": s.id})["recordings"].([]any)
			if len(list) == 1 && list[0].(object)["state"] == "done" {
				one := list[0].(object)
				data, _ := base64.StdEncoding.DecodeString(s.do("GetSandboxRecording", object{"id": one["id"]})["data"].(string))
				if file := string(data); one["terminal"] != true || !strings.Contains(file, `"width":101`) || !strings.Contains(file, `"r","77x22"`) || !strings.Contains(file, "a42 [hidden]") || strings.Contains(file, "the-secret") {
					t.Errorf("its recording: %v\n%s", one, file)
				}
				break
			}
			if time.Since(start) > 20*time.Second {
				t.Fatalf("its recording does not end: %v", list)
			}
		}
	})
}

// A terminal with a name stays when its connection is cut (#392).
func TestLiveSandboxTerminalAgain(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		s.create(nil)
		type terminal struct {
			*websocket.Conn
			seen string
		}
		open := func(first string) *terminal {
			t.Helper()
			conn, _, err := websocket.Dial(t.Context(), s.url+"/api/sandboxes/"+s.id+"/terminal", &websocket.DialOptions{Subprotocols: []string{"norix-terminal", "bearer." + s.token}})
			s.must(err)
			s.must(conn.Write(t.Context(), websocket.MessageText, []byte(first)))
			return &terminal{Conn: conn}
		}
		until := func(conn *terminal, want string) {
			t.Helper()
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			for !strings.Contains(conn.seen, want) {
				_, data, err := conn.Read(ctx)
				if err != nil {
					t.Fatalf("%v, without %q in %.2000q", err, want, conn.seen)
				}
				conn.seen += string(data)
			}
		}
		say := func(conn *terminal, text string) {
			t.Helper()
			s.must(conn.Write(t.Context(), websocket.MessageBinary, []byte(text)))
		}

		first := open(`{"columns":80,"rows":24,"session":"work"}`)
		until(first, `{"at":0,"session":"work"}`)
		until(first, "#")
		say(first, "x=still; (sleep 2; echo while-$((40+2))) & echo r$((1+1))\n")
		until(first, "r2")
		first.CloseNow()
		time.Sleep(3 * time.Second)

		// Somebody with nothing gets what it wrote, also while nobody was there.
		second := open(`{"columns":90,"rows":30,"session":"work"}`)
		defer second.CloseNow()
		until(second, "while-42")
		if !strings.Contains(second.seen, "r2") {
			t.Errorf("the beginning is missing: %q", second.seen)
		}
		say(second, "echo $x-here; stty size\n")
		until(second, "still-here")
		until(second, "30 90")

		// Who has a part gets the rest. The newest connection stays with it.
		third := open(`{"columns":90,"rows":30,"session":"work","seen":5}`)
		defer third.CloseNow()
		until(third, `{"at":5,"session":"work"}`)
		until(second, "opened in another place")
		until(third, "still-here")

		// More than it remembers: the note says where the rest begins.
		say(third, "seq 100000; echo e$((1+1))nd\n")
		until(third, "e2nd")
		third.CloseNow()
		last := open(`{"columns":90,"rows":30,"session":"work"}`)
		defer last.CloseNow()
		until(last, "e2nd")
		if strings.Contains(last.seen, `"at":0,`) || len(last.seen) > 140<<10 {
			t.Errorf("it remembers too much: %d %.100q", len(last.seen), last.seen)
		}

		// Another name is another terminal, and the end of the program ends its name.
		other := open(`{"columns":80,"rows":24,"session":"other","command":["sh","-c","echo [$x]; exit 5"]}`)
		defer other.CloseNow()
		until(other, "[]")
		until(other, `{"exit":5}`)
		say(last, "exit 3\n")
		until(last, `{"exit":3}`)
		gone := open(`{"columns":80,"rows":24,"session":"work","seen":9}`)
		defer gone.CloseNow()
		until(gone, "not there any more")
		wrong := open(`{"columns":80,"rows":24,"session":"a b"}`)
		defer wrong.CloseNow()
		until(wrong, "at most 64")

		for i := range 8 {
			one := open(fmt.Sprintf(`{"columns":80,"rows":24,"session":"n%d"}`, i))
			defer one.CloseNow()
			until(one, "#")
		}
		most := open(`{"columns":80,"rows":24,"session":"n8"}`)
		defer most.CloseNow()
		until(most, "too many terminals")
	})
}

func TestLiveSandboxNetwork(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		s.create(nil)
		get := func(address string) string {
			return s.sh("wget -T 4 -q -O - " + address + " 2>&1 | head -c 100000 | grep -ic html")
		}
		if got := get("http://example.com"); got != "0" {
			t.Error("a new sandbox reaches the internet")
		}
		if out := s.sh("nslookup example.com 2>&1"); !strings.Contains(out, "NXDOMAIN") {
			t.Errorf("a name that is not allowed: %s", out)
		}
		// The node and the panel, by the address of its own network.
		gateway := s.sh("ip route | sed -n 's/default via \\([0-9.]*\\).*/\\1/p'")
		if gateway == "" {
			t.Fatal("no gateway")
		}
		panel, _ := url.Parse(s.url)
		closed := []string{gateway + ":22", gateway + ":" + panel.Port(), "169.254.169.254:80", "1.1.1.1:443", "8.8.8.8:53"}
		connect := func(address string) bool {
			host, port, _ := strings.Cut(address, ":")
			return s.exec(nil, "sh", "-c", "nc -w 3 "+host+" "+port+" </dev/null").code == 0
		}
		for _, address := range closed {
			if connect(address) {
				t.Errorf("a new sandbox reaches %s", address)
			}
		}
		// The DNS of Docker, which is in each container also without resolv.conf.
		if out := s.sh("nslookup example.com 127.0.0.11 2>&1"); strings.Contains(out, "Name:") {
			t.Errorf("the DNS of Docker: %s", out)
		}
		// Another DNS is not a way out.
		if out := s.sh("nslookup example.com 1.1.1.1 2>&1"); strings.Contains(out, "Name:") {
			t.Errorf("another DNS: %s", out)
		}
		for _, bad := range []struct{ address, want string }{
			{"169.254.169.254:80", "cannot be opened"}, {"10.0.0.0/8:80", "private network"}, {"192.168.1.20", "private network"}, {"a b", "is not a name"},
		} {
			if _, problem := s.call("SetSandboxEgress", object{"egressMode": "restricted", "egressAllow": []string{bad.address}}); !strings.Contains(problem, bad.want) {
				t.Errorf("%s: %q", bad.address, problem)
			}
		}
	})
}

// The internet is test/smoke/sandbox_internet.py.
func TestLiveSandboxInternet(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		s.create(object{"egressAllow": []string{"allowed.test:80", "*.wild.test", "rebind.test", "192.168.177.20:11434"}})
		check := func(when string, open bool, addresses ...string) {
			t.Helper()
			for _, address := range addresses {
				out := s.exec(nil, "sh", "-c", "wget -T 3 -q -O - "+address)
				if got := out.stdout == "the internet\n"; got != open {
					t.Errorf("%s: %s = %v, %s", when, address, got, out.stderr)
				}
			}
		}
		check("allowed", true, "http://allowed.test", "http://a.wild.test", "http://a.wild.test:443", "http://192.168.177.20:11434")
		check("not allowed", false, "http://allowed.test:443", "http://other.test", "http://203.0.113.9",
			"http://192.168.177.20", "http://192.168.177.1", "http://rebind.test", "http://203.0.113.2:443")
		s.do("SetSandboxEgress", object{"egressMode": "open"})
		check("open", true, "http://other.test", "http://203.0.113.3")
		check("open", false, "http://192.168.177.20", "http://192.168.177.20:11434", "http://rebind.test", "http://203.0.113.1")
		s.do("SetSandboxEgress", object{"egressMode": "deny"})
		check("closed", false, "http://allowed.test", "http://203.0.113.2", "http://203.0.113.3")
	})
}

func TestLiveSandboxesDoNotSeeEachOther(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		s.create(object{"egressMode": "open"})
		s.sh("(while true; do echo hello | nc -l -p 9000; done) >/dev/null 2>&1 &")
		address := s.sh("hostname -i")
		other := &liveSandbox{T: t, url: s.url, token: s.token, tier: s.tier}
		other.create(object{"egressMode": "open"})
		if out := other.exec(nil, "sh", "-c", "nc -w 3 "+address+" 9000 </dev/null"); out.code == 0 || out.stdout != "" {
			t.Errorf("one sandbox reaches another: %+v", out)
		}
	})
}

func TestLiveSandboxSecrets(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		secret := "s3cret-" + base64.RawURLEncoding.EncodeToString([]byte(time.Now().String()))
		s.create(object{"secrets": object{"API_KEY": secret}})
		if got := s.sh("echo $API_KEY"); got != secret {
			t.Errorf("the program does not have its secret")
		}
		shown, _ := json.Marshal(s.do("GetSandbox", object{}))
		if strings.Contains(string(shown), secret) || !strings.Contains(string(shown), "API_KEY") {
			t.Errorf("the panel shows %s", shown)
		}
		if s.tier == "microvm" {
			unit := "norix-vm-" + s.id
			for _, command := range [][]string{{"systemctl", "show", unit}, {"journalctl", "-u", unit, "--no-pager"}} {
				said, err := exec.Command(command[0], command[1:]...).CombinedOutput()
				if err != nil || bytes.Contains(said, []byte(secret)) {
					t.Errorf("the secret is in %v (%v)", command, err)
				}
			}
			return
		}
		name := "norix-sbx-" + strings.ReplaceAll(s.id, "-", "")
		described, err := exec.Command("docker", "inspect", name).CombinedOutput()
		if err != nil || bytes.Contains(described, []byte(secret)) {
			t.Errorf("the secret is in the description of the container (%v)", err)
		}
		logs, _ := exec.Command("docker", "logs", name).CombinedOutput()
		if bytes.Contains(logs, []byte(secret)) {
			t.Error("the secret is in the logs of the container")
		}
	})
}

func TestLiveSandboxPorts(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		s.create(nil)
		s.file("PUT", "/www/index.html", strings.NewReader("from the sandbox"))
		s.sh("busybox-extras httpd -h /www -p 8080 2>/dev/null || (while true; do { printf 'HTTP/1.0 200 OK\\r\\nSet-Cookie: a=b; Domain=localhost\\r\\n\\r\\n'; cat /www/index.html; } | nc -l -p 8080; done) >/dev/null 2>&1 &")
		visit := func(port object, token string) (int, string, http.Header) {
			t.Helper()
			address, err := url.Parse(port["url"].(string))
			s.must(err)
			request, _ := http.NewRequest("GET", s.url+"/", nil)
			request.Host = address.Host
			if token != "" {
				request.Header.Set("X-Norix-Token", token)
			}
			response, err := http.DefaultClient.Do(request)
			s.must(err)
			defer response.Body.Close()
			body, _ := io.ReadAll(response.Body)
			return response.StatusCode, string(body), response.Header
		}
		port := s.do("ExposeSandboxPort", object{"port": 8080})["port"].(object)
		if code, body, _ := visit(port, ""); code != 401 {
			t.Errorf("without the token: %d %s", code, body)
		}
		code, body, header := 0, "", http.Header(nil)
		for range 10 {
			if code, body, header = visit(port, port["token"].(string)); code == 200 {
				break
			}
			time.Sleep(300 * time.Millisecond)
		}
		if code != 200 || body != "from the sandbox" || header.Get("Set-Cookie") != "a=b" {
			t.Errorf("with the token: %d %s %v", code, body, header)
		}
		port = s.do("ExposeSandboxPort", object{"port": 8080, "access": "private"})["port"].(object)
		if code, _, _ := visit(port, "x"); code != 401 {
			t.Errorf("private, for a stranger: %d", code)
		}
		time.Sleep(200 * time.Millisecond)
		if code, body, _ := visit(port, s.token); code != 200 {
			t.Errorf("private, for the owner: %d %s", code, body)
		}
		s.do("CloseSandboxPort", object{"port": 8080})
		if code, _, _ := visit(port, s.token); code != 404 {
			t.Errorf("a closed port: %d", code)
		}

		// A name of a person (#437), with the same access.
		name := fmt.Sprint("demo-", time.Now().UnixNano(), ".example.com")
		asked := func() int {
			response, err := http.Get(s.url + SandboxAskPath + "?domain=" + name)
			s.must(err)
			response.Body.Close()
			return response.StatusCode
		}
		if code := asked(); code != 404 {
			t.Errorf("a certificate for a name of nobody: %d", code)
		}
		named := s.do("ExposeSandboxPort", object{"port": 8080, "domain": name})["port"].(object)
		if !strings.HasSuffix(named["url"].(string), "://"+name) || asked() != 200 {
			t.Errorf("with a name: %v, and for a certificate %d", named, asked())
		}
		if code, _, _ := visit(named, ""); code != 401 {
			t.Errorf("a name without the token: %d", code)
		}
		time.Sleep(200 * time.Millisecond)
		if code, body, _ := visit(named, named["token"].(string)); code != 200 || body != "from the sandbox" {
			t.Errorf("a name with the token: %d %s", code, body)
		}
		for _, bad := range []string{"panel.example.test", "localhost", "a b.com", "x.sandbox.localhost:18337"} {
			if _, problem := s.call("ExposeSandboxPort", object{"port": 8081, "domain": bad}); !strings.Contains(problem, "invalid_argument") {
				t.Errorf("the name %q: %q", bad, problem)
			}
		}
		other := &liveSandbox{T: s.T, url: s.url, token: s.token, tier: s.tier}
		other.create(nil)
		if _, problem := other.call("ExposeSandboxPort", object{"port": 80, "domain": name}); !strings.Contains(problem, "another sandbox") {
			t.Errorf("the same name in two: %q", problem)
		}
		port = s.do("ExposeSandboxPort", object{"port": 9999, "access": "public"})["port"].(object)
		if code, body, _ := visit(port, ""); code != 502 || !strings.Contains(body, "nothing answers on port 9999") {
			t.Errorf("nobody listens: %d %s", code, body)
		}
		s.do("DestroySandbox", object{})
		if code, _, _ := visit(port, ""); code != 404 {
			t.Errorf("a destroyed sandbox: %d", code)
		}
		if code := asked(); code != 404 {
			t.Errorf("a certificate after its sandbox: %d", code)
		}
		if _, problem := other.call("ExposeSandboxPort", object{"port": 80, "domain": name}); problem != "" {
			t.Errorf("a name that is free: %q", problem)
		}
	})
}

// Who opened a port and closes it, or changes who can enter, also ends the visits that are there.
func TestLiveSandboxClosedPortEndsItsVisits(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		s.create(nil)
		s.sh("(while true; do { printf 'HTTP/1.0 200 OK\\r\\n\\r\\n'; while echo tick; do sleep 1; done; } | nc -l -p 8080; done) >/dev/null 2>&1 &")
		port := s.do("ExposeSandboxPort", object{"port": 8080})["port"].(object)
		address, err := url.Parse(port["url"].(string))
		s.must(err)
		ctx, cancel := context.WithTimeout(s.Context(), 25*time.Second)
		defer cancel()
		var response *http.Response
		for range 10 {
			request, _ := http.NewRequestWithContext(ctx, "GET", s.url+"/", nil)
			request.Host = address.Host
			// A page of another sandbox can leave its own cookie with this name for the whole domain.
			request.Header.Set("Cookie", "norix_token=of-another; norix_token="+port["token"].(string))
			response, err = http.DefaultClient.Do(request)
			s.must(err)
			defer response.Body.Close()
			if response.StatusCode != 502 {
				break
			}
			time.Sleep(300 * time.Millisecond)
		}
		if response.StatusCode != 200 {
			s.Fatalf("with two cookies: %d", response.StatusCode)
		}
		_, err = io.ReadFull(response.Body, make([]byte, 10))
		s.must(err)
		s.do("ExposeSandboxPort", object{"port": 8080}) // Another token.
		_, _ = io.Copy(io.Discard, response.Body)
		if ctx.Err() != nil {
			t.Error("the visit with the old token goes on")
		}
	})
}

func TestLiveSandboxOverItsDisk(t *testing.T) {
	for name, script := range map[string]string{
		"files": "for i in 1 2 3; do head -c 20000000 /dev/zero > /root/$i; done",
		// Docker keeps these two apart from the other files.
		"of Docker": "for i in hosts hostname; do head -c 20000000 /dev/zero > /etc/$i; done",
		// They are not in any folder, and they still take their place.
		"deleted and open": "(for i in 3 4 5; do eval \"exec $i>/root/$i\"; rm /root/$i; eval \"head -c 20000000 /dev/zero >&$i\"; done; exec sleep 60) >/dev/null 2>&1 &",
	} {
		t.Run(name, func(t *testing.T) { overItsDisk(t, script) })
	}
}

func overItsDisk(t *testing.T, script string) {
	eachTier(t, func(s *liveSandbox) {
		s.create(object{"diskMb": 32})
		s.sh(script)
		if s.tier == "microvm" {
			// Its disk has that size: the programs see that it is full, and the sandbox goes on.
			if got := s.sh("head -c 40000000 /dev/zero >/root/more 2>&1 || echo full"); !strings.Contains(got, "full") {
				t.Errorf("it writes more than its disk: %q", got)
			}
			return
		}
		for range 40 {
			sandbox := s.do("GetSandbox", object{})["sandbox"].(object)
			if sandbox["state"] == "SANDBOX_STATE_FAILED" {
				if sandbox["stateMessage"] != "it wrote more than its disk" {
					t.Errorf("%v", sandbox)
				}
				return
			}
			time.Sleep(time.Second)
		}
		t.Error("it is still running")
	})
}

func TestLiveSandboxIsolationIsNeverLower(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		if s.tier != "microvm" && !strings.Contains(os.Getenv("NORIX_SANDBOX_TIERS"), "microvm") {
			if _, problem := s.call("CreateSandbox", object{"projectId": os.Getenv("NORIX_SANDBOX_PROJECT"), "name": "vm", "isolation": "require-microvm"}); !strings.Contains(problem, "micro-VM") {
				t.Errorf("a micro-VM: %q", problem)
			}
		}
		if s.tier == "container" {
			if _, problem := s.call("CreateSandbox", object{"projectId": os.Getenv("NORIX_SANDBOX_PROJECT"), "name": "strict", "isolation": "require-gvisor"}); !strings.Contains(problem, "no node has gVisor") {
				t.Errorf("gVisor without gVisor: %q", problem)
			}
			return
		}
		s.create(nil)
		version := s.sh("cat /proc/version")
		if s.tier == "microvm" {
			own, err := os.ReadFile("/proc/version")
			s.must(err)
			if !strings.HasPrefix(version, "Linux version") || version == strings.TrimSpace(string(own)) {
				t.Errorf("the kernel of the sandbox is %q", version)
			}
		} else if !strings.Contains(strings.ToLower(version), "gvisor") {
			t.Errorf("the kernel of the sandbox is %q", version)
		}
	})
}

// An assistant of the panel does it through /mcp (#441).
func TestLiveSandboxAssistant(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		post := func(path, token string, body, into any) {
			t.Helper()
			data, _ := json.Marshal(body)
			request, _ := http.NewRequest("POST", s.url+path, bytes.NewReader(data))
			request.Header.Set("Authorization", "Bearer "+token)
			request.Header.Set("Content-Type", "application/json")
			response, err := http.DefaultClient.Do(request)
			s.must(err)
			defer response.Body.Close()
			s.must(json.NewDecoder(response.Body).Decode(into))
		}
		token := func(scope string) string {
			var made struct{ Plaintext string }
			post("/api/v1.AuthService/CreatePersonalAccessToken", s.token, object{"name": "robot " + scope, "scopes": []string{scope, "assistant"}}, &made)
			return made.Plaintext
		}
		worker, looks := token("*"), token("read")
		use := func(token, tool string, arguments object) (answer object, problem string) {
			t.Helper()
			var out struct {
				Result struct {
					Content []struct{ Text string }
					IsError bool
				}
			}
			post("/mcp", token, object{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": object{"name": tool, "arguments": arguments}}, &out)
			if len(out.Result.Content) != 1 {
				t.Fatalf("%s: %+v", tool, out)
			}
			if out.Result.IsError {
				return nil, out.Result.Content[0].Text
			}
			s.must(json.Unmarshal([]byte(out.Result.Content[0].Text), &answer))
			return answer, ""
		}
		if answer, problem := use(worker, "norix_sandbox_create", object{"name": "robot", "minutes": 5}); answer["state"] != "running" {
			t.Fatalf("create: %v %s", answer, problem)
		}
		defer use(worker, "norix_sandbox_delete", object{"sandbox": "robot"})
		use(worker, "norix_sandbox_write", object{"sandbox": "Robot", "path": "/root/a.sh", "content": "echo \"ñ $1\"; echo bad >&2; exit 4"})
		answer, problem := use(worker, "norix_sandbox_run", object{"sandbox": "robot", "command": "sh /root/a.sh ok"})
		if answer["output"] != "ñ ok\n" || answer["errors"] != "bad\n" || answer["exitCode"] != 4.0 {
			t.Errorf("run: %v %s", answer, problem)
		}
		if answer, _ := use(worker, "norix_sandbox_run", object{"sandbox": "robot", "command": "head -c 1000000 /dev/zero | tr '\\0' x"}); answer["cut"] != true || len(answer["output"].(string)) != maxAssistantOutput {
			t.Errorf("a long output: %v", answer["cut"])
		}
		if answer, problem := use(worker, "norix_sandbox_read", object{"sandbox": "robot", "path": "/root/a.sh"}); !strings.HasPrefix(fmt.Sprint(answer["content"]), "echo") {
			t.Errorf("read: %v %s", answer, problem)
		}
		for _, bad := range []struct {
			token, tool string
			arguments   object
			want        string
		}{
			{worker, "norix_sandbox_read", object{"sandbox": "robot", "path": "/none"}, "does not exist"},
			{worker, "norix_sandbox_run", object{"sandbox": "other", "command": "true"}, "there are 0 sandboxes"},
			{looks, "norix_sandbox_run", object{"sandbox": "robot", "command": "true"}, "can only look"},
		} {
			if _, problem := use(bad.token, bad.tool, bad.arguments); !strings.Contains(problem, bad.want) {
				t.Errorf("%s %v: %q", bad.tool, bad.arguments, problem)
			}
		}
		if answer, _ := use(looks, "norix_sandboxes", object{}); !strings.Contains(fmt.Sprint(answer), "robot") {
			t.Errorf("list: %v", answer)
		}
	})
}

// A coding agent, from the file that test/smoke/sandboxes.sh puts in NORIX_SANDBOX_AGENTS_DIR (#647).
func TestLiveSandboxAgent(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		if answer := fmt.Sprint(s.do("ListSandboxAgents", object{})); !strings.Contains(answer, "freehand") || !strings.Contains(answer, "ROBOT_KEY") {
			t.Fatalf("agents: %s", answer)
		}
		project := os.Getenv("NORIX_SANDBOX_PROJECT")
		if _, problem := s.call("CreateSandbox", object{"projectId": project, "name": "x", "agent": "robot"}); !strings.Contains(problem, "ROBOT_KEY") {
			t.Errorf("without a key: %q", problem)
		}
		if _, problem := s.call("CreateSandbox", object{"projectId": project, "name": "x", "agent": "robot", "secrets": object{"ROBOT_KEY": "k"}, "egressMode": "open"}); !strings.Contains(problem, "only reaches") {
			t.Errorf("with the whole internet: %q", problem)
		}
		key := "key-" + fmt.Sprint(time.Now().UnixNano())
		s.create(object{"agent": "robot", "secrets": object{"ROBOT_KEY": key}})
		terminal := func(until string) string {
			t.Helper()
			conn, _, err := websocket.Dial(t.Context(), s.url+"/api/sandboxes/"+s.id+"/terminal", &websocket.DialOptions{Subprotocols: []string{"norix-terminal", "bearer." + s.token}})
			s.must(err)
			defer conn.CloseNow()
			s.must(conn.Write(t.Context(), websocket.MessageText, []byte(`{"columns":80,"rows":24}`)))
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			seen := ""
			for !strings.Contains(seen, until) {
				_, data, err := conn.Read(ctx)
				if err != nil {
					t.Fatalf("%v in %q", err, seen)
				}
				seen += string(data)
			}
			return seen
		}
		// The internet of the test is there, so it installs; the first time something is missing.
		if seen := terminal("Open the terminal again"); !strings.Contains(seen, "Installing Robot 1") {
			t.Errorf("a failed installation: %q", seen)
		}
		sandbox := func() object { return s.do("GetSandbox", object{})["sandbox"].(object) }
		if sandbox()["agentPending"] != true {
			t.Error("it says that it is installed")
		}
		s.sh("touch /root/fixed")
		if seen := terminal(`{"exit":0}`); !strings.Contains(seen, "robot sees the model: the internet, and not the shop") || !strings.Contains(seen, "installed without the key") {
			t.Errorf("the first time: %q", seen)
		}
		if seen := terminal(`{"exit":0}`); strings.Contains(seen, "Installing") || !strings.Contains(seen, "and it remembers") {
			t.Errorf("the second time: %q", seen)
		}
		if now := sandbox(); now["agentPending"] == true || now["agent"] != "robot" || fmt.Sprint(now["egressAllow"]) != "[allowed.test:80]" || strings.Contains(fmt.Sprint(now), key) {
			t.Errorf("after the installation: %v", now)
		}

		// Who changes the network before the end of the installation keeps the change.
		s.create(object{"agent": "robot", "secrets": object{"ROBOT_KEY": key}})
		s.do("SetSandboxEgress", object{"egressAllow": []string{"other.test:80"}})
		s.sh("touch /root/fixed")
		terminal(`{"exit":0}`)
		if now := sandbox(); now["agentPending"] == true || fmt.Sprint(now["egressAllow"]) != "[other.test:80]" {
			t.Errorf("a change before the end: %v", now)
		}
	})
}
