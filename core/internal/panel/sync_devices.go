package panel

import (
	"context"
	"errors"

	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/panelsync"
)

// applyDevices records the devices a node saw and removes those it dropped,
// returning the ones refused for lack of a free slot. A node speaks only for
// its own groups' users: entries for other users, or without a device ID,
// are ignored. Removing a device the panel does not know is not an error.
func (p *Panel) applyDevices(ctx context.Context, node store.Node, req panelsync.PollRequest) ([]panelsync.DeviceRef, error) {
	if len(req.Devices) == 0 && len(req.RemovedDevices) == 0 {
		return nil, nil
	}
	member := map[string]bool{}
	owns := func(userID, deviceID string) (bool, error) {
		if deviceID == "" {
			return false, nil
		}
		in, ok := member[userID]
		if !ok {
			groups, err := p.Store.UserGroups(ctx, userID)
			if err != nil {
				return false, err
			}
			in = store.SharesGroup(groups, node.GroupIDs)
			member[userID] = in
		}
		return in, nil
	}

	var seen []panelsync.DeviceSeen
	for _, d := range req.Devices {
		ok, err := owns(d.UserID, d.ID)
		if err != nil {
			return nil, err
		}
		if ok {
			seen = append(seen, d)
		}
	}
	rejected, err := p.Store.RecordDevices(ctx, node.ID, seen, p.now())
	if err != nil {
		return nil, err
	}
	for _, d := range req.RemovedDevices {
		ok, err := owns(d.UserID, d.ID)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		// The node acts for the panel; owns has checked it serves the user.
		if err := p.Store.RemoveDevice(ctx, store.AllWorkspaces(), d.UserID, d.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}
	return rejected, nil
}

// load maps every node that has reported to its live sessions.
func (p *Panel) load(ctx context.Context) (map[string]int, error) {
	nodes, err := p.Store.ListNodes(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int, len(nodes))
	for _, n := range nodes {
		if n.Info != nil {
			out[n.ID] = n.Info.Sessions
		}
	}
	return out, nil
}
