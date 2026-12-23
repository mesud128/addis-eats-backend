package stream

import (
	"sync"
	"sync/atomic"

	"github.com/coder/websocket"
)

// Client represents an active WebSocket connection bound to a specific user.
type Client struct {
	UserID string
	Send   chan []byte
	Conn   *websocket.Conn
}

// Hub manages client connection registries and user-scoped real-time broadcasting.
type Hub struct {
	mu           sync.RWMutex
	clients      map[*Client]struct{}
	byUser       map[string]map[*Client]struct{}
	droppedCount int64
}

// NewHub initializes a new thread-safe client hub.
func NewHub() *Hub {
	return &Hub{
		clients: make(map[*Client]struct{}),
		byUser:  make(map[string]map[*Client]struct{}),
	}
}

// Add registers a new active client connection with the hub.
func (h *Hub) Add(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.clients[c] = struct{}{}
	if _, ok := h.byUser[c.UserID]; !ok {
		h.byUser[c.UserID] = make(map[*Client]struct{})
	}
	h.byUser[c.UserID][c] = struct{}{}
}

// Remove unregisters a client connection and closes its send channel.
func (h *Hub) Remove(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		if userClients, ok := h.byUser[c.UserID]; ok {
			delete(userClients, c)
			if len(userClients) == 0 {
				delete(h.byUser, c.UserID)
			}
		}
		close(c.Send)
	}
}

// ToUser broadcasts binary or JSON message payloads to all active connections for a given user ID.
// Non-Blocking Broadcast: Locks are released before attempting channel writes. If a client's send buffer
// is full, the client is dropped immediately to prevent slow networks from stalling API threads.
func (h *Hub) ToUser(userID string, msg []byte) {
	h.mu.RLock()
	userClients, ok := h.byUser[userID]
	if !ok || len(userClients) == 0 {
		h.mu.RUnlock()
		return
	}
	targets := make([]*Client, 0, len(userClients))
	for c := range userClients {
		targets = append(targets, c)
	}
	h.mu.RUnlock()

	for _, c := range targets {
		select {
		case c.Send <- msg:
		default:
			// Buffer full: increment drop metric and remove lagging client
			atomic.AddInt64(&h.droppedCount, 1)
			h.Remove(c)
		}
	}
}

// Metrics returns active connection counts and total dropped client statistics for monitoring.
func (h *Hub) Metrics() (openCount int, droppedTotal int64) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients), atomic.LoadInt64(&h.droppedCount)
}