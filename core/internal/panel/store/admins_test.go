package store

import (
	"context"
	"errors"
	"testing"

	"github.com/redstone-md/veil/core/internal/panel/authz"
)

// A password signs in only while it is current and the login is enabled;
// a wrong password, an unknown user and a disabled login fail alike.
func TestAdminCredentials(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	if err := s.CreateAdmin(ctx, "root", "pw1", authz.RoleOwner); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateAdmin(ctx, "root", "pw2", authz.RoleViewer); !errors.Is(err, ErrDuplicateName) {
		t.Fatalf("duplicate admin: %v", err)
	}
	if a, err := s.VerifyAdmin(ctx, "root", "pw1"); err != nil || a.Role != authz.RoleOwner {
		t.Fatalf("verify: %+v %v", a, err)
	}
	_, wrongPw := s.VerifyAdmin(ctx, "root", "nope")
	_, unknown := s.VerifyAdmin(ctx, "ghost", "pw1")
	if !errors.Is(wrongPw, ErrBadCredentials) || wrongPw != unknown {
		t.Fatalf("wrong password %v, unknown user %v; want the same error", wrongPw, unknown)
	}
	if err := s.SetAdminPassword(ctx, "root", "pw3"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.VerifyAdmin(ctx, "root", "pw1"); err == nil {
		t.Fatal("old password still works")
	}
	if err := s.CreateAdmin(ctx, "ops", "pw4", authz.RoleOperator); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateAdmin(ctx, "ops", PasswordlessGuard{}, func(a *Admin) { a.Disabled = true }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.VerifyAdmin(ctx, "ops", "pw4"); !errors.Is(err, ErrBadCredentials) {
		t.Fatalf("disabled admin signed in: %v", err)
	}
	if err := s.SetAdminPassword(ctx, "ghost", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("set unknown admin: %v", err)
	}
}

// The last enabled owner can be neither demoted, disabled nor removed.
func TestLastOwnerStays(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	for name, role := range map[string]authz.Role{"root": authz.RoleOwner, "co": authz.RoleOwner} {
		if err := s.CreateAdmin(ctx, name, "password1", role); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.UpdateAdmin(ctx, "co", PasswordlessGuard{}, func(a *Admin) { a.Role = authz.RoleAdmin }); err != nil {
		t.Fatalf("demote one of two owners: %v", err)
	}
	for what, err := range map[string]error{
		"demote":  second(s.UpdateAdmin(ctx, "root", PasswordlessGuard{}, func(a *Admin) { a.Role = authz.RoleViewer })),
		"disable": second(s.UpdateAdmin(ctx, "root", PasswordlessGuard{}, func(a *Admin) { a.Disabled = true })),
		"delete":  s.DeleteAdmin(ctx, "root", PasswordlessGuard{}),
	} {
		if !errors.Is(err, ErrLastOwner) {
			t.Errorf("%s the last owner: %v, want ErrLastOwner", what, err)
		}
	}
	if a, err := s.GetAdmin(ctx, "root"); err != nil || a.Role != authz.RoleOwner || a.Disabled {
		t.Fatalf("last owner changed: %+v %v", a, err)
	}
}

func second[T any](_ T, err error) error { return err }
