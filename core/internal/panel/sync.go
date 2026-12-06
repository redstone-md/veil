package panel

import (
	"encoding/json"
	"errors"
	"net/http"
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
// answers with the user changes since its revision.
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
	// Changes below already carries them.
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

	// A first sync asks from revision 0, which is already everything.
	changed, deleted, rev, err := p.Store.Changes(ctx, req.Revision)
	full := req.Revision == 0
	if err == nil && req.Revision > rev {
		// A node ahead of a restored panel: send everything.
		full = true
		changed, deleted, rev, err = p.Store.Changes(ctx, 0)
	}
	if err != nil {
		p.logger().Error("collect changes", "node", node.ID, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	resp := panelsync.PollResponse{
		AckedSeq:   req.Seq,
		Revision:   rev,
		Full:       full,
		Users:      make([]panelsync.UserRecord, 0, len(changed)),
		Deleted:    deleted,
		PollAfterS: pollAfterS,
	}
	for _, u := range changed {
		rec := panelsync.UserRecord{
			ID: u.ID, Name: u.Name, PubkeyB64: u.PubkeyB64,
			Status: string(u.Status), Quota: u.Quota, Used: u.Used,
		}
		if u.ExpiresAt != nil {
			t := u.ExpiresAt.Unix()
			rec.ExpiresAt = &t
		}
		resp.Users = append(resp.Users, rec)
	}
	writeJSON(w, http.StatusOK, resp)
}
