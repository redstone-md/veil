package store

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
)

func mustAdmin(t *testing.T, s *Store, name string, role authz.Role) {
	t.Helper()
	if err := s.CreateAdmin(context.Background(), name, "password1", role); err != nil {
		t.Fatal(err)
	}
}

// A challenge finishes once; tries stop at the limit; an expired one is gone.
func TestChallenges(t *testing.T) {
	ctx, s, now := context.Background(), openStore(t), time.Unix(1_800_000_000, 0)
	tok, err := s.NewChallenge(ctx, Challenge{Kind: "mfa", Admin: "root", Data: []byte(`{"a":1}`)}, now, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PeekChallenge(ctx, tok, "oidc", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other kind: %v", err)
	}
	for i := 1; i <= 2; i++ {
		c, err := s.TryChallenge(ctx, tok, "mfa", 2, now)
		if err != nil || c.Admin != "root" || c.Attempts != i || string(c.Data) != `{"a":1}` {
			t.Fatalf("try %d = %+v, %v", i, c, err)
		}
	}
	if _, err := s.TryChallenge(ctx, tok, "mfa", 2, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("third try: %v, want ErrNotFound", err)
	}
	if _, err := s.TakeChallenge(ctx, tok, "mfa", now.Add(time.Minute)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired take: %v", err)
	}
	if _, err := s.TakeChallenge(ctx, tok, "mfa", now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TakeChallenge(ctx, tok, "mfa", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second take: %v, want ErrNotFound", err)
	}
}

// A TOTP step is accepted once, and a recovery code is spent once.
func TestTOTPStepsAndRecoveryCodes(t *testing.T) {
	ctx, s, now := context.Background(), openStore(t), time.Unix(1_800_000_000, 0)
	mustAdmin(t, s, "root", authz.RoleOwner)
	if err := s.StartTOTP(ctx, "root", []byte("sealed"), now); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.UseTOTPStep(ctx, "root", 10); err != nil || ok {
		t.Fatalf("pending secret accepted a code: %v %v", ok, err)
	}
	if err := s.ConfirmTOTP(ctx, "root", 10, []string{"code-a", "code-b"}); err != nil {
		t.Fatal(err)
	}
	if err := s.StartTOTP(ctx, "root", []byte("other"), now); !errors.Is(err, ErrTOTPEnabled) {
		t.Fatalf("restart while on: %v", err)
	}
	for step, want := range map[int64]bool{10: false, 9: false, 11: true} {
		if ok, err := s.UseTOTPStep(ctx, "root", step); err != nil || ok != want {
			t.Errorf("step %d: %v %v, want %v", step, ok, err, want)
		}
	}
	for i, want := range []bool{true, false} {
		if ok, err := s.UseRecoveryCode(ctx, "root", "code-a", now); err != nil || ok != want {
			t.Errorf("recovery use %d: %v %v", i, ok, err)
		}
	}
	if f, err := s.SecondFactorsOf(ctx, "root"); err != nil || !f.TOTP {
		t.Fatalf("factors = %+v, %v", f, err)
	}
	if err := s.RemoveTOTP(ctx, "root"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.UseRecoveryCode(ctx, "root", "code-b", now); ok {
		t.Error("recovery code outlived TOTP")
	}
}

func TestPasskeysAndHandles(t *testing.T) {
	ctx, s, now := context.Background(), openStore(t), time.Unix(1_800_000_000, 0)
	mustAdmin(t, s, "root", authz.RoleOwner)
	h1, err := s.WebAuthnHandle(ctx, "root")
	if err != nil || len(h1) != 32 {
		t.Fatalf("handle %x, %v", h1, err)
	}
	if h2, _ := s.WebAuthnHandle(ctx, "root"); !bytes.Equal(h1, h2) {
		t.Fatal("handle changed")
	}
	if a, err := s.AdminByWebAuthnHandle(ctx, h1); err != nil || a.Username != "root" {
		t.Fatalf("by handle = %+v, %v", a, err)
	}
	pk, err := s.AddPasskey(ctx, Passkey{Admin: "root", CredentialID: []byte{1}, Name: "laptop", Credential: []byte("{}")}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddPasskey(ctx, Passkey{Admin: "root", CredentialID: []byte{1}, Name: "again", Credential: []byte("{}")}, now); !errors.Is(err, ErrDuplicateKey) {
		t.Fatalf("duplicate credential: %v", err)
	}
	if err := s.UsePasskey(ctx, "root", []byte{1}, []byte(`{"n":2}`), now); err != nil {
		t.Fatal(err)
	}
	list, err := s.Passkeys(ctx, "root")
	if err != nil || len(list) != 1 || list[0].LastUsed == nil || string(list[0].Credential) != `{"n":2}` {
		t.Fatalf("passkeys = %+v, %v", list, err)
	}
	if ok, _ := s.OwnerCanSignInWithoutPassword(ctx, ""); !ok {
		t.Error("an owner with a passkey can sign in without a password")
	}
	guard := PasswordlessGuard{Active: true}
	if err := s.RemovePasskey(ctx, "root", pk.ID, guard); !errors.Is(err, ErrNoOwnerSignIn) {
		t.Fatalf("delete the last owner passkey with passwords off: %v", err)
	}
	if err := s.RemovePasskey(ctx, "root", pk.ID, PasswordlessGuard{}); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.OwnerCanSignInWithoutPassword(ctx, ""); ok {
		t.Error("no passkey left")
	}
}

func TestIdentities(t *testing.T) {
	ctx, s, now := context.Background(), openStore(t), time.Unix(1_800_000_000, 0)
	mustAdmin(t, s, "root", authz.RoleOwner)
	mustAdmin(t, s, "ops", authz.RoleOperator)
	id := Identity{Admin: "root", Issuer: "https://idp", Subject: "42", Email: "r@example.com"}
	if err := s.LinkIdentity(ctx, id, now); err != nil {
		t.Fatal(err)
	}
	id.Admin = "ops"
	if err := s.LinkIdentity(ctx, id, now); !errors.Is(err, ErrIdentityLinked) {
		t.Fatalf("link to another admin: %v", err)
	}
	a, err := s.AdminByIdentity(ctx, "https://idp", "42", now)
	if err != nil || a.Username != "root" {
		t.Fatalf("by identity = %+v, %v", a, err)
	}
	if ok, _ := s.OwnerCanSignInWithoutPassword(ctx, "https://idp"); !ok {
		t.Error("an owner with a linked identity can sign in without a password")
	}
	if ok, _ := s.OwnerCanSignInWithoutPassword(ctx, "https://other"); ok {
		t.Error("the identity is at another provider")
	}
	list, _ := s.Identities(ctx, "root")
	if len(list) != 1 || list[0].LastLogin == nil {
		t.Fatalf("identities = %+v", list)
	}
	if err := s.UnlinkIdentity(ctx, "ops", list[0].ID, PasswordlessGuard{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unlink another admin's identity: %v", err)
	}
}

func TestAuthSettingsRoundTrip(t *testing.T) {
	ctx, s := context.Background(), openStore(t)
	if a, err := s.GetAuthSettings(ctx); err != nil || a.Require2FA || a.PasswordLoginOff || len(a.OIDC) != 0 {
		t.Fatalf("defaults = %+v, %v", a, err)
	}
	want := AuthSettings{Require2FA: true, PasswordLoginOff: true, OIDC: []byte(`{"enabled":true}`)}
	if err := s.SaveAuthSettings(ctx, want); err != nil {
		t.Fatal(err)
	}
	if err := s.AllowPasswordLogin(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetAuthSettings(ctx)
	if err != nil || !got.Require2FA || got.PasswordLoginOff || string(got.OIDC) != `{"enabled":true}` {
		t.Fatalf("settings = %+v, %v", got, err)
	}
}
