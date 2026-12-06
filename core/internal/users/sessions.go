package users

import (
	"context"
	"sync"
)

// Sessions tracks the live sessions of each user on this node so a
// revoked user can be cut off immediately instead of at next reconnect.
type Sessions struct {
	mu   sync.Mutex
	next uint64
	byID map[string]map[uint64]context.CancelFunc
}

func NewSessions() *Sessions {
	return &Sessions{byID: make(map[string]map[uint64]context.CancelFunc)}
}

// Add records a live session; the returned func removes it.
func (s *Sessions) Add(userID string, cancel context.CancelFunc) (remove func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	id := s.next
	if s.byID[userID] == nil {
		s.byID[userID] = make(map[uint64]context.CancelFunc)
	}
	s.byID[userID][id] = cancel
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.byID[userID], id)
		if len(s.byID[userID]) == 0 {
			delete(s.byID, userID)
		}
	}
}

// Close cancels every live session of the user and returns how many.
func (s *Sessions) Close(userID string) int {
	s.mu.Lock()
	cancels := s.byID[userID]
	delete(s.byID, userID)
	s.mu.Unlock()
	for _, c := range cancels {
		c()
	}
	return len(cancels)
}

// Count returns the number of live sessions across all users.
func (s *Sessions) Count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, m := range s.byID {
		n += len(m)
	}
	return n
}
