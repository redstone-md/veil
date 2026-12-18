package serve

import (
	"context"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/redstone-md/veil/core/internal/auth"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/control"
	"github.com/redstone-md/veil/core/internal/nodesync"
	"github.com/redstone-md/veil/core/internal/session"
	"github.com/redstone-md/veil/core/internal/users"
)

func newTestServer(t *testing.T) *server {
	t.Helper()
	store, err := users.Open(filepath.Join(t.TempDir(), "users.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	sessions := users.NewSessions()
	return &server{store: store, sessions: sessions, devices: users.NewDevices(sessions), directory: &nodesync.Directory{}}
}

func newAdmitServer(t *testing.T) (*server, *users.User) {
	t.Helper()
	s := newTestServer(t)
	u, err := s.store.CreateUser(context.Background(), "alice", "key-a")
	if err != nil {
		t.Fatal(err)
	}
	return s, u
}

// newReplicaServer stores alice as a panel's user with access.
func newReplicaServer(t *testing.T, access users.Access) (*server, *users.User) {
	t.Helper()
	ctx := context.Background()
	s := newTestServer(t)
	r := users.ReplicaUser{ID: "u1", Name: "alice", PubkeyB64: "key-a", Status: users.StatusActive, Access: access}
	if _, err := s.store.ApplyReplica(ctx, true, []users.ReplicaUser{r}, nil, 1); err != nil {
		t.Fatal(err)
	}
	u, err := s.store.GetUser(ctx, "u1")
	if err != nil {
		t.Fatal(err)
	}
	return s, u
}

func testDevice(b byte, name string) *session.Device {
	d := &session.Device{Name: name}
	d.ID[0] = b
	return d
}

// openSession admits a session of u from dev and returns its context and
// control handler.
func openSession(t *testing.T, s *server, u *users.User, dev *session.Device) (context.Context, *sessionControl) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	adm, err := s.admit(context.Background(), &auth.Result{UserID: u.ID, Name: u.Name}, u.PubkeyB64, dev, cancel, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(adm.remove)
	return ctx, s.control(u.ID, dev, adm.limited, false)
}

// A poll can revoke, delete or re-key a user between the handshake's auth
// check and the session's registration, too late for the poll to close it.
// admit registers first and then checks the user again, so such a session
// never starts.
func TestAdmitRefusesUserChangedDuringHandshake(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name   string
		change func(*testing.T, *users.Store, string)
	}{
		{"deleted", func(t *testing.T, s *users.Store, id string) {
			if err := s.DeleteUser(ctx, id); err != nil {
				t.Fatal(err)
			}
		}},
		{"re-keyed", func(t *testing.T, s *users.Store, id string) {
			if err := s.RegenKey(ctx, id, "key-b"); err != nil {
				t.Fatal(err)
			}
		}},
		{"revoked", func(t *testing.T, s *users.Store, id string) {
			if err := s.SetStatus(ctx, id, users.StatusRevoked); err != nil {
				t.Fatal(err)
			}
		}},
		{"unreadable", func(t *testing.T, s *users.Store, _ string) { s.Close() }},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, u := newAdmitServer(t)
			c.change(t, s.store, u.ID)
			_, err := s.admit(ctx, &auth.Result{UserID: u.ID, Name: u.Name}, "key-a", nil, func() {}, nil)
			if err == nil {
				t.Fatal("session admitted")
			}
			if n := s.sessions.Count(); n != 0 {
				t.Fatalf("%d sessions left registered", n)
			}
		})
	}
}

func TestAdmitRegistersActiveUser(t *testing.T) {
	s, u := newAdmitServer(t)
	adm, err := s.admit(context.Background(), &auth.Result{UserID: u.ID, Name: u.Name}, "key-a", nil, func() {}, nil)
	if err != nil || adm.acc == nil || adm.limited {
		t.Fatalf("admit = %+v, %v; want a full session with an accountant", adm, err)
	}
	if s.sessions.Count() != 1 {
		t.Fatal("session not registered")
	}
	adm.remove()
	if s.sessions.Count() != 0 {
		t.Fatal("session still registered after remove")
	}
}

// A user with a device limit cannot connect from a client that sends no
// device: there is nothing to count against the limit.
func TestAdmitRefusesUserWithLimitAndNoDevice(t *testing.T) {
	s, u := newReplicaServer(t, users.Access{DeviceLimit: 2})
	if _, err := s.admit(context.Background(), &auth.Result{UserID: u.ID, Name: u.Name}, "key-a", nil, func() {}, nil); err == nil {
		t.Fatal("session admitted without a device")
	}
	if n := s.sessions.Count(); n != 0 {
		t.Fatalf("%d sessions left registered", n)
	}
}

// A device over the limit gets a limited session. It holds no slot: the
// panel never hears of it and closing devices leaves it alone, but closing
// the user still reaches it.
func TestAdmitLimitedSessionHoldsNoSlot(t *testing.T) {
	known := testDevice(1, "phone")
	s, u := newReplicaServer(t, users.Access{DeviceLimit: 1, Devices: []string{known.HexID()}})
	ctx, _ := openSession(t, s, u, testDevice(2, "laptop"))
	adm, err := s.admit(context.Background(), &auth.Result{UserID: u.ID, Name: u.Name}, "key-a", testDevice(3, "tablet"), func() {}, nil)
	if err != nil || !adm.limited {
		t.Fatalf("admit = %+v, %v; want a limited session", adm, err)
	}
	defer adm.remove()
	if got := s.sessions.LiveDevices(); len(got) != 0 {
		t.Fatalf("limited sessions hold slots: %v", got)
	}
	if got := s.devices.Seen(); len(got) != 0 {
		t.Fatalf("limited devices reported: %v", got)
	}
	s.sessions.Close(u.ID)
	if ctx.Err() == nil {
		t.Fatal("closing the user missed a limited session")
	}
}

// Removing a device ends its sessions on this node, the session asking
// included when it is that device, and queues the removal for the panel.
// The user's other devices stay connected.
func TestRemoveDeviceClosesItsSessionsAndReports(t *testing.T) {
	ctx := context.Background()
	phone, laptop := testDevice(1, "phone"), testDevice(2, "laptop")
	s, u := newReplicaServer(t, users.Access{DeviceLimit: 2, Devices: []string{phone.HexID(), laptop.HexID()}})
	current, h := openSession(t, s, u, phone)
	otherPhone, _ := openSession(t, s, u, phone)
	laptopSess, _ := openSession(t, s, u, laptop)

	if err := h.RemoveDevice(ctx, strings.ToUpper(phone.HexID())); err != nil {
		t.Fatal(err)
	}
	if current.Err() == nil || otherPhone.Err() == nil {
		t.Fatal("the removed device's sessions are still live")
	}
	if laptopSess.Err() != nil {
		t.Fatal("the user's other device lost its session")
	}
	want := []string{phone.HexID()}
	var got []string
	for _, r := range s.devices.Removed() {
		got = append(got, r.ID)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("removals for the next poll = %v, want %v", got, want)
	}
	devs, err := h.Devices(ctx)
	if err != nil || len(devs) != 1 || devs[0].ID != laptop.HexID() {
		t.Fatalf("devices after removal = %+v, %v; want the laptop", devs, err)
	}
	if err := h.RemoveDevice(ctx, phone.HexID()); err == nil || err.Error() != "unknown device" {
		t.Fatalf("removing it again: %v, want unknown device", err)
	}
}

func TestDevicesMarksTheCurrentDevice(t *testing.T) {
	phone, laptop := testDevice(1, "phone"), testDevice(2, "laptop")
	s, u := newReplicaServer(t, users.Access{DeviceLimit: 3, Devices: []string{phone.HexID()}})
	openSession(t, s, u, phone)
	_, h := openSession(t, s, u, laptop) // pending
	devs, err := h.Devices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []control.DeviceInfo{
		{ID: phone.HexID(), Name: "phone", LastSeen: devs[0].LastSeen},
		{ID: laptop.HexID(), Name: "laptop", LastSeen: devs[1].LastSeen, Current: true},
	}
	if !slices.Equal(devs, want) || devs[0].LastSeen == 0 {
		t.Fatalf("devices = %+v, want %+v", devs, want)
	}
}

func TestHelloReportsLimitedState(t *testing.T) {
	known := testDevice(1, "phone")
	s, u := newReplicaServer(t, users.Access{DeviceLimit: 1, Devices: []string{known.HexID()}})
	_, full := openSession(t, s, u, known)
	_, limited := openSession(t, s, u, testDevice(2, "laptop"))
	for h, want := range map[*sessionControl]string{full: control.StateFull, limited: control.StateLimited} {
		if hello, err := h.Hello(context.Background(), control.HelloRequest{}); err != nil || hello.State != want {
			t.Fatalf("hello = %+v, %v; want state %s", hello, err, want)
		}
	}
}

// A limited session's hello reads "full" once a slot is free, here one freed
// from another session, so the client reconnects and is admitted.
func TestHelloOfALimitedSessionSaysFullOnceASlotIsFree(t *testing.T) {
	ctx := context.Background()
	phone := testDevice(1, "phone")
	s, u := newReplicaServer(t, users.Access{DeviceLimit: 1, Devices: []string{phone.HexID()}})
	_, phoneCtl := openSession(t, s, u, phone)
	_, limited := openSession(t, s, u, testDevice(2, "laptop"))
	if hello, err := limited.Hello(ctx, control.HelloRequest{}); err != nil || hello.State != control.StateLimited {
		t.Fatalf("hello = %+v, %v; want limited while the phone holds the slot", hello, err)
	}
	if err := phoneCtl.RemoveDevice(ctx, phone.HexID()); err != nil {
		t.Fatal(err)
	}
	if hello, err := limited.Hello(ctx, control.HelloRequest{}); err != nil || hello.State != control.StateFull {
		t.Fatalf("hello = %+v, %v; want full once the phone is removed", hello, err)
	}
}

// A limited session's first hello says "limited" even when a slot freed
// since admission: the client reconnects only on a "full" after it, and would
// otherwise stay on a session that carries nothing.
func TestFirstHelloOfALimitedSessionSaysLimited(t *testing.T) {
	ctx := context.Background()
	phone := testDevice(1, "phone")
	s, u := newReplicaServer(t, users.Access{DeviceLimit: 1, Devices: []string{phone.HexID()}})
	_, limited := openSession(t, s, u, testDevice(2, "laptop"))
	s.devices.Remove(u.ID, phone.HexID())
	for _, want := range []string{control.StateLimited, control.StateFull} {
		if hello, err := limited.Hello(ctx, control.HelloRequest{}); err != nil || hello.State != want {
			t.Fatalf("hello = %+v, %v; want %s", hello, err, want)
		}
	}
}

func TestHelloSendsNodesOnlyWhenDigestDiffers(t *testing.T) {
	ctx := context.Background()
	n1, n2, n3 := config.ClientNode{ID: "n1", Group: "G1"}, config.ClientNode{ID: "n2", Group: "G2"}, config.ClientNode{ID: "n3", Group: "G2"}
	s, u := newReplicaServer(t, users.Access{Groups: []string{"g2", "g1"}})
	s.directory.Update(map[string][]config.ClientNode{"g1": {n1}, "g2": {n2, n3}, "g3": {{ID: "n4", Group: "G3"}}}, "d1", map[string]int{"n1": 2})
	n1.Groups, n2.Groups, n3.Groups = []string{"G1"}, []string{"G2"}, []string{"G2"}
	_, h := openSession(t, s, u, nil)

	hello, err := h.Hello(ctx, control.HelloRequest{})
	if err != nil {
		t.Fatal(err)
	}
	want := []config.ClientNode{n2, n3, n1}
	if !slices.EqualFunc(hello.Nodes, want, func(a, b config.ClientNode) bool { return a.ID == b.ID }) {
		t.Fatalf("nodes = %+v, want %+v", hello.Nodes, want)
	}
	if hello.NodesDigest != control.NodesDigest(want) || hello.Load["n1"] != 2 {
		t.Fatalf("hello = %+v", hello)
	}

	again, err := h.Hello(ctx, control.HelloRequest{NodesDigest: hello.NodesDigest})
	if err != nil {
		t.Fatal(err)
	}
	if again.Nodes != nil || again.NodesDigest != hello.NodesDigest {
		t.Fatalf("hello with the current digest = %+v, want no nodes", again)
	}
}

// Hello gives the load of the user's nodes only, so a user learns nothing of
// the groups they are not in; with the client's list current too.
func TestHelloLoadCoversTheUsersNodesOnly(t *testing.T) {
	ctx := context.Background()
	s, u := newReplicaServer(t, users.Access{Groups: []string{"g1"}})
	s.directory.Update(map[string][]config.ClientNode{"g1": {{ID: "n1"}}, "g2": {{ID: "n2"}}}, "d1", map[string]int{"n1": 2, "n2": 5})
	_, h := openSession(t, s, u, nil)
	hello, err := h.Hello(ctx, control.HelloRequest{})
	if err != nil {
		t.Fatal(err)
	}
	again, err := h.Hello(ctx, control.HelloRequest{NodesDigest: hello.NodesDigest})
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range []map[string]int{hello.Load, again.Load} {
		if !maps.Equal(got, map[string]int{"n1": 2}) {
			t.Errorf("load = %v, want n1's only", got)
		}
	}
}

// A user whose groups have no nodes here gets an empty list, so the app can
// say there are no servers; its digest is that of an empty JSON array.
func TestUserWithoutGroupsGetsEmptyNodeList(t *testing.T) {
	s, u := newReplicaServer(t, users.Access{})
	s.directory.Update(map[string][]config.ClientNode{"g1": {{ID: "n1"}}}, "d1", nil)
	_, h := openSession(t, s, u, nil)
	hello, err := h.Hello(context.Background(), control.HelloRequest{NodesDigest: "old"})
	if err != nil {
		t.Fatal(err)
	}
	if hello.Nodes == nil || len(hello.Nodes) != 0 {
		t.Fatalf("nodes = %#v, want an empty list", hello.Nodes)
	}
	if want := control.NodesDigest([]config.ClientNode{}); hello.NodesDigest != want {
		t.Fatalf("digest = %q, want %q", hello.NodesDigest, want)
	}
}

// A node that holds no directory (no panel, or no answer yet since it
// started) cannot tell a client its nodes: it answers with the client's own
// digest, so the client keeps the list it has.
func TestHelloWithoutDirectoryKeepsClientNodes(t *testing.T) {
	s, u := newAdmitServer(t)
	_, h := openSession(t, s, u, nil)
	hello, err := h.Hello(context.Background(), control.HelloRequest{NodesDigest: "abc"})
	if err != nil {
		t.Fatal(err)
	}
	if hello.Nodes != nil || hello.NodesDigest != "abc" || hello.State != control.StateFull {
		t.Fatalf("hello = %+v, want the client's digest back", hello)
	}
}

// A session a bridge tunnelled here reaches the client through the
// bridge's address, which the directory does not list: the hello never
// hands it the directory, whose nodes the client would dial directly,
// and keeps the client's own list.
func TestHelloThroughABridgeKeepsClientNodes(t *testing.T) {
	s, u := newReplicaServer(t, users.Access{Groups: []string{"g1"}})
	s.directory.Update(map[string][]config.ClientNode{"g1": {{ID: "n1"}}}, "d1", map[string]int{"n1": 2})
	h := s.control(u.ID, nil, false, true) // a tunnelled session
	hello, err := h.Hello(context.Background(), control.HelloRequest{NodesDigest: "abc"})
	if err != nil {
		t.Fatal(err)
	}
	if hello.Nodes != nil || hello.NodesDigest != "abc" || len(hello.Load) != 0 || hello.State != control.StateFull {
		t.Fatalf("hello = %+v, want the client's digest back and nothing else", hello)
	}
}
