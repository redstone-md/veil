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
	for _, u := range us {
		devices, err := p.Store.ListDevices(ctx, u.ID)
		if err != nil {
			return nil, err
		}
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
			Devices:     make([]string, 0, len(devices)),
		}
		if u.ExpiresAt != nil {
			t := u.ExpiresAt.Unix()
			rec.ExpiresAt = &t
		}
		for _, d := range devices {
			rec.Devices = append(rec.Devices, d.ID)
		}
		out = append(out, rec)
	}
	return out, nil
}
