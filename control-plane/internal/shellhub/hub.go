// Package shellhub relays terminal I/O between a browser WebSocket and an agent WebSocket (#196).
package shellhub

import (
	"sync"
	"time"
)

const (
	DefaultIdleTTL       = 30 * time.Minute
	DefaultMaxPerNode    = 4
	DefaultMaxPerOrg     = 16
	ModeWorkload         = "workload"
	ModeHost             = "host"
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

	mu       sync.Mutex
	browser  chan []byte // frames to browser
	agent    chan []byte // frames to agent
	closed   bool
	closeCh  chan struct{}
	hasBrowser bool
	hasAgent   bool
}

type Hub struct {
	mu       sync.Mutex
	sessions map[string]*Session
	byNode   map[string][]string // nodeID → session IDs waiting for agent
}

func New() *Hub {
	h := &Hub{
		sessions: make(map[string]*Session),
		byNode:   make(map[string][]string),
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
			idle := now.After(s.ExpiresAt) || now.Sub(s.LastActive) > DefaultIdleTTL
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
	h.byNode[s.NodeID] = append(h.byNode[s.NodeID], s.ID)
	return nil
}

func (h *Hub) Get(id string) (*Session, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, ok := h.sessions[id]
	return s, ok && s != nil && !s.isClosed()
}

// ClaimNext returns the oldest unattached session for a node (agent claim).
func (h *Hub) ClaimNext(nodeID string) (*Session, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	ids := h.byNode[nodeID]
	for i, id := range ids {
		s := h.sessions[id]
		if s == nil || s.isClosed() {
			continue
		}
		s.mu.Lock()
		if s.hasAgent {
			s.mu.Unlock()
			continue
		}
		s.hasAgent = true
		s.mu.Unlock()
		h.byNode[nodeID] = append(ids[:i], ids[i+1:]...)
		return s, true
	}
	return nil, false
}

func (h *Hub) Close(id string) {
	h.mu.Lock()
	s, ok := h.sessions[id]
	if ok {
		delete(h.sessions, id)
		list := h.byNode[s.NodeID]
		filtered := list[:0]
		for _, sid := range list {
			if sid != id {
				filtered = append(filtered, sid)
			}
		}
		if len(filtered) == 0 {
			delete(h.byNode, s.NodeID)
		} else {
			h.byNode[s.NodeID] = filtered
		}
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

func (s *Session) MarkBrowser() {
	s.mu.Lock()
	s.hasBrowser = true
	s.mu.Unlock()
}

func (s *Session) SendToAgent(frame []byte) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	select {
	case s.agent <- frame:
		return true
	default:
		return false
	}
}

func (s *Session) SendToBrowser(frame []byte) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	select {
	case s.browser <- frame:
		return true
	default:
		return false
	}
}

func (s *Session) AgentCh() <-chan []byte { return s.agent }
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
