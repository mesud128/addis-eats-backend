package order

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"sync"
	"time"
)

type MemoryStore struct {
	mu     sync.RWMutex
	orders map[string]*Order
}

func NewMemoryStore() Store {
	return &MemoryStore{
		orders: make(map[string]*Order),
	}
}

// newID generates cryptographically random hex IDs (`o-a1b2`).
// SECURITY NOTE: Avoid sequential integer IDs (1, 2, 3). Sequential IDs create
// Insecure Direct Object Reference (IDOR) vulnerabilities where attackers iterate through order IDs.
func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return fmt.Sprintf("o-%s", hex.EncodeToString(b))
}

func (s *MemoryStore) Create(o *Order) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for {
		o.ID = newID()
		if _, exists := s.orders[o.ID]; !exists {
			break
		}
	}
	o.PlacedAt = time.Now().UTC()
	s.orders[o.ID] = o
	return nil
}

func (s *MemoryStore) ByID(id string) (Order, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	o, ok := s.orders[id]
	if !ok {
		return Order{}, ErrNotFound
	}
	return *o, nil
}

// UpdateStatus validates transitions and mutates order status atomically under a write-lock.
func (s *MemoryStore) UpdateStatus(id string, newStatus Status) (Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	o, ok := s.orders[id]
	if !ok {
		return Order{}, ErrNotFound
	}

	// Verify workflow transition rules
	if !isValidTransition(o.Status, newStatus) {
		return Order{}, fmt.Errorf("cannot transition from %s to %s: %w", o.Status, newStatus, ErrIllegalTransition)
	}

	o.Status = newStatus
	return *o, nil
}

// Page filters stored orders based on JWT scope and returns the requested page slice.
func (s *MemoryStore) Page(f Filter, page, limit int) ([]Order, int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var filtered []Order
	for _, o := range s.orders {
		if f.UserID != "" && o.UserID != f.UserID {
			continue
		}
		if f.CourierID != "" && o.CourierID != f.CourierID && o.CourierID != "" {
			continue
		}
		if f.Status != "" && o.Status.String() != f.Status {
			continue
		}
		filtered = append(filtered, *o)
	}

	total := len(filtered)
	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].PlacedAt.Equal(filtered[j].PlacedAt) {
			return filtered[i].ID < filtered[j].ID
		}
		return filtered[i].PlacedAt.Before(filtered[j].PlacedAt)
	})

	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 1
	}
	start := (page - 1) * limit
	if start >= total {
		return []Order{}, total, nil
	}

	end := start + limit
	if end > total {
		end = total
	}

	return filtered[start:end], total, nil
}

func isValidTransition(from, to Status) bool {
	switch from {
	case StatusPlaced:
		return to == StatusPreparing || to == StatusCancelled
	case StatusPreparing:
		return to == StatusDispatched || to == StatusCancelled
	case StatusDispatched:
		return to == StatusDelivered
	default:
		return false
	}
}
