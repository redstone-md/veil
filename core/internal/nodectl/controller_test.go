package nodectl_test

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"github.com/redstone-md/veil/core/internal/applog"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/nodectl"
	"github.com/redstone-md/veil/core/internal/nodeprofile"
	"github.com/redstone-md/veil/core/internal/panelsync"
)

func yaml() *config.ServerConfig {
	return &config.ServerConfig{
		Transports:    []config.ServerTransport{{Type: config.TransportQUIC, Listen: ":443"}},
		StaticKeyPath: "/k", UserDBPath: "/db",
	}
}

func profile(rev int64, listen string) *panelsync.Profile {
	return &panelsync.Profile{ID: "prof-1", Revision: rev, Settings: nodeprofile.Settings{
		Transports: []nodeprofile.Transport{{Type: "quic", Listen: listen}},
	}}
}

func reloaded(c *nodectl.Controller) bool {
	select {
	case <-c.Reload():
		return true
	default:
		return false
	}
}

func TestProfileAppliesFailsBackAndSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "node-state.json")
	c, err := nodectl.Open(path, yaml())
	if err != nil {
		t.Fatal(err)
	}
	cfg, p := c.Config()
	c.Bound(p, nil)
	if p != nil || cfg.Transports[0].Listen != ":443" || *c.Status() != (panelsync.ProfileStatus{}) {
		t.Fatal("a node without a profile does not run its YAML")
	}

	c.SetProfile(profile(1, ":8443"))
	if !reloaded(c) {
		t.Fatal("a new profile did not ask for the listeners to be rebuilt")
	}
	cfg, p = c.Config()
	if cfg.Transports[0].Listen != ":8443" {
		t.Fatalf("listen = %s, want the profile's", cfg.Transports[0].Listen)
	}
	c.Bound(p, errors.New("address already in use"))
	if st := c.Status(); st.Revision != 1 || !strings.Contains(st.Error, "in use") {
		t.Fatalf("status = %+v, want revision 1 failed", st)
	}
	if cfg, _ = c.Config(); cfg.Transports[0].Listen != ":443" {
		t.Fatal("a profile that failed to bind is still used")
	}
	c.SetProfile(profile(1, ":8443"))
	if reloaded(c) {
		t.Fatal("the failed revision was tried again")
	}

	c.SetProfile(profile(2, ":9443"))
	_, p = c.Config()
	c.Bound(p, nil)
	if st := c.Status(); st.Revision != 2 || st.Error != "" {
		t.Fatalf("status = %+v, want revision 2 applied", st)
	}

	again, err := nodectl.Open(path, yaml())
	if err != nil {
		t.Fatal(err)
	}
	if cfg, _ = again.Config(); cfg.Transports[0].Listen != ":9443" {
		t.Fatal("the profile did not survive a restart")
	}
}

func TestInvalidProfileIsReportedWithoutReload(t *testing.T) {
	c, err := nodectl.Open(filepath.Join(t.TempDir(), "s.json"), yaml())
	if err != nil {
		t.Fatal(err)
	}
	c.SetProfile(profile(1, "nonsense"))
	if reloaded(c) || c.Status().Error == "" {
		t.Fatalf("status = %+v; an invalid profile must fail without touching the listeners", c.Status())
	}
}

// A profile the YAML refuses leaves the node on the profile it runs, also
// after a restart, and is not checked again until its revision changes.
func TestInvalidProfileKeepsTheRunningOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.json")
	c, err := nodectl.Open(path, yaml())
	if err != nil {
		t.Fatal(err)
	}
	c.SetProfile(profile(1, ":8443"))
	_, p := c.Config()
	c.Bound(p, nil)
	reloaded(c)

	c.SetProfile(profile(2, "nonsense"))
	if reloaded(c) {
		t.Fatal("an invalid profile rebuilt the listeners")
	}
	if st := c.Status(); st.Revision != 2 || st.Error == "" {
		t.Fatalf("status = %+v, want revision 2 failed", st)
	}
	again, err := nodectl.Open(path, yaml())
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []*nodectl.Controller{c, again} {
		if cfg, _ := n.Config(); cfg.Transports[0].Listen != ":8443" {
			t.Fatalf("listen = %s, want revision 1's", cfg.Transports[0].Listen)
		}
	}
	again.SetProfile(profile(2, "nonsense"))
	if reloaded(again) || again.Status().Revision != 2 {
		t.Fatalf("the refused revision was handled again: %+v", again.Status())
	}
}

func TestCommandResultsWaitForThePanelAcrossRestarts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.json")
	c, _ := nodectl.Open(path, yaml())
	restarted := false
	c.Restart = func() { restarted = true }
	c.Run(panelsync.Command{ID: "c1", Kind: panelsync.CommandDrain})
	c.Run(panelsync.Command{ID: "c2", Kind: panelsync.CommandRestart})
	c.Run(panelsync.Command{ID: "c3", Kind: panelsync.CommandUpdate})
	if !restarted || !c.Draining() {
		t.Fatal("restart or drain did not happen")
	}

	again, _ := nodectl.Open(path, yaml())
	res := again.Results()
	if len(res) != 3 || res[1].Status != panelsync.ResultOK || res[2].Status != panelsync.ResultUnsupported {
		t.Fatalf("results after restart = %+v", res)
	}
	if !again.Draining() {
		t.Fatal("draining was lost on restart")
	}
	again.Delivered(res[:2])
	if left := again.Results(); len(left) != 1 || left[0].ID != "c3" {
		t.Fatalf("results left = %+v, want c3", left)
	}
}

func TestLogsAreRedactedAndCapped(t *testing.T) {
	j := applog.New(nodectl.JournalBytes)
	fmt.Fprintf(j, "INFO joined token=vjt1.abcdef peer=203.0.113.7:5555 user=alice\n")
	for i := range 3000 {
		fmt.Fprintf(j, "INFO line %d %s\n", i, strings.Repeat("x", 40))
	}
	out := nodectl.Tail(j, 0)
	if n := strings.Count(out, "\n"); n != nodectl.DefaultLogLines {
		t.Fatalf("lines = %d, want %d", n, nodectl.DefaultLogLines)
	}
	if !strings.HasSuffix(out, "line 2999 "+strings.Repeat("x", 40)+"\n") {
		t.Fatal("the newest line is not last")
	}
	if out = nodectl.Tail(j, nodectl.MaxLogLines); len(out) > nodectl.MaxLogBytes {
		t.Fatalf("answer is %d bytes, over the cap", len(out))
	}

	j = applog.New(4096)
	fmt.Fprintf(j, "WARN auth rejected token=vjt1.abc.def peer=203.0.113.7:5555 target=\"example.com:443\"\n")
	out = nodectl.Tail(j, 10)
	for _, leak := range []string{"vjt1", "203.0.113.7", "example.com"} {
		if strings.Contains(out, leak) {
			t.Fatalf("log answer %q leaks %q", out, leak)
		}
	}
}

// A profile whose Reality target names a node-local service is refused
// before it is taken, the way an invalid one is.
func TestProfileWithALocalTargetIsRefused(t *testing.T) {
	c, err := nodectl.Open(filepath.Join(t.TempDir(), "s.json"), yaml())
	if err != nil {
		t.Fatal(err)
	}
	c.SetProfile(&panelsync.Profile{ID: "prof-1", Revision: 1, Settings: nodeprofile.Settings{
		Transports: []nodeprofile.Transport{{Type: "reality", Listen: ":443", TargetSNI: "www.example.com", TargetAddr: "localhost:6060"}},
	}})
	if st := c.Status(); reloaded(c) || st.Revision != 1 || !strings.Contains(st.Error, "own networks") {
		t.Fatalf("status = %+v; a profile splicing probes to localhost must fail without touching the listeners", st)
	}
}

// Reality target names resolve through Lookup: an answer in the node's own
// networks refuses the profile, a public one lets it through.
func TestProfileTargetsResolveThroughLookup(t *testing.T) {
	c, err := nodectl.Open(filepath.Join(t.TempDir(), "s.json"), yaml())
	if err != nil {
		t.Fatal(err)
	}
	answer := netip.MustParseAddr("10.1.2.3")
	c.Lookup = func(context.Context, string, string) ([]netip.Addr, error) { return []netip.Addr{answer}, nil }
	reality := func(rev int64) *panelsync.Profile {
		return &panelsync.Profile{ID: "prof-1", Revision: rev, Settings: nodeprofile.Settings{
			Transports: []nodeprofile.Transport{{Type: "reality", Listen: ":443", TargetSNI: "www.example.com"}},
		}}
	}
	c.SetProfile(reality(1))
	if st := c.Status(); reloaded(c) || !strings.Contains(st.Error, "own networks") {
		t.Fatalf("status = %+v, want the private answer refused", st)
	}
	answer = netip.MustParseAddr("203.0.113.10")
	c.SetProfile(reality(2))
	if _, p := c.Config(); !reloaded(c) || p == nil || p.Revision != 2 {
		t.Fatalf("profile = %+v, want revision 2 taken", p)
	}
}

// A kept profile the YAML no longer takes, edited since, is reported
// failed as the node starts, before anything asks for its configuration,
// and the node runs its YAML.
func TestProfileTheNewYAMLRefusesFailsAtStart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.json")
	c, err := nodectl.Open(path, yaml())
	if err != nil {
		t.Fatal(err)
	}
	c.SetProfile(profile(1, ":8443"))

	edited := yaml()
	edited.Upstreams = []config.UpstreamConfig{{Name: "exit", Link: "veil://exit"}}
	edited.Transports = append(edited.Transports, config.ServerTransport{Type: config.TransportQUIC, Listen: ":8443", Tunnel: true})
	again, err := nodectl.Open(path, edited)
	if err != nil {
		t.Fatal(err)
	}
	if st := again.Status(); st.Revision != 1 || !strings.Contains(st.Error, "8443") {
		t.Fatalf("status = %+v, want revision 1 failed on the port the YAML now holds", st)
	}
	if cfg, p := again.Config(); p != nil || len(cfg.Transports) != 2 {
		t.Fatalf("config = %+v with profile %v, want the YAML alone", cfg.Transports, p)
	}
}

// Draining, the profile and pending results belong to the panel that set
// them: a node that joins as another node, of another panel or after being
// removed, starts without them, at once and after a restart.
func TestJoiningAsAnotherNodeDropsControlState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.json")
	c, err := nodectl.Open(path, yaml())
	if err != nil {
		t.Fatal(err)
	}
	c.Joined("n1")
	c.SetProfile(profile(1, ":8443"))
	_, p := c.Config()
	c.Bound(p, nil)
	reloaded(c)
	c.Run(panelsync.Command{ID: "c1", Kind: panelsync.CommandDrain})

	same, err := nodectl.Open(path, yaml())
	if err != nil {
		t.Fatal(err)
	}
	same.Joined("n1")
	if !same.Draining() || len(same.Results()) != 1 {
		t.Fatal("a restart as the same node dropped its control state")
	}

	c.Joined("n2")
	if !reloaded(c) {
		t.Fatal("dropping the profile did not rebuild the listeners")
	}
	moved, err := nodectl.Open(path, yaml())
	if err != nil {
		t.Fatal(err)
	}
	moved.Joined("n2")
	for _, n := range []*nodectl.Controller{c, moved} {
		cfg, p := n.Config()
		if n.Draining() || len(n.Results()) != 0 || p != nil || cfg.Transports[0].Listen != ":443" {
			t.Fatalf("draining %v, results %v, profile %v: the old panel's state survived", n.Draining(), n.Results(), p)
		}
	}
}
