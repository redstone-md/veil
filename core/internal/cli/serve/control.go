package serve

import (
	"context"
	"strings"
	"sync/atomic"

	"github.com/redstone-md/veil/core/internal/control"
	"github.com/redstone-md/veil/core/internal/nodesync"
	"github.com/redstone-md/veil/core/internal/session"
	"github.com/redstone-md/veil/core/internal/users"
)

// sessionControl answers the control requests of one session: its state,
// its user's nodes and devices, and removing a device.
type sessionControl struct {
	store     *users.Store // nil without a user store
	devices   *users.Devices
	directory *nodesync.Directory
	userID    string // "" for a key from authorized_keys
	device    string // the session's device ID, "" if the client sent none
	limited   bool
	// toldLimited: a hello said "limited", so the client knows it is held
	// and reconnects on a later "full".
	toldLimited atomic.Bool
	// tunneled: a bridge forwarded the session, so the client reaches this
	// node at the bridge's address, which the directory does not list.
	tunneled bool
}

// control returns the control handler of a session of userID from dev;
// tunneled says a bridge forwarded it.
func (s *server) control(userID string, dev *session.Device, limited, tunneled bool) *sessionControl {
	return &sessionControl{
		store:     s.store,
		devices:   s.devices,
		directory: s.directory,
		userID:    userID,
		device:    dev.HexID(),
		limited:   limited,
		tunneled:  tunneled,
	}
}

// user reads the session's user again, so answers follow the latest poll;
// nil when the session has no stored user.
func (c *sessionControl) user(ctx context.Context) (*users.User, error) {
	if c.store == nil || c.userID == "" {
		return nil, nil
	}
	return c.store.GetUser(ctx, c.userID)
}

// Hello answers with the session's state and the nodes of the user's groups,
// listed only when digest is stale, with their load. A limited session reads
// "full" once a slot is free, after a first "limited", so its client
// reconnects to take it. A node holding no directory (no panel, or none
// received yet) answers with digest itself, so the client keeps the nodes it
// has; so does a tunneled session, whose client would otherwise trade its
// bridge for the nodes' own addresses. The nodes leave out the optional
// fields the client did not announce (control.HelloRequest.Nodes).
func (c *sessionControl) Hello(ctx context.Context, req control.HelloRequest) (control.Hello, error) {
	digest := req.NodesDigest
	h := control.Hello{State: control.StateFull, NodesDigest: digest}
	u, err := c.user(ctx)
	if err != nil {
		return h, err
	}
	if c.limited && (!c.toldLimited.Load() || u == nil || !c.devices.HasRoom(u)) {
		h.State = control.StateLimited
		c.toldLimited.Store(true)
	}
	if c.tunneled || u == nil {
		return h, nil
	}
	nodes, ok := c.directory.Nodes(u.Groups)
	if !ok {
		return h, nil
	}
	h.Load = c.directory.Load(nodes)
	nodes = req.Nodes(nodes)
	h.NodesDigest = control.NodesDigest(nodes)
	if h.NodesDigest != digest {
		h.Nodes = nodes
	}
	return h, nil
}

// Devices lists the user's accepted and pending devices.
func (c *sessionControl) Devices(ctx context.Context) ([]control.DeviceInfo, error) {
	u, err := c.user(ctx)
	if err != nil || u == nil {
		return nil, err
	}
	list := c.devices.List(u)
	out := make([]control.DeviceInfo, 0, len(list))
	for _, d := range list {
		out = append(out, control.DeviceInfo{ID: d.ID, Name: d.Name, LastSeen: d.LastSeen, Current: d.ID == c.device})
	}
	return out, nil
}

// RemoveDevice frees one of the user's device slots. The device's sessions
// on this node end, this one too when it is that device: the client may then
// see the session close before the answer arrives.
func (c *sessionControl) RemoveDevice(ctx context.Context, id string) error {
	id = strings.ToLower(id)
	u, err := c.user(ctx)
	if err != nil {
		return err
	}
	if u == nil || !c.devices.Has(u, id) {
		return control.ErrUnknownDevice
	}
	c.devices.Remove(u.ID, id)
	return nil
}
