package users

import (
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/session"
)

// Admission is how a node lets a user's session in.
type Admission int

const (
	// AdmitFull is a session that carries traffic.
	AdmitFull Admission = iota
	// AdmitLimited is a device over the user's limit: the session carries
	// control streams only, so the user can free a slot.
	AdmitLimited
	// AdmitRefused is a user with a device limit whose client sent no
	// device: there is nothing to count, so the session does not start.
	AdmitRefused
)

func (a Admission) String() string {
	switch a {
	case AdmitFull:
		return "full"
	case AdmitLimited:
		return "limited"
	case AdmitRefused:
		return "refused"
	default:
		return "unknown"
	}
}

// Device is one of a user's devices as this node knows it. LastSeen is unix
// seconds, 0 when the device did not connect here this run.
type Device struct {
	ID, Name string
	LastSeen int64
}

// seenDevice is a device's latest name and admission time on this node.
type seenDevice struct {
	name string
	at   int64
}

// Devices is a node's side of the device limit. The replica holds each
// user's devices the panel accepted; Devices adds what the panel has not
// decided yet, and tells the panel what this node saw and removed:
//
//   - a new device admitted into a free slot is pending, and counts against
//     the limit, until the panel lists it or rejects it;
//   - a device removed here no longer counts, though the replica lists it
//     until the panel has applied the removal;
//   - every admitted device is reported to the panel with its name.
//
// The state lives in memory: a restarted node learns again from its clients.
type Devices struct {
	sessions *Sessions
	now      func() time.Time

	mu      sync.Mutex
	names   map[panelsync.DeviceRef]seenDevice // every device admitted this run
	fresh   map[panelsync.DeviceRef]struct{}   // admitted since the last Seen
	pending map[panelsync.DeviceRef]struct{}
	removed map[panelsync.DeviceRef]struct{} // still listed by the replica
	outbox  []panelsync.DeviceRef            // removals not yet sent
	sending map[string]struct{}              // users whose removals are in flight
}

// NewDevices returns empty device state whose closes go to sessions.
func NewDevices(sessions *Sessions) *Devices {
	return &Devices{
		sessions: sessions,
		now:      time.Now,
		names:    make(map[panelsync.DeviceRef]seenDevice),
		fresh:    make(map[panelsync.DeviceRef]struct{}),
		pending:  make(map[panelsync.DeviceRef]struct{}),
		removed:  make(map[panelsync.DeviceRef]struct{}),
		sending:  make(map[string]struct{}),
	}
}

// Admit decides how a session of u from dev starts. Without a device, a
// user without a limit is admitted and one with a limit is refused. A known
// or pending device is admitted; a new one is too, as pending, while the
// accepted and pending devices leave a slot free (always, without a limit);
// otherwise it is limited.
func (d *Devices) Admit(u *User, dev *session.Device) Admission {
	if dev == nil {
		if u.DeviceLimit > 0 {
			return AdmitRefused
		}
		return AdmitFull
	}
	ref := panelsync.DeviceRef{UserID: u.ID, ID: dev.HexID()}
	d.mu.Lock()
	defer d.mu.Unlock()
	accepted := d.accepted(u)
	_, pending := d.pending[ref]
	switch {
	case pending || slices.Contains(accepted, ref.ID):
	case d.hasRoom(u):
		d.pending[ref] = struct{}{}
	default:
		return AdmitLimited
	}
	d.names[ref] = seenDevice{name: dev.Name, at: d.now().Unix()}
	d.fresh[ref] = struct{}{}
	return AdmitFull
}

// HasRoom reports whether Admit would let a new device of u in now: u has
// no limit, or its accepted and pending devices leave a slot free.
func (d *Devices) HasRoom(u *User) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.hasRoom(u)
}

// hasRoom is HasRoom for callers that hold mu.
func (d *Devices) hasRoom(u *User) bool {
	return u.DeviceLimit == 0 || len(d.accepted(u))+d.pendingOf(u.ID) < u.DeviceLimit
}

// accepted is u's devices the panel accepted, less those removed here.
func (d *Devices) accepted(u *User) []string {
	return slices.DeleteFunc(slices.Clone(u.Devices), func(id string) bool {
		_, gone := d.removed[panelsync.DeviceRef{UserID: u.ID, ID: id}]
		return gone
	})
}

func (d *Devices) pendingOf(userID string) int {
	n := 0
	for ref := range d.pending {
		if ref.UserID == userID {
			n++
		}
	}
	return n
}

// Seen returns the devices to report in the next poll: each admitted since
// the last call, and each still pending, with its admission time. A device
// that stays connected is not reported again: the panel gives an unknown
// device a free slot, so reporting it after a removal elsewhere would add it
// back. A user's new devices wait until that user's removals have reached
// the panel, which records new devices before it applies removals and would
// refuse one whose slot a removal in the same poll frees.
func (d *Devices) Seen() []panelsync.DeviceSeen {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make(map[panelsync.DeviceRef]panelsync.DeviceSeen)
	add := func(ref panelsync.DeviceRef) {
		if _, pending := d.pending[ref]; pending && d.removing(ref.UserID) {
			return
		}
		seen := d.names[ref]
		out[ref] = panelsync.DeviceSeen{UserID: ref.UserID, ID: ref.ID, Name: seen.name, SeenAt: seen.at}
	}
	for ref := range d.fresh {
		add(ref)
	}
	for ref := range d.pending {
		add(ref)
	}
	clear(d.fresh)
	return slices.Collect(maps.Values(out))
}

// removing reports whether userID has removals not yet applied by the panel.
func (d *Devices) removing(userID string) bool {
	if _, ok := d.sending[userID]; ok {
		return true
	}
	return slices.ContainsFunc(d.outbox, func(r panelsync.DeviceRef) bool { return r.UserID == userID })
}

// Removed drains the removals to send in the next poll.
func (d *Devices) Removed() []panelsync.DeviceRef {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := d.outbox
	d.outbox = nil
	for _, r := range out {
		d.sending[r.UserID] = struct{}{}
	}
	return out
}

// Unsent puts back the reports of a poll that failed, for the next one.
func (d *Devices) Unsent(seen []panelsync.DeviceSeen, removed []panelsync.DeviceRef) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, s := range seen {
		ref := panelsync.DeviceRef{UserID: s.UserID, ID: s.ID}
		if _, ok := d.names[ref]; ok {
			d.fresh[ref] = struct{}{}
		}
	}
	for _, r := range removed {
		if !slices.Contains(d.outbox, r) {
			d.outbox = append(d.outbox, r)
		}
	}
}

// Reject applies the panel's refusal of pending devices: they found no free
// slot, so their sessions end.
func (d *Devices) Reject(refs []panelsync.DeviceRef) {
	d.mu.Lock()
	for _, r := range refs {
		delete(d.pending, r)
		delete(d.fresh, r)
	}
	d.mu.Unlock()
	for _, r := range refs {
		d.sessions.CloseDevice(r.UserID, r.ID)
	}
}

// Remove frees a device's slot: its sessions on this node end, it no longer
// counts against the limit, and the removal goes to the panel in the next
// poll. The device can connect again and take a free slot.
func (d *Devices) Remove(userID, id string) {
	ref := panelsync.DeviceRef{UserID: userID, ID: id}
	d.mu.Lock()
	delete(d.pending, ref)
	delete(d.fresh, ref)
	d.removed[ref] = struct{}{}
	if !slices.Contains(d.outbox, ref) {
		d.outbox = append(d.outbox, ref)
	}
	d.mu.Unlock()
	d.sessions.CloseDevice(userID, id)
}

// Reconcile brings the state in line with the replica after a poll applied
// it; all is every stored user. Pending devices the panel now lists are
// settled, removals it applied are done, and users it deleted are
// forgotten. A device that holds a live session but is neither listed nor
// pending was removed elsewhere: its sessions end. A device not admitted yet
// (its session registered, Admit still to come) is left to Admit. The
// sessions without a device of a user who has a limit end too, as admission
// refuses them now.
func (d *Devices) Reconcile(all []*User) {
	live := d.sessions.LiveDevices()
	byID := make(map[string]*User, len(all))
	for _, u := range all {
		byID[u.ID] = u
	}
	listed := func(ref panelsync.DeviceRef) bool {
		u := byID[ref.UserID]
		return u != nil && slices.Contains(u.Devices, ref.ID)
	}

	d.mu.Lock()
	clear(d.sending)
	for ref := range d.removed {
		if !listed(ref) {
			delete(d.removed, ref)
		}
	}
	for ref := range d.pending {
		// A device removed here and connected again stays pending while a
		// stale answer still lists it from before the removal.
		_, removed := d.removed[ref]
		if byID[ref.UserID] == nil || (listed(ref) && !removed) {
			delete(d.pending, ref)
		}
	}
	for ref := range d.names {
		if byID[ref.UserID] == nil {
			delete(d.names, ref)
			delete(d.fresh, ref)
		}
	}
	var dropped []panelsync.DeviceRef
	for _, ref := range live {
		if _, admitted := d.names[ref]; !admitted || byID[ref.UserID] == nil {
			continue
		}
		_, pending := d.pending[ref]
		_, removed := d.removed[ref]
		if !pending && (removed || !listed(ref)) {
			dropped = append(dropped, ref)
		}
	}
	d.mu.Unlock()
	for _, ref := range dropped {
		d.sessions.CloseDevice(ref.UserID, ref.ID)
	}
	// Every applied poll checks again; once closed there is nothing to close.
	for _, u := range all {
		if u.DeviceLimit > 0 {
			d.sessions.CloseDeviceless(u.ID)
		}
	}
}

// List returns u's devices: those the panel accepted, less any removed
// here, then the pending ones by ID. A device not seen here this run is
// named by its ID.
func (d *Devices) List(u *User) []Device {
	d.mu.Lock()
	defer d.mu.Unlock()
	describe := func(id string) Device {
		seen, ok := d.names[panelsync.DeviceRef{UserID: u.ID, ID: id}]
		if !ok {
			return Device{ID: id, Name: id}
		}
		return Device{ID: id, Name: seen.name, LastSeen: seen.at}
	}
	accepted := d.accepted(u)
	out := make([]Device, 0, len(accepted))
	for _, id := range accepted {
		out = append(out, describe(id))
	}
	var pending []string
	for ref := range d.pending {
		if ref.UserID == u.ID && !slices.Contains(accepted, ref.ID) {
			pending = append(pending, ref.ID)
		}
	}
	slices.Sort(pending)
	for _, id := range pending {
		out = append(out, describe(id))
	}
	return out
}

// Has reports whether id is one of u's devices as List shows them.
func (d *Devices) Has(u *User, id string) bool {
	return slices.ContainsFunc(d.List(u), func(dev Device) bool { return dev.ID == id })
}
