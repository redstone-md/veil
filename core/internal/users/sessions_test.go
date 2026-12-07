package users

import (
	"context"
	"testing"
)

func TestSessionsCloseCancelsOnlyThatUser(t *testing.T) {
	s := NewSessions()
	ctxA1, cancelA1 := context.WithCancel(context.Background())
	ctxA2, cancelA2 := context.WithCancel(context.Background())
	ctxB, cancelB := context.WithCancel(context.Background())
	defer cancelA1()
	defer cancelA2()
	defer cancelB()
	s.Add("a", cancelA1)
	s.Add("a", cancelA2)
	s.Add("b", cancelB)

	if n := s.Close("a"); n != 2 {
		t.Fatalf("Close(a) = %d, want 2", n)
	}
	if ctxA1.Err() == nil || ctxA2.Err() == nil {
		t.Fatal("sessions of a must be cancelled")
	}
	if ctxB.Err() != nil {
		t.Fatal("session of b must stay live")
	}
	if got := s.Count(); got != 1 {
		t.Fatalf("Count() = %d, want 1", got)
	}
}

func TestSessionsRemove(t *testing.T) {
	s := NewSessions()
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	remove := s.Add("a", cancel)
	remove()
	if n := s.Close("a"); n != 0 {
		t.Fatalf("Close after remove = %d, want 0", n)
	}
	if s.Count() != 0 {
		t.Fatal("Count must be 0 after remove")
	}
}
