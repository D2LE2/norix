package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"regexp"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/D2LE2/norix/control-plane/internal/auth"
	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/D2LE2/norix/control-plane/internal/sandboxhub"
	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5/pgxpool"
)

// sandboxListEvery is how often a node gets its list when nothing changed here. It also carries what another
// process of the panel changed.
const sandboxListEvery = 20 * time.Second

type sandboxSocket struct{ conn *websocket.Conn }

func (s sandboxSocket) Read(ctx context.Context) ([]byte, error) {
	_, data, err := s.conn.Read(ctx)
	return data, err
}

func (s sandboxSocket) Write(ctx context.Context, message []byte) error {
	// A node that does not read for this time is lost. Each stream has its own limit before this one.
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return s.conn.Write(ctx, websocket.MessageBinary, message)
}

// SandboxAgentHandler is the channel of the sandboxes of a node (#398). Its agent opens it.
func SandboxAgentHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := auth.HashSessionToken(bearerFromRequest(r))
		node, err := agentNode(r.Context(), systemPool, token)
		if err != nil {
			status := http.StatusServiceUnavailable
			if connect.CodeOf(err) == connect.CodeUnauthenticated {
				status = http.StatusUnauthorized
			}
			http.Error(w, err.Error(), status)
			return
		}
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true}) // Not a browser.
		if err != nil {
			shellWSLog.Warn("the channel of a node", "node", node.Name, "error", err)
			return
		}
		defer conn.CloseNow()
		conn.SetReadLimit(sandboxhub.MaxMessage)
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		go keepShell(ctx, cancel, conn, func() bool {
			_, err := agentNode(ctx, systemPool, token)
			return connect.CodeOf(err) != connect.CodeUnauthenticated
		})
		haveNode(ctx, systemPool, node.OrganizationID, node.ID, true)
		defer func() {
			if !sandboxhub.Default.Here(node.ID) { // It can be back in another connection.
				haveNode(context.WithoutCancel(ctx), systemPool, node.OrganizationID, node.ID, false)
			}
		}()
		go func() {
			tick := time.NewTicker(sandboxListEvery)
			defer tick.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
					haveNode(ctx, systemPool, node.OrganizationID, node.ID, true)
					tellSandboxNode(ctx, appPool, node.OrganizationID, node.ID)
				}
			}
		}()
		_ = sandboxhub.Default.Serve(ctx, node.ID, sandboxSocket{conn}, func(message []byte) {
			hearSandboxNode(ctx, appPool, node, message)
		})
	}
}

func hearSandboxNode(ctx context.Context, pool *pgxpool.Pool, node db.Node, message []byte) {
	var said struct {
		Type  string `json:"type"`
		Tiers struct {
			SandboxTiers  []string `json:"sandboxTiers"`
			GvisorVersion string   `json:"gvisorVersion"`
			Missing       string   `json:"missing"`
		} `json:"tiers"`
		Network    bool `json:"network"`
		Models     bool `json:"models"`
		Holds      bool `json:"holds"`
		Recordings bool `json:"recordings"`
		Restores   bool `json:"restores"`
		Sessions   bool `json:"sessions"`
		Report     struct {
			ID         string `json:"id"`
			Generation int64  `json:"generation"`
			State      string `json:"state"`
			Message    string `json:"message"`
		} `json:"report"`
		Use db.SandboxUse `json:"use"`
	}
	if json.Unmarshal(message, &said) != nil {
		return
	}
	var err error
	switch said.Type {
	case "hello":
		err = db.SetNodeSandboxes(ctx, pool, node.OrganizationID, node.ID, said.Tiers.SandboxTiers, said.Tiers.GvisorVersion, said.Tiers.Missing, said.Network, said.Models, said.Holds, said.Recordings, said.Restores, said.Sessions)
		go tellSandboxNode(ctx, pool, node.OrganizationID, node.ID)
	case "use":
		var stopped []string
		stopped, err = db.SaveSandboxUse(ctx, pool, node.OrganizationID, node.ID, said.Use)
		if len(stopped) > 0 {
			shellWSLog.Warn("sandboxes over the limits of the organization", "node", node.Name, "names", stopped)
			go tellSandboxNode(ctx, pool, node.OrganizationID, node.ID)
		}
	case "report":
		err = db.ReportSandbox(ctx, pool, node.OrganizationID, node.ID, said.Report.ID, said.Report.Generation, said.Report.State, said.Report.Message)
		if said.Report.State == db.SandboxRestarting {
			go tellSandboxNode(ctx, pool, node.OrganizationID, node.ID) // Its new generation.
		}
	}
	if said.Type != "use" {
		sandboxhub.Default.Signal()
	}
	if err != nil && ctx.Err() == nil {
		// The next list asks for it again.
		shellWSLog.Error("what a node said of its sandboxes", "node", node.Name, "error", err)
	}
}

// tellSandboxNode sends the complete list of what the node must have. When it is not connected, it gets the
// list as soon as it is back.
func tellSandboxNode(ctx context.Context, pool *pgxpool.Pool, organizationID, nodeID string) {
	if nodeID == "" {
		return
	}
	err := sandboxhub.Default.Tell(nodeID, func() (any, error) {
		wanted, err := db.WantedSandboxes(ctx, pool, organizationID, nodeID)
		if err != nil {
			return nil, err
		}
		snapshots, err := db.WantedSnapshots(ctx, pool, organizationID, nodeID)
		if err != nil {
			return nil, err
		}
		limits, err := db.GetSandboxLimits(ctx, pool, organizationID)
		return map[string]any{"sandboxes": wanted, "snapshots": snapshots, "limits": limits}, err
	})
	if err != nil && !errors.Is(err, sandboxhub.ErrOffline) && ctx.Err() == nil {
		shellWSLog.Error("send the sandboxes of a node", "node_id", nodeID, "error", err)
	}
}

// waitSandbox returns when the sandbox is not in this state any more, or how it is after the limit.
func waitSandbox(ctx context.Context, pool *pgxpool.Pool, organizationID, id, state string, limit time.Duration) (db.Sandbox, error) {
	end := time.After(limit)
	for {
		changed := sandboxhub.Default.Changed()
		item, err := db.GetSandbox(ctx, pool, organizationID, id)
		if err != nil || item.State != state {
			return item, err
		}
		select {
		case <-ctx.Done():
			return item, ctx.Err()
		case <-end:
			return item, nil
		case <-changed:
		case <-time.After(2 * time.Second): // Another process of the panel can have changed it.
		}
	}
}

// sandboxStart is what a request waits for a sandbox that is starting. The first one of an image downloads it.
const sandboxStart = 2 * time.Minute

// usableSandbox returns a sandbox of a node that can take a command now.
func usableSandbox(ctx context.Context, pool *pgxpool.Pool, organizationID, id string) (db.Sandbox, error) {
	item, err := waitSandbox(ctx, pool, organizationID, strings.TrimSpace(id), db.SandboxCreating, sandboxStart)
	if err != nil {
		return item, err
	}
	if item.NodeID == "" {
		return item, db.SandboxProblemf(db.SandboxUnsupported, "this sandbox is on the server of the panel, where only commands work: connect a node and create it again")
	}
	switch {
	case item.State == db.SandboxCreating:
		return item, db.SandboxProblemf(db.SandboxNotRunning, "the sandbox %s is still starting, try again", item.Name)
	case item.State == db.SandboxFailed:
		return item, db.SandboxProblemf(db.SandboxNotRunning, "the sandbox %s failed: %s", item.Name, item.StateMessage)
	case item.State == db.SandboxPaused || item.State == db.SandboxPausing:
		return item, db.SandboxProblemf(db.SandboxNotRunning, "the sandbox %s is paused: resume it first", item.Name)
	case item.State != db.SandboxRunning || item.ExpiresAt.Before(time.Now()):
		return item, db.SandboxProblemf(db.SandboxNotRunning, "the sandbox %s is not running", item.Name)
	case !sandboxhub.Default.Connected(item.NodeID):
		return item, db.SandboxProblemf(db.SandboxNodeOffline, "the node %s does not answer, and the sandbox %s is there", item.NodeName, item.Name)
	}
	return item, nil
}

// sandboxOperation and sandboxOutcome are Operation and Outcome of agent/src/sandbox_channel.rs.
type sandboxOperation struct {
	Op             string            `json:"op"`
	Sandbox        string            `json:"sandbox"`
	Command        []string          `json:"command,omitempty"`
	Env            map[string]string `json:"env,omitempty"`
	Cwd            string            `json:"cwd,omitempty"`
	TimeoutSeconds int32             `json:"timeoutSeconds,omitempty"`
	Terminal       bool              `json:"terminal,omitempty"`
	Columns        uint16            `json:"columns,omitempty"`
	Rows           uint16            `json:"rows,omitempty"`
	Session        string            `json:"session,omitempty"`
	Seen           *uint64           `json:"seen,omitempty"`
	Background     bool              `json:"background,omitempty"`
	Logged         bool              `json:"logged,omitempty"` // A command of a person: a log drain can take what it writes (#481).
	Record         bool              `json:"record,omitempty"` // Save what it writes (#489).
	Signal         int32             `json:"signal,omitempty"`
	Snapshot       string            `json:"snapshot,omitempty"`
	Memory         bool              `json:"memory,omitempty"`
	Volume         string            `json:"volume,omitempty"`
	Action         string            `json:"action,omitempty"`
	SizeMB         int32             `json:"sizeMb,omitempty"`
	Container      bool              `json:"container,omitempty"`
	From           string            `json:"from,omitempty"`
	Key            string            `json:"key,omitempty"`
	URL            string            `json:"url,omitempty"`
	Port           int32             `json:"port,omitempty"`
	EgressMode     string            `json:"egressMode,omitempty"`
	EgressAllow    []string          `json:"egressAllow,omitempty"`

	Credentials *[]db.NodeCredential `json:"credentials,omitempty"`
}

type sandboxOutcome struct {
	Code     int32  `json:"code"`
	TimedOut bool   `json:"timedOut"`
	Error    string `json:"error"`
}

type sandboxStream struct {
	*sandboxhub.Stream
	stop func()
}

func (s sandboxStream) Close() {
	s.Stream.Close()
	s.stop()
}

// Outcome waits for the end, after everything was read.
func (s sandboxStream) Outcome(ctx context.Context) (outcome sandboxOutcome, err error) {
	if err := s.Result(ctx, &outcome); err != nil {
		return outcome, sandboxStreamError(err)
	}
	if outcome.Error != "" {
		return outcome, db.SandboxProblemf(db.SandboxNotRunning, "%s", outcome.Error)
	}
	return outcome, nil
}

func sandboxStreamError(err error) error {
	if errors.Is(err, sandboxhub.ErrOffline) {
		return db.SandboxProblemf(db.SandboxNodeOffline, "%s", err.Error())
	}
	if errors.Is(err, sandboxhub.ErrTooLarge) {
		return db.SandboxProblemf(db.SandboxInvalid, "%s", err.Error())
	}
	return err
}

var traceparent = regexp.MustCompile(`^00-[0-9a-f]{32}-[0-9a-f]{16}-[0-9a-f]{2}$`)

// withTrace gives a command the trace of who runs it (#489), unless its variables say another one.
func withTrace(env map[string]string, given string) map[string]string {
	if _, set := env["TRACEPARENT"]; set || !traceparent.MatchString(given) {
		return env
	}
	env = maps.Clone(env)
	if env == nil {
		env = map[string]string{}
	}
	env["TRACEPARENT"] = given
	return env
}

// openSandbox starts an operation. The sandbox counts as used until Close.
func openSandbox(ctx context.Context, pool *pgxpool.Pool, item db.Sandbox, operation sandboxOperation) (sandboxStream, error) {
	operation.Sandbox = item.ID
	operation.Record = item.Record && (operation.Logged || operation.Terminal)
	if info, ok := connect.CallInfoForServerContext(ctx); ok && operation.Logged {
		operation.Env = withTrace(operation.Env, info.RequestHeader().Get("traceparent"))
	}
	stream, err := sandboxhub.Default.Open(item.NodeID, operation)
	if err != nil {
		return sandboxStream{}, sandboxStreamError(err)
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	touch := func() { _ = db.TouchSandbox(ctx, pool, item.OrganizationID, item.ID) }
	go func() {
		tick := time.NewTicker(30 * time.Second) // Less than the shortest idle time.
		defer tick.Stop()
		for {
			touch()
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	return sandboxStream{stream, cancel}, nil
}

// sandboxOutput reads what a program writes and keeps the first bytes of each output.
func sandboxOutput(ctx context.Context, stream sandboxStream, most int) (stdout, stderr []byte, err error) {
	for {
		chunk, err := stream.Next(ctx)
		if errors.Is(err, io.EOF) {
			return stdout, stderr, nil
		}
		if err != nil {
			return stdout, stderr, sandboxStreamError(err)
		}
		into := &stdout
		if chunk.Channel == sandboxhub.Stderr {
			into = &stderr
		}
		*into = append(*into, chunk.Data[:min(len(chunk.Data), max(most-len(*into), 0))]...)
	}
}
