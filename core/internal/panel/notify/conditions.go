package notify

import (
	"context"
	"math"
	"regexp"
	"strconv"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/users"
)

// CheckConditions announces what the panel notices on its own: users close
// to their expiry or quota, nodes that stopped polling or came back, nodes
// near or at their traffic cap or due for renewal, and nodes on an older
// release. Each condition is announced once (see store.Mark): an expiry
// warning once per expiry date, a quota warning once per usage period, a
// node's traffic alert and cap once per cap period, a renewal once per
// date, an outdated node once per node version. Node events concern the
// panel, so only channels without a workspace receive them.
func (s *Service) CheckConditions(ctx context.Context) error {
	now := s.now()
	set, err := s.Store.GetNotifySettings(ctx)
	if err != nil {
		return err
	}
	list, err := s.Store.ListUsers(ctx, store.AllWorkspaces())
	if err != nil {
		return err
	}
	var pending []pendingEvent
	add := func(typ, workspace string, data any, once, clears *store.Mark) error {
		ev, err := newEvent(typ, now, data)
		if err == nil {
			pending = append(pending, pendingEvent{event: ev, once: once, clears: clears, workspace: workspace})
		}
		return err
	}
	for _, u := range list {
		if u.Status != users.StatusActive {
			continue
		}
		if left, ok := expiring(u, now, set.ExpiryDays); ok {
			mark := &store.Mark{Kind: UserExpiring, Subject: u.ID, Mark: strconv.FormatInt(u.ExpiresAt.Unix(), 10)}
			if err := add(UserExpiring, u.Workspace, ExpiringData{describeUser(u), left}, mark, nil); err != nil {
				return err
			}
		}
		if pct, ok := nearQuota(u, set.QuotaPercent); ok {
			mark := &store.Mark{Kind: UserQuotaWarning, Subject: u.ID, Mark: periodMark(u, now)}
			if err := add(UserQuotaWarning, u.Workspace, QuotaWarningData{describeUser(u), pct}, mark, nil); err != nil {
				return err
			}
		}
	}
	nodes, err := s.Store.ListNodes(ctx)
	if err != nil {
		return err
	}
	offline, err := s.Store.MarkedSubjects(ctx, NodeOffline)
	if err != nil {
		return err
	}
	threshold := time.Duration(set.OfflineMinutes) * time.Minute
	for _, n := range nodes {
		if n.LastPoll == nil {
			continue
		}
		data := describeNode(n)
		mark := &store.Mark{Kind: NodeOffline, Subject: n.ID}
		switch down := now.Sub(*n.LastPoll) > threshold; {
		case down && !offline[n.ID]:
			err = add(NodeOffline, "", data, mark, nil)
		case !down && offline[n.ID]:
			err = add(NodeOnline, "", data, nil, mark)
		}
		if err != nil {
			return err
		}
		for _, c := range nodeConditions(n, now) {
			if err := add(c.typ, "", c.data, c.once, nil); err != nil {
				return err
			}
		}
		if data.Version != "" && Older(data.Version, s.PanelVersion) {
			mark := &store.Mark{Kind: NodeOutdated, Subject: n.ID, Mark: data.Version}
			if err := add(NodeOutdated, "", OutdatedData{data, s.PanelVersion}, mark, nil); err != nil {
				return err
			}
		}
	}
	return s.enqueue(ctx, pending, 0)
}

// expiring reports whether u expires within days of now, and in how many
// whole days, rounded up.
func expiring(u store.User, now time.Time, days int) (int, bool) {
	if u.ExpiresAt == nil || !u.ExpiresAt.After(now) {
		return 0, false
	}
	left := u.ExpiresAt.Sub(now)
	if left > time.Duration(days)*24*time.Hour {
		return 0, false
	}
	return int(math.Ceil(left.Hours() / 24)), true
}

// nearQuota reports whether u has used at least percent of their quota
// without reaching it, and the share used.
func nearQuota(u store.User, percent int) (int, bool) {
	if u.Quota == nil || *u.Quota <= 0 || u.Used >= *u.Quota {
		return 0, false
	}
	share := float64(u.Used) / float64(*u.Quota) * 100
	return int(share), share >= float64(percent)
}

// periodMark names u's current usage period. Users on the month strategy
// keep their period start across monthly resets, so the month goes in too.
func periodMark(u store.User, now time.Time) string {
	mark := strconv.FormatInt(u.PeriodStart.Unix(), 10)
	if u.ResetStrategy == store.ResetMonth {
		mark += "/" + now.UTC().Format("2006-01")
	}
	return mark
}

func describeNode(n store.Node) NodeData {
	d := NodeData{ID: n.ID, Name: n.Name, LastPollAt: utc(n.LastPoll)}
	if n.Info != nil {
		d.Version = n.Info.Version
	}
	return d
}

var releaseVersion = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)$`)

// Older reports whether version is an older release than panel. Only plain
// vX.Y.Z releases compare; a dev build or a pre-release never counts as
// older. The console's isOlder applies the same rule.
func Older(version, panel string) bool {
	a, b := releaseVersion.FindStringSubmatch(version), releaseVersion.FindStringSubmatch(panel)
	if a == nil || b == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x < y
		}
	}
	return false
}
