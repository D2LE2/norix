package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/D2LE2/norix/control-plane/internal/shellhub"
	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var shellWSLog = slog.Default().With("component", "shell-ws")

type shellFrame struct {
	Type      string `json:"type"`
	Data      string `json:"data,omitempty"`
	Cols      uint16 `json:"cols,omitempty"`
	Rows      uint16 `json:"rows,omitempty"`
	Message   string `json:"message,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	Mode      string `json:"mode,omitempty"`
	Workload  string `json:"workload_id,omitempty"`
	Shell     string `json:"shell,omitempty"`
}

func bearerFromRequest(r *http.Request) string {
	authz := r.Header.Get("Authorization")
	if strings.HasPrefix(authz, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(authz, "Bearer "))
	}
	// A page can only choose the address and the protocols. An address ends in the logs of the proxies.
	for _, protocol := range strings.Split(r.Header.Get("Sec-WebSocket-Protocol"), ",") {
		if token, ok := strings.CutPrefix(strings.TrimSpace(protocol), "bearer."); ok {
			return token
		}
	}
	return ""
}

func originPatterns() []string {
	return []string{"http://127.0.0.1:*", "http://localhost:*", "https://*"}
}

const (
	shellMaxFrame = 1 << 20 // a long text that is pasted
	shellPing     = 30 * time.Second
)

// shellAgentWait is what a page waits for the node before it says that it does not answer.
var shellAgentWait = 15 * time.Second

// shellPerson returns who can use a terminal with this token: an owner or an admin.
func shellPerson(ctx context.Context, systemPool *pgxpool.Pool, token string) (auth.SessionIdentity, int, error) {
	hash := auth.HashSessionToken(token)
	identity, err := findActiveSession(ctx, systemPool, hash)
	if err != nil {
		if identity, err = db.FindIdentityByPATHash(ctx, systemPool, hash); err != nil {
			if !errors.Is(err, pgx.ErrNoRows) {
				return identity, http.StatusServiceUnavailable, errors.New("could not check the session, try again")
			}
			return identity, http.StatusUnauthorized, errors.New("session is invalid or expired")
		}
	}
	if identity.ReadOnly {
		return identity, http.StatusForbidden, errReadOnlyToken
	}
	if identity.Role != "owner" && identity.Role != "admin" {
		return identity, http.StatusForbidden, errors.New("owner or admin role required")
	}
	return identity, 0, nil
}

// keepShell sends a ping every 30 seconds, so a dead connection is noticed, and checks again that its
// credential works. It cancels the connection when one of them fails.
func keepShell(ctx context.Context, cancel context.CancelFunc, conn *websocket.Conn, allowed func() bool) {
	defer cancel()
	tick := time.NewTicker(shellPing)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if !allowed() {
			return
		}
		pingCtx, done := context.WithTimeout(ctx, shellPing)
		err := conn.Ping(pingCtx)
		done()
		if err != nil {
			return
		}
	}
}

func writeShell(ctx context.Context, conn *websocket.Conn, frame []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return conn.Write(ctx, websocket.MessageText, frame)
}

// ShellBrowserWSHandler upgrades a browser session to a shell WebSocket (#196).
func ShellBrowserWSHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !shellhub.Enabled() {
			http.Error(w, "web shell disabled", http.StatusPreconditionFailed)
			return
		}
		token := bearerFromRequest(r)
		if token == "" {
			http.Error(w, "Bearer token required", http.StatusUnauthorized)
			return
		}
		identity, status, err := shellPerson(r.Context(), systemPool, token)
		if err != nil {
			http.Error(w, err.Error(), status)
			return
		}

		sessionID := strings.TrimSpace(r.URL.Query().Get("session_id"))
		if sessionID == "" {
			http.Error(w, "session_id required", http.StatusBadRequest)
			return
		}
		sess, ok := shellhub.Default.Get(sessionID)
		if !ok || sess.OrganizationID != identity.OrganizationID || sess.UserID != identity.UserID {
			http.Error(w, "session not found", http.StatusNotFound)
			return
		}
		if !shellhub.Default.Attach(sess) {
			http.Error(w, "this session is already open in another page", http.StatusConflict)
			return
		}
		defer shellhub.Default.Close(sess.ID)

		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
			OriginPatterns: originPatterns(),
			Subprotocols:   []string{"norix-shell"},
		})
		if err != nil {
			shellWSLog.Warn("browser ws accept failed", "error", err)
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "")

		conn.SetReadLimit(shellMaxFrame)
		audit := func(action string) {
			_ = db.RecordAudit(context.WithoutCancel(r.Context()), appPool, identity.OrganizationID, action, "node", sess.NodeID, db.AuditActor{
				UserID: identity.UserID,
				Email:  identity.Email,
			}, map[string]string{"session_id": sessionID, "client_ip": clientAddress(r.RemoteAddr, r.Header.Values("X-Forwarded-For"), trustedProxies())})
		}
		audit("shell.attach")
		defer audit("shell.close")

		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		go keepShell(ctx, cancel, conn, func() bool {
			_, status, _ := shellPerson(ctx, systemPool, token)
			return status == 0 || status == http.StatusServiceUnavailable
		})
		go readBrowser(ctx, cancel, conn, sess)
		writeBrowser(ctx, conn, sess)
	}
}

func readBrowser(ctx context.Context, cancel context.CancelFunc, conn *websocket.Conn, sess *shellhub.Session) {
	defer cancel()
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		sess.Touch()
		var frame shellFrame
		if json.Unmarshal(data, &frame) != nil {
			continue
		}
		switch frame.Type {
		case "resize":
			sess.SetSize(frame.Cols, frame.Rows)
		case "stdin":
		case "close":
			return
		default:
			continue
		}
		// Its own session, whatever the page says: another one can belong to another person.
		frame.SessionID = sess.ID
		data, _ = json.Marshal(frame)
		if !sess.SendToAgent(data) {
			return
		}
	}
}

// writeBrowser returns when the page or the session ends.
func writeBrowser(ctx context.Context, conn *websocket.Conn, sess *shellhub.Session) {
	noAgent := time.After(shellAgentWait)
	for {
		select {
		case <-ctx.Done():
			return
		case <-noAgent:
			if !sess.HasAgent() {
				_ = writeShell(ctx, conn, []byte(`{"type":"error","message":"no_agent"}`))
				return
			}
		case frame := <-sess.BrowserCh():
			if writeShell(ctx, conn, frame) != nil {
				return
			}
		case <-sess.Closed():
			// What was sent before the end, such as the exit code.
			for {
				select {
				case frame := <-sess.BrowserCh():
					if writeShell(ctx, conn, frame) != nil {
						return
					}
				default:
					return
				}
			}
		}
	}
}

// ShellAgentWSHandler lets the agent claim and drive shell sessions for its node (#196).
func ShellAgentWSHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !shellhub.Enabled() {
			http.Error(w, "web shell disabled", http.StatusPreconditionFailed)
			return
		}
		token := bearerFromRequest(r)
		if token == "" {
			http.Error(w, "Bearer token required", http.StatusUnauthorized)
			return
		}
		node, err := agentNode(r.Context(), systemPool, auth.HashSessionToken(token))
		if err != nil {
			status := http.StatusServiceUnavailable
			if connect.CodeOf(err) == connect.CodeUnauthenticated {
				status = http.StatusUnauthorized
			}
			http.Error(w, err.Error(), status)
			return
		}

		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
			InsecureSkipVerify: true,
		})
		if err != nil {
			shellWSLog.Warn("agent ws accept failed", "error", err)
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "")

		conn.SetReadLimit(shellMaxFrame)

		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		go keepShell(ctx, cancel, conn, func() bool {
			_, err := agentNode(ctx, systemPool, auth.HashSessionToken(token))
			return connect.CodeOf(err) != connect.CodeUnauthenticated
		})
		go func() {
			for sess := shellhub.Default.Claim(ctx, node.ID); sess != nil; sess = shellhub.Default.Claim(ctx, node.ID) {
				go writeAgent(ctx, conn, sess)
			}
		}()

		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var frame shellFrame
			if json.Unmarshal(data, &frame) != nil {
				continue
			}
			sess, ok := shellhub.Default.Get(frame.SessionID)
			if !ok || sess.NodeID != node.ID {
				continue
			}
			switch frame.Type {
			case "stdout", "ready":
				sess.Touch()
				sess.SendToBrowser(data)
			case "error", "exit":
				sess.SendToBrowser(data)
				shellhub.Default.Close(sess.ID)
			}
		}
	}
}

// writeAgent starts the session in the agent, and returns when the session or the connection ends.
func writeAgent(ctx context.Context, conn *websocket.Conn, sess *shellhub.Session) {
	defer shellhub.Default.Close(sess.ID)
	mode, workload, shell, cols, rows := sess.Snapshot()
	start, _ := json.Marshal(shellFrame{
		Type: "session", SessionID: sess.ID, Mode: mode, Workload: workload, Shell: shell, Cols: cols, Rows: rows,
	})
	if writeShell(ctx, conn, start) != nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			sess.SendToBrowser([]byte(`{"type":"error","message":"agent_gone"}`))
			return
		case <-sess.Closed():
			end, _ := json.Marshal(shellFrame{Type: "close", SessionID: sess.ID})
			_ = writeShell(ctx, conn, end)
			return
		case frame := <-sess.AgentCh():
			if writeShell(ctx, conn, frame) != nil {
				return
			}
		}
	}
}
