package users

import (
	"context"
	"sync"

	"github.com/redstone-md/veil/core/internal/panelsync"
)

// Sessions tracks the live sessions of each user on this node so a
// revoked user, or a removed device, can be cut off immediately instead of
// at next reconnect.
type Sessions struct {
	mu   sync.Mutex
	next uint64
	byID map[string]map[uint64]liveSession
}

// liveSession is one registered session: the device whose slot it holds
// ("" when it holds none), whether it is limited, and how to end it.
type liveSession struct {
	device  string
	limited bool
	cancel  context.CancelFunc
}

func NewSessions() *Sessions {
	return &Sessions{byID: make(map[string]map[uint64]liveSession)}
}

// Add records a live session of userID; the returned func removes it.
// deviceID is the device whose slot the session holds, "" for a client that
// sent no device.
func (s *Sessions) Add(userID, deviceID string, cancel context.CancelFunc) (remove func()) {
	return s.add(userID, liveSession{device: deviceID, cancel: cancel})
}

// AddLimited records a limited session of userID: it holds no device slot,
// so only Close ends it.
func (s *Sessions) AddLimited(userID string, cancel context.CancelFunc) (remove func()) {
	return s.add(userID, liveSession{limited: true, cancel: cancel})
}

func (s *Sessions) add(userID string, l liveSession) (remove func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	id := s.next
	if s.byID[userID] == nil {
		s.byID[userID] = make(map[uint64]liveSession)
	}
	s.byID[userID][id] = l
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
	live := s.byID[userID]
	delete(s.byID, userID)
	s.mu.Unlock()
	for _, l := range live {
		l.cancel()
	}
	return len(live)
}

// CloseDevice cancels the user's live sessions that hold deviceID's slot
// and returns how many.
func (s *Sessions) CloseDevice(userID, deviceID string) int {
	if deviceID == "" {
		return 0
	}
	return s.closeWhere(userID, func(l liveSession) bool { return l.device == deviceID })
}

// CloseDeviceless cancels the user's sessions from clients that sent no
// device, limited ones aside, and returns how many.
func (s *Sessions) CloseDeviceless(userID string) int {
	return s.closeWhere(userID, func(l liveSession) bool { return l.device == "" && !l.limited })
}

func (s *Sessions) closeWhere(userID string, match func(liveSession) bool) int {
	s.mu.Lock()
	var cancels []context.CancelFunc
	for id, l := range s.byID[userID] {
		if match(l) {
			cancels = append(cancels, l.cancel)
			delete(s.byID[userID], id)
		}
	}
	if len(s.byID[userID]) == 0 {
		delete(s.byID, userID)
	}
	s.mu.Unlock()
	for _, c := range cancels {
		c()
	}
	return len(cancels)
}

// LiveDevices returns each device that holds a live session, once.
func (s *Sessions) LiveDevices() []panelsync.DeviceRef {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := make(map[panelsync.DeviceRef]bool)
	var out []panelsync.DeviceRef
	for userID, live := range s.byID {
		for _, l := range live {
			ref := panelsync.DeviceRef{UserID: userID, ID: l.device}
			if l.device != "" && !seen[ref] {
				seen[ref] = true
				out = append(out, ref)
			}
		}
	}
	return out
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
