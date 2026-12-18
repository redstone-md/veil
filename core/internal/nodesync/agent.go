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

// ErrRemoved means the panel refused the node's credential: the node was
// removed in the panel, or the credential belongs to a panel that no longer
// knows it. The node keeps serving its last users until it joins again.
var ErrRemoved = errors.New("this node was removed from the panel; add it again and run the new join command")

// Agent keeps a node's user store in step with its panel: each poll reports
// usage, node info and the devices seen and removed here, then applies the
// users, device verdicts and node directory the panel sends back.
type Agent struct {
	Store     *users.Store
	Sessions  *users.Sessions
	Devices   *users.Devices
	Directory *Directory
	Cred      panelsync.Credential
	Info      func() panelsync.NodeInfo
	Client    *http.Client // nil = built from Cred.TLSConfig()
	Logger    *slog.Logger

	// Rejoin, when set, joins the panel again with the token the node was
	// started with. It is tried once, the first time the panel refuses Cred:
	// that is how a node removed and added again comes back. A spent token
	// would be refused on every later try.
	Rejoin func(ctx context.Context) (panelsync.Credential, error)

	// Control, when set, makes the agent speak sync protocol 2: it reports
	// the profile the node runs and its command results, and hands the
	// panel's profile and commands to Control.
	Control Control
}

// Control is the node's side of panel control (nodectl.Controller).
type Control interface {
	Status() *panelsync.ProfileStatus
	SetProfile(p *panelsync.Profile)
	Run(cmd panelsync.Command)
	Results() []panelsync.CommandResult
	Delivered(sent []panelsync.CommandResult)
}

// refused reports whether err is the panel refusing the credential: an empty
// 404, or a 401 from panels that answered that way.
func refused(err error) bool {
	var se *statusError
	return errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusNotFound)
}

// rejoin handles a refused credential: it joins again with Rejoin when the
// agent has one left, else reports ErrRemoved.
func (a *Agent) rejoin(ctx context.Context) error {
	if a.Rejoin == nil {
		return ErrRemoved
	}
	join := a.Rejoin
	a.Rejoin = nil
	cred, err := join(ctx)
	if err != nil {
		return fmt.Errorf("%w (joining with the given token failed: %v)", ErrRemoved, err)
	}
	a.Cred, a.Client = cred, nil
	a.logger().Info("joined panel again", "url", cred.URL, "node_id", cred.NodeID)
	return nil
}

func (a *Agent) logger() *slog.Logger {
	if a.Logger != nil {
		return a.Logger
	}
	return slog.Default()
}

// PollOnce sends one PollRequest and applies the response; on a non-2xx or
// transport error it changes nothing and returns the error, ErrRemoved when
// the panel refused the credential and Rejoin could not replace it. next is
// how long the panel wants to wait before the following poll.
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
	req := panelsync.PollRequest{
		Revision: rev,
		Info:     a.Info(),
		// Either order holds back a user's new devices behind their
		// removals: Seen checks the outbox, and Removed marks them in flight.
		Devices:         a.Devices.Seen(),
		RemovedDevices:  a.Devices.Removed(),
		DirectoryDigest: a.Directory.Digest(),
	}
	if len(batch.Bytes) > 0 {
		req.Seq, req.Usage = batch.Seq, batch.Bytes
	}
	if a.Control != nil {
		req.Protocol = panelsync.Protocol
		req.Profile = a.Control.Status()
		req.Results = a.Control.Results()
	}

	var resp panelsync.PollResponse
	url := strings.TrimRight(a.Cred.URL, "/") + panelsync.PollPath
	bearer := a.Cred.NodeID + "." + a.Cred.NodeSecret
	if err := postJSON(ctx, a.Client, url, bearer, req, &resp); err != nil {
		// The device reports go out again with the next poll.
		a.Devices.Unsent(req.Devices, req.RemovedDevices)
		if refused(err) {
			if err := a.rejoin(ctx); err != nil {
				return 0, err
			}
			// The usage batch is still unacknowledged, so this poll resends
			// it under the new credential.
			return a.PollOnce(ctx)
		}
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
	err = a.apply(ctx, req, resp)
	// The panel counts its commands delivered once it has answered, so they
	// run even when the answer's users could not be stored.
	a.control(req, resp)
	if err != nil {
		// Reports the panel may have applied already are safe to resend.
		a.Devices.Unsent(req.Devices, req.RemovedDevices)
		return 0, err
	}

	next = time.Duration(resp.PollAfterS) * time.Second
	if next <= 0 {
		next = defaultEvery
	}
	return next, nil
}

// apply applies a poll answer: it acks the usage batch, stores the users,
// keeps the directory, and closes the sessions the new state no longer allows.
func (a *Agent) apply(ctx context.Context, req panelsync.PollRequest, resp panelsync.PollResponse) error {
	recs, err := replicaUsers(resp.Users)
	if err != nil {
		return err
	}
	// Ack before applying: the panel's totals already include the batch, so
	// applying first would count its bytes twice.
	if req.Seq != 0 && resp.AckedSeq == req.Seq {
		if err := a.Store.AckUsageBatch(ctx, req.Seq); err != nil {
			return err
		}
	}
	changed, err := a.Store.ApplyReplica(ctx, resp.Full, recs, resp.Deleted, resp.Revision)
	if err != nil {
		return err
	}
	a.Devices.Reject(resp.RejectedDevices)
	a.Directory.Update(resp.Directory, resp.DirectoryDigest, resp.Load)
	return a.closeStaleSessions(ctx, changed, resp.Deleted)
}

// control hands a protocol 2 answer to Control: the panel has the results
// the request carried, and its profile and commands are the node's to
// apply. An older panel's answer changes nothing, so a node keeps the
// profile it has.
func (a *Agent) control(req panelsync.PollRequest, resp panelsync.PollResponse) {
	if a.Control == nil || resp.Protocol < 2 {
		return
	}
	a.Control.Delivered(req.Results)
	a.Control.SetProfile(resp.Profile)
	for _, cmd := range resp.Commands {
		a.Control.Run(cmd)
	}
}

// closeStaleSessions cuts every session the new state no longer allows: users
// that changed or were deleted, every user that is not active, and devices
// the panel no longer lists. Sweeping the whole store also covers a revoke
// that landed between a handshake's auth check and its session registration.
func (a *Agent) closeStaleSessions(ctx context.Context, changed, deleted []string) error {
	all, err := a.Store.ListUsers(ctx)
	if err != nil {
		return err
	}
	a.Devices.Reconcile(all)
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
			Access: users.Access{Groups: r.Groups, DeviceLimit: r.DeviceLimit, Devices: r.Devices},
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
	backoff := minBackoff
	for {
		wait, err := a.PollOnce(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if errors.Is(err, ErrRemoved) {
				a.logger().Error("panel refused this node's credential", "err", err, "retry_in", backoff)
			} else {
				a.logger().Warn("panel poll failed", "err", err, "retry_in", backoff)
			}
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
