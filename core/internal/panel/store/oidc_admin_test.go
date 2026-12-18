package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
)

// An admin made for an identity-provider account is created with the
// account linked, or not at all: when the link fails, no admin is left
// whose name would be taken for good.
func TestCreateLinkedAdminIsAllOrNothing(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	if err := s.CreateAdmin(ctx, "bob", "password1", authz.RoleViewer); err != nil {
		t.Fatal(err)
	}
	taken := Identity{Admin: "bob", Issuer: "https://idp.example", Subject: "sub-1"}
	if err := s.LinkIdentity(ctx, taken, time.Now()); err != nil {
		t.Fatal(err)
	}

	err := s.CreateLinkedAdmin(ctx, "dave", "password1", authz.RoleViewer, nil, taken, time.Now())
	if !errors.Is(err, ErrIdentityLinked) {
		t.Fatalf("link taken identity: %v, want ErrIdentityLinked", err)
	}
	if _, err := s.GetAdmin(ctx, "dave"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("admin left after a failed link: %v", err)
	}

	fresh := Identity{Issuer: "https://idp.example", Subject: "sub-2", Email: "dave@example.com"}
	if err := s.CreateLinkedAdmin(ctx, "dave", "password1", authz.RoleViewer, nil, fresh, time.Now()); err != nil {
		t.Fatal(err)
	}
	a, err := s.AdminByIdentity(ctx, fresh.Issuer, fresh.Subject, time.Now())
	if err != nil || a.Username != "dave" || a.Role != authz.RoleViewer {
		t.Errorf("linked admin = %+v, %v", a, err)
	}
	if err := s.CreateLinkedAdmin(ctx, "dave", "password1", authz.RoleViewer, nil,
		Identity{Issuer: "https://idp.example", Subject: "sub-3"}, time.Now()); !errors.Is(err, ErrDuplicateName) {
		t.Errorf("taken name: %v, want ErrDuplicateName", err)
	}
}
