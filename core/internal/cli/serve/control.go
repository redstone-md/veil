package serve

import (
	"context"
	"errors"
	"strings"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/control"
	"github.com/redstone-md/veil/core/internal/nodesync"
	"github.com/redstone-md/veil/core/internal/session"
	"github.com/redstone-md/veil/core/internal/users"
)

var errUnknownDevice = errors.New("unknown device")

// sessionControl answers the control requests of one session: its state,
// its user's nodes and devices, and removing a device.
type sessionControl struct {
	store     *users.Store // nil without a user store
	devices   *users.Devices
	directory *nodesync.Directory
	userID    string // "" for a key from authorized_keys
	device    string // the session's device ID, "" if the client sent none
	limited   bool
}

// control returns the control handler of a session of userID from dev.
func (s *server) control(userID string, dev *session.Device, limited bool) *sessionControl {
	return &sessionControl{
		store:     s.store,
		devices:   s.devices,
		directory: s.directory,
		userID:    userID,
		device:    users.DeviceHex(dev),
		limited:   limited,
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
// listed only when digest is stale. A node holding no directory (no panel,
// or none received yet) answers with digest itself, so the client keeps the
// nodes it has.
func (c *sessionControl) Hello(ctx context.Context, digest string) (control.Hello, error) {
	h := control.Hello{State: control.StateFull, NodesDigest: digest, Load: c.directory.Load()}
	if c.limited {
		h.State = control.StateLimited
	}
	u, err := c.user(ctx)
	if err != nil || u == nil {
		return h, err
	}
	nodes, ok := c.directory.Nodes(u.Groups)
	if !ok {
		return h, nil
	}
	h.NodesDigest = config.NodesDigest(nodes)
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
		return errUnknownDevice
	}
	c.devices.Remove(u.ID, id)
	return nil
}
