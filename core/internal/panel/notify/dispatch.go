package notify

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// Dispatch sends every delivery due now, a batch at a time with a few in
// parallel, and records each attempt. A failed attempt is retried on the
// schedule of NextRetry. Once ctx is done it starts no more deliveries and
// returns ctx's error after those under way.
func (s *Service) Dispatch(ctx context.Context) error {
	for {
		due, err := s.Store.DueDeliveries(ctx, s.now(), dispatchBatch)
		if err != nil || len(due) == 0 {
			return err
		}
		sem := make(chan struct{}, dispatchWorkers)
		var (
			wg   sync.WaitGroup
			mu   sync.Mutex
			errs []error
		)
		for _, d := range due {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
			}
			if ctx.Err() != nil {
				break
			}
			wg.Add(1)
			go func() {
				defer func() { <-sem; wg.Done() }()
				if err := s.deliver(ctx, d); err != nil {
					mu.Lock()
					errs = append(errs, err)
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		if err := errors.Join(append(errs, ctx.Err())...); err != nil || len(due) < dispatchBatch {
			return err
		}
	}
}

// deliver makes one attempt at d and records it. An attempt that got no
// answer because ctx ended, on shutdown or a lost leadership, is not
// counted: d stays due for whoever dispatches next.
func (s *Service) deliver(ctx context.Context, d store.Delivery) error {
	a := s.attempt(ctx, d.Channel, d.EventID, d.EventType, d.Target, d.Payload)
	if a.StatusCode == 0 && ctx.Err() != nil {
		return nil
	}
	var next *time.Time
	if !a.OK() {
		next = NextRetry(d.Attempts+1, a.At)
	}
	// The endpoint answered; record that even when ctx ends meanwhile.
	return s.Store.RecordAttempt(context.WithoutCancel(ctx), a, d.ID, next)
}

// attempt sends an event body to one target of a channel and describes
// how it went.
func (s *Service) attempt(ctx context.Context, c store.Channel, eventID, eventType, target string, body []byte) store.Attempt {
	start := s.now()
	a := store.Attempt{ChannelID: c.ID, EventID: eventID, EventType: eventType, Target: target, At: start}
	status, err := s.send(ctx, c, eventID, eventType, target, body)
	a.StatusCode, a.Duration = status, s.now().Sub(start)
	if err != nil {
		a.Error = truncate(err.Error(), 300)
	}
	return a
}

func (s *Service) send(ctx context.Context, c store.Channel, eventID, eventType, target string, body []byte) (int, error) {
	secret, err := s.Open(c.SecretSealed)
	if err != nil {
		return 0, errors.New("cannot unseal the channel's secret; set it again")
	}
	switch c.Kind {
	case store.ChannelWebhook:
		return postWebhook(ctx, s.client(c.AllowPrivate), c.URL, string(secret), eventID, eventType, body, s.now())
	case store.ChannelTelegram:
		text, err := Message(body, c.Language)
		if err != nil {
			return 0, err
		}
		return postTelegram(ctx, s.client(false), s.telegramAPI(), string(secret), target, text)
	}
	return 0, fmt.Errorf("unknown channel kind %q", c.Kind)
}

// Test sends a test event to every target of c at once, in parallel and
// outside the outbox, records the attempts in its log and returns them.
func (s *Service) Test(ctx context.Context, c store.Channel) ([]store.Attempt, error) {
	e, err := newEvent(Test, s.now(), TestData{Message: "Test notification from the Veil panel."})
	if err != nil {
		return nil, err
	}
	body, err := e.encode()
	if err != nil {
		return nil, err
	}
	targets := []string{""}
	if c.Kind == store.ChannelTelegram {
		targets = c.ChatIDs
	}
	out := make([]store.Attempt, len(targets))
	var wg sync.WaitGroup
	for i, target := range targets {
		wg.Go(func() { out[i] = s.attempt(ctx, c, e.ID, e.Type, target, body) })
	}
	wg.Wait()
	for _, a := range out {
		if err := s.Store.RecordAttempt(context.WithoutCancel(ctx), a, 0, nil); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}
