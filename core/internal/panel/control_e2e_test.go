package panel

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"github.com/redstone-md/veil/core/internal/applog"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/nodectl"
	"github.com/redstone-md/veil/core/internal/nodesync"
	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/users"
)

// controlNode is a node agent with real panel control, joined to f's panel
// over TLS. rebind does what serve does when the controller asks for new
// listeners, with bindErr as the outcome.
type controlNode struct {
	agent   *nodesync.Agent
	ctl     *nodectl.Controller
	id      string
	bindErr error
	rebind  func()
}

func newControlNode(t *testing.T, f *apiFixture) *controlNode {
	t.Helper()
	ctx := context.Background()
	sync := httptest.NewTLSServer(f.p.syncHandler())
	t.Cleanup(sync.Close)
	sum := sha256.Sum256(sync.Certificate().RawSubjectPublicKeyInfo)
	f.p.PublicURL, f.p.PinSHA256 = sync.URL, hex.EncodeToString(sum[:])
	var created struct {
		Token string `json:"token"`
	}
	mustDecode(t, f.call("POST", "/api/nodes", map[string]string{"name": "nl1", "group_id": defaultGroup(t, f.p.Store)}), http.StatusCreated, &created)
	token, _ := panelsync.DecodeJoinToken(created.Token)
	cred, err := nodesync.Join(ctx, token, nil)
	if err != nil {
		t.Fatal(err)
	}
	store, err := users.Open(filepath.Join(t.TempDir(), "node.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	base := &config.ServerConfig{
		Transports:    []config.ServerTransport{{Type: config.TransportQUIC, Listen: ":443"}},
		StaticKeyPath: "/k", UserDBPath: "/db", PublicHost: "nl1.example",
	}
	ctl, err := nodectl.Open(filepath.Join(t.TempDir(), "node-state.json"), base)
	if err != nil {
		t.Fatal(err)
	}
	// Reality targets resolve to a public address without the network.
	ctl.Lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("203.0.113.10")}, nil
	}
	ctl.Journal = applog.New(nodectl.JournalBytes)
	fmt.Fprintf(ctl.Journal, "INFO client authenticated peer=198.51.100.9:5000\nINFO listening addr=:443\n")
	ctl.Restart = func() {}
	n := &controlNode{ctl: ctl, id: cred.NodeID}
	running, _ := ctl.Config()
	sessions := users.NewSessions()
	n.agent = &nodesync.Agent{
		Store: store, Sessions: sessions, Devices: users.NewDevices(sessions), Directory: &nodesync.Directory{},
		Cred: cred, Control: ctl,
		Info: func() panelsync.NodeInfo {
			info := panelsync.NodeInfo{Version: "test", PublicHost: "nl1.example", StaticPubkeyB64: base64.StdEncoding.EncodeToString([]byte("k")),
				Capabilities: ctl.Capabilities(), Draining: ctl.Draining()}
			for _, ep := range running.Endpoints(running.PublicHost) {
				info.Transports = append(info.Transports, panelsync.Transport{Type: string(ep.Type), Addr: ep.Addr, SNI: ep.SNI})
			}
			return info
		},
	}
	n.rebind = func() {
		select {
		case <-ctl.Reload():
		default:
			return
		}
		cfg, p := ctl.Config()
		ctl.Bound(p, n.bindErr)
		if n.bindErr != nil {
			cfg, p = ctl.Config()
			ctl.Bound(p, nil)
		}
		running = cfg
	}
	return n
}

// poll runs one poll and then, like serve, rebuilds listeners if asked.
func (n *controlNode) poll(t *testing.T) {
	t.Helper()
	if _, err := n.agent.PollOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	n.rebind()
}

func (f *apiFixture) nodeView(t *testing.T, id string) nodeView {
	t.Helper()
	var nodes []nodeView
	mustDecode(t, f.call("GET", "/api/nodes", nil), http.StatusOK, &nodes)
	for _, n := range nodes {
		if n.ID == id {
			return n
		}
	}
	t.Fatalf("node %s not listed", id)
	return nodeView{}
}

func TestProfileRoundTripsToNodeAndDirectory(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	n := newControlNode(t, f)
	n.poll(t)

	var prof profileView
	mustDecode(t, f.call("POST", "/api/node-profiles", map[string]any{"name": "EU", "settings": map[string]any{
		"transports": []map[string]string{{"type": "reality", "listen": ":443", "target_sni": "www.microsoft.com"}, {"type": "quic", "listen": ":8443"}},
	}}), http.StatusCreated, &prof)
	mustDecode(t, f.call("POST", "/api/node-profiles", map[string]any{"name": "bad", "settings": map[string]any{
		"transports": []map[string]string{{"type": "reality", "listen": ":443"}},
	}}), http.StatusBadRequest, nil)
	mustDecode(t, f.call("PUT", "/api/nodes/"+n.id+"/profile", map[string]any{"profile_id": prof.ID}), http.StatusOK, nil)
	if st := f.nodeView(t, n.id).Profile.State; st != profilePending {
		t.Fatalf("before the node polls: %s, want pending", st)
	}

	n.poll(t) // gets the profile and rebinds
	n.poll(t) // reports it and its new transports
	if v := f.nodeView(t, n.id); v.Profile.State != profileApplied || v.Profile.Revision != 1 {
		t.Fatalf("profile = %+v, want applied at revision 1", v.Profile)
	}
	dir, err := f.p.directory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	entries := dir[defaultGroup(t, f.p.Store)]
	if len(entries) != 1 || len(entries[0].Servers) != 2 || entries[0].Servers[0].SNI != "www.microsoft.com" || entries[0].Servers[1].Addr != "nl1.example:8443" {
		t.Fatalf("directory = %+v, want the profile's transports", entries)
	}

	n.bindErr = errors.New("listen udp :9443: address already in use")
	mustDecode(t, f.call("PATCH", "/api/node-profiles/"+prof.ID, map[string]any{"settings": map[string]any{
		"transports": []map[string]string{{"type": "quic", "listen": ":9443"}},
	}}), http.StatusOK, nil)
	n.poll(t)
	n.poll(t)
	if v := f.nodeView(t, n.id); v.Profile.State != profileFailed || !strings.Contains(v.Profile.Error, "in use") {
		t.Fatalf("profile = %+v, want failed with the bind error", v.Profile)
	}

	mustDecode(t, f.call("PUT", "/api/nodes/"+n.id+"/profile", map[string]any{"profile_id": nil}), http.StatusOK, nil)
	n.poll(t)
	n.poll(t)
	if v := f.nodeView(t, n.id); v.Profile.State != profileNone {
		t.Fatalf("after unassigning: %+v, want none", v.Profile)
	}
}

func TestCommandsRunOnTheNodeAndReportBack(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	n := newControlNode(t, f)
	n.poll(t)

	var logs commandView
	mustDecode(t, f.call("POST", "/api/nodes/"+n.id+"/commands", map[string]any{"kind": "logs", "lines": 50}), http.StatusCreated, &logs)
	mustDecode(t, f.call("POST", "/api/nodes/"+n.id+"/commands", map[string]any{"kind": "logs"}), http.StatusConflict, nil)
	var bulk struct {
		Results []struct {
			NodeID string `json:"node_id"`
			Error  string `json:"error"`
		} `json:"results"`
	}
	mustDecode(t, f.call("POST", "/api/nodes/commands", map[string]any{"kind": "drain", "node_ids": []string{n.id, "missing"}}), http.StatusOK, &bulk)
	if len(bulk.Results) != 2 || bulk.Results[0].Error != "" || bulk.Results[1].Error != "no such node" {
		t.Fatalf("bulk = %+v", bulk)
	}

	n.poll(t) // runs logs and drain
	n.poll(t) // reports both, now draining
	var got commandView
	mustDecode(t, f.call("GET", "/api/nodes/"+n.id+"/commands/"+logs.ID, nil), http.StatusOK, &got)
	if got.Status != panelsync.ResultOK || !strings.Contains(got.Output, "listening") || strings.Contains(got.Output, "198.51.100.9") {
		t.Fatalf("logs command = %+v, want its redacted output", got)
	}
	if !f.nodeView(t, n.id).Info.Draining {
		t.Fatal("the node does not report draining")
	}
	dir, _ := f.p.directory(context.Background())
	if len(dir) != 0 {
		t.Fatalf("directory = %+v, want the draining node left out", dir)
	}
	var history []commandView
	mustDecode(t, f.call("GET", "/api/nodes/"+n.id+"/commands", nil), http.StatusOK, &history)
	if len(history) != 2 || history[0].Output != "" {
		t.Fatalf("history = %+v, want two commands without output", history)
	}
}

// A node older than protocol 2 polls as before: it gets no profile or
// commands, which stay queued, and cannot be sent one it does not support.
func TestOldNodePollsUnchanged(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	n := f.addNode(t, "old", realityNode(), 0)
	mustDecode(t, f.call("POST", "/api/nodes/"+n.ID+"/commands", map[string]any{"kind": "restart"}), http.StatusConflict, nil)
	if _, err := f.p.Store.QueueCommand(context.Background(), n.ID, "restart", 0, "", f.now); err != nil {
		t.Fatal(err)
	}
	resp, err := f.p.answerPoll(context.Background(), n, panelsync.PollRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Profile != nil || len(resp.Commands) != 0 || resp.Protocol != panelsync.Protocol {
		t.Fatalf("answer = %+v, want the version only", resp)
	}
	var history []commandView
	mustDecode(t, f.call("GET", "/api/nodes/"+n.ID+"/commands", nil), http.StatusOK, &history)
	if len(history) != 1 || history[0].Status != "queued" {
		t.Fatalf("history = %+v, want the command still queued", history)
	}
}
