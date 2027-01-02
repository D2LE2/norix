package api

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// The ones of a session work together, and nobody else comes in (#488).
func TestLiveSandboxSessions(t *testing.T) {
	eachTier(t, func(s *liveSandbox) {
		made := s.do("CreateSandboxSession", object{"projectId": os.Getenv("NORIX_SANDBOX_PROJECT"), "name": fmt.Sprint("team-", time.Now().UnixNano()), "maxSandboxes": 3, "ttlSeconds": 600})["session"].(object)
		session := made["id"].(string)
		defer s.call("DeleteSandboxSession", object{"id": session})
		member := func(name string, more object) *liveSandbox {
			t.Helper()
			one := &liveSandbox{T: s.T, url: s.url, token: s.token, tier: s.tier}
			body := object{"name": name, "sessionId": session, "egressMode": "deny"}
			for key, value := range more {
				body[key] = value
			}
			one.create(body)
			return one
		}
		const serve = "(while true; do echo hello from $(cat /root/who) | nc -l -p 9000; done) >/dev/null 2>&1 &"
		asks := func(from *liveSandbox, to string) string {
			out := from.exec(nil, "sh", "-c", "nc -w 3 "+to+" 9000 </dev/null")
			return strings.TrimSpace(out.stdout)
		}
		stamp := fmt.Sprint(time.Now().UnixNano())
		db, web := member("DB "+stamp, nil), member("web-"+stamp, nil)
		for name, one := range map[string]*liveSandbox{"db": db, "web": web} {
			one.sh("echo " + name + " >/root/who; " + serve)
		}
		time.Sleep(300 * time.Millisecond)
		dbName, webName := "db-"+stamp+".session", "web-"+stamp+".session"
		if got := db.do("GetSandbox", object{})["sandbox"].(object); got["sessionAddress"] != dbName || got["sessionId"] != session {
			t.Errorf("its address: %v", got)
		}
		if a, b := asks(web, dbName), asks(db, webName); a != "hello from db" || b != "hello from web" {
			t.Errorf("between them: %q %q", a, b)
		}
		// Only a container can use raw sockets.
		if got := web.exec(nil, "ping", "-c", "1", "-W", "3", dbName); got.code != 0 && s.tier == "container" {
			t.Errorf("ping: %+v", got)
		}
		address := db.sh("hostname -i")

		// Nobody else, by the name or by the address. Not even one of another session with everything open.
		alone := &liveSandbox{T: s.T, url: s.url, token: s.token, tier: s.tier}
		alone.create(object{"egressMode": "open"})
		second := s.do("CreateSandboxSession", object{"projectId": os.Getenv("NORIX_SANDBOX_PROJECT"), "name": "other-" + stamp})["session"].(object)["id"].(string)
		defer s.call("DeleteSandboxSession", object{"id": second})
		stranger := member("stranger-"+stamp, object{"sessionId": second, "egressMode": "open"})
		for name, from := range map[string]*liveSandbox{"one without a session": alone, "one of another session": stranger} {
			if got := asks(from, address); got != "" {
				t.Errorf("%s comes in: %q", name, got)
			}
			if got := from.exec(nil, "nslookup", dbName); got.code == 0 {
				t.Errorf("%s knows the name: %q", name, got.stdout)
			}
		}
		// And their internet is still closed.
		if got := web.exec(nil, "sh", "-c", "wget -T 3 -q -O - http://allowed.test"); got.code == 0 {
			t.Error("with a session, the internet is open")
		}
		if got := web.exec(nil, "sh", "-c", "nc -w 3 "+stranger.sh("hostname -i")+" 9000 </dev/null"); got.stdout != "" {
			t.Errorf("out to another session: %q", got.stdout)
		}

		// The third one is the last one.
		third := member("third-"+stamp, nil)
		if _, problem := s.call("CreateSandbox", object{"projectId": os.Getenv("NORIX_SANDBOX_PROJECT"), "name": "fourth-" + stamp, "sessionId": session}); !strings.Contains(problem, "has 3 sandboxes") {
			t.Errorf("one more: %q", problem)
		}
		// One that stops goes out, and comes back.
		db.do("StopSandbox", object{})
		if got := asks(web, dbName); got != "" {
			t.Errorf("one that is stopped: %q", got)
		}
		db.do("StartSandbox", object{})
		db.sh(serve)
		time.Sleep(300 * time.Millisecond)
		if got := asks(third, dbName); got != "hello from db" {
			t.Errorf("after a start: %q", got)
		}

		// All of them end with it.
		s.do("DeleteSandboxSession", object{"id": session})
		for _, one := range []*liveSandbox{db, web, third} {
			if got := one.do("GetSandbox", object{})["sandbox"].(object)["state"]; got != "SANDBOX_STATE_DELETED" {
				t.Errorf("after the session: %v", got)
			}
		}
		if _, problem := s.call("CreateSandbox", object{"projectId": os.Getenv("NORIX_SANDBOX_PROJECT"), "name": "late-" + stamp, "sessionId": session}); !strings.Contains(problem, "it ended") {
			t.Errorf("in one that ended: %q", problem)
		}
	})
}
