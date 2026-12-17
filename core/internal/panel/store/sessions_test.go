package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
)

func TestAdminSessions(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	if err := s.CreateAdmin(ctx, "root", "hunter2!", authz.RoleOwner); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	open := func() string {
		tok, err := s.OpenSession(ctx, "root", authz.RoleOwner, StageFull, now, now.Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	keep, other := open(), open()
	if ss, err := s.Session(ctx, keep, now); err != nil || ss.Admin != "root" || ss.Role != authz.RoleOwner {
		t.Fatalf("session = %+v, %v", ss, err)
	}
	if _, err := s.Session(ctx, keep, now.Add(time.Hour)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired session: %v, want ErrNotFound", err)
	}
	if err := s.RevokeSessions(ctx, "root", keep); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Session(ctx, other, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoked session: %v, want ErrNotFound", err)
	}
	if err := s.CloseSession(ctx, keep); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Session(ctx, keep, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("closed session: %v, want ErrNotFound", err)
	}
}
