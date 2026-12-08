package panel

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/panelsync"
)

const (
	maxSyncBody = 1 << 20
	pollAfterS  = 5
)

// syncHandler serves the node-facing API: POST /sync/v1/join exchanges a join
// token for node credentials, POST /sync/v1/poll takes a node's usage and
// devices and answers with the changes to its group's users since its
// revision, the node directory and the load of every node.
//
// To anyone holding neither a join token nor a node credential it answers an
// empty 404, as for any unknown path: a wrong method, a join body that is not
// a token, an unknown token, and a poll without valid credentials. Only a
// redeemed or expired token (410) and an authenticated node get an answer
// with a body.
func (p *Panel) syncHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+panelsync.JoinPath, p.handleJoin)
	mux.HandleFunc("POST "+panelsync.PollPath, p.handlePoll)
	mux.HandleFunc("/", notFound)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A pattern with a method answers 405 and Allow on a mismatch;
		// unknown methods match only the catch-all instead.
		if _, pattern := mux.Handler(r); pattern == "" {
			notFound(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// decodeBody reads a size-limited JSON body, tolerating unknown fields so
// newer nodes can talk to an older panel. A body that does not decode gets
// status, with an empty body when status is 404.
func decodeBody(w http.ResponseWriter, r *http.Request, v any, status int) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxSyncBody)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		if status == http.StatusNotFound {
			notFound(w, r)
		} else {
			http.Error(w, "bad request", status)
		}
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (p *Panel) handleJoin(w http.ResponseWriter, r *http.Request) {
	var req panelsync.JoinRequest
	if !decodeBody(w, r, &req, http.StatusNotFound) {
		return
	}
	node, secret, err := p.Store.RedeemJoinToken(r.Context(), req.Secret, p.now())
	switch {
	case errors.Is(err, store.ErrTokenUsed):
		http.Error(w, "token already used", http.StatusGone)
	case errors.Is(err, store.ErrTokenExpired):
		http.Error(w, "token expired", http.StatusGone)
	case errors.Is(err, store.ErrNotFound):
		notFound(w, r)
	case err != nil:
		p.logger().Error("redeem join token", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	default:
		p.logger().Info("node joined", "node", node.ID, "name", node.Name)
		writeJSON(w, http.StatusOK, panelsync.JoinResponse{NodeID: node.ID, NodeSecret: secret})
	}
}

// bearerCredentials splits "Authorization: Bearer <node_id>.<node_secret>".
func bearerCredentials(r *http.Request) (id, secret string, ok bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return "", "", false
	}
	id, secret, ok = strings.Cut(token, ".")
	return id, secret, ok && id != "" && secret != ""
}

func (p *Panel) handlePoll(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, secret, ok := bearerCredentials(r)
	if !ok {
		notFound(w, r)
		return
	}
	node, err := p.Store.AuthNode(ctx, id, secret)
	if errors.Is(err, store.ErrBadCredentials) {
		notFound(w, r)
		return
	}
	if err != nil {
		p.logger().Error("authenticate node", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	var req panelsync.PollRequest
	if !decodeBody(w, r, &req, http.StatusBadRequest) {
		return
	}
	// A batch number below what the panel already accepted means the node
	// lost its database; it must renumber, and nothing is recorded.
	if req.Seq != 0 && req.Seq < node.LastSeq {
		writeJSON(w, http.StatusConflict, panelsync.SeqConflict{LastSeq: node.LastSeq})
		return
	}

	// RecordPoll marks quota crossings inside its transaction, so the
	// changes answerPoll collects already carry them.
	exceeded, err := p.Store.RecordPoll(ctx, node.ID, req, r.RemoteAddr, p.now())
	switch {
	case errors.Is(err, store.ErrBadUsage):
		http.Error(w, "bad usage", http.StatusBadRequest)
		return
	case err != nil:
		p.logger().Error("record poll", "node", node.ID, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	for _, uid := range exceeded {
		p.logger().Info("user over quota", "user", uid, "node", node.ID)
	}

	resp, err := p.answerPoll(ctx, node, req)
	if err != nil {
		p.logger().Error("answer poll", "node", node.ID, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// answerPoll applies a node's device reports and collects what it needs: the
// changes to its group's users, the directory when the node's copy is stale,
// and the load of every node. Devices are recorded before removals, and both
// before the changes, so the users they touch are in this answer.
func (p *Panel) answerPoll(ctx context.Context, node store.Node, req panelsync.PollRequest) (panelsync.PollResponse, error) {
	rejected, err := p.applyDevices(ctx, node, req)
	if err != nil {
		return panelsync.PollResponse{}, err
	}

	changed, deleted, rev, full, err := p.changesFor(ctx, node, req.Revision)
	if err != nil {
		return panelsync.PollResponse{}, err
	}
	records, err := p.userRecords(ctx, changed)
	if err != nil {
		return panelsync.PollResponse{}, err
	}
	dir, err := p.directory(ctx)
	if err != nil {
		return panelsync.PollResponse{}, err
	}
	digest := dir.Digest()
	load, err := p.load(ctx)
	if err != nil {
		return panelsync.PollResponse{}, err
	}
	resp := panelsync.PollResponse{
		AckedSeq:        req.Seq,
		Revision:        rev,
		Full:            full,
		Users:           records,
		Deleted:         deleted,
		PollAfterS:      pollAfterS,
		RejectedDevices: rejected,
		DirectoryDigest: digest,
		Load:            load,
	}
	if digest != req.DirectoryDigest {
		resp.Directory = dir
	}
	return resp, nil
}

// changesFor collects the changes to the node's group's users since the
// node's revision. A first sync asks from revision 0, which is already
// everything. A node that changed groups is owed a full snapshot until it
// polls from the revision one was answered at: a poll from an earlier
// revision means the answer was lost, and gets the snapshot again.
func (p *Panel) changesFor(ctx context.Context, node store.Node, since int64) (changed []store.User, deleted []string, rev int64, full bool, err error) {
	owed := node.FullSync
	if owed && node.FullSyncRev > 0 && since >= node.FullSyncRev {
		if err := p.Store.ClearFullSync(ctx, node.ID, node.FullSyncRev); err != nil {
			return nil, nil, 0, false, err
		}
		owed = false
	}
	if owed {
		since = 0
	}
	changed, deleted, rev, err = p.Store.Changes(ctx, since, node.GroupID)
	if err == nil && since > rev {
		// A node ahead of a restored panel: send everything.
		since = 0
		changed, deleted, rev, err = p.Store.Changes(ctx, 0, node.GroupID)
	}
	if err != nil {
		return nil, nil, 0, false, err
	}
	if owed {
		if err := p.Store.FullSyncAnswered(ctx, node.ID, node.GroupID, rev); err != nil {
			return nil, nil, 0, false, err
		}
	}
	return changed, deleted, rev, since == 0, nil
}

// applyDevices records the devices a node saw and removes those it dropped,
// returning the ones refused for lack of a free slot. A node speaks only for
// its own group's users: entries for other users, or without a device ID,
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
			in = slices.Contains(groups, node.GroupID)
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
		if err := p.Store.RemoveDevice(ctx, d.UserID, d.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}
	return rejected, nil
}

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
		rec := panelsync.UserRecord{
			ID: u.ID, Name: u.Name, PubkeyB64: u.PubkeyB64,
			Status: string(u.Status), Quota: u.Quota, Used: u.Used,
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
