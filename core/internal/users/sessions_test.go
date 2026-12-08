package users

import (
	"context"
	"testing"

	"github.com/redstone-md/veil/core/internal/panelsync"
)

func TestSessionsCloseCancelsOnlyThatUser(t *testing.T) {
	s := NewSessions()
	ctxA1, cancelA1 := context.WithCancel(context.Background())
	ctxA2, cancelA2 := context.WithCancel(context.Background())
	ctxB, cancelB := context.WithCancel(context.Background())
	defer cancelA1()
	defer cancelA2()
	defer cancelB()
	s.Add("a", "d1", cancelA1)
	s.Add("a", "", cancelA2)
	s.Add("b", "d1", cancelB)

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

func TestSessionsCloseDeviceCancelsOnlyThatDevice(t *testing.T) {
	s := NewSessions()
	ctx1, cancel1 := context.WithCancel(context.Background())
	ctx2, cancel2 := context.WithCancel(context.Background())
	ctxOther, cancelOther := context.WithCancel(context.Background())
	ctxNone, cancelNone := context.WithCancel(context.Background())
	defer cancel1()
	defer cancel2()
	defer cancelOther()
	defer cancelNone()
	s.Add("a", "d1", cancel1)
	s.Add("a", "d1", cancel2)
	s.Add("a", "d2", cancelOther)
	s.Add("a", "", cancelNone)

	if n := s.CloseDevice("a", "d1"); n != 2 {
		t.Fatalf("CloseDevice = %d, want 2", n)
	}
	if ctx1.Err() == nil || ctx2.Err() == nil {
		t.Fatal("sessions of d1 must be cancelled")
	}
	if ctxOther.Err() != nil || ctxNone.Err() != nil {
		t.Fatal("other sessions of the user must stay live")
	}
	if got := s.Count(); got != 2 {
		t.Fatalf("Count() = %d, want 2", got)
	}
	want := []panelsync.DeviceRef{{UserID: "a", ID: "d2"}}
	if got := s.LiveDevices(); len(got) != 1 || got[0] != want[0] {
		t.Fatalf("LiveDevices() = %v, want %v", got, want)
	}
}

// A limited session holds no slot: closing devices, or the sessions without
// a device, leaves it alone, and only closing its user ends it.
func TestSessionsLimitedOnlyClosesWithItsUser(t *testing.T) {
	s := NewSessions()
	ctxLimited, cancelLimited := context.WithCancel(context.Background())
	ctxNone, cancelNone := context.WithCancel(context.Background())
	defer cancelLimited()
	defer cancelNone()
	s.AddLimited("a", cancelLimited)
	s.Add("a", "", cancelNone)

	if n := s.CloseDeviceless("a"); n != 1 || ctxNone.Err() == nil {
		t.Fatalf("CloseDeviceless = %d; want the session without a device closed", n)
	}
	if s.CloseDevice("a", "") != 0 || len(s.LiveDevices()) != 0 || ctxLimited.Err() != nil {
		t.Fatal("limited session touched by device closes or listed as a device")
	}
	if s.Count() != 1 || s.Close("a") != 1 || ctxLimited.Err() == nil {
		t.Fatal("closing the user must end the limited session")
	}
}

func TestSessionsRemove(t *testing.T) {
	s := NewSessions()
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	remove := s.Add("a", "d1", cancel)
	remove()
	if n := s.Close("a"); n != 0 {
		t.Fatalf("Close after remove = %d, want 0", n)
	}
	if s.Count() != 0 {
		t.Fatal("Count must be 0 after remove")
	}
}
