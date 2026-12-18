package notify

import (
	"slices"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/panelsync"
)

// A node's traffic alert and cap each fire once per cap period, however
// often the panel checks, and again in the next period.
func TestNodeTrafficEventsOncePerPeriod(t *testing.T) {
	f := newFixture(t)
	rc := newReceiver(t)
	f.channel(store.Channel{Kind: store.ChannelWebhook, Name: "hook", URL: rc.URL, AllowPrivate: true,
		Events: []string{NodeTrafficAlert, NodeTrafficCapReached}})
	u, err := f.st.CreateUser(f.ctx, store.User{Name: "alice", PubkeyB64: "pk", PrivkeySealed: []byte("k")})
	if err != nil {
		t.Fatal(err)
	}
	n := f.node("n1")
	capBytes, alert := int64(1000), 80
	if _, err := f.st.SetNodeDetails(f.ctx, n.ID, store.NodeDetails{TrafficCapBytes: &capBytes, TrafficAlertPct: &alert,
		TrafficResetDay: 1, Multiplier: 1}, f.now); err != nil {
		t.Fatal(err)
	}
	seq := int64(0)
	use := func(bytes int64) {
		t.Helper()
		seq++
		req := panelsync.PollRequest{Seq: seq, Usage: map[string]int64{u.ID: bytes}, Info: panelsync.NodeInfo{Version: "v1.2.0"}}
		if _, err := f.st.RecordPoll(f.ctx, n.ID, req, "", f.now); err != nil {
			t.Fatal(err)
		}
	}
	use(850)
	f.check()
	f.check()
	if got := rc.types(t); !slices.Equal(got, []string{NodeTrafficAlert}) {
		t.Fatalf("at 85%% got %v, want one node.traffic_alert", got)
	}
	use(200)
	f.check()
	f.check()
	want := []string{NodeTrafficAlert, NodeTrafficCapReached}
	if got := rc.types(t); !slices.Equal(got, want) {
		t.Fatalf("past the cap got %v, want %v", got, want)
	}
	f.now = time.Date(2027, 1, 1, 0, 5, 0, 0, time.UTC)
	use(900)
	f.check()
	if got := rc.types(t); !slices.Equal(got, append(want, NodeTrafficAlert)) {
		t.Errorf("in the next period got %v, want a new alert", got)
	}
}
