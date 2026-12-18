package panel

import (
	"context"

	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/users"
)

// userRecords turns users into their replicated form, with each user's
// effective device limit and accepted devices.
func (p *Panel) userRecords(ctx context.Context, us []store.User) ([]panelsync.UserRecord, error) {
	out := make([]panelsync.UserRecord, 0, len(us))
	if len(us) == 0 {
		return out, nil
	}
	defaults, err := p.Store.GetDefaults(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(us))
	for i, u := range us {
		ids[i] = u.ID
	}
	devices, err := p.Store.UserDeviceIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, u := range us {
		status := u.Status
		if status == store.StatusOnHold {
			// Nodes admit an on-hold user as active, so the first
			// connection, which starts the expiry, can happen.
			status = users.StatusActive
		}
		rec := panelsync.UserRecord{
			ID: u.ID, Name: u.Name, PubkeyB64: u.PubkeyB64,
			Status: string(status), Quota: u.Quota, Used: u.Used,
			Groups:      u.Groups,
			DeviceLimit: store.EffectiveLimit(u, defaults),
			Devices:     devices[u.ID],
		}
		if rec.Devices == nil {
			rec.Devices = []string{}
		}
		if u.ExpiresAt != nil {
			t := u.ExpiresAt.Unix()
			rec.ExpiresAt = &t
		}
		out = append(out, rec)
	}
	return out, nil
}
