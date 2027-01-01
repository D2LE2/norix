package sandboxhub

import (
	"context"
	"encoding/binary"
	"sync"
	"time"
)

// With several panels, each node is connected to one of them (#446). Another panel reaches it through that one: a
// link speaks the same messages as a node, and the panel in the middle only changes the numbers of the streams. What
// one side can send before the other one reads is from end to end.

// Peers knows the other panels. nil: this one is alone.
type Peers interface {
	// Nodes are the ones that are connected to another panel.
	Nodes() []string
	// Dial opens a link to the panel of this node.
	Dial(ctx context.Context, nodeID string) (Socket, error)
}

const dialTime = 5 * time.Second

func (h *Hub) SetPeers(peers Peers) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.peers = peers
}

// link returns the one that there is, or a new one.
func (h *Hub) link(nodeID string) *Conn {
	h.mu.Lock()
	conn, peers := h.links[nodeID], h.peers
	h.mu.Unlock()
	if conn != nil || peers == nil {
		return conn
	}
	dial, cancelDial := context.WithTimeout(context.Background(), dialTime)
	defer cancelDial()
	socket, err := peers.Dial(dial, nodeID)
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	conn = newConn(ctx, socket)
	h.mu.Lock()
	if other := h.links[nodeID]; other != nil { // Two at the same time.
		h.mu.Unlock()
		cancel()
		closeSocket(socket)
		return other
	}
	h.links[nodeID] = conn
	h.mu.Unlock()
	go func() {
		// The other panel says when a sandbox changes.
		_ = conn.read(func([]byte) { h.Signal() })
		cancel()
		closeSocket(socket)
		h.mu.Lock()
		if h.links[nodeID] == conn {
			delete(h.links, nodeID)
		}
		h.mu.Unlock()
		conn.lost()
	}()
	return conn
}

func closeSocket(socket Socket) {
	if it, ok := socket.(interface{ CloseNow() error }); ok {
		_ = it.CloseNow()
	}
}

// askToTell: only the panel of the node sends its list, so an old one never arrives after a new one.
func (h *Hub) askToTell(nodeID string) error {
	conn := h.link(nodeID)
	if conn == nil {
		return ErrOffline
	}
	return conn.send(kindControl, 0, []byte(`{"type":"tell"}`))
}

// queue writes apart from who gives it a message: another panel that does not read must not stop the channel of the
// node. It does not grow without end, because each stream has its window.
type queue struct {
	Socket
	mu       sync.Mutex
	messages [][]byte
	more     chan struct{}
}

func (q *queue) Write(_ context.Context, message []byte) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.messages = append(q.messages, message)
	select {
	case q.more <- struct{}{}:
	default:
	}
	return nil
}

func (q *queue) run(ctx context.Context, cancel func()) {
	defer cancel()
	for {
		q.mu.Lock()
		messages := q.messages
		q.messages = nil
		q.mu.Unlock()
		for _, message := range messages {
			if q.Socket.Write(ctx, message) != nil {
				return
			}
		}
		if len(messages) == 0 {
			select {
			case <-ctx.Done():
				return
			case <-q.more:
			}
		}
	}
}

// Relay serves a link of another panel to a node that is connected here, until it ends. It calls tell when the other
// panel changed something of the node.
func (h *Hub) Relay(ctx context.Context, nodeID string, socket Socket, tell func()) error {
	node := h.conn(nodeID)
	if node == nil {
		return ErrOffline
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	context.AfterFunc(node.ctx, cancel)
	link := newConn(ctx, &queue{Socket: socket, more: make(chan struct{}, 1)})
	go link.socket.(*queue).run(ctx, cancel)
	var mu sync.Mutex
	numbers := map[uint32]uint32{} // Of the other panel, to the ones of the node.
	defer func() {
		mu.Lock()
		defer mu.Unlock()
		node.mu.Lock()
		for _, id := range numbers {
			delete(node.relays, id)
		}
		node.mu.Unlock()
		for _, id := range numbers {
			_ = node.send(kindReset, id, nil)
		}
	}()
	changed := h.Changed() // From here, and again before each message: none is lost in between.
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-changed:
				changed = h.Changed()
				_ = link.send(kindControl, 0, []byte(`{"type":"changed"}`))
			}
		}
	}()
	for {
		message, err := socket.Read(ctx)
		if err != nil {
			return err
		}
		if len(message) < 5 {
			continue
		}
		kind, theirs, body := message[0], binary.BigEndian.Uint32(message[1:5]), message[5:]
		if kind == kindControl {
			go tell()
			continue
		}
		mu.Lock()
		id, known := numbers[theirs]
		if !known && kind == kindOpen {
			node.mu.Lock()
			node.next++
			id = node.next
			node.relays[id] = func(kind byte, body []byte) {
				if kind == kindResult {
					mu.Lock()
					delete(numbers, theirs)
					mu.Unlock()
				}
				_ = link.send(kind, theirs, body)
			}
			node.mu.Unlock()
			numbers[theirs], known = id, true
		}
		if kind == kindReset {
			delete(numbers, theirs)
			node.mu.Lock()
			delete(node.relays, id)
			node.mu.Unlock()
		}
		mu.Unlock()
		if known {
			if err := node.send(kind, id, body); err != nil {
				return err
			}
		}
	}
}
