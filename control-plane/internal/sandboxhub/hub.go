// Package sandboxhub is the panel side of the channel of each node (#398, ADR-011): one WebSocket that the
// agent opens, with the list of its sandboxes and many streams inside. agent/src/sandbox_channel.rs is the
// other side.
//
// Every message is binary: one byte with its kind, four with the stream, and the rest.
package sandboxhub

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"sync"
)

const (
	kindControl byte = iota // JSON for the whole channel. The stream is 0.
	kindOpen                // JSON: what to do.
	kindData                // One byte with the channel (1: errors of a program), and the bytes.
	kindEnd                 // This side sends no more data.
	kindResult              // JSON: how it ended. Only the agent sends it, and it is the last message.
	kindWindow              // How many more bytes the other side can send.
	kindReset               // The panel does not want the stream any more.
)

const (
	// Window is what one side can send before the other one reads. A client that does not read stops its
	// own stream, and not the others.
	Window     = 256 << 10
	maxPayload = 32 << 10
	// chunkCost is what each message counts besides its bytes: many of one byte also use memory.
	chunkCost = 64
	// maxOpen is the largest operation, such as a command with its arguments.
	maxOpen = 1 << 20
	// MaxMessage is the largest message of the channel: the report of many sandboxes.
	MaxMessage = 4 << 20
)

var (
	// ErrOffline: the node has no channel with this panel now.
	ErrOffline = errors.New("the node of the sandbox does not answer")
	errClosed  = errors.New("the stream is closed")
	// ErrTooLarge: the operation does not fit in one message.
	ErrTooLarge = errors.New("the command and its variables are larger than 1 MiB: write a file first")
)

// Socket is what the channel needs of a WebSocket. Write can be called from several goroutines.
type Socket interface {
	Read(ctx context.Context) ([]byte, error)
	Write(ctx context.Context, message []byte) error
}

type Hub struct {
	mu      sync.Mutex
	nodes   map[string]*Conn
	links   map[string]*Conn // To the nodes that are connected to another panel (peers.go).
	peers   Peers
	changed chan struct{} // Closed, and another one made, with each Signal.
}

func New() *Hub {
	return &Hub{nodes: map[string]*Conn{}, links: map[string]*Conn{}, changed: make(chan struct{})}
}

// Changed closes with the next Signal: a sandbox has another state.
func (h *Hub) Changed() <-chan struct{} {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.changed
}

func (h *Hub) Signal() {
	h.mu.Lock()
	defer h.mu.Unlock()
	close(h.changed)
	h.changed = make(chan struct{})
}

// Default is the one of this panel.
var Default = New()

// Conn is the channel of one node.
type Conn struct {
	socket Socket
	ctx    context.Context
	list   sync.Mutex // One Tell at a time.

	mu      sync.Mutex
	streams map[uint32]*Stream
	relays  map[uint32]func(kind byte, body []byte) // The streams of another panel.
	next    uint32
}

func newConn(ctx context.Context, socket Socket) *Conn {
	return &Conn{socket: socket, ctx: ctx, streams: map[uint32]*Stream{}, relays: map[uint32]func(byte, []byte){}}
}

// Serve keeps the channel of a node until it ends. The newest one is the good one: after a cut, the agent can
// be back before this side knows it.
func (h *Hub) Serve(ctx context.Context, nodeID string, socket Socket, control func([]byte)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	conn := newConn(ctx, socket)
	h.mu.Lock()
	h.nodes[nodeID] = conn
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		if h.nodes[nodeID] == conn {
			delete(h.nodes, nodeID)
		}
		h.mu.Unlock()
		conn.lost()
	}()
	return conn.read(control)
}

// lost ends what was open.
func (c *Conn) lost() {
	c.mu.Lock()
	for _, stream := range c.streams {
		stream.fail(ErrOffline)
	}
	relays := c.relays
	c.relays = map[uint32]func(byte, []byte){}
	c.mu.Unlock()
	offline, _ := json.Marshal(map[string]string{"error": ErrOffline.Error()})
	for _, relay := range relays {
		relay(kindResult, offline)
	}
}

func (c *Conn) read(control func([]byte)) error {
	for {
		message, err := c.socket.Read(c.ctx)
		if err != nil {
			return err
		}
		if len(message) < 5 {
			continue
		}
		kind, id, body := message[0], binary.BigEndian.Uint32(message[1:5]), message[5:]
		if kind == kindControl {
			control(body)
			continue
		}
		c.mu.Lock()
		stream, relay := c.streams[id], c.relays[id]
		if kind == kindResult {
			delete(c.streams, id)
			delete(c.relays, id)
		}
		c.mu.Unlock()
		if relay != nil {
			relay(kind, body)
		}
		if stream != nil {
			stream.receive(kind, body)
		}
	}
}

func (h *Hub) conn(nodeID string) *Conn {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.nodes[nodeID]
}

// Here says if the node is connected to this panel, and not to another one.
func (h *Hub) Here(nodeID string) bool { return h.conn(nodeID) != nil }

func (h *Hub) Connected(nodeID string) bool { return slices.Contains(h.Nodes(), nodeID) }

// Nodes are the ones with a channel in this panel, or in another one that this one knows.
func (h *Hub) Nodes() (ids []string) {
	h.mu.Lock()
	peers := h.peers
	for id := range h.nodes {
		ids = append(ids, id)
	}
	h.mu.Unlock()
	if peers != nil {
		for _, id := range peers.Nodes() {
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

// Tell sends a message for the whole channel. It is made inside, one at a time: a list that was read before
// never arrives after a newer one.
func (h *Hub) Tell(nodeID string, make func() (any, error)) error {
	conn := h.conn(nodeID)
	if conn == nil {
		return h.askToTell(nodeID)
	}
	conn.list.Lock()
	defer conn.list.Unlock()
	message, err := make()
	if err != nil {
		return err
	}
	body, err := json.Marshal(message)
	if err != nil {
		return err
	}
	return conn.send(kindControl, 0, body)
}

// Open starts an operation on the node. The caller has to call Close.
func (h *Hub) Open(nodeID string, operation any) (*Stream, error) {
	conn := h.conn(nodeID)
	if conn == nil {
		if conn = h.link(nodeID); conn == nil {
			return nil, ErrOffline
		}
	}
	body, err := json.Marshal(operation)
	if err != nil {
		return nil, err
	}
	if len(body) > maxOpen {
		return nil, ErrTooLarge
	}
	conn.mu.Lock()
	conn.next++
	stream := &Stream{conn: conn, id: conn.next, credit: Window, changed: make(chan struct{})}
	conn.streams[stream.id] = stream
	conn.mu.Unlock()
	if err := conn.send(kindOpen, stream.id, body); err != nil {
		stream.Close()
		return nil, ErrOffline
	}
	return stream, nil
}

func (c *Conn) send(kind byte, id uint32, body []byte) error {
	message := make([]byte, 5, 5+len(body))
	message[0] = kind
	binary.BigEndian.PutUint32(message[1:], id)
	return c.socket.Write(c.ctx, append(message, body...))
}

// Stream is one operation: a command, a file or a visit to a port.
type Stream struct {
	conn *Conn
	id   uint32

	mu       sync.Mutex
	changed  chan struct{} // Closed, and another one made, each time that something below changes.
	received []Chunk
	waiting  int // Bytes in received, with chunkCost for each one.
	read     int // Bytes that the caller took and the agent does not know yet.
	credit   int // Bytes that this side can send.
	ended    bool
	result   json.RawMessage
	err      error
	over     bool
}

// Chunk is a part of what a program wrote.
type Chunk struct {
	Channel byte
	Data    []byte
}

const (
	Stderr byte = 1 // The errors of a program.
	Note   byte = 2 // JSON of the agent for the person, about a terminal with a name.
)

func (s *Stream) signal() {
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *Stream) fail(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.over {
		s.over, s.err = true, err
		s.signal()
	}
}

func (s *Stream) receive(kind byte, body []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.over {
		return
	}
	switch kind {
	case kindData:
		if len(body) < 2 {
			return
		}
		cost := len(body) - 1 + chunkCost
		if s.waiting+cost > Window {
			s.over, s.err = true, errors.New("the node sent more than it can")
			break
		}
		s.received = append(s.received, Chunk{body[0], bytes.Clone(body[1:])}) // The buffer of a small message is large.
		s.waiting += cost
	case kindEnd:
		s.ended = true
	case kindResult:
		s.over, s.result = true, body
	case kindWindow:
		if len(body) == 4 {
			s.credit += int(binary.BigEndian.Uint32(body))
		}
	}
	s.signal()
}

// wait runs step with the lock until it says that it is ready.
func (s *Stream) wait(ctx context.Context, step func() (ready bool)) error {
	for {
		s.mu.Lock()
		ready, changed := step(), s.changed
		s.mu.Unlock()
		if ready {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
	}
}

// Next returns the next part of the output, and io.EOF at the end.
func (s *Stream) Next(ctx context.Context) (chunk Chunk, err error) {
	give := 0
	waitErr := s.wait(ctx, func() bool {
		switch {
		case len(s.received) > 0:
			chunk, s.received = s.received[0], s.received[1:]
			s.waiting -= len(chunk.Data) + chunkCost
			s.read += len(chunk.Data) + chunkCost
			if s.read >= Window/4 {
				give, s.read = s.read, 0
			}
		case s.err != nil:
			err = s.err
		case s.ended || s.over:
			err = io.EOF
		default:
			return false
		}
		return true
	})
	if waitErr != nil {
		return chunk, waitErr
	}
	if give > 0 {
		_ = s.conn.send(kindWindow, s.id, binary.BigEndian.AppendUint32(nil, uint32(give)))
	}
	return chunk, err
}

// Send waits until the node can take the data.
func (s *Stream) Send(ctx context.Context, data []byte) error {
	for len(data) > 0 {
		var part []byte
		var over error
		if err := s.wait(ctx, func() bool {
			if s.over {
				over = errClosed
				return true
			}
			size := min(len(data), s.credit-chunkCost, maxPayload)
			if size <= 0 {
				return false
			}
			part, data = data[:size], data[size:]
			s.credit -= size + chunkCost
			return true
		}); err != nil {
			return err
		}
		if over != nil {
			return over
		}
		if err := s.conn.send(kindData, s.id, append([]byte{0}, part...)); err != nil {
			return ErrOffline
		}
	}
	return nil
}

// Tell sends something that is not data, such as the size of a terminal.
func (s *Stream) Tell(message any) error {
	body, err := json.Marshal(message)
	if err != nil {
		return err
	}
	return s.conn.send(kindOpen, s.id, body)
}

// End says that this side sends no more.
func (s *Stream) End() error { return s.conn.send(kindEnd, s.id, nil) }

// Result waits for the end of the operation, and reads how it was. What nobody read is lost.
func (s *Stream) Result(ctx context.Context, into any) error {
	for {
		if _, err := s.Next(ctx); err == io.EOF {
			break
		} else if err != nil {
			return err
		}
	}
	var result json.RawMessage
	if err := s.wait(ctx, func() bool { result = s.result; return s.over }); err != nil {
		return err
	}
	if s.err != nil {
		return s.err
	}
	return json.Unmarshal(result, into)
}

// Close forgets the stream, and stops it on the node if it has not ended.
func (s *Stream) Close() {
	s.conn.mu.Lock()
	_, open := s.conn.streams[s.id]
	delete(s.conn.streams, s.id)
	s.conn.mu.Unlock()
	if open {
		_ = s.conn.send(kindReset, s.id, nil)
	}
	s.fail(errClosed)
}
