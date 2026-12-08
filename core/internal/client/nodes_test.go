// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package client

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/control"
	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/frame"
	"github.com/redstone-md/veil/core/internal/outbound"
	"github.com/redstone-md/veil/core/internal/proxy"
	"github.com/redstone-md/veil/core/internal/session"
	"github.com/redstone-md/veil/core/internal/transport"
	"github.com/redstone-md/veil/core/internal/transport/quictr"
)

// testNode is a node in group whose one endpoint is named after id.
func testNode(id, group string) config.ClientNode {
	return config.ClientNode{
		ID: id, Name: id, Group: group, ServerStaticKeyB64: "a2V5",
		Servers: []config.ClientServer{{Type: config.TransportQUIC, Addr: id + ":443"}},
	}
}

// fixedProbe answers each node's latency from ms (node ID -> ms) and
// counts its calls; a node missing from ms fails its probe.
type fixedProbe struct {
	ms    map[string]int
	mu    sync.Mutex
	calls int
}

func (p *fixedProbe) probe(_ context.Context, n config.ClientNode) (time.Duration, error) {
	p.mu.Lock()
	p.calls++
	p.mu.Unlock()
	ms, ok := p.ms[n.ID]
	if !ok {
		return 0, errors.New("unreachable")
	}
	return time.Duration(ms) * time.Millisecond, nil
}

func seeded(seed uint64) *rand.Rand { return rand.New(rand.NewPCG(seed, seed)) }

func mustNext(t *testing.T, p *NodePicker) string {
	t.Helper()
	n, err := p.Next(t.Context())
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	return n.ID
}

func TestPickerPrefersLeastLoadedWithinLatency(t *testing.T) {
	nodes := []config.ClientNode{testNode("a", "g"), testNode("b", "g"), testNode("c", "g")}
	probe := &fixedProbe{ms: map[string]int{"a": 20, "b": 25, "c": 90}}
	p := NewNodePicker(nodes, NodeChoice{}, probe.probe, seeded(1))
	p.SetLoad(map[string]int{"a": 50, "b": 10, "c": 0})
	if got := mustNext(t, p); got != "b" {
		t.Errorf("Next = %s, want b (within 1.5x of the best, least loaded)", got)
	}
}

func TestPickerSpreadsTies(t *testing.T) {
	nodes := []config.ClientNode{testNode("a", "g"), testNode("b", "g")}
	probe := &fixedProbe{ms: map[string]int{"a": 30, "b": 30}}
	chosen := map[string]bool{}
	for seed := range uint64(64) {
		chosen[mustNext(t, NewNodePicker(nodes, NodeChoice{}, probe.probe, seeded(seed)))] = true
	}
	if !chosen["a"] || !chosen["b"] {
		t.Errorf("chosen = %v, want both nodes across seeds", chosen)
	}
}

func TestPickerFailsOverInOrder(t *testing.T) {
	nodes := []config.ClientNode{testNode("a", "g"), testNode("b", "g"), testNode("c", "g"), testNode("d", "g")}
	probe := &fixedProbe{ms: map[string]int{"a": 20, "b": 200, "c": 70}} // d's probe fails
	p := NewNodePicker(nodes, NodeChoice{}, probe.probe, seeded(1))
	var got []string
	for range 5 {
		id := mustNext(t, p)
		got = append(got, id)
		p.Fail(id)
	}
	if want := []string{"a", "c", "b", "d", "a"}; !slices.Equal(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
	if probe.calls != 2*len(nodes) {
		t.Errorf("probes = %d, want two rounds of %d (first Next, then once all failed)", probe.calls, len(nodes))
	}
}

func TestPickerPinnedNode(t *testing.T) {
	nodes := []config.ClientNode{testNode("a", "g"), testNode("b", "g")}
	probe := &fixedProbe{ms: map[string]int{"a": 20, "b": 300}}
	p := NewNodePicker(nodes, NodeChoice{Group: "g", Node: "b"}, probe.probe, seeded(1))
	for range 3 {
		id := mustNext(t, p)
		if id != "b" {
			t.Fatalf("Next = %s, want the pinned b", id)
		}
		p.Fail(id)
	}
	if probe.calls != 0 {
		t.Errorf("probes = %d, want none for a pinned node", probe.calls)
	}
	if got := mustNext(t, NewNodePicker(nodes, NodeChoice{Group: "g", Node: "gone"}, probe.probe, seeded(1))); got != "a" {
		t.Errorf("a pinned node gone from the directory: Next = %s, want a, Auto's pick", got)
	}
}

func TestAutoPrefersLatencyAcrossGroups(t *testing.T) {
	nodes := []config.ClientNode{testNode("de", "Germany"), testNode("nl", "Netherlands")}
	probe := &fixedProbe{ms: map[string]int{"de": 120, "nl": 20}}
	load := map[string]int{"de": 0, "nl": 90}

	auto := NewNodePicker(nodes, NodeChoice{}, probe.probe, seeded(1))
	auto.SetLoad(load)
	if got := mustNext(t, auto); got != "nl" {
		t.Errorf("Auto: Next = %s, want nl (latency first, whatever the load)", got)
	}
	group := NewNodePicker(nodes, NodeChoice{Group: "Germany"}, probe.probe, seeded(1))
	if got := mustNext(t, group); got != "de" {
		t.Errorf("group Germany: Next = %s, want de", got)
	}
	if got := mustNext(t, NewNodePicker(nodes, NodeChoice{Group: "France"}, probe.probe, seeded(1))); got != "nl" {
		t.Errorf("a group gone from the directory: Next = %s, want nl, Auto's pick", got)
	}
	shared := testNode("de", "Germany")
	shared.Groups = []string{"Germany", "Premium"}
	if got := mustNext(t, NewNodePicker([]config.ClientNode{shared, testNode("nl", "Netherlands")}, NodeChoice{Group: "Premium"}, probe.probe, seeded(1))); got != "de" {
		t.Errorf("group Premium, de's second group: Next = %s, want de", got)
	}
	if _, err := NewNodePicker(nil, NodeChoice{Group: "Germany"}, probe.probe, nil).Next(t.Context()); !errors.Is(err, ErrNoNodes) {
		t.Errorf("empty directory: err = %v, want ErrNoNodes", err)
	}
}

// A working node is kept whatever the load says; a node the directory
// drops is replaced at the next pick.
func TestPickerStaysUntilFailed(t *testing.T) {
	nodes := []config.ClientNode{testNode("a", "g"), testNode("b", "g")}
	probe := &fixedProbe{ms: map[string]int{"a": 20, "b": 20}}
	p := NewNodePicker(nodes, NodeChoice{}, probe.probe, seeded(1))
	p.SetLoad(map[string]int{"a": 0, "b": 5})
	if got := mustNext(t, p); got != "a" {
		t.Fatalf("Next = %s, want a", got)
	}
	p.SetLoad(map[string]int{"a": 100, "b": 0})
	renamed := testNode("a", "g")
	renamed.Name = "a-renamed"
	p.SetNodes([]config.ClientNode{renamed, testNode("b", "g")})
	n, err := p.Next(t.Context())
	if err != nil || n.ID != "a" || n.Name != "a-renamed" {
		t.Errorf("after SetLoad/SetNodes: Next = %s (%s), %v; want the updated a", n.ID, n.Name, err)
	}
	p.SetNodes([]config.ClientNode{testNode("b", "g")})
	if got := mustNext(t, p); got != "b" {
		t.Errorf("after a's removal: Next = %s, want b", got)
	}
}

// A one-node config (an old link) is never probed.
func TestPickerSingleNodeSkipsProbe(t *testing.T) {
	probe := &fixedProbe{}
	cfg := config.ClientConfig{ServerStaticKeyB64: "a2V5", Servers: testNode("x", "").Servers}
	p := NewNodePicker(cfg.NodeList(), NodeChoice{}, probe.probe, nil)
	n, err := p.Next(t.Context())
	if err != nil || n.Servers[0].Addr != "x:443" {
		t.Fatalf("Next = %+v, %v; want the config's one node", n, err)
	}
	if probe.calls != 0 {
		t.Errorf("probes = %d, want none", probe.calls)
	}
}

// freeUDPAddr returns a loopback UDP address nothing listens on.
func freeUDPAddr(t *testing.T) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	return pc.LocalAddr().String()
}

// The probe times a TCP endpoint and a QUIC one, and never opens a
// session stream that the server would take for a client.
func TestProbeTimesTCPAndQUICEndpoints(t *testing.T) {
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcp.Close()
	quicAddr := freeUDPAddr(t)
	q, err := quictr.Listen(quicAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	for _, s := range []config.ClientServer{
		{Type: config.TransportReality, Addr: tcp.Addr().String()},
		{Type: config.TransportQUIC, Addr: quicAddr},
	} {
		if _, err := probeTCP(t.Context(), config.ClientNode{Servers: []config.ClientServer{s}}); err != nil {
			t.Errorf("probe %s: %v", s.Type, err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if conn, err := q.Accept(ctx); err == nil {
		_ = conn.Close()
		t.Error("the QUIC probe opened a session stream")
	}
}

// keyed gives every node the key of a fresh server keypair, which it
// returns.
func keyed(t *testing.T, nodes ...config.ClientNode) ([]config.ClientNode, *crypto.Keypair) {
	t.Helper()
	server, err := crypto.GenerateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	for i := range nodes {
		nodes[i].ServerStaticKeyB64 = crypto.EncodePublicKey(server.Public)
	}
	return nodes, server
}

func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// realDialers builds node dialers with the client's own BuildFallback.
func realDialers(picker *NodePicker) *nodeDialers {
	logger := discardLogger()
	return newNodeDialers(picker, func(servers []config.ClientServer, pub []byte) (*transport.FallbackDialer, error) {
		return BuildFallback(servers, pub, logger)
	}, logger)
}

// broken is a node whose transport the client does not know.
func broken(id, group string) config.ClientNode {
	n := testNode(id, group)
	n.Servers[0].Type = "bogus"
	return n
}

// A node that does not build is passed over, at start and after the
// directory changes; it stops the client only when nothing else builds.
func TestBrokenNodesArePassedOver(t *testing.T) {
	nodes, _ := keyed(t, testNode("good", "g"), broken("bad", "g"), broken("elsewhere", "other"))
	probe := &fixedProbe{ms: map[string]int{"good": 100, "bad": 10, "late": 10}}
	picker := NewNodePicker(nodes, NodeChoice{Group: "g"}, probe.probe, seeded(1))
	dialers := realDialers(picker)
	if err := dialers.prepare(); err != nil {
		t.Fatalf("prepare: %v, want the bad nodes left out", err)
	}
	next := func() string {
		t.Helper()
		d, err := dialers.next(t.Context())
		if err != nil {
			t.Fatalf("next: %v", err)
		}
		return d.node.ID
	}
	if got := next(); got != "good" {
		t.Fatalf("next = %s, want good", got)
	}
	late, _ := keyed(t, broken("late", "g"))
	picker.SetNodes(append(nodes, late...))
	picker.Fail("good")
	if got := next(); got != "good" {
		t.Errorf("after a broken node joined: next = %s, want good", got)
	}

	onlyBad := realDialers(NewNodePicker(nodes, NodeChoice{Node: "bad"}, probe.probe, nil))
	if err := onlyBad.prepare(); err == nil {
		t.Error("prepare with only a broken node chosen: want its error")
	}
}

// A one-server config whose node does not build fails to start, naming
// what failed: its key or its transports.
func TestPrepareNamesWhatFailed(t *testing.T) {
	good, _ := keyed(t, testNode("x", ""))
	cases := map[string]config.ClientConfig{
		"server static key: ": {ServerStaticKeyB64: "not base64!", Servers: good[0].Servers},
		"transports: ":        {ServerStaticKeyB64: good[0].ServerStaticKeyB64, Servers: broken("x", "").Servers},
	}
	for prefix, cfg := range cases {
		err := realDialers(NewNodePicker(cfg.NodeList(), NodeChoice{}, nil, nil)).prepare()
		if err == nil || !strings.HasPrefix(err.Error(), prefix) {
			t.Errorf("prepare = %v, want an error starting %q", err, prefix)
		}
	}
}

// pipeDialer hands out in-memory connections: dial(addr) builds each.
type pipeDialer func(addr string) (transport.Conn, error)

func (d pipeDialer) Dial(_ context.Context, addr string) (transport.Conn, error) { return d(addr) }

// servingPeer is a transport to a server that answers the handshake and
// runs a session until the client hangs up. The server answers control
// streams through r.answers; with none it answers no stream at all, as a
// node from before control streams. It records the device each handshake
// announces and keeps its latest session in r.serverSess.
func (r *loopRig) servingPeer() net.Conn {
	conn, peer := net.Pipe()
	go func() {
		defer peer.Close()
		est, err := session.HandshakeAsResponder(peer, *r.server, session.DenyPolicy{})
		if err != nil {
			return
		}
		r.mu.Lock()
		r.devices = append(r.devices, est.Device)
		r.mu.Unlock()
		sess := session.New(session.NewSecureChannel(peer, est), session.Options{Role: session.RoleServer})
		r.serverSess.Store(sess)
		if r.answers != nil {
			go answerControl(sess, r.answers)
		}
		_ = sess.Run()
	}()
	return conn
}

// answerControl serves sess's control streams through h and closes any
// other stream, as a node does for a limited session.
func answerControl(sess *session.Session, h control.Handler) {
	for {
		st, err := sess.AcceptStream(context.Background())
		if err != nil {
			return
		}
		if st.Type() != frame.StreamTypeControl {
			_ = st.Close()
			continue
		}
		go func() { _ = control.Serve(context.Background(), st, h) }()
	}
}

// loopRig runs reconnectLoop inside a synctest bubble over in-memory
// nodes: dialing node "down" fails, node "silent" connects to a server
// that never answers, nodes "reject" and "reject2" to servers that hang up
// after the handshake, and every other node serves sessions.
type loopRig struct {
	t       *testing.T
	c       *Client
	picker  *NodePicker
	server  *crypto.Keypair
	answers control.Handler // the server's control handler; nil answers none
	start   time.Time
	cancel  context.CancelFunc
	done    chan error

	serverSess atomic.Pointer[session.Session]

	mu      sync.Mutex
	dialed  []string
	devices []*session.Device
}

// newLoopRig returns a rig over nodes for group, with a client whose
// config lists them and whose choice is group.
func newLoopRig(t *testing.T, group string, probe *fixedProbe, nodes ...config.ClientNode) *loopRig {
	t.Helper()
	nodes, server := keyed(t, nodes...)
	cfg := &config.ClientConfig{Nodes: nodes, StaticKeyInlineB64: testUserKey}
	c := New(cfg, discardLogger(), nil)
	c.router.Store(outbound.New(nil, nil))
	choice := NodeChoice{Group: group}
	c.SetNodeChoice(choice)
	return &loopRig{t: t, c: c, server: server, picker: NewNodePicker(cfg.NodeList(), choice, probe.probe, seeded(1))}
}

// testUserKey is the user's inline key in a rig client's config.
const testUserKey = "Y2xpZW50"

// node returns a node of group served by the rig's server.
func (r *loopRig) node(id, group string) config.ClientNode {
	n := testNode(id, group)
	n.ServerStaticKeyB64 = crypto.EncodePublicKey(r.server.Public)
	return n
}

func (r *loopRig) dial(addr string) (transport.Conn, error) {
	r.mu.Lock()
	r.dialed = append(r.dialed, addr)
	r.mu.Unlock()
	switch addr {
	case "down:443":
		return nil, errors.New("connection refused")
	case "silent:443":
		return silentPeer(r.t), nil
	case "reject:443", "reject2:443":
		return r.rejectingPeer(), nil
	}
	return r.servingPeer(), nil
}

// rejectingPeer is a transport to a server that completes the handshake
// and hangs up, as a node that does not know the user.
func (r *loopRig) rejectingPeer() net.Conn {
	conn, peer := net.Pipe()
	go func() {
		defer peer.Close()
		_, _ = session.HandshakeAsResponder(peer, *r.server, session.DenyPolicy{})
	}()
	return conn
}

// run starts the client's reconnect loop with the rig's static key.
func (r *loopRig) run() {
	r.runAs(mustKeypair(r.t))
}

func (r *loopRig) runAs(static *crypto.Keypair) {
	logger := discardLogger()
	build := func(servers []config.ClientServer, _ []byte) (*transport.FallbackDialer, error) {
		fb := transport.NewFallback(logger)
		fb.Add("fake", servers[0].Addr, pipeDialer(r.dial))
		return fb, nil
	}
	ctx, cancel := context.WithCancel(r.t.Context())
	r.cancel, r.done, r.start = cancel, make(chan error, 1), time.Now()
	go func() {
		r.done <- r.c.reconnectLoop(ctx, newNodeDialers(r.picker, build, logger), static,
			proxy.NewSOCKS5(nil, logger), make(chan error))
	}()
}

func mustKeypair(t *testing.T) *crypto.Keypair {
	t.Helper()
	kp, err := crypto.GenerateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	return kp
}

// waitSession returns the next live session, failing the test when none
// comes up within a minute.
func (r *loopRig) waitSession() *session.Session {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(r.t.Context(), time.Minute)
	defer cancel()
	s, err := r.c.WaitSession(ctx)
	if err != nil {
		r.stop()
		r.t.Fatalf("no session: %v", err)
	}
	return s
}

func (r *loopRig) stop() {
	r.cancel()
	if err := <-r.done; err != nil {
		r.t.Errorf("reconnectLoop: %v", err)
	}
}

func (r *loopRig) assertDialed(want ...string) {
	r.t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if !slices.Equal(r.dialed, want) {
		r.t.Errorf("dialed %v, want %v", r.dialed, want)
	}
}

func TestReconnectMovesToNextNodeAfterHandshakeTimeout(t *testing.T) {
	crypto.AESGCMThroughput() // times itself on the real clock, which never moves in a bubble
	synctest.Test(t, func(t *testing.T) {
		probe := &fixedProbe{ms: map[string]int{"silent": 10, "live": 100}}
		r := newLoopRig(t, "", probe, testNode("silent", "g"), testNode("live", "g"))
		r.run()
		r.waitSession()
		if elapsed, want := time.Since(r.start), defaultHandshakeTimeout+minBackoff; elapsed != want {
			t.Errorf("session up after %v, want %v (handshake timeout, then a short pause)", elapsed, want)
		}
		r.stop()
		r.assertDialed("silent:443", "live:443")
	})
}

func TestReconnectMovesToNextNodeWhenItsTransportsFail(t *testing.T) {
	crypto.AESGCMThroughput()
	synctest.Test(t, func(t *testing.T) {
		probe := &fixedProbe{ms: map[string]int{"down": 10, "live": 100}}
		r := newLoopRig(t, "", probe, testNode("down", "g"), testNode("live", "g"))
		r.run()
		r.waitSession()
		if elapsed := time.Since(r.start); elapsed != minBackoff {
			t.Errorf("session up after %v, want %v", elapsed, minBackoff)
		}
		r.stop()
		r.assertDialed("down:443", "live:443")
	})
}

// A node that hangs up right after the handshake (one that no longer knows
// the user) counts as down, so the client moves to the next node.
func TestReconnectMovesOffANodeThatRejects(t *testing.T) {
	crypto.AESGCMThroughput()
	synctest.Test(t, func(t *testing.T) {
		probe := &fixedProbe{ms: map[string]int{"reject": 10, "live": 100}}
		r := newLoopRig(t, "", probe, testNode("reject", "g"), testNode("live", "g"))
		r.run()
		time.Sleep(time.Minute)
		synctest.Wait()
		r.stop()
		r.assertDialed("reject:443", "live:443")
	})
}

// Nodes that all reject still meet the backoff, not a tight loop.
func TestReconnectBacksOffWhenEveryNodeRejects(t *testing.T) {
	crypto.AESGCMThroughput()
	synctest.Test(t, func(t *testing.T) {
		probe := &fixedProbe{ms: map[string]int{"reject": 10, "reject2": 20}}
		r := newLoopRig(t, "", probe, testNode("reject", "g"), testNode("reject2", "g"))
		r.run()
		time.Sleep(time.Minute)
		synctest.Wait()
		r.stop()
		r.mu.Lock()
		defer r.mu.Unlock()
		if n := len(r.dialed); n > 16 || !slices.Contains(r.dialed, "reject2:443") {
			t.Errorf("dialed %v in a minute, want both nodes and at most 16 dials", r.dialed)
		}
	})
}

// A running client whose group leaves the directory connects through
// Auto, with no word of having no nodes.
func TestReconnectReadsAVanishedGroupAsAuto(t *testing.T) {
	crypto.AESGCMThroughput()
	synctest.Test(t, func(t *testing.T) {
		r := newLoopRig(t, "g", &fixedProbe{}, testNode("live", "g"))
		events := r.recordEvents()
		r.run()
		first := r.waitSession()

		r.picker.SetNodes([]config.ClientNode{r.node("other", "h")})
		_ = first.Close()
		if again := r.waitSession(); again == first {
			t.Fatal("no new session after the group left the directory")
		}
		r.stop()
		r.assertDialed("live:443", "other:443")
		if got := drained(events, EventNoNodes); len(got) != 0 {
			t.Errorf("no-nodes events %+v, want none while the directory has a node", got)
		}
	})
}

// A running client whose directory empties waits, says so, and connects
// again once the directory gives a node back.
func TestReconnectWaitsOutAnEmptyDirectory(t *testing.T) {
	crypto.AESGCMThroughput()
	synctest.Test(t, func(t *testing.T) {
		r := newLoopRig(t, "g", &fixedProbe{}, testNode("live", "g"))
		events := r.recordEvents()
		r.run()
		first := r.waitSession()

		r.picker.SetNodes(nil)
		_ = first.Close()
		if e := nextEvent(events, EventNoNodes); e.Message != "1" {
			t.Fatalf("no-nodes message %q, want 1 once the directory is empty", e.Message)
		}
		r.picker.SetNodes([]config.ClientNode{r.node("live", "g")})
		if e := nextEvent(events, EventNoNodes); e.Message != "0" {
			t.Fatalf("no-nodes message %q, want 0 once the directory has a node", e.Message)
		}
		if again := r.waitSession(); again == first {
			t.Error("no new session after the node came back")
		}
		r.stop()
	})
}

// A chosen transport keeps only that transport's endpoints of each node
// and leaves out the nodes without one.
func TestPickerKeepsTheChosenTransport(t *testing.T) {
	both := testNode("both", "g")
	both.Servers = append(both.Servers, config.ClientServer{Type: config.TransportReality, Addr: "both:8443"})
	nodes := []config.ClientNode{testNode("quic", "g"), both}
	p := NewNodePicker(nodes, NodeChoice{Transport: config.TransportReality}, (&fixedProbe{}).probe, seeded(1))
	n, err := p.Next(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if n.ID != "both" || len(n.Servers) != 1 || n.Servers[0].Type != config.TransportReality {
		t.Errorf("picked %+v, want node both with its reality endpoint only", n)
	}
	if !reflect.DeepEqual(p.list(), nodes) {
		t.Error("the picker's directory lost endpoints")
	}
}

// A vanished group read as Auto keeps the chosen transport.
func TestVanishedGroupKeepsTheChosenTransport(t *testing.T) {
	both := testNode("both", "g")
	both.Servers = append(both.Servers, config.ClientServer{Type: config.TransportReality, Addr: "both:8443"})
	p := NewNodePicker([]config.ClientNode{testNode("quic", "g"), both},
		NodeChoice{Group: "gone", Transport: config.TransportReality}, (&fixedProbe{}).probe, seeded(1))
	if ids := nodeIDs(p.chosen()); !reflect.DeepEqual(ids, []string{"both"}) {
		t.Errorf("chosen %v, want [both], Auto over reality", ids)
	}
}
