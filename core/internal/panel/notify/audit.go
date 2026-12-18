package notify

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/users"
)

// auditBatch is how many audit entries one pass reads at a time.
const auditBatch = 200

// A burst of failed sign-ins is loginBurst failures from one address within
// loginWindow; it is announced at most once per address per hour.
const (
	loginBurst  = 5
	loginWindow = 15 * time.Minute
)

// ScanAudit turns the audit entries written since the last pass into
// events. The events and the new watermark are stored together, so an
// entry is announced once even across a crash.
func (s *Service) ScanAudit(ctx context.Context) error {
	for {
		after, err := s.Store.NotifyWatermark(ctx)
		if err != nil {
			return err
		}
		entries, err := s.Store.AuditAfter(ctx, after, auditBatch)
		if err != nil || len(entries) == 0 {
			return err
		}
		var pending []pendingEvent
		for _, e := range entries {
			p, err := s.fromAudit(ctx, e)
			if err != nil {
				return err
			}
			pending = append(pending, p...)
		}
		if err := s.enqueue(ctx, pending, entries[len(entries)-1].ID); err != nil {
			return err
		}
		if len(entries) < auditBatch {
			return nil
		}
	}
}

// fromAudit returns the events one audit entry stands for, if any.
func (s *Service) fromAudit(ctx context.Context, e store.AuditEntry) ([]pendingEvent, error) {
	var (
		typ  string
		data any
	)
	switch e.Action {
	case "user.create", "user.hold_ended":
		typ = UserCreated
		if e.Action == "user.hold_ended" {
			typ = UserHoldEnded
		}
		u, err := s.userData(ctx, e)
		if err != nil {
			return nil, err
		}
		data = u
	case "user.delete":
		typ, data = UserDeleted, UserData{ID: e.TargetID, Name: e.TargetLabel}
	case "user.status_change":
		switch statusTo(e.Detail) {
		case users.StatusExpired:
			typ = UserExpired
		case users.StatusQuotaExceeded:
			typ = UserQuotaReached
		default:
			return nil, nil
		}
		u, err := s.userData(ctx, e)
		if err != nil {
			return nil, err
		}
		data = u
	case "node.joined":
		typ, data = NodeJoined, NodeData{ID: e.TargetID, Name: e.TargetLabel}
	case "node.command_failed":
		d := ActionFailedData{NodeData: NodeData{ID: e.TargetID, Name: e.TargetLabel}}
		_ = json.Unmarshal(e.Detail, &d)
		d.ID, d.Name = e.TargetID, e.TargetLabel
		typ, data = NodeActionFailed, d
	case "auth.login_failed":
		return s.loginBurst(ctx, e)
	default:
		return nil, nil
	}
	ev, err := newEvent(typ, e.At, data)
	if err != nil {
		return nil, err
	}
	return []pendingEvent{{event: ev, workspace: e.Workspace}}, nil
}

// userData describes the user an entry names as they are now, or by the
// entry's ID and label when the user is gone.
func (s *Service) userData(ctx context.Context, e store.AuditEntry) (UserData, error) {
	u, err := s.Store.GetUser(ctx, store.AllWorkspaces(), e.TargetID)
	if errors.Is(err, store.ErrNotFound) {
		return UserData{ID: e.TargetID, Name: e.TargetLabel}, nil
	}
	if err != nil {
		return UserData{}, err
	}
	return describeUser(u), nil
}

func describeUser(u store.User) UserData {
	used := u.Used
	return UserData{ID: u.ID, Name: u.Name, Status: string(u.Status), ExpiresAt: utc(u.ExpiresAt), Quota: u.Quota, Used: &used}
}

// statusTo reads the new status from the detail of a status change.
func statusTo(detail json.RawMessage) users.Status {
	var d struct {
		Changes struct {
			Status struct {
				To users.Status `json:"to"`
			} `json:"status"`
		} `json:"changes"`
	}
	_ = json.Unmarshal(detail, &d)
	return d.Changes.Status.To
}

// loginBurst announces a failed sign-in that completes a burst from its
// address, once per address and hour.
func (s *Service) loginBurst(ctx context.Context, e store.AuditEntry) ([]pendingEvent, error) {
	if e.IP == "" {
		return nil, nil
	}
	n, err := s.Store.CountAudit(ctx, e.Action, e.IP, e.At.Add(-loginWindow), e.At)
	if err != nil || n < loginBurst {
		return nil, err
	}
	ev, err := newEvent(LoginFailed, e.At, LoginFailedData{
		IP: e.IP, Failures: n, WindowMinutes: int(loginWindow / time.Minute), Username: e.TargetID,
	})
	if err != nil {
		return nil, err
	}
	hour := strconv.FormatInt(e.At.Unix()/3600, 10)
	return []pendingEvent{{event: ev, once: &store.Mark{Kind: LoginFailed, Subject: e.IP, Mark: hour}}}, nil
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
