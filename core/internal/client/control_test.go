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
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/control"
	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/session"
	"github.com/redstone-md/veil/core/internal/sharelink"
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

func (n *fakeNode) Hello(_ context.Context, digest string) (control.Hello, error) {
	n.mu.Lock()
	n.digests = append(n.digests, digest)
	n.mu.Unlock()
	h := control.Hello{State: n.state, NodesDigest: digest, Load: map[string]int{"a": 7}}
	if n.directory != nil {
		h.NodesDigest = config.NodesDigest(n.directory)
		if h.NodesDigest != digest {
			h.Nodes = n.directory
		}
	}
	return h, nil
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
		if want := config.NodesDigest(node.directory); len(digests) != 2 || digests[1] != want {
			t.Errorf("hellos sent digests %v, want the new list's %s second", digests, want)
		}
		r.stop()
	})
}

// Review Focus 4: an old single-node config, connected to a node that
// holds no directory, gets no profile update.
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
		if digests, want := node.sentDigests(), config.NodesDigest(old.NodeList()); len(digests) != 1 || digests[0] != want {
			t.Errorf("hello sent digests %v, want [%s]", digests, want)
		}
		if old.Nodes != nil || len(old.Servers) != 1 {
			t.Errorf("the config changed: %+v", old)
		}
		r.stop()
	})
}

func TestEmptyNodeListEmitsNoNodes(t *testing.T) {
	crypto.AESGCMThroughput()
	synctest.Test(t, func(t *testing.T) {
		r, events := helloRig(t, &fakeNode{state: control.StateFull, directory: []config.ClientNode{}})
		if got := drained(events, EventNoNodes, EventProfileUpdate); len(got) != 1 || got[0].Type != EventNoNodes {
			t.Fatalf("events %+v, want one no-nodes event", got)
		}
		if n := len(r.picker.list()); n != 0 {
			t.Errorf("the picker holds %d nodes, want none", n)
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
		if node.removed[0] != "d2" {
			t.Errorf("removed %v", node.removed)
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

// Removing its own device ends the session, maybe before the node's
// answer is out: that is the removal working.
func TestRemoveOwnDeviceSucceedsWhenTheSessionEnds(t *testing.T) {
	crypto.AESGCMThroughput()
	synctest.Test(t, func(t *testing.T) {
		static := mustKeypair(t)
		node := &fakeNode{state: control.StateFull}
		r := newLoopRig(t, "", &fixedProbe{}, testNode("a", "g"))
		node.onRemove = func() { _ = r.serverSess.Load().Close() }
		r.answers = node
		r.c.SetDevice("android-id-1", "Pixel 8")
		r.runAs(static)
		r.waitSession()

		own := session.DeviceID("android-id-1", static.Public)
		if err := r.c.RemoveDevice(t.Context(), hex.EncodeToString(own[:])); err != nil {
			t.Errorf("removing its own device: %v", err)
		}
		r.waitSession()
		if err := r.c.RemoveDevice(t.Context(), "d2"); err == nil {
			t.Error("a removal whose session ends unanswered succeeded for another device")
		}
		r.stop()
	})
}

func nodeIDs(nodes []config.ClientNode) []string {
	ids := make([]string, len(nodes))
	for i, n := range nodes {
		ids[i] = n.ID
	}
	return ids
}
