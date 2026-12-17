package notify

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// Loop intervals: due deliveries and new audit entries are picked up every
// dispatchInterval, or at once after Wake; conditions such as expiry and
// offline nodes are checked every checkInterval.
const (
	dispatchInterval = 5 * time.Second
	checkInterval    = 30 * time.Second
	dispatchBatch    = 32
	dispatchWorkers  = 4
)

// Service produces and delivers notifications. Store and Open are
// required: Open unseals a channel's secret. The other fields have
// defaults: Now time.Now, Logger slog.Default, TelegramAPI
// DefaultTelegramAPI. PanelVersion is the release nodes are compared with
// for node.outdated.
type Service struct {
	Store        *store.Store
	Open         func(sealed []byte) ([]byte, error)
	Now          func() time.Time
	Logger       *slog.Logger
	PanelVersion string
	TelegramAPI  string
	// Client returns the HTTP client for a channel; tests replace it. By
	// default it is the guarded client of guard.go.
	Client func(allowPrivate bool) *http.Client

	once     sync.Once
	wake     chan struct{}
	public   *http.Client
	internal *http.Client
}

func (s *Service) init() {
	s.once.Do(func() {
		s.wake = make(chan struct{}, 1)
		s.public, s.internal = newClient(false), newClient(true)
	})
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) logger() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}

func (s *Service) client(allowPrivate bool) *http.Client {
	if s.Client != nil {
		return s.Client(allowPrivate)
	}
	s.init()
	if allowPrivate {
		return s.internal
	}
	return s.public
}

func (s *Service) telegramAPI() string {
	if s.TelegramAPI != "" {
		return s.TelegramAPI
	}
	return DefaultTelegramAPI
}

// Wake makes Run pick up new audit entries and due deliveries now rather
// than at its next tick. It never blocks.
func (s *Service) Wake() {
	s.init()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run produces and delivers notifications until ctx is done. Failures are
// logged and retried on the next pass.
func (s *Service) Run(ctx context.Context) {
	s.init()
	dispatch := time.NewTicker(dispatchInterval)
	defer dispatch.Stop()
	check := time.NewTicker(checkInterval)
	defer check.Stop()
	s.step(ctx, true)
	for {
		select {
		case <-ctx.Done():
			return
		case <-check.C:
			s.step(ctx, true)
		case <-dispatch.C:
			s.step(ctx, false)
		case <-s.wake:
			s.step(ctx, false)
		}
	}
}

// step runs one pass: the audit log, the conditions when conditions is set,
// then the due deliveries.
func (s *Service) step(ctx context.Context, conditions bool) {
	report := func(what string, err error) {
		if err != nil && ctx.Err() == nil {
			s.logger().Error("notifications: "+what, "err", err)
		}
	}
	report("read the audit log", s.ScanAudit(ctx))
	if conditions {
		report("check conditions", s.CheckConditions(ctx))
	}
	report("deliver", s.Dispatch(ctx))
}

// enqueue encodes events and stores them, moving the audit watermark to
// auditID when it is not 0.
func (s *Service) enqueue(ctx context.Context, pending []pendingEvent, auditID int64) error {
	out := make([]store.OutboxEvent, 0, len(pending))
	for _, p := range pending {
		body, err := p.event.encode()
		if err != nil {
			return err
		}
		out = append(out, store.OutboxEvent{
			ID: p.event.ID, Type: p.event.Type, CreatedAt: p.event.CreatedAt, Payload: body, Once: p.once, Clears: p.clears,
			Workspace: p.workspace,
		})
	}
	_, err := s.Store.EnqueueEvents(ctx, out, auditID)
	return err
}

// Announce queues an event about the whole panel, such as BackupFailed,
// for the channels without a workspace, and wakes the dispatcher.
func (s *Service) Announce(ctx context.Context, typ string, data any) error {
	ev, err := newEvent(typ, s.now(), data)
	if err != nil {
		return err
	}
	if err := s.enqueue(ctx, []pendingEvent{{event: ev}}, 0); err != nil {
		return err
	}
	s.Wake()
	return nil
}

// pendingEvent is an event about to be enqueued, with its marks.
type pendingEvent struct {
	event  Event
	once   *store.Mark
	clears *store.Mark
	// workspace is the workspace of the user the event concerns, so the
	// channels of other workspaces skip it.
	workspace string
}
