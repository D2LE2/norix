package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/sandboxhub"
	"github.com/D2LE2/norix/control-plane/internal/secrets"
	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// With several panels for the same database, a node is connected to one, and the others reach its sandboxes through
// it (#446). It needs NORIX_PANEL_ADDRESS in each one: how the other panels call it, such as http://10.0.0.2:8080.

const (
	// SandboxRelayPath is only for the other panels.
	SandboxRelayPath = "/api/internal/sandbox-relay"
	peerHeader       = "X-Norix-Panel"
	peersEvery       = 5 * time.Second
	// A panel that stopped does not say it.
	peerForgotten = 3 * sandboxListEvery
	relayTime     = time.Minute
)

func peerAddress() string {
	return strings.TrimRight(strings.TrimSpace(os.Getenv("NORIX_PANEL_ADDRESS")), "/")
}

// relayMark proves that who calls has the key of the installation. It is for one node and for a minute.
func relayMark(nodeID string, at int64) (string, error) {
	key, err := secrets.KeyFromEnv()
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	fmt.Fprintf(mac, "norix sandbox relay\n%s\n%d", nodeID, at)
	return hex.EncodeToString(mac.Sum(nil)), nil
}

type sandboxPeers struct {
	mu     sync.Mutex
	panels map[string]string // By node.
}

// StartSandboxPeers looks at which nodes the other panels have.
func StartSandboxPeers(ctx context.Context, systemPool *pgxpool.Pool) {
	if peerAddress() == "" {
		return
	}
	if _, err := relayMark("", 0); err != nil {
		slog.Error("NORIX_PANEL_ADDRESS needs NORIX_BUILD_SECRETS_KEY, the same in all the panels", "error", err)
		return
	}
	peers := &sandboxPeers{}
	sandboxhub.Default.SetPeers(peers)
	look := func() {
		if err := peers.look(ctx, systemPool); err != nil && ctx.Err() == nil {
			slog.Warn("the nodes of the other panels", "error", err)
		}
	}
	look() // Before the first request: without a node, a sandbox would start on the server of this panel.
	go func() {
		tick := time.NewTicker(peersEvery)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				look()
			}
		}
	}()
}

func (p *sandboxPeers) look(ctx context.Context, systemPool *pgxpool.Pool) error {
	rows, err := systemPool.Query(ctx, `SELECT node_id::text, panel FROM sandbox_channels WHERE panel <> $1 AND seen_at > NOW() - make_interval(secs => $2)`, peerAddress(), peerForgotten.Seconds())
	if err != nil {
		return err
	}
	panels := map[string]string{}
	var node, panel string
	if _, err := pgx.ForEachRow(rows, []any{&node, &panel}, func() error { panels[node] = panel; return nil }); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.panels = panels
	return nil
}

func (p *sandboxPeers) Nodes() (ids []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for id := range p.panels {
		ids = append(ids, id)
	}
	return ids
}

func (p *sandboxPeers) Dial(ctx context.Context, nodeID string) (sandboxhub.Socket, error) {
	p.mu.Lock()
	panel := p.panels[nodeID]
	p.mu.Unlock()
	if panel == "" {
		return nil, sandboxhub.ErrOffline
	}
	at := time.Now().UnixNano()
	mark, err := relayMark(nodeID, at)
	if err != nil {
		return nil, err
	}
	conn, _, err := websocket.Dial(ctx, panel+SandboxRelayPath+"?node="+nodeID, &websocket.DialOptions{
		HTTPHeader: http.Header{peerHeader: {strconv.FormatInt(at, 10) + "." + mark}},
	})
	if err != nil {
		slog.Warn("the panel of a node does not answer", "panel", panel, "node_id", nodeID, "error", err)
		return nil, err
	}
	conn.SetReadLimit(sandboxhub.MaxMessage)
	return peerSocket{sandboxSocket{conn}}, nil
}

type peerSocket struct{ sandboxSocket }

func (s peerSocket) CloseNow() error { return s.conn.CloseNow() }

// usedMarks are the ones of the last two minutes: who reads one on the network cannot use it again.
type usedMarks struct {
	mu   sync.Mutex
	used map[string]time.Time
}

func (m *usedMarks) first(mark string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	maps.DeleteFunc(m.used, func(_ string, at time.Time) bool { return time.Since(at) > 2*relayTime })
	if _, there := m.used[mark]; there {
		return false
	}
	m.used[mark] = time.Now()
	return true
}

// SandboxRelayHandler serves the other panels.
func SandboxRelayHandler(appPool, systemPool *pgxpool.Pool) http.HandlerFunc {
	marks := &usedMarks{used: map[string]time.Time{}}
	return func(w http.ResponseWriter, r *http.Request) {
		nodeID := r.URL.Query().Get("node")
		text, mark, _ := strings.Cut(r.Header.Get(peerHeader), ".")
		at, err := strconv.ParseInt(text, 10, 64)
		age := time.Since(time.Unix(0, at))
		good, markErr := relayMark(nodeID, at)
		if peerAddress() == "" || err != nil || markErr != nil || age.Abs() > relayTime || !hmac.Equal([]byte(mark), []byte(good)) {
			http.Error(w, "only for the panels of this installation, with the same key and the same time", http.StatusUnauthorized)
			return
		}
		if !marks.first(mark) {
			http.Error(w, "this call was already made", http.StatusUnauthorized)
			return
		}
		var organizationID string
		if err := systemPool.QueryRow(r.Context(), `SELECT organization_id::text FROM nodes WHERE id::text = $1`, nodeID).Scan(&organizationID); err != nil {
			http.Error(w, "this node does not exist", http.StatusNotFound)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		conn.SetReadLimit(sandboxhub.MaxMessage)
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		err = sandboxhub.Default.Relay(ctx, nodeID, sandboxSocket{conn}, func() { tellSandboxNode(ctx, appPool, organizationID, nodeID) })
		if errors.Is(err, sandboxhub.ErrOffline) {
			_ = conn.Close(websocket.StatusTryAgainLater, "the node is not here any more")
		}
	}
}

// haveNode says to the other panels that this node is here, or that it is not.
func haveNode(ctx context.Context, systemPool *pgxpool.Pool, organizationID, nodeID string, here bool) {
	panel := peerAddress()
	if panel == "" {
		return
	}
	query := `INSERT INTO sandbox_channels (node_id, organization_id, panel) VALUES ($1::uuid, $2::uuid, $3) ON CONFLICT (node_id) DO UPDATE SET panel = EXCLUDED.panel, seen_at = NOW()`
	args := []any{nodeID, organizationID, panel}
	if !here {
		// The node can be in another panel already.
		query, args = `DELETE FROM sandbox_channels WHERE node_id = $1::uuid AND panel = $2`, []any{nodeID, panel}
	}
	if _, err := systemPool.Exec(ctx, query, args...); err != nil && ctx.Err() == nil {
		slog.Warn("say where a node is", "node_id", nodeID, "error", err)
	}
}
