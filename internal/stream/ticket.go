package stream

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

type TicketRecord struct {
	UserID    string
	ExpiresAt time.Time
}

// TicketStore maintains thread-safe, single-use WebSocket authentication tickets.
type TicketStore struct {
	mu      sync.Mutex
	tickets map[string]TicketRecord
}

// NewTicketStore initializes the in-memory ticket store.
func NewTicketStore() *TicketStore {
	return &TicketStore{
		tickets: make(map[string]TicketRecord),
	}
}

// Issue generates a single-use random ticket valid for 30 seconds.
func (s *TicketStore) Issue(userID string) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	ticket := "st_" + hex.EncodeToString(b)

	s.mu.Lock()
	defer s.mu.Unlock()

	s.tickets[ticket] = TicketRecord{
		UserID:    userID,
		ExpiresAt: time.Now().Add(30 * time.Second),
	}
	return ticket
}

// Consume validates and invalidates a ticket in a single atomic operation.
func (s *TicketStore) Consume(ticket string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.tickets[ticket]
	if !ok || time.Now().After(rec.ExpiresAt) {
		delete(s.tickets, ticket)
		return "", false
	}

	// Single-use guarantee: Delete immediately upon consumption
	delete(s.tickets, ticket)
	return rec.UserID, true
}