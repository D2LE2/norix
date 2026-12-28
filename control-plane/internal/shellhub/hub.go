// Package shellhub relays terminal I/O between a browser WebSocket and an agent WebSocket (#196).
package shellhub

import (
	"context"
	"sync"
	"time"
)

const (
	DefaultIdleTTL    = 30 * time.Minute
	DefaultMaxPerNode = 4
	DefaultMaxPerOrg  = 16
	attachTTL         = time.Minute // to open the page of a session that was just created
	ModeWorkload      = "workload"
	ModeHost          = "host"
)

type Session struct {
	ID             string
	OrganizationID string
	NodeID         string
	WorkloadID     string
	Mode           string
	Shell          string
	UserID         string
	UserEmail      string
	Cols           uint16
	Rows           uint16
	CreatedAt      time.Time
	ExpiresAt      time.Time
	LastActive     time.Time

	mu         sync.Mutex
	browser    chan []byte // frames to browser
	agent      chan []byte // frames to agent
	closed     bool
	closeCh    chan struct{}
	hasBrowser bool
	hasAgent   bool
}

type Hub struct {
	mu       sync.Mutex
	sessions map[string]*Session
	waiting  chan struct{} // closed when a session starts to wait for its agent
}

func New() *Hub {
	h := &Hub{
		sessions: make(map[string]*Session),
		waiting:  make(chan struct{}),
	}
	go h.reaper()
	return h
}

var Default = New()

func (h *Hub) reaper() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		h.mu.Lock()
		now := time.Now()
		var expired []string
		for id, s := range h.sessions {
			s.mu.Lock()
			idle := now.After(s.ExpiresAt) || now.Sub(s.LastActive) > DefaultIdleTTL ||
				!s.hasBrowser && now.Sub(s.CreatedAt) > attachTTL
			s.mu.Unlock()
			if idle {
				expired = append(expired, id)
			}
		}
		h.mu.Unlock()
		for _, id := range expired {
			h.Close(id)
		}
	}
}

func (h *Hub) CountForNode(nodeID string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, s := range h.sessions {
		if s.NodeID == nodeID && !s.isClosed() {
			n++
		}
	}
	return n
}

func (h *Hub) CountForOrg(orgID string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, s := range h.sessions {
		if s.OrganizationID == orgID && !s.isClosed() {
			n++
		}
	}
	return n
}

func (h *Hub) Create(s *Session) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	s.browser = make(chan []byte, 64)
	s.agent = make(chan []byte, 64)
	s.closeCh = make(chan struct{})
	s.LastActive = time.Now()
	if s.ExpiresAt.IsZero() {
		s.ExpiresAt = time.Now().Add(DefaultIdleTTL)
	}
	h.sessions[s.ID] = s
	return nil
}

func (h *Hub) Get(id string) (*Session, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, ok := h.sessions[id]
	return s, ok && s != nil && !s.isClosed()
}

// Attach gives the session to the page that opened it. Only once: two pages do not share a terminal.
func (h *Hub) Attach(s *Session) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.hasBrowser {
		return false
	}
	s.hasBrowser = true
	close(h.waiting)
	h.waiting = make(chan struct{})
	return true
}

// Claim waits for a session of the node that has a page and no agent. nil when the context ends.
func (h *Hub) Claim(ctx context.Context, nodeID string) *Session {
	for {
		s, waiting := h.claim(nodeID)
		if s != nil {
			return s
		}
		select {
		case <-ctx.Done():
			return nil
		case <-waiting:
		}
	}
}

func (h *Hub) claim(nodeID string) (*Session, <-chan struct{}) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, s := range h.sessions {
		if s.NodeID != nodeID {
			continue
		}
		s.mu.Lock()
		free := s.hasBrowser && !s.hasAgent && !s.closed
		s.hasAgent = s.hasAgent || free
		s.mu.Unlock()
		if free {
			return s, nil
		}
	}
	return nil, h.waiting
}

func (h *Hub) Close(id string) {
	h.mu.Lock()
	s, ok := h.sessions[id]
	if ok {
		delete(h.sessions, id)
	}
	h.mu.Unlock()
	if !ok || s == nil {
		return
	}
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.closeCh)
	}
	s.mu.Unlock()
}

func (s *Session) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func (s *Session) Closed() <-chan struct{} {
	return s.closeCh
}

func (s *Session) Touch() {
	s.mu.Lock()
	s.LastActive = time.Now()
	s.ExpiresAt = time.Now().Add(DefaultIdleTTL)
	s.mu.Unlock()
}

func (s *Session) HasAgent() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hasAgent
}

// SendToAgent waits when the other side is slower: a terminal cannot lose a part. False when it is closed.
func (s *Session) SendToAgent(frame []byte) bool { return s.send(s.agent, frame) }

// SendToBrowser waits like SendToAgent. A page that does not read for 10 seconds loses its session.
func (s *Session) SendToBrowser(frame []byte) bool { return s.send(s.browser, frame) }

func (s *Session) send(to chan<- []byte, frame []byte) bool {
	select {
	case to <- frame:
		return true
	case <-s.closeCh:
		return false
	}
}

func (s *Session) AgentCh() <-chan []byte   { return s.agent }
func (s *Session) BrowserCh() <-chan []byte { return s.browser }

func (s *Session) Snapshot() (mode, workloadID, shell string, cols, rows uint16) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Mode, s.WorkloadID, s.Shell, s.Cols, s.Rows
}

func (s *Session) SetSize(cols, rows uint16) {
	s.mu.Lock()
	if cols > 0 {
		s.Cols = cols
	}
	if rows > 0 {
		s.Rows = rows
	}
	s.mu.Unlock()
}
