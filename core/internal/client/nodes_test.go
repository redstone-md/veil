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
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/crypto"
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
	p := NewNodePicker(nodes, "", "", probe.probe, seeded(1))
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
		chosen[mustNext(t, NewNodePicker(nodes, "", "", probe.probe, seeded(seed)))] = true
	}
	if !chosen["a"] || !chosen["b"] {
		t.Errorf("chosen = %v, want both nodes across seeds", chosen)
	}
}

func TestPickerFailsOverInOrder(t *testing.T) {
	nodes := []config.ClientNode{testNode("a", "g"), testNode("b", "g"), testNode("c", "g"), testNode("d", "g")}
	probe := &fixedProbe{ms: map[string]int{"a": 20, "b": 200, "c": 70}} // d's probe fails
	p := NewNodePicker(nodes, "", "", probe.probe, seeded(1))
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
	p := NewNodePicker(nodes, "g", "b", probe.probe, seeded(1))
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
	if _, err := NewNodePicker(nodes, "", "gone", probe.probe, nil).Next(t.Context()); !errors.Is(err, ErrNoNodes) {
		t.Errorf("missing pinned node: err = %v, want ErrNoNodes", err)
	}
}

func TestAutoPrefersLatencyAcrossGroups(t *testing.T) {
	nodes := []config.ClientNode{testNode("de", "Germany"), testNode("nl", "Netherlands")}
	probe := &fixedProbe{ms: map[string]int{"de": 120, "nl": 20}}
	load := map[string]int{"de": 0, "nl": 90}

	auto := NewNodePicker(nodes, "", "", probe.probe, seeded(1))
	auto.SetLoad(load)
	if got := mustNext(t, auto); got != "nl" {
		t.Errorf("Auto: Next = %s, want nl (latency first, whatever the load)", got)
	}
	group := NewNodePicker(nodes, "Germany", "", probe.probe, seeded(1))
	if got := mustNext(t, group); got != "de" {
		t.Errorf("group Germany: Next = %s, want de", got)
	}
	if _, err := NewNodePicker(nodes, "France", "", probe.probe, nil).Next(t.Context()); !errors.Is(err, ErrNoNodes) {
		t.Errorf("empty group: err = %v, want ErrNoNodes", err)
	}
}

// A working node is kept whatever the load says; a node the directory
// drops is replaced at the next pick.
func TestPickerStaysUntilFailed(t *testing.T) {
	nodes := []config.ClientNode{testNode("a", "g"), testNode("b", "g")}
	probe := &fixedProbe{ms: map[string]int{"a": 20, "b": 20}}
	p := NewNodePicker(nodes, "", "", probe.probe, seeded(1))
	p.SetLoad(map[string]int{"a": 0, "b": 5})
	if got := mustNext(t, p); got != "a" {
		t.Fatalf("Next = %s, want a", got)
	}
	p.SetLoad(map[string]int{"a": 100, "b": 0})
	renamed := testNode("a", "g")
	renamed.Name = "a-renamed"
	p.SetNodes([]config.ClientNode{renamed, testNode("b", "g")})
	if n, _ := p.Next(t.Context()); n.ID != "a" || n.Name != "a-renamed" {
		t.Errorf("after SetLoad/SetNodes: Next = %s (%s), want the updated a", n.ID, n.Name)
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
	p := NewNodePicker(cfg.NodeList(), "", "", probe.probe, nil)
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

// pipeDialer hands out in-memory connections: dial(addr) builds each.
type pipeDialer func(addr string) transport.Conn

func (d pipeDialer) Dial(_ context.Context, addr string) (transport.Conn, error) { return d(addr), nil }

// servingPeer is a transport to a server that answers the handshake and
// runs a session until the client hangs up.
func servingPeer(t *testing.T, server *crypto.Keypair) net.Conn {
	t.Helper()
	conn, peer := net.Pipe()
	go func() {
		defer peer.Close()
		est, err := session.HandshakeAsResponder(peer, *server, session.DenyPolicy{})
		if err != nil {
			return
		}
		_ = session.New(session.NewSecureChannel(peer, est), session.Options{Role: session.RoleServer}).Run()
	}()
	return conn
}

func TestReconnectMovesToNextNodeAfterHandshakeTimeout(t *testing.T) {
	crypto.AESGCMThroughput() // times itself on the real clock, which never moves in a bubble
	synctest.Test(t, func(t *testing.T) {
		clientKP, err := crypto.GenerateKeypair()
		if err != nil {
			t.Fatal(err)
		}
		server, err := crypto.GenerateKeypair()
		if err != nil {
			t.Fatal(err)
		}
		silent, live := testNode("silent", "g"), testNode("live", "g")
		silent.ServerStaticKeyB64 = crypto.EncodePublicKey(server.Public)
		live.ServerStaticKeyB64 = crypto.EncodePublicKey(server.Public)
		probe := &fixedProbe{ms: map[string]int{"silent": 10, "live": 100}}
		picker := NewNodePicker([]config.ClientNode{silent, live}, "", "", probe.probe, seeded(1))

		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		var mu sync.Mutex
		var dialed []string
		build := func(servers []config.ClientServer, _ []byte) (*transport.FallbackDialer, error) {
			fb := transport.NewFallback(logger)
			fb.Add("fake", servers[0].Addr, pipeDialer(func(addr string) transport.Conn {
				mu.Lock()
				dialed = append(dialed, addr)
				mu.Unlock()
				if addr == "silent:443" {
					return silentPeer(t)
				}
				return servingPeer(t, server)
			}))
			return fb, nil
		}

		c := New(&config.ClientConfig{}, logger, nil)
		c.router.Store(outbound.New(nil, nil))
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		start := time.Now()
		go func() {
			done <- c.reconnectLoop(ctx, newNodeDialers(picker, build, logger), clientKP,
				proxy.NewSOCKS5(nil, logger), make(chan error))
		}()
		waitCtx, stopWaiting := context.WithTimeout(ctx, time.Minute)
		defer stopWaiting()
		if _, err := c.WaitSession(waitCtx); err != nil {
			cancel()
			<-done
			t.Fatalf("no session: %v", err)
		}
		if elapsed, want := time.Since(start), defaultHandshakeTimeout+minBackoff; elapsed != want {
			t.Errorf("session up after %v, want %v (handshake timeout, then a short pause)", elapsed, want)
		}
		cancel()
		if err := <-done; err != nil {
			t.Errorf("reconnectLoop: %v", err)
		}
		mu.Lock()
		defer mu.Unlock()
		if want := []string{"silent:443", "live:443"}; !slices.Equal(dialed, want) {
			t.Errorf("dialed %v, want %v", dialed, want)
		}
	})
}
