// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package client

import (
	"context"
	"encoding/hex"
	"errors"
	"reflect"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/control"
	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/session"
	"github.com/redstone-md/veil/core/internal/sharelink"
	"github.com/redstone-md/veil/core/internal/transport"
)

// fakeNode answers control requests as a node would: hello from a fixed
// state and directory, devices from a list. A nil directory echoes the
// client's digest, as a node that holds none.
type fakeNode struct {
	state     string
	directory []config.ClientNode // the user's nodes; nil = no directory
	devices   []control.DeviceInfo
	// onRemove runs before a removal is answered; the node ends the
	// session of a device it removes, maybe before its answer is out.
	onRemove func()

	mu      sync.Mutex
	digests []string
	removed []string
}

func (n *fakeNode) Hello(_ context.Context, req control.HelloRequest) (control.Hello, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.digests = append(n.digests, req.NodesDigest)
	h := control.Hello{State: n.state, NodesDigest: req.NodesDigest, Load: map[string]int{"a": 7}}
	if n.directory != nil {
		h.NodesDigest = control.NodesDigest(n.directory)
		if h.NodesDigest != req.NodesDigest {
			h.Nodes = n.directory
		}
	}
	return h, nil
}

// setState changes the session's state for the next hello.
func (n *fakeNode) setState(state string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.state = state
}

// setDirectory changes the user's nodes for the next hello.
func (n *fakeNode) setDirectory(nodes []config.ClientNode) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.directory = nodes
}

func (n *fakeNode) removals() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]string(nil), n.removed...)
}

func (n *fakeNode) Devices(context.Context) ([]control.DeviceInfo, error) { return n.devices, nil }

func (n *fakeNode) RemoveDevice(_ context.Context, id string) error {
	n.mu.Lock()
	n.removed = append(n.removed, id)
	n.mu.Unlock()
	if n.onRemove != nil {
		n.onRemove()
	}
	return nil
}

func (n *fakeNode) sentDigests() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]string(nil), n.digests...)
}

// recordEvents sends the rig client's events to the returned channel.
func (r *loopRig) recordEvents() <-chan Event {
	ch := make(chan Event, 256)
	r.c.listener = ListenerFunc(func(e Event) { ch <- e })
	return ch
}

// drained returns the events of the given types sent so far.
func drained(ch <-chan Event, types ...EventType) []Event {
	var out []Event
	for {
		select {
		case e := <-ch:
			for _, typ := range types {
				if e.Type == typ {
					out = append(out, e)
				}
			}
		default:
			return out
		}
	}
}

// nextEvent waits for the next event of type typ, dropping the others.
func nextEvent(ch <-chan Event, typ EventType) Event {
	for {
		if e := <-ch; e.Type == typ {
			return e
		}
	}
}

// helloRig starts a rig whose one node answers control requests through
// node, and waits for its first session and hello.
func helloRig(t *testing.T, node *fakeNode) (*loopRig, <-chan Event) {
	t.Helper()
	r := newLoopRig(t, "", &fixedProbe{}, testNode("a", "g"))
	r.answers = node
	events := r.recordEvents()
	r.run()
	r.waitSession()
	synctest.Wait()
	return r, events
}

// nextHello waits out the hello interval, so the client asks again.
func nextHello() {
	time.Sleep(helloInterval)
	synctest.Wait()
}

func TestHelloLimitedEmitsDeviceLimit(t *testing.T) {
	crypto.AESGCMThroughput()
	synctest.Test(t, func(t *testing.T) {
		r, events := helloRig(t, &fakeNode{state: control.StateLimited})
		if got := drained(events, EventDeviceLimit); len(got) != 1 {
			t.Fatalf("%d device limit events after the first hello, want 1", len(got))
		}
		// A host that missed the event (its UI restarted) reads it from the metrics.
		if !r.c.Snapshot().DeviceLimit {
			t.Error("metrics do not say the session is held at the device limit")
		}
		nextHello()
		if got := drained(events, EventDeviceLimit, EventDisconnected); len(got) != 0 {
			t.Errorf("a later hello on the same limited session sent %+v", got)
		}
		// A limited session is no failure: the client stays on it.
		r.stop()
		r.assertDialed("a:443")
	})
}

func TestHelloWithNewNodesEmitsProfileUpdate(t *testing.T) {
	crypto.AESGCMThroughput()
	synctest.Test(t, func(t *testing.T) {
		node := &fakeNode{state: control.StateFull}
		r := newLoopRig(t, "", &fixedProbe{}, testNode("a", "g"))
		node.directory = []config.ClientNode{r.node("a", "g"), r.node("b", "h")}
		r.answers = node
		events := r.recordEvents()
		r.run()
		r.waitSession()
		synctest.Wait()

		updates := drained(events, EventProfileUpdate)
		if len(updates) != 1 {
			t.Fatalf("%d profile updates, want 1", len(updates))
		}
		linked, err := sharelink.Decode(updates[0].Message)
		if err != nil {
			t.Fatalf("the update's link: %v", err)
		}
		if !reflect.DeepEqual(linked.Nodes, node.directory) || linked.StaticKeyInlineB64 != testUserKey ||
			linked.Servers != nil || linked.ServerStaticKeyB64 != "" {
			t.Errorf("the update's link decodes to %+v", linked)
		}
		if err := linked.Validate(); err != nil {
			t.Errorf("the update's link does not validate: %v", err)
		}
		if !reflect.DeepEqual(r.c.cfg.Nodes, node.directory) {
			t.Errorf("the client's config keeps %+v, want the new nodes", r.c.cfg.Nodes)
		}
		if ids := nodeIDs(r.picker.list()); !reflect.DeepEqual(ids, []string{"a", "b"}) {
			t.Errorf("the picker holds %v, want [a b]", ids)
		}

		// The next hello names the new list, so nothing changes.
		nextHello()
		if got := drained(events, EventProfileUpdate); len(got) != 0 {
			t.Errorf("a second hello sent %d more profile updates", len(got))
		}
		digests := node.sentDigests()
		if want := control.NodesDigest(node.directory); len(digests) != 2 || digests[1] != want {
			t.Errorf("hellos sent digests %v, want the new list's %s second", digests, want)
		}
		r.stop()
	})
}

// An old single-node config, connected to a node that holds no directory,
// gets no profile update.
func TestHelloSameDigestNoUpdate(t *testing.T) {
	crypto.AESGCMThroughput()
	synctest.Test(t, func(t *testing.T) {
		node := &fakeNode{state: control.StateFull}
		r := newLoopRig(t, "", &fixedProbe{}, testNode("a", "g"))
		old := &config.ClientConfig{
			Servers:            []config.ClientServer{{Type: config.TransportQUIC, Addr: "a:443"}},
			ServerStaticKeyB64: crypto.EncodePublicKey(r.server.Public),
			StaticKeyInlineB64: testUserKey,
		}
		r.c.cfg = old
		r.answers = node
		events := r.recordEvents()
		r.run()
		r.waitSession()
		synctest.Wait()

		if got := drained(events, EventProfileUpdate, EventNoNodes, EventDeviceLimit); len(got) != 0 {
			t.Errorf("hello sent %+v", got)
		}
		if digests, want := node.sentDigests(), control.NodesDigest(old.NodeList()); len(digests) != 1 || digests[0] != want {
			t.Errorf("hello sent digests %v, want [%s]", digests, want)
		}
		if old.Nodes != nil || len(old.Servers) != 1 {
			t.Errorf("the config changed: %+v", old)
		}
		r.stop()
	})
}

// An empty directory is reported, but the client keeps its nodes to
// reconnect through, and the host its link.
func TestEmptyNodeListEmitsNoNodes(t *testing.T) {
	crypto.AESGCMThroughput()
	synctest.Test(t, func(t *testing.T) {
		r, events := helloRig(t, &fakeNode{state: control.StateFull, directory: []config.ClientNode{}})
		if got := drained(events, EventNoNodes, EventProfileUpdate); len(got) != 1 || got[0].Type != EventNoNodes || got[0].Message != "1" {
			t.Fatalf("events %+v, want one no-nodes event with message 1", got)
		}
		if ids := nodeIDs(r.picker.list()); !reflect.DeepEqual(ids, []string{"a"}) {
			t.Errorf("the picker holds %v, want its node a kept", ids)
		}
		if len(r.c.cfg.Nodes) != 1 {
			t.Errorf("the config lost its nodes: %+v", r.c.cfg.Nodes)
		}
		nextHello()
		if got := drained(events, EventNoNodes); len(got) != 0 {
			t.Errorf("a second empty hello sent %d more no-nodes events", len(got))
		}
		r.stop()
	})
}

// Once the node lists the client's nodes again (the user is back in their
// groups), the no-nodes state clears.
func TestMatchingHelloClearsNoNodes(t *testing.T) {
	crypto.AESGCMThroughput()
	synctest.Test(t, func(t *testing.T) {
		node := &fakeNode{state: control.StateFull, directory: []config.ClientNode{}}
		r, events := helloRig(t, node)
		if got := drained(events, EventNoNodes); len(got) != 1 || got[0].Message != "1" {
			t.Fatalf("no-nodes events after an empty hello %+v, want message 1", got)
		}
		node.setDirectory(r.c.cfg.Nodes)
		nextHello()
		if got := drained(events, EventNoNodes); len(got) != 1 || got[0].Message != "0" {
			t.Errorf("no-nodes events after a matching hello %+v, want message 0", got)
		}
		r.stop()
	})
}

// A directory without the chosen group is read as Auto: the client takes
// it and says nothing of having no nodes.
func TestHelloWithoutTheChosenGroupIsAuto(t *testing.T) {
	crypto.AESGCMThroughput()
	synctest.Test(t, func(t *testing.T) {
		node := &fakeNode{state: control.StateFull}
		r := newLoopRig(t, "g", &fixedProbe{}, testNode("a", "g"))
		node.directory = []config.ClientNode{r.node("b", "h")}
		r.answers = node
		events := r.recordEvents()
		r.run()
		r.waitSession()
		synctest.Wait()
		if got := drained(events, EventNoNodes, EventProfileUpdate); len(got) != 1 || got[0].Type != EventProfileUpdate {
			t.Errorf("events %+v, want one profile update and no no-nodes event", got)
		}
		if ids := nodeIDs(r.picker.chosen()); !reflect.DeepEqual(ids, []string{"b"}) {
			t.Errorf("the picker chooses from %v, want [b]", ids)
		}
		r.stop()
	})
}

// A profile whose key is in a file is static: it keeps its own nodes, as
// its host does, and sends no link, which could not carry the key. The
// load and the no-nodes report still follow the node.
func TestHelloKeylessProfileKeepsItsNodes(t *testing.T) {
	crypto.AESGCMThroughput()
	synctest.Test(t, func(t *testing.T) {
		node := &fakeNode{state: control.StateFull}
		r := newLoopRig(t, "", &fixedProbe{}, testNode("a", "g"))
		r.c.cfg.StaticKeyInlineB64, r.c.cfg.StaticKeyPath = "", "client.key"
		own := r.c.cfg.Nodes
		node.directory = []config.ClientNode{r.node("a", "g"), r.node("b", "h")}
		r.answers = node
		events := r.recordEvents()
		r.run()
		r.waitSession()
		synctest.Wait()
		if got := drained(events, EventProfileUpdate, EventNoNodes); len(got) != 0 {
			t.Errorf("events %+v, want none", got)
		}
		if !reflect.DeepEqual(r.c.cfg.Nodes, own) {
			t.Errorf("the config holds %+v, want its own nodes", r.c.cfg.Nodes)
		}
		if ids := nodeIDs(r.picker.list()); !reflect.DeepEqual(ids, []string{"a"}) {
			t.Errorf("the picker holds %v, want [a]", ids)
		}
		if got := r.picker.logAttrs(own[0]); !slices.Contains(got, any("load")) {
			t.Errorf("the picker has no load for a: %v", got)
		}

		node.setDirectory([]config.ClientNode{})
		nextHello()
		if got := drained(events, EventNoNodes); len(got) != 1 || got[0].Message != "1" {
			t.Errorf("no-nodes events after an empty hello %+v, want message 1", got)
		}
		node.setDirectory([]config.ClientNode{r.node("b", "h")})
		nextHello()
		if got := drained(events, EventNoNodes); len(got) != 1 || got[0].Message != "0" {
			t.Errorf("no-nodes events after a hello with nodes %+v, want message 0", got)
		}
		if ids := nodeIDs(r.picker.list()); !reflect.DeepEqual(ids, []string{"a"}) {
			t.Errorf("the picker holds %v, want [a]", ids)
		}
		r.stop()
	})
}

// A directory that does not list the server the session ends at came
// through a bridge: from an exit behind a relay bridge, which answers as the
// bridge's account. The client keeps the nodes it reaches the bridge by and
// sends no link, as for a profile whose key is in a file.
func TestHelloThroughABridgeKeepsItsNodes(t *testing.T) {
	crypto.AESGCMThroughput()
	synctest.Test(t, func(t *testing.T) {
		node := &fakeNode{state: control.StateFull}
		r := newLoopRig(t, "", &fixedProbe{}, testNode("bridge", ""))
		own := r.c.cfg.Nodes
		exit, _ := keyed(t, testNode("exit", "g")) // the exit's own key, not the bridge's
		node.directory = exit
		r.answers = node
		events := r.recordEvents()
		r.run()
		r.waitSession()
		synctest.Wait()
		if got := drained(events, EventProfileUpdate, EventNoNodes); len(got) != 0 {
			t.Errorf("events %+v, want none", got)
		}
		if !reflect.DeepEqual(r.c.cfg.Nodes, own) {
			t.Errorf("the config holds %+v, want its own nodes", r.c.cfg.Nodes)
		}
		if ids := nodeIDs(r.picker.list()); !reflect.DeepEqual(ids, []string{"bridge"}) {
			t.Errorf("the picker holds %v, want [bridge]", ids)
		}
		r.stop()
	})
}

// A node that answers no control stream leaves the session as it is.
func TestHelloFromAnOldNodeChangesNothing(t *testing.T) {
	crypto.AESGCMThroughput()
	synctest.Test(t, func(t *testing.T) {
		r := newLoopRig(t, "", &fixedProbe{}, testNode("a", "g"))
		events := r.recordEvents()
		r.run()
		first := r.waitSession()
		nextHello()
		if got := drained(events, EventProfileUpdate, EventNoNodes, EventDeviceLimit, EventDisconnected); len(got) != 0 {
			t.Errorf("events %+v", got)
		}
		if r.c.Session() != first {
			t.Error("the session changed")
		}
		r.stop()
	})
}

func TestSetDeviceAnnouncesHashedID(t *testing.T) {
	crypto.AESGCMThroughput()
	synctest.Test(t, func(t *testing.T) {
		static := mustKeypair(t)
		r := newLoopRig(t, "", &fixedProbe{}, testNode("a", "g"))
		r.c.SetDevice("android-id-1", "Pixel 8")
		r.runAs(static)
		r.waitSession()
		synctest.Wait()
		r.stop()

		r.mu.Lock()
		defer r.mu.Unlock()
		want := session.Device{ID: session.DeviceID("android-id-1", static.Public), Name: "Pixel 8"}
		if len(r.devices) != 1 || r.devices[0] == nil || *r.devices[0] != want {
			t.Errorf("the handshake announced %+v, want %+v", r.devices, want)
		}
	})
}

func TestDevicesListsAndRemoves(t *testing.T) {
	crypto.AESGCMThroughput()
	synctest.Test(t, func(t *testing.T) {
		if _, err := New(&config.ClientConfig{}, nil, nil).Devices(t.Context()); !errors.Is(err, ErrNotConnected) {
			t.Fatalf("Devices with no session: %v, want ErrNotConnected", err)
		}
		list := []control.DeviceInfo{{ID: "d1", Name: "phone", LastSeen: 42, Current: true}}
		node := &fakeNode{state: control.StateFull, devices: list}
		r, _ := helloRig(t, node)
		got, err := r.c.Devices(t.Context())
		if err != nil || !reflect.DeepEqual(got, list) {
			t.Fatalf("Devices = %+v, %v", got, err)
		}
		if err := r.c.RemoveDevice(t.Context(), "d2"); err != nil {
			t.Fatal(err)
		}
		if removed := node.removals(); !reflect.DeepEqual(removed, []string{"d2"}) {
			t.Errorf("removed %v", removed)
		}
		r.stop()
	})
}

// A limited session that frees a slot is dropped and replaced at once, so
// the next handshake is admitted.
func TestRemoveDeviceWhileLimitedReconnects(t *testing.T) {
	crypto.AESGCMThroughput()
	synctest.Test(t, func(t *testing.T) {
		r, _ := helloRig(t, &fakeNode{state: control.StateLimited})
		first := r.c.Session()
		if err := r.c.RemoveDevice(t.Context(), "d2"); err != nil {
			t.Fatal(err)
		}
		removed := time.Now()
		synctest.Wait()
		if again := r.waitSession(); again == first {
			t.Fatal("still on the limited session")
		}
		if waited := time.Since(removed); waited != 0 {
			t.Errorf("reconnected after %v, want at once", waited)
		}
		r.stop()
		r.assertDialed("a:443", "a:443")
	})
}

// A limited session asks again every limitedHelloInterval; once a slot is
// free elsewhere (the node answers "full"), the client replaces the session
// at once, so the next handshake is admitted.
func TestLimitedSessionReconnectsOnceASlotIsFree(t *testing.T) {
	crypto.AESGCMThroughput()
	synctest.Test(t, func(t *testing.T) {
		node := &fakeNode{state: control.StateLimited}
		r, _ := helloRig(t, node)
		first := r.c.Session()
		node.setState(control.StateFull)
		time.Sleep(limitedHelloInterval)
		synctest.Wait()
		if again := r.waitSession(); again == first {
			t.Fatal("still on the limited session")
		}
		if waited := time.Since(r.start); waited != limitedHelloInterval {
			t.Errorf("reconnected after %v, want %v", waited, limitedHelloInterval)
		}
		r.stop()
		r.assertDialed("a:443", "a:443")
	})
}

// Removing its own device ends the session, maybe before the node's
// answer is out: that is the removal working, and the client stops
// rather than reconnect and take the slot back. Another device's removal
// that goes unanswered is an error.
func TestRemoveOwnDeviceStopsTheClient(t *testing.T) {
	crypto.AESGCMThroughput()
	synctest.Test(t, func(t *testing.T) {
		static := mustKeypair(t)
		node := &fakeNode{state: control.StateFull}
		r := newLoopRig(t, "", &fixedProbe{}, testNode("a", "g"))
		node.onRemove = func() { _ = r.serverSess.Load().Close() }
		r.answers = node
		events := r.recordEvents()
		r.c.SetDevice("android-id-1", "Pixel 8")
		r.runAs(static)
		r.waitSession()

		if err := r.c.RemoveDevice(t.Context(), "d2"); err == nil {
			t.Error("a removal whose session ends unanswered succeeded for another device")
		}
		// The client may still hold the session the node just ended; the
		// next removal has to go over the one that replaces it.
		nextEvent(events, EventDisconnected)
		nextEvent(events, EventConnected)
		r.waitSession()
		drained(events)
		own := session.DeviceID("android-id-1", static.Public)
		if err := r.c.RemoveDevice(t.Context(), hex.EncodeToString(own[:])); err != nil {
			t.Errorf("removing its own device: %v", err)
			r.cancel() // the client keeps running, so stop it here
		}
		if err := <-r.done; err != nil {
			t.Errorf("the client stopped with %v, want nil", err)
		}
		if got := drained(events, EventDisconnected, EventConnected); len(got) != 1 || got[0].Type != EventDisconnected {
			t.Errorf("events after the removal %+v, want one disconnect", got)
		}
		r.cancel()
		r.assertDialed("a:443", "a:443")
	})
}

// A limited session that dies young blames neither its node nor its
// transport, unlike a full one.
func TestLimitedSessionDyingYoungBlamesNoNode(t *testing.T) {
	crypto.AESGCMThroughput()
	synctest.Test(t, func(t *testing.T) {
		r, _ := helloRig(t, &fakeNode{state: control.StateLimited})
		sess := r.c.Session()
		r.stop()
		for _, limited := range []bool{true, false} {
			var mu sync.Mutex
			var dialed []string
			fb := transport.NewFallback(discardLogger())
			for _, addr := range []string{"first:443", "second:443"} {
				fb.Add("fake", addr, pipeDialer(func(addr string) (transport.Conn, error) {
					mu.Lock()
					dialed = append(dialed, addr)
					mu.Unlock()
					return silentPeer(t), nil
				}))
			}
			conn, backend, err := fb.Dial(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			_ = conn.Close()
			r.c.limited.Store(limited)
			end := r.c.sessionDied(&nodeDialer{fb: fb}, backend, sess, session.ErrKeepAliveTimeout, time.Second)

			mu.Lock()
			dialed = nil
			mu.Unlock()
			conn, _, err = fb.Dial(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			_ = conn.Close()
			heldBack := dialed[0] != "first:443"
			if end.nodeDown == limited || heldBack == limited {
				t.Errorf("limited %v: node down %v, transport held back %v", limited, end.nodeDown, heldBack)
			}
		}
	})
}

func nodeIDs(nodes []config.ClientNode) []string {
	ids := make([]string, len(nodes))
	for i, n := range nodes {
		ids[i] = n.ID
	}
	return ids
}
