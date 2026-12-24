package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/D2LE2/norix/control-plane/internal/shellhub"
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
	if t := strings.TrimSpace(r.URL.Query().Get("access_token")); t != "" {
		return t
	}
	return ""
}

func clientIP(r *http.Request) string {
	ip := r.RemoteAddr
	if host, _, err := net.SplitHostPort(ip); err == nil {
		ip = host
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[0])
	}
	return ip
}

func originPatterns() []string {
	return []string{"http://127.0.0.1:*", "http://localhost:*", "https://*"}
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
		hash := auth.HashSessionToken(token)
		identity, err := findActiveSession(r.Context(), systemPool, hash)
		if err != nil {
			patIdentity, patErr := db.FindIdentityByPATHash(r.Context(), systemPool, hash)
			if patErr != nil {
				http.Error(w, "session is invalid or expired", http.StatusUnauthorized)
				return
			}
			identity = patIdentity
		}
		switch identity.Role {
		case "owner", "admin":
		default:
			http.Error(w, "owner or admin role required", http.StatusForbidden)
			return
		}

		sessionID := strings.TrimSpace(r.URL.Query().Get("session_id"))
		if sessionID == "" {
			http.Error(w, "session_id required", http.StatusBadRequest)
			return
		}
		sess, ok := shellhub.Default.Get(sessionID)
		if !ok || sess.OrganizationID != identity.OrganizationID {
			http.Error(w, "session not found", http.StatusNotFound)
			return
		}

		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
			OriginPatterns: originPatterns(),
		})
		if err != nil {
			shellWSLog.Warn("browser ws accept failed", "error", err)
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "")

		sess.MarkBrowser()
		sess.Touch()
		_ = db.RecordAudit(r.Context(), appPool, identity.OrganizationID, "shell.attach", "node", sess.NodeID, db.AuditActor{
			UserID: identity.UserID,
			Email:  identity.Email,
		}, map[string]string{"session_id": sessionID, "client_ip": clientIP(r)})

		relayBrowser(r.Context(), conn, sess)
	}
}

func relayBrowser(ctx context.Context, conn *websocket.Conn, sess *shellhub.Session) {
	errCh := make(chan error, 2)

	go func() {
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				errCh <- err
				return
			}
			sess.Touch()
			var frame shellFrame
			if err := json.Unmarshal(data, &frame); err != nil {
				continue
			}
			switch frame.Type {
			case "stdin", "resize":
				if frame.Type == "resize" {
					sess.SetSize(frame.Cols, frame.Rows)
				}
				_ = sess.SendToAgent(data)
			case "close":
				shellhub.Default.Close(sess.ID)
				errCh <- nil
				return
			}
		}
	}()

	go func() {
		for {
			select {
			case <-sess.Closed():
				errCh <- nil
				return
			case frame := <-sess.BrowserCh():
				writeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
				err := conn.Write(writeCtx, websocket.MessageText, frame)
				cancel()
				if err != nil {
					errCh <- err
					return
				}
			}
		}
	}()

	<-errCh
	shellhub.Default.Close(sess.ID)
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
		hash := auth.HashSessionToken(token)
		node, err := db.FindNodeByTokenHash(r.Context(), systemPool, hash)
		if err != nil {
			http.Error(w, "node credential is invalid", http.StatusUnauthorized)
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

		ctx := r.Context()
		var cancelPump context.CancelFunc
		var activeID string

		for {
			if activeID == "" {
				if sess, ok := shellhub.Default.ClaimNext(node.ID); ok {
					activeID = sess.ID
					mode, wl, shell, cols, rows := sess.Snapshot()
					announce, _ := json.Marshal(shellFrame{
						Type:      "session",
						SessionID: sess.ID,
						Mode:      mode,
						Workload:  wl,
						Shell:     shell,
						Cols:      cols,
						Rows:      rows,
					})
					writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
					_ = conn.Write(writeCtx, websocket.MessageText, announce)
					cancel()
					if cancelPump != nil {
						cancelPump()
					}
					pumpCtx, c := context.WithCancel(ctx)
					cancelPump = c
					go pumpAgentSession(pumpCtx, conn, sess)
				}
			}

			readCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			_, data, err := conn.Read(readCtx)
			cancel()
			if err != nil {
				if ctx.Err() != nil {
					if cancelPump != nil {
						cancelPump()
					}
					return
				}
				if activeID != "" {
					if _, ok := shellhub.Default.Get(activeID); !ok {
						activeID = ""
						if cancelPump != nil {
							cancelPump()
							cancelPump = nil
						}
					}
				}
				continue
			}

			var frame shellFrame
			if err := json.Unmarshal(data, &frame); err != nil {
				continue
			}
			switch frame.Type {
			case "stdout", "stderr", "error", "exit", "ready":
				sid := frame.SessionID
				if sid == "" {
					sid = activeID
				}
				if sid == "" {
					continue
				}
				if sess, ok := shellhub.Default.Get(sid); ok {
					sess.Touch()
					_ = sess.SendToBrowser(data)
					if frame.Type == "exit" || frame.Type == "error" {
						shellhub.Default.Close(sid)
						if activeID == sid {
							activeID = ""
							if cancelPump != nil {
								cancelPump()
								cancelPump = nil
							}
						}
					}
				}
			case "ping":
				writeCtx, c := context.WithTimeout(ctx, 2*time.Second)
				_ = conn.Write(writeCtx, websocket.MessageText, []byte(`{"type":"pong"}`))
				c()
			}
		}
	}
}

func pumpAgentSession(ctx context.Context, conn *websocket.Conn, sess *shellhub.Session) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-sess.Closed():
			return
		case frame := <-sess.AgentCh():
			writeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := conn.Write(writeCtx, websocket.MessageText, frame)
			cancel()
			if err != nil {
				return
			}
		}
	}
}
