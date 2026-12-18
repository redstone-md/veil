package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/redstone-md/veil/core/internal/users"
)

// ErrPanelHasUsers is returned by ImportLocalUsers when the panel already
// holds users.
var ErrPanelHasUsers = errors.New("panel store: the panel already holds users")

// ImportLocalUsers hands a server's own users (those `veil user` manages) to
// a panel that holds none yet, all in one transaction: `veil serve --panel`
// calls it before the node becomes the panel's replica, whose first sync
// would otherwise replace them with an empty list. A panel with users is
// left alone (ErrPanelHasUsers).
//
// Each user keeps their ID, key, creation and last-seen times, expiry,
// quota, usage, note, tags and revocation, so the node goes on serving and
// counting them under the same IDs. The server's quota period is a rolling
// 30 days and it has no device limit, so the users get rolling_30 and
// unlimited devices; they join the default workspace's default group, which
// the node joins too. The server holds no private keys, so none is sealed:
// clients keep the key they have, and the panel issues a link once the key
// is reset there. Status is settled at now (see SettleStatus).
func (s *Store) ImportLocalUsers(ctx context.Context, local []*users.User, now time.Time) error {
	return s.inTx(ctx, func(tx *sqlTx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
			return fmt.Errorf("panel store: count users: %w", err)
		}
		if n > 0 {
			return ErrPanelHasUsers
		}
		d, err := getDefaults(ctx, tx)
		if err != nil {
			return err
		}
		group, err := workspaceDefaultGroup(ctx, tx, DefaultWorkspace, d.GroupID)
		if err != nil {
			return err
		}
		for _, l := range local {
			if err := importLocalUser(ctx, tx, fromLocal(l), group, now); err != nil {
				return fmt.Errorf("user %q: %w", l.Name, err)
			}
		}
		return nil
	})
}

// fromLocal is the panel user a server's own user l becomes.
func fromLocal(l *users.User) User {
	unlimited := 0
	return User{
		ID: l.ID, Name: l.Name, PubkeyB64: l.PubkeyB64, PrivkeySealed: []byte{},
		CreatedAt: l.CreatedAt, ExpiresAt: l.ExpiresAt, LastSeen: l.LastSeen,
		Quota: l.QuotaBytesPerMonth, Used: l.UsedBytesCurrentMonth, Status: l.Status,
		DeviceLimit: &unlimited, Note: l.Notes, Tags: l.Tags,
		ResetStrategy: ResetRolling30, PeriodStart: l.QuotaPeriodStart, Workspace: DefaultWorkspace,
	}
}

// importLocalUser writes u, which keeps its ID and creation time, in group.
// It holds u to the workspace's quotas and the metadata rules as CreateUser
// does.
func importLocalUser(ctx context.Context, tx *sqlTx, u User, group string, now time.Time) error {
	if err := admitUser(ctx, tx, &u, now); err != nil {
		return err
	}
	if err := CheckMeta(&u); err != nil {
		return err
	}
	u.PeriodStart, u.PeriodEnd = u.ResetStrategy.period(u.PeriodStart, now)
	u.Status = SettleStatus(u, now)
	var err error
	if u.Revision, err = nextRevision(ctx, tx); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
INSERT INTO users (id, name, pubkey_b64, privkey_sealed, created_at, expires_at, quota, used, last_seen, status, revision, device_limit,
                   note, tags, reset_strategy, period_start, period_end, on_hold_days, workspace_id)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.Name, u.PubkeyB64, u.PrivkeySealed, u.CreatedAt.Unix(), unixOrNull(u.ExpiresAt),
		u.Quota, u.Used, unixOrNull(u.LastSeen), string(u.Status), u.Revision, u.DeviceLimit,
		u.Note, encodeTags(u.Tags), string(u.ResetStrategy), u.PeriodStart.Unix(), unixOrNull(u.PeriodEnd), u.OnHoldDays,
		u.Workspace)
	if err := classifyUserErr(tx.d, err, u); err != nil {
		return err
	}
	return insertUserGroups(ctx, tx, u.ID, u.Workspace, []string{group})
}
