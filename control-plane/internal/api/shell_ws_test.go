package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/coder/websocket"
)

type shellFixture struct {
	*apiFixture
	server          string
	node, nodeToken string
}

func newShellFixture(t *testing.T) *shellFixture {
	f := &shellFixture{apiFixture: newAPIFixture(t)}
	t.Setenv("NORIX_WEB_SHELL", "1")
	t.Setenv("NORIX_NODE_HOST_SHELL", "1")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /shell/ws", ShellBrowserWSHandler(f.app, f.system))
	mux.HandleFunc("GET /agent/shell-ws", ShellAgentWSHandler(f.app, f.system))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	f.server = server.URL
	token, hash, err := auth.NewSessionToken()
	f.must(err)
	f.nodeToken = token
	f.must(f.system.QueryRow(f.ctx, `INSERT INTO nodes (organization_id, name, status, token_hash, last_seen_at)
		VALUES ($1::uuid, $2, 'online', $3, NOW()) RETURNING id::text`, f.org, "shell"+f.stamp, hash).Scan(&f.node))
	return f
}

// dial returns the connection, or the status of the refusal.
func (f *shellFixture) dial(path, token string) (*websocket.Conn, int) {
	f.t.Helper()
	options := &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + token}}}
	if strings.HasPrefix(path, "/shell/") { // as a browser
		options = &websocket.DialOptions{Subprotocols: []string{"norix-shell", "bearer." + token}}
	}
	conn, response, err := websocket.Dial(f.ctx, f.server+path, options)
	if err != nil {
		if response == nil {
			f.t.Fatal(err)
		}
		return nil, response.StatusCode
	}
	f.t.Cleanup(func() { _ = conn.CloseNow() })
	return conn, 0
}

func (f *shellFixture) open(token string) (id string) {
	f.t.Helper()
	status, body := f.call(token, "AgentService/OpenNodeShell", `{"nodeId":"`+f.node+`","mode":"host","cols":100,"rows":30}`)
	var opened struct{ SessionID string }
	_ = json.Unmarshal([]byte(body), &opened)
	if status != http.StatusOK || opened.SessionID == "" {
		f.t.Fatalf("open = %d %s", status, body)
	}
	return opened.SessionID
}

func (f *shellFixture) send(conn *websocket.Conn, frame shellFrame) {
	f.t.Helper()
	data, _ := json.Marshal(frame)
	f.must(conn.Write(f.ctx, websocket.MessageText, data))
}

func (f *shellFixture) read(conn *websocket.Conn) (frame shellFrame) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(f.ctx, 5*time.Second)
	defer cancel()
	_, data, err := conn.Read(ctx)
	f.must(err)
	f.must(json.Unmarshal(data, &frame))
	return frame
}

// #698: two terminals of one node at the same time, each one with what belongs to it.
func TestShellRelaysTwoSessions(t *testing.T) {
	f := newShellFixture(t)
	_, owner := f.login(f.org, "owner")
	_, admin := f.login(f.org, "admin")
	agent, _ := f.dial("/agent/shell-ws", f.nodeToken)

	pages, ids := map[string]*websocket.Conn{}, []string{}
	for _, token := range []string{owner, admin} {
		id := f.open(token)
		pages[id], _ = f.dial("/shell/ws?session_id="+id, token)
		ids = append(ids, id)
		if start := f.read(agent); start.Type != "session" || start.SessionID != id || start.Cols != 100 || start.Rows != 30 {
			t.Fatalf("start = %+v", start)
		}
	}
	// A page cannot write in the session of another one.
	f.send(pages[ids[0]], shellFrame{Type: "stdin", SessionID: ids[1], Data: "Zmlyc3Q="})
	if got := f.read(agent); got.SessionID != ids[0] || got.Data != "Zmlyc3Q=" {
		t.Fatalf("input = %+v", got)
	}
	f.send(pages[ids[1]], shellFrame{Type: "resize", Cols: 60, Rows: 20})
	if got := f.read(agent); got.SessionID != ids[1] || got.Type != "resize" || got.Cols != 60 || got.Rows != 20 {
		t.Fatalf("resize = %+v", got)
	}
	// More frames than the queue has, while the page does not read: nothing is lost.
	const many = 300
	go func() {
		for range many {
			data, _ := json.Marshal(shellFrame{Type: "stdout", SessionID: ids[0], Data: strings.Repeat("eA==", 1000)})
			_ = agent.Write(f.ctx, websocket.MessageText, data)
		}
		data, _ := json.Marshal(shellFrame{Type: "exit", SessionID: ids[0], Message: "exit 3"})
		_ = agent.Write(f.ctx, websocket.MessageText, data)
	}()
	time.Sleep(200 * time.Millisecond)
	for i := range many {
		if got := f.read(pages[ids[0]]); got.Type != "stdout" {
			t.Fatalf("frame %d = %+v", i, got)
		}
	}
	if got := f.read(pages[ids[0]]); got.Type != "exit" || got.Message != "exit 3" {
		t.Fatalf("end = %+v", got)
	}
	if got := f.read(agent); got.Type != "close" || got.SessionID != ids[0] {
		t.Fatalf("after the exit = %+v", got)
	}
	// Closing the page closes the shell in the node.
	_ = pages[ids[1]].CloseNow()
	if got := f.read(agent); got.Type != "close" || got.SessionID != ids[1] {
		t.Fatalf("after closing the page = %+v", got)
	}
}

// #698: the panel used to close the connection of an agent without sessions after 2 seconds.
func TestShellKeepsAnIdleAgent(t *testing.T) {
	f := newShellFixture(t)
	_, owner := f.login(f.org, "owner")
	agent, _ := f.dial("/agent/shell-ws", f.nodeToken)
	time.Sleep(5 * time.Second)
	id := f.open(owner)
	page, _ := f.dial("/shell/ws?session_id="+id, owner)
	if got := f.read(agent); got.SessionID != id {
		t.Fatalf("start = %+v", got)
	}
	_ = agent.CloseNow()
	if got := f.read(page); got.Type != "error" || got.Message != "agent_gone" {
		t.Fatalf("the agent left = %+v", got)
	}
}

func TestShellWithoutAgent(t *testing.T) {
	f := newShellFixture(t)
	shellAgentWait = 100 * time.Millisecond
	t.Cleanup(func() { shellAgentWait = 15 * time.Second })
	_, owner := f.login(f.org, "owner")
	page, _ := f.dial("/shell/ws?session_id="+f.open(owner), owner)
	if got := f.read(page); got.Type != "error" || got.Message != "no_agent" {
		t.Fatalf("no agent = %+v", got)
	}
}

func TestShellRefusals(t *testing.T) {
	f := newShellFixture(t)
	_, owner := f.login(f.org, "owner")
	_, admin := f.login(f.org, "admin")
	_, member := f.login(f.org, "member")
	_, stranger := f.login(f.newOrg("second"), "owner")
	path := "/shell/ws?session_id=" + f.open(owner)
	for name, c := range map[string]struct {
		token string
		want  int
	}{
		"nobody":               {"", http.StatusUnauthorized},
		"a node":               {f.nodeToken, http.StatusUnauthorized},
		"a member":             {member, http.StatusForbidden},
		"another person":       {admin, http.StatusNotFound},
		"another organization": {stranger, http.StatusNotFound},
	} {
		if _, status := f.dial(path, c.token); status != c.want {
			t.Errorf("%s = %d, want %d", name, status, c.want)
		}
	}
	if _, status := f.dial(path, owner); status != 0 {
		t.Fatalf("owner = %d", status)
	}
	if _, status := f.dial(path, owner); status != http.StatusConflict {
		t.Errorf("second page = %d", status)
	}
	if _, status := f.dial("/agent/shell-ws", owner); status != http.StatusUnauthorized {
		t.Errorf("a person as an agent = %d", status)
	}
	for name, token := range map[string]string{"member": member, "another organization": stranger} {
		if status, _ := f.call(token, "AgentService/OpenNodeShell", `{"nodeId":"`+f.node+`","mode":"host"}`); status == http.StatusOK {
			t.Errorf("%s opens a session", name)
		}
	}
	t.Setenv("NORIX_WEB_SHELL", "0")
	if _, status := f.dial("/agent/shell-ws", f.nodeToken); status != http.StatusPreconditionFailed {
		t.Errorf("off = %d", status)
	}
}
