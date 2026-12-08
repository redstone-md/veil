package users

import (
	"encoding/hex"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/session"
)

func device(b byte, name string) *session.Device {
	d := &session.Device{Name: name}
	d.ID[0] = b
	return d
}

func hexID(d *session.Device) string { return hex.EncodeToString(d.ID[:]) }

func ref(d *session.Device) panelsync.DeviceRef {
	return panelsync.DeviceRef{UserID: "u1", ID: hexID(d)}
}

func limitedUser(limit int, devices ...*session.Device) *User {
	u := &User{ID: "u1", Status: StatusActive}
	u.DeviceLimit = limit
	for _, d := range devices {
		u.Devices = append(u.Devices, hexID(d))
	}
	return u
}

func newDevices(t *testing.T) (*Devices, *Sessions) {
	t.Helper()
	s := NewSessions()
	d := NewDevices(s)
	d.now = func() time.Time { return time.Unix(1000, 0) }
	return d, s
}

func seenIDs(seen []panelsync.DeviceSeen) []string {
	ids := make([]string, 0, len(seen))
	for _, s := range seen {
		ids = append(ids, s.ID)
	}
	slices.Sort(ids)
	return ids
}

func TestAdmit(t *testing.T) {
	a, b, c := device(1, "a"), device(2, "b"), device(3, "c")
	for _, tc := range []struct {
		name  string
		user  *User
		setup func(*Devices)
		dev   *session.Device
		want  Admission
		// pending is whether dev is left waiting for the panel's verdict.
		pending bool
	}{
		{name: "unlimited without device", user: limitedUser(0), want: AdmitFull},
		{name: "unlimited new device", user: limitedUser(0, a), dev: b, want: AdmitFull, pending: true},
		{name: "limit without device", user: limitedUser(2), want: AdmitRefused},
		{name: "known device at the limit", user: limitedUser(1, a), dev: a, want: AdmitFull},
		{name: "pending device at the limit", user: limitedUser(1), setup: func(d *Devices) { d.Admit(limitedUser(1), b) }, dev: b, want: AdmitFull, pending: true},
		{name: "new device under the limit", user: limitedUser(2, a), dev: b, want: AdmitFull, pending: true},
		{name: "new device at the limit", user: limitedUser(1, a), dev: b, want: AdmitLimited},
		{name: "pending devices count", user: limitedUser(2, a), setup: func(d *Devices) { d.Admit(limitedUser(2, a), c) }, dev: b, want: AdmitLimited},
		{name: "removed device takes a free slot again", user: limitedUser(1, a), setup: func(d *Devices) { d.Remove("u1", hexID(a)) }, dev: a, want: AdmitFull, pending: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, _ := newDevices(t)
			if tc.setup != nil {
				tc.setup(d)
			}
			if got := d.Admit(tc.user, tc.dev); got != tc.want {
				t.Fatalf("Admit = %v, want %v", got, tc.want)
			}
			if tc.dev == nil {
				return
			}
			if _, pending := d.pending[ref(tc.dev)]; pending != tc.pending {
				t.Fatalf("pending = %v, want %v", pending, tc.pending)
			}
		})
	}
}

// A device is reported in the poll after it is admitted, and a new one in
// every poll until the panel decides on it. A known device is not reported
// again while it stays connected: the panel would put a device it removed
// meanwhile back into the freed slot. A limited device is never reported.
func TestSeenReportsNewAndPendingDevices(t *testing.T) {
	a, b, c := device(1, "phone"), device(2, "laptop"), device(3, "tablet")
	d, _ := newDevices(t)
	d.Admit(limitedUser(2, a), a)
	d.Admit(limitedUser(2, a), b) // pending
	if got := d.Admit(limitedUser(2, a), c); got != AdmitLimited {
		t.Fatalf("Admit(c) = %v, want limited", got)
	}

	for poll, want := range [][]string{{hexID(a), hexID(b)}, {hexID(b)}} {
		got := d.Seen()
		if ids := seenIDs(got); !slices.Equal(ids, want) {
			t.Fatalf("poll %d reported %v, want %v", poll, ids, want)
		}
		i := slices.IndexFunc(got, func(s panelsync.DeviceSeen) bool { return s.ID == want[0] })
		if got[i].UserID != "u1" || got[i].SeenAt != 1000 || got[i].Name == "" {
			t.Fatalf("poll %d reported %+v", poll, got[i])
		}
	}
}

// A known device that connected and left between polls is reported once.
func TestSeenReportsDeviceThatLeftOnce(t *testing.T) {
	a := device(1, "phone")
	d, _ := newDevices(t)
	d.Admit(limitedUser(1, a), a)
	if got := seenIDs(d.Seen()); !slices.Equal(got, []string{hexID(a)}) {
		t.Fatalf("first poll reported %v", got)
	}
	if got := d.Seen(); len(got) != 0 {
		t.Fatalf("second poll reported %v, want nothing", got)
	}
}

// The panel records new devices before it applies removals, so a new device
// reported in the same poll as the removal that frees its slot would be
// refused. New devices of a user wait for that user's removals to land.
func TestSeenHoldsNewDevicesBackUntilRemovalsLand(t *testing.T) {
	a, b := device(1, "old"), device(2, "new")
	d, _ := newDevices(t)
	d.Remove("u1", hexID(a))
	if got := d.Admit(limitedUser(1, a), b); got != AdmitFull {
		t.Fatalf("Admit = %v, want full", got)
	}
	removed := d.Removed()
	if len(removed) != 1 || removed[0] != ref(a) {
		t.Fatalf("Removed() = %v, want a", removed)
	}
	if got := d.Seen(); len(got) != 0 {
		t.Fatalf("new device reported with its user's removal: %v", got)
	}
	d.Reconcile([]*User{limitedUser(1)}) // the panel dropped a
	if got := seenIDs(d.Seen()); !slices.Equal(got, []string{hexID(b)}) {
		t.Fatalf("after the removal landed: %v, want b", got)
	}
}

// A poll that fails puts its reports back for the next one.
func TestUnsentReportsAreResent(t *testing.T) {
	a, b := device(1, "phone"), device(2, "laptop")
	d, _ := newDevices(t)
	d.Admit(limitedUser(1, b), b)
	d.Remove("u1", hexID(a))
	seen, removed := d.Seen(), d.Removed()
	d.Unsent(seen, removed)
	if got := d.Removed(); !slices.Equal(got, removed) {
		t.Fatalf("Removed() after a failed poll = %v, want %v", got, removed)
	}
	if got := seenIDs(d.Seen()); !slices.Equal(got, []string{hexID(b)}) {
		t.Fatalf("Seen() after a failed poll = %v, want b", got)
	}
}

func TestRejectClosesSessionsAndFreesTheSlot(t *testing.T) {
	a, b := device(1, "a"), device(2, "b")
	d, s := newDevices(t)
	closed := false
	d.Admit(limitedUser(1), a)
	s.Add("u1", hexID(a), func() { closed = true })
	d.Reject([]panelsync.DeviceRef{ref(a)})
	if !closed {
		t.Fatal("rejected device's session still live")
	}
	if got := d.Admit(limitedUser(1), b); got != AdmitFull {
		t.Fatalf("Admit(b) = %v, want the slot a held", got)
	}
}

func TestRemoveClosesSessionsAndQueuesTheRemoval(t *testing.T) {
	a := device(1, "a")
	d, s := newDevices(t)
	closed := false
	s.Add("u1", hexID(a), func() { closed = true })
	d.Remove("u1", hexID(a))
	d.Remove("u1", hexID(a))
	if !closed {
		t.Fatal("removed device's session still live")
	}
	if got := d.Removed(); len(got) != 1 || got[0] != ref(a) {
		t.Fatalf("Removed() = %v, want a once", got)
	}
	if got := d.Removed(); len(got) != 0 {
		t.Fatalf("second Removed() = %v, want nothing", got)
	}
}

// A device the panel stopped listing (removed in the panel or on another
// node) loses its sessions here, unless it is waiting for a verdict. That
// holds for unlimited users too; limited sessions are left alone.
func TestReconcileClosesDroppedDevices(t *testing.T) {
	a, b := device(1, "a"), device(2, "b")
	d, s := newDevices(t)
	live := map[string]bool{}
	open := func(userID, id string) {
		key := userID + "/" + id
		live[key] = true
		s.Add(userID, id, func() { live[key] = false })
	}
	d.Admit(limitedUser(2, a), a)
	open("u1", hexID(a))
	d.Admit(limitedUser(2, a), b) // pending
	open("u1", hexID(b))
	live["u1/limited"] = true
	s.AddLimited("u1", func() { live["u1/limited"] = false })
	unlimited := &User{ID: "u2", Status: StatusActive}
	unlimited.Devices = []string{hexID(a)}
	d.Admit(unlimited, a)
	d.Admit(unlimited, b) // pending
	open("u2", hexID(a))
	open("u2", hexID(b))

	unlimited.Devices = nil
	d.Reconcile([]*User{limitedUser(2), unlimited})

	want := map[string]bool{
		"u1/" + hexID(a): false, "u1/" + hexID(b): true, "u1/limited": true,
		"u2/" + hexID(a): false, "u2/" + hexID(b): true,
	}
	for key, alive := range want {
		if live[key] != alive {
			t.Errorf("%s live = %v, want %v", key, live[key], alive)
		}
	}
}

// admit registers a session with its device before it reads the user and
// calls Admit. A poll reconciling in that window must not take the new
// device, neither listed nor pending yet, for one removed elsewhere.
func TestReconcileSparesDevicesNotYetAdmitted(t *testing.T) {
	a := device(1, "a")
	d, s := newDevices(t)
	closed := false
	s.Add("u1", hexID(a), func() { closed = true })
	d.Reconcile([]*User{limitedUser(2)})
	if closed {
		t.Fatal("a session still being admitted was closed")
	}
	if got := d.Admit(limitedUser(2), a); got != AdmitFull {
		t.Fatalf("Admit = %v, want full", got)
	}
}

// A device removed here and connected again is pending. A poll answered
// before the panel applied the removal still lists it; that must not settle
// it, or the sweep would take it for removed and close it.
func TestReconcileKeepsReconnectedRemovedDevicePending(t *testing.T) {
	a := device(1, "a")
	d, s := newDevices(t)
	d.Remove("u1", hexID(a))
	if got := d.Admit(limitedUser(2, a), a); got != AdmitFull {
		t.Fatalf("Admit = %v, want full", got)
	}
	closed := false
	s.Add("u1", hexID(a), func() { closed = true })
	d.Reconcile([]*User{limitedUser(2, a)}) // stale: the removal is not applied yet
	if closed {
		t.Fatal("the reconnected device's session was closed")
	}
	if _, ok := d.pending[ref(a)]; !ok {
		t.Fatal("the reconnected device is no longer pending")
	}
}

// A user who gets a device limit (from unlimited) can no longer keep a
// session from a client that sent no device: admission would refuse it now.
// Limited sessions stay, so the user can still free a slot.
func TestReconcileClosesDevicelessSessionsOnceALimitIsSet(t *testing.T) {
	d, s := newDevices(t)
	var deviceless, limited bool
	s.Add("u1", "", func() { deviceless = true })
	s.AddLimited("u1", func() { limited = true })

	d.Reconcile([]*User{limitedUser(0)})
	if deviceless {
		t.Fatal("unlimited user's session without a device closed")
	}
	d.Reconcile([]*User{limitedUser(2)})
	if !deviceless {
		t.Fatal("session without a device survived the new limit")
	}
	if limited {
		t.Fatal("limited session closed")
	}
}

// The panel listing a pending device settles it: it no longer needs reporting.
func TestReconcileSettlesListedDevices(t *testing.T) {
	a := device(1, "a")
	d, _ := newDevices(t)
	d.Admit(limitedUser(1), a)
	d.Reconcile([]*User{limitedUser(1, a)})
	if _, ok := d.pending[ref(a)]; ok {
		t.Fatal("listed device still pending")
	}
	d.Seen() // drain the admission itself
	if got := d.Seen(); len(got) != 0 {
		t.Fatalf("settled device still reported: %v", got)
	}
}

// A user gone from the replica takes their device state along.
func TestReconcileForgetsDeletedUsers(t *testing.T) {
	a := device(1, "a")
	d, _ := newDevices(t)
	d.Admit(limitedUser(1), a)
	d.Reconcile(nil)
	if len(d.pending) != 0 || len(d.names) != 0 {
		t.Fatalf("state kept for a deleted user: pending %v, names %v", d.pending, d.names)
	}
}

func TestListShowsAcceptedThenPendingWithNames(t *testing.T) {
	a, b, c := device(1, "phone"), device(2, "laptop"), device(3, "tablet")
	d, _ := newDevices(t)
	u := limitedUser(3, a, c)
	d.Admit(u, a)
	d.Admit(u, b)
	d.Remove("u1", hexID(c))

	got := d.List(u)
	want := []Device{
		{ID: hexID(a), Name: "phone", LastSeen: 1000},
		{ID: hexID(b), Name: "laptop", LastSeen: 1000},
	}
	if !slices.EqualFunc(got, want, func(x, y Device) bool { return x == y }) {
		t.Fatalf("List = %+v, want %+v", got, want)
	}

	// A device this node never saw is shown by its ID.
	other := limitedUser(3, c)
	other.ID = "u9"
	if got := d.List(other); len(got) != 1 || got[0].Name != hexID(c) || got[0].LastSeen != 0 {
		t.Fatalf("List of an unseen device = %+v", got)
	}
}

func TestDeviceHex(t *testing.T) {
	if DeviceHex(nil) != "" {
		t.Fatal("nil device must have no ID")
	}
	a := device(0xab, "")
	if got := DeviceHex(a); got != "ab"+strings.Repeat("0", 30) {
		t.Fatalf("DeviceHex = %q", got)
	}
}
