package store

import (
	"context"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
)

// A token's last use is written at most once a minute, whatever address
// it comes from, so a client that hops addresses cannot turn every request
// into a write.
func TestTouchAPITokenAtMostOnceAMinute(t *testing.T) {
	ctx, s, now := context.Background(), openStore(t), time.Unix(1_800_000_000, 0)
	mustAdmin(t, s, "root", authz.RoleOwner)
	tok, _, err := s.CreateAPIToken(ctx, APIToken{Name: "ci", Scopes: []authz.Permission{authz.UsersRead}, CreatedBy: "root"}, now)
	if err != nil {
		t.Fatal(err)
	}
	lastUse := func() (time.Time, string) {
		t.Helper()
		list, err := s.ListAPITokens(ctx)
		if err != nil || len(list) != 1 || list[0].LastUsedAt == nil {
			t.Fatalf("tokens = %+v, %v", list, err)
		}
		return *list[0].LastUsedAt, list[0].LastUsedIP
	}
	for _, use := range []struct {
		after time.Duration
		ip    string
	}{{0, "192.0.2.1"}, {10 * time.Second, "192.0.2.2"}, {time.Minute, "192.0.2.3"}} {
		if err := s.TouchAPIToken(ctx, tok.ID, use.ip, now.Add(use.after)); err != nil {
			t.Fatal(err)
		}
	}
	if at, ip := lastUse(); !at.Equal(now.Add(time.Minute)) || ip != "192.0.2.3" {
		t.Fatalf("last use %v from %s, want the use a minute later", at, ip)
	}
	if err := s.TouchAPIToken(ctx, tok.ID, "192.0.2.4", now.Add(70*time.Second)); err != nil {
		t.Fatal(err)
	}
	if at, ip := lastUse(); !at.Equal(now.Add(time.Minute)) || ip != "192.0.2.3" {
		t.Fatalf("a new address ten seconds on was written: %v from %s", at, ip)
	}
}
