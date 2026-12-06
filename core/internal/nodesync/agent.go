package nodesync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/users"
)

const (
	minBackoff   = 5 * time.Second
	maxBackoff   = 60 * time.Second
	defaultEvery = 5 * time.Second
)

// Agent keeps a node's user store in step with its panel: each poll reports
// usage and node info, then applies the users the panel sends back.
type Agent struct {
	Store    *users.Store
	Sessions *users.Sessions
	Cred     panelsync.Credential
	Info     func() panelsync.NodeInfo
	Client   *http.Client // nil = built from Cred.TLSConfig()
	Logger   *slog.Logger
}

// PollOnce sends one PollRequest and applies the response; on a non-2xx or
// transport error it changes nothing and returns the error. next is how long
// the panel wants to wait before the following poll.
func (a *Agent) PollOnce(ctx context.Context) (next time.Duration, err error) {
	if a.Client == nil {
		a.Client = pinnedClient(a.Cred)
	}
	rev, err := a.Store.Revision(ctx)
	if err != nil {
		return 0, err
	}
	batch, err := a.Store.TakeUsageBatch(ctx)
	if err != nil {
		return 0, err
	}
	req := panelsync.PollRequest{Revision: rev, Info: a.Info()}
	if len(batch.Bytes) > 0 {
		req.Seq, req.Usage = batch.Seq, batch.Bytes
	}

	var resp panelsync.PollResponse
	url := strings.TrimRight(a.Cred.URL, "/") + panelsync.PollPath
	bearer := a.Cred.NodeID + "." + a.Cred.NodeSecret
	if err := postJSON(ctx, a.Client, url, bearer, req, &resp); err != nil {
		var se *statusError
		if req.Seq != 0 && errors.As(err, &se) && se.Code == http.StatusConflict {
			// The panel has seen higher batch numbers than ours: this node
			// lost its database. Renumber past them; the next tick resends.
			var c panelsync.SeqConflict
			if json.Unmarshal([]byte(se.Body), &c) == nil && c.LastSeq > 0 {
				if rerr := a.Store.RebaseUsageSeq(ctx, c.LastSeq+1); rerr != nil {
					return 0, rerr
				}
			}
		}
		return 0, fmt.Errorf("poll: %w", err)
	}
	recs, err := replicaUsers(resp.Users)
	if err != nil {
		return 0, err
	}

	// Ack before applying: the panel's totals already include the batch, so
	// applying first would count its bytes twice.
	if req.Seq != 0 && resp.AckedSeq == req.Seq {
		if err := a.Store.AckUsageBatch(ctx, req.Seq); err != nil {
			return 0, err
		}
	}
	changed, err := a.Store.ApplyReplica(ctx, resp.Full, recs, resp.Deleted, resp.Revision)
	if err != nil {
		return 0, err
	}
	if err := a.closeStaleSessions(ctx, changed, resp.Deleted); err != nil {
		return 0, err
	}

	next = time.Duration(resp.PollAfterS) * time.Second
	if next <= 0 {
		next = defaultEvery
	}
	return next, nil
}

// closeStaleSessions cuts every session the new state no longer allows: users
// that changed or were deleted, and every user that is not active. Sweeping
// the whole store also covers a revoke that landed between a handshake's auth
// check and its session registration.
func (a *Agent) closeStaleSessions(ctx context.Context, changed, deleted []string) error {
	all, err := a.Store.ListUsers(ctx)
	if err != nil {
		return err
	}
	for _, u := range all {
		if u.Status != users.StatusActive {
			a.Sessions.Close(u.ID)
		}
	}
	for _, id := range changed {
		a.Sessions.Close(id)
	}
	for _, id := range deleted {
		a.Sessions.Close(id)
	}
	return nil
}

func replicaUsers(recs []panelsync.UserRecord) ([]users.ReplicaUser, error) {
	out := make([]users.ReplicaUser, 0, len(recs))
	for _, r := range recs {
		st := users.Status(r.Status)
		switch st {
		case users.StatusActive, users.StatusRevoked, users.StatusExpired, users.StatusQuotaExceeded:
		default:
			return nil, fmt.Errorf("panel sent user %s with unknown status %q", r.ID, r.Status)
		}
		u := users.ReplicaUser{
			ID: r.ID, Name: r.Name, PubkeyB64: r.PubkeyB64,
			Status: st, QuotaBytesPerMonth: r.Quota, UsedBytes: r.Used,
		}
		if r.ExpiresAt != nil {
			t := time.Unix(*r.ExpiresAt, 0).UTC()
			u.ExpiresAt = &t
		}
		out = append(out, u)
	}
	return out, nil
}

// Run polls until ctx ends. Failures back off from 5 s to 60 s; successes
// wait as long as the panel asks.
func (a *Agent) Run(ctx context.Context) {
	logger := a.Logger
	if logger == nil {
		logger = slog.Default()
	}
	backoff := minBackoff
	for {
		wait, err := a.PollOnce(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			logger.Warn("panel poll failed", "err", err, "retry_in", backoff)
			wait = backoff
			backoff = min(backoff*2, maxBackoff)
		} else {
			backoff = minBackoff
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}
