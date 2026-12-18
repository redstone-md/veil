package backup

import (
	"testing"
	"time"
)

// The backup list reads the status while a snapshot is being taken.
func TestStatusDoesNotWaitForASnapshot(t *testing.T) {
	s := &Scheduler{}
	s.mu.Lock() // as BackUp holds it for the whole snapshot
	defer s.mu.Unlock()
	done := make(chan Status)
	go func() { done <- s.Status() }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Status waited for the running snapshot")
	}
}
