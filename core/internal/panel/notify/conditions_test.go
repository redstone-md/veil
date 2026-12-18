package notify

import (
	"slices"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// A user inside the warning window gets one user.expiring however often
// the panel checks, and another once their expiry moves.
func TestExpiryWarningFiresOncePerExpiry(t *testing.T) {
	f := newFixture(t)
	rc := newReceiver(t)
	f.channel(store.Channel{Kind: store.ChannelWebhook, Name: "hook", URL: rc.URL, AllowPrivate: true,
		Events: []string{UserExpiring}})
	expires := f.now.Add(50 * time.Hour)
	u, err := f.st.CreateUser(f.ctx, store.User{Name: "alice", PubkeyB64: "pk", PrivkeySealed: []byte("k"), ExpiresAt: &expires})
	if err != nil {
		t.Fatal(err)
	}
	f.check()
	f.now = f.now.Add(time.Hour)
	f.check()
	if got := rc.types(t); !slices.Equal(got, []string{UserExpiring}) {
		t.Fatalf("after two checks got %v, want one user.expiring", got)
	}

	later := expires.Add(12 * time.Hour)
	if _, err := f.st.UpdateUser(f.ctx, store.AllWorkspaces(), u.ID, f.now, func(u *store.User) error { u.ExpiresAt = &later; return nil }); err != nil {
		t.Fatal(err)
	}
	f.check()
	if got := rc.types(t); len(got) != 2 {
		t.Errorf("after the expiry moved got %v, want a second warning", got)
	}
}

// A node that stops polling is announced offline once it has been silent
// past the threshold, once, and online when it polls again.
func TestNodeOfflineAfterThresholdAndOnlineOnRecovery(t *testing.T) {
	f := newFixture(t)
	rc := newReceiver(t)
	f.channel(store.Channel{Kind: store.ChannelWebhook, Name: "hook", URL: rc.URL, AllowPrivate: true})
	n := f.node("n1")

	f.now = f.now.Add(4 * time.Minute)
	f.check()
	if got := rc.types(t); len(got) != 0 {
		t.Fatalf("within the threshold got %v", got)
	}
	f.now = f.now.Add(2 * time.Minute)
	f.check()
	f.now = f.now.Add(time.Minute)
	f.check()
	if got := rc.types(t); !slices.Equal(got, []string{NodeOffline}) {
		t.Fatalf("past the threshold got %v, want one node.offline", got)
	}

	f.poll(n, 1)
	f.check()
	f.check()
	if got := rc.types(t); !slices.Equal(got, []string{NodeOffline, NodeOnline}) {
		t.Errorf("after the node came back got %v, want node.online once", got)
	}
}
