package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// The kits of Norix with their real programs (#439, #440, #493): test/smoke/sandbox-kits.sh prepares their images.
func TestLiveSandboxKits(t *testing.T) {
	kits := strings.Fields(os.Getenv("NORIX_SMOKE_KITS"))
	if len(kits) == 0 {
		t.Skip("NORIX_SMOKE_KITS required: run test/smoke/sandbox-kits.sh")
	}
	eachTier(t, func(s *liveSandbox) {
		project := os.Getenv("NORIX_SANDBOX_PROJECT")
		prepared := func(kit string) (name string) {
			s.Helper()
			name = kit + "-" + s.tier
			made := s.do("BuildSandboxTemplate", object{"id": "", "projectId": project, "name": name, "kit": kit, "isolation": tierIsolation[s.tier]})["template"].(object)
			for end := time.Now().Add(5 * time.Minute); made["state"] == "building"; time.Sleep(300 * time.Millisecond) {
				if time.Now().After(end) {
					s.Fatalf("%s: it takes too long", kit)
				}
				made = s.do("GetSandboxTemplate", object{"id": made["id"]})["template"].(object)
			}
			if made["state"] != "ready" {
				s.Fatalf("%s: %v", kit, made)
			}
			s.callAtTheEnd("DeleteSandboxTemplate", object{"projectId": project, "name": name})
			return name
		}
		// request is one of a program from the outside.
		request := func(method, path, token, body string, header map[string]string) *http.Response {
			s.Helper()
			request, err := http.NewRequestWithContext(s.Context(), method, s.url+path, strings.NewReader(body))
			s.must(err)
			if token != "" {
				request.Header.Set("Authorization", "Bearer "+token)
			}
			for name, value := range header {
				request.Header.Set(name, value)
			}
			response, err := http.DefaultClient.Do(request)
			s.must(err)
			s.Cleanup(func() { response.Body.Close() })
			return response
		}
		open := func() (path, token string) {
			s.Helper()
			answer := s.do("OpenSandboxKit", object{})
			return answer["path"].(string), answer["token"].(string)
		}
		screen := func(answer object) []byte {
			s.Helper()
			png, err := base64.StdEncoding.DecodeString(fmt.Sprint(answer["png"]))
			if err != nil || answer["width"] != 1280.0 || answer["height"] != 800.0 || len(png) < 1000 {
				s.Errorf("the screen: %v x %v, %d bytes, %v", answer["width"], answer["height"], len(png), err)
			}
			return png
		}
		until := func(what, script string) {
			s.Helper()
			for range 60 {
				if s.exec(nil, "sh", "-c", script).code == 0 {
					return
				}
				time.Sleep(500 * time.Millisecond)
			}
			if folder := os.Getenv("NORIX_SMOKE_SHOTS"); folder != "" {
				png, _ := base64.StdEncoding.DecodeString(fmt.Sprint(s.do("GetSandboxScreen", object{})["png"]))
				_ = os.WriteFile(folder+"/failed-"+s.tier+".png", png, 0o644)
			}
			s.Errorf("%s: it does not happen. %s", what, s.sh("cat /root/server.log /root/typed 2>/dev/null | tail -5"))
		}

		if slices.Contains(kits, "browser") {
			s.create(object{"template": prepared("browser"), "memoryMb": 1024})
			s.file("PUT", "/root/site/index.html", strings.NewReader(`<title>Shop</title><input id=who autofocus><button onclick="document.title='Hello '+who.value">Greet</button>`))
			s.sh("cd /root/site && (python3 -m http.server 8081 >/root/server.log 2>&1 &)")
			s.file("PUT", "/root/visit.py", strings.NewReader(`
from playwright.sync_api import sync_playwright
with sync_playwright() as p:
    browser = p.chromium.connect_over_cdp("http://127.0.0.1:9222")
    page = browser.contexts[0].new_page()
    page.goto("http://127.0.0.1:8081/")
    page.fill("#who", "Ada")
    page.click("button")
    print(page.title(), len(page.screenshot()) > 1000)
    try:
        page.goto("http://blocked.example.com/", timeout=20000)
        print("it reached a site that nobody allowed")
    except Exception:
        print("blocked")
    page.close()
`))
			if got := s.exec(nil, "python3", "/root/visit.py"); got.stdout != "Hello Ada True\nblocked\n" {
				s.Errorf("Playwright inside: %+v", got)
			}
			path, token := open()
			if got := s.do("GetSandbox", object{})["sandbox"].(object); got["kit"] != "browser" || got["kitOpen"] != true || got["ports"] != nil {
				s.Errorf("what the sandbox says: %v %v %v", got["kit"], got["kitOpen"], got["ports"])
			}
			var version struct{ WebSocketDebuggerURL string }
			answer := request("GET", path+"/json/version/", token, "", nil)
			s.must(json.NewDecoder(answer.Body).Decode(&version))
			if !strings.HasPrefix(version.WebSocketDebuggerURL, strings.Replace(s.url, "http", "ws", 1)+path+"/devtools/browser/") {
				s.Fatalf("the address of the browser: %q", version.WebSocketDebuggerURL)
			}
			conn, _, err := websocket.Dial(s.Context(), version.WebSocketDebuggerURL, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + token}}})
			s.must(err)
			s.must(conn.Write(s.Context(), websocket.MessageText, []byte(`{"id":1,"method":"Browser.getVersion"}`)))
			if _, said, err := conn.Read(s.Context()); err != nil || !strings.Contains(string(said), "Chrome/") {
				s.Errorf("the browser from the outside: %s %v", said, err)
			}
			for what, status := range map[string]int{
				"no token":    request("GET", path+"/json/version", "", "", nil).StatusCode,
				"another one": request("GET", path+"/json/version", token+"x", "", nil).StatusCode,
			} {
				if status != 401 {
					s.Errorf("%s: %d", what, status)
				}
			}
			if status := request("GET", path+"/json/version", token, "", map[string]string{"Origin": s.url}).StatusCode; status != 403 {
				s.Errorf("from a page: %d", status)
			}
			if status := request("GET", path+"/anything", token, "", nil).StatusCode; status != 404 {
				s.Errorf("another address: %d", status)
			}
			s.do("CloseSandboxKit", object{})
			if status := request("GET", path+"/json/version", token, "", nil).StatusCode; status != 401 {
				s.Errorf("closed: %d", status)
			}
			if _, _, err := conn.Read(s.Context()); err == nil {
				s.Error("the connection goes on after it was closed")
			}
			if !slices.Contains(kits, "no-screen") {
				screen(s.do("GetSandboxScreen", object{}))
				answer := s.do("SendSandboxInput", object{"screen": true, "actions": []object{
					{"kind": "key", "text": "ctrl+l"}, {"kind": "type", "text": "http://127.0.0.1:8081/?from=keyboard"}, {"kind": "key", "text": "Return"}, {"kind": "wait", "milliseconds": 500},
				}})
				screen(answer["screen"].(object))
				until("a page that somebody typed", "grep -q from=keyboard /root/server.log")
				if _, problem := s.call("SendSandboxInput", object{"actions": []object{{"kind": "key", "text": "a; reboot"}}}); !strings.Contains(problem, "the action 1: a key is written like") {
					s.Errorf("a wrong key: %q", problem)
				}
				s.do("StopSandbox", object{})
				s.do("StartSandbox", object{})
				back, problem := s.call("GetSandboxScreen", object{}) // The windows come back alone.
				if problem != "" {
					s.Fatalf("the screen after a stop: %s\n%s", problem, s.sh("ls -la /tmp /tmp/.X11-unix; cat /proc/[0-9]*/comm | sort | uniq -c"))
				}
				screen(back)
			}
		}

		if slices.Contains(kits, "desktop") {
			s.create(object{"template": prepared("desktop"), "memoryMb": 1536, "env": object{"LANG": "C.UTF-8"}})
			before := screen(s.do("GetSandboxScreen", object{}))
			times := []time.Duration{}
			for range 11 {
				start := time.Now()
				s.do("GetSandboxScreen", object{})
				times = append(times, time.Since(start))
			}
			slices.Sort(times)
			s.Logf("how long a screen takes (#496): %d ms, and %d ms the slowest of 11", times[5].Milliseconds(), times[10].Milliseconds())
			if times[5] > 3*time.Second {
				s.Errorf("the screen is too slow: %s", times[5])
			}
			s.sh("(xterm -geometry 80x20+100+100 >/dev/null 2>&1 &)")
			until("the terminal opens", "xdotool search --onlyvisible --class xterm")
			after := screen(s.do("SendSandboxInput", object{"screen": true, "actions": []object{
				{"kind": "click", "x": 300, "y": 250}, {"kind": "type", "text": "echo \"it's $((40 + 2)) ñ\" >/root/typed"}, {"kind": "key", "text": "Return"},
			}})["screen"].(object))
			if bytes.Equal(before, after) {
				s.Error("the screen did not change")
			}
			until("what somebody typed", `[ "$(cat /root/typed)" = "it's 42 ñ" ]`)
			start := time.Now()
			for range 5 {
				screen(s.do("GetSandboxScreen", object{}))
			}
			t.Logf("%s: a screen in %d ms", s.tier, time.Since(start).Milliseconds()/5)
			if _, problem := s.call("OpenSandboxKit", object{}); !strings.Contains(problem, "has no service") {
				s.Errorf("the service of a desktop: %q", problem)
			}
		}

		// A client of MCP, as the specification says.
		type client struct {
			path, token, session string
		}
		ask := func(c *client, body string) string {
			s.Helper()
			header := map[string]string{"Content-Type": "application/json", "Accept": "application/json, text/event-stream"}
			if c.session != "" {
				header["Mcp-Session-Id"], header["Mcp-Protocol-Version"] = c.session, "2025-06-18"
			}
			answer := request("POST", c.path, c.token, body, header)
			if session := answer.Header.Get("Mcp-Session-Id"); session != "" {
				c.session = session
			}
			data, err := io.ReadAll(answer.Body)
			s.must(err)
			if answer.StatusCode/100 != 2 || answer.Header.Get("X-Content-Type-Options") != "nosniff" {
				s.Errorf("MCP answered %d: %s", answer.StatusCode, data)
			}
			return string(data)
		}
		connect := func() *client {
			s.Helper()
			c := &client{}
			c.path, c.token = open()
			ask(c, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"smoke","version":"1"}}}`)
			ask(c, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
			return c
		}
		if slices.Contains(kits, "mcp-files") {
			s.create(object{"template": prepared("mcp-files"), "memoryMb": 512})
			c := connect()
			if got := ask(c, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`); !strings.Contains(got, `"write_file"`) {
				s.Errorf("its tools: %.300s", got)
			}
			if got := ask(c, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"write_file","arguments":{"path":"/root/files/a.txt","content":"hola"}}}`); !strings.Contains(got, "Successfully") {
				s.Errorf("a tool: %.300s", got)
			}
			if got := s.sh("cat /root/files/a.txt"); got != "hola" {
				s.Errorf("the file: %q", got)
			}
			refused := request("POST", c.path, "", "{}", nil)
			if refused.StatusCode != 401 || refused.Header.Get("WWW-Authenticate") == "" {
				s.Errorf("without a token: %d", refused.StatusCode)
			}
			if _, problem := s.call("GetSandboxScreen", object{}); !strings.Contains(problem, "has no screen") {
				s.Errorf("the screen of a server of tools: %q", problem)
			}
			first := c.token
			again := connect()
			if status := request("POST", c.path, first, "{}", nil).StatusCode; status != 401 || again.token == first {
				s.Errorf("the token of before: %d", status)
			}
		}
		if slices.Contains(kits, "mcp-fetch") {
			s.create(object{"template": prepared("mcp-fetch"), "memoryMb": 512})
			if got := ask(connect(), `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"fetch","arguments":{"url":"https://blocked.example.com/"}}}`); !strings.Contains(got, `"isError":true`) {
				s.Errorf("a site that nobody allowed: %.300s", got)
			}
		}
		s.create(nil)
		if _, problem := s.call("OpenSandboxKit", object{}); !strings.Contains(problem, "has no browser") {
			s.Errorf("one without a kit: %q", problem)
		}
	})
}
