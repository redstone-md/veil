package panel

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/redstone-md/veil/core/internal/buildinfo"
	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/users"
)

const (
	onlineWithin   = 30 * time.Second
	joinTokenTTL   = 24 * time.Hour
	sampleInterval = 5 * time.Second
	rateSeriesLen  = 24 // 2 minutes at sampleInterval
	maxAPIBody     = 1 << 20
	joinCommand    = "veil serve --config /etc/veil/server.yaml --join "
)

// apiHandler serves the operator JSON API. Anything that is not a known
// route and method answers 404 with an empty body; every route but login and
// version needs a session.
//
// CSRF: every POST, PUT, PATCH and DELETE must declare Content-Type
// application/json. A cross-site form cannot send that without a CORS
// preflight, and the session cookie is SameSite=Strict, so together they keep
// other sites from driving the API with the operator's session.
func (p *Panel) apiHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/login", p.handleLogin)
	mux.HandleFunc("POST /api/logout", p.handleLogout)
	mux.HandleFunc("GET /api/version", p.handleVersion)
	mux.HandleFunc("GET /api/overview", p.handleOverview)
	mux.HandleFunc("GET /api/users", p.handleListUsers)
	mux.HandleFunc("POST /api/users", p.handleCreateUser)
	mux.HandleFunc("PATCH /api/users/{id}", p.handlePatchUser)
	mux.HandleFunc("POST /api/users/{id}/reset-key", p.handleResetKey)
	mux.HandleFunc("DELETE /api/users/{id}", p.handleDeleteUser)
	mux.HandleFunc("GET /api/users/{id}/link", p.handleUserLink)
	mux.HandleFunc("GET /api/users/{id}/devices", p.handleListDevices)
	mux.HandleFunc("DELETE /api/users/{id}/devices/{device}", p.handleRemoveDevice)
	mux.HandleFunc("GET /api/groups", p.handleListGroups)
	mux.HandleFunc("POST /api/groups", p.handleCreateGroup)
	mux.HandleFunc("PATCH /api/groups/{id}", p.handleRenameGroup)
	mux.HandleFunc("DELETE /api/groups/{id}", p.handleDeleteGroup)
	mux.HandleFunc("GET /api/defaults", p.handleGetDefaults)
	mux.HandleFunc("PUT /api/defaults", p.handlePutDefaults)
	mux.HandleFunc("GET /api/nodes", p.handleListNodes)
	mux.HandleFunc("POST /api/nodes", p.handleCreateNode)
	mux.HandleFunc("PATCH /api/nodes/{id}", p.handlePatchNode)
	mux.HandleFunc("DELETE /api/nodes/{id}", p.handleDeleteNode)
	mux.HandleFunc("POST /api/nodes/{id}/join-command", p.handleNewJoinCommand)

	public := map[string]bool{"POST /api/login": true, "GET /api/version": true}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Answers carry user data and private-key links; errors too stay
		// out of every cache.
		w.Header().Set("Cache-Control", "no-store")
		// Handler only matches; mux.ServeHTTP below re-matches and fills in the path values.
		_, pattern := mux.Handler(r)
		switch {
		case pattern == "": // unknown path, or a known path with the wrong method
			w.WriteHeader(http.StatusNotFound)
		case !public[pattern] && !p.hasSession(r):
			w.WriteHeader(http.StatusUnauthorized)
		case isStateChanging(r.Method) && !isJSON(r):
			writeError(w, http.StatusUnsupportedMediaType, "requests must be sent as application/json")
		default:
			mux.ServeHTTP(w, r)
		}
	})
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// fail logs err and answers 500 without leaking it.
func (p *Panel) fail(w http.ResponseWriter, op string, err error) {
	p.logger().Error(op, "err", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}

// storeOK reports whether err is nil; otherwise it has answered the request:
// 404 (empty) for an unknown ID, 500 for anything else.
func (p *Panel) storeOK(w http.ResponseWriter, op string, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, store.ErrNotFound):
		w.WriteHeader(http.StatusNotFound)
	default:
		p.fail(w, op, err)
	}
	return false
}

// readJSON decodes a size-limited JSON request body into v, answering 400 on
// failure.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxAPIBody)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "request body is not valid JSON")
		return false
	}
	return true
}

func (p *Panel) handleVersion(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"version": buildinfo.Version, "commit": buildinfo.Commit, "date": buildinfo.Date,
	})
}

// --- users ---

type userView struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	CreatedAt   int64             `json:"created_at"`
	ExpiresAt   *int64            `json:"expires_at,omitempty"`
	QuotaBytes  *int64            `json:"quota_bytes,omitempty"`
	UsedBytes   int64             `json:"used_bytes"`
	LastSeen    *int64            `json:"last_seen,omitempty"`
	Status      users.Status      `json:"status"`
	UsageByNode []store.NodeBytes `json:"usage_by_node"`
	Groups      []string          `json:"groups"`
	DeviceLimit *int              `json:"device_limit"` // null = the panel default
	Devices     int               `json:"devices"`
}

func unixPtr(t *time.Time) *int64 {
	if t == nil {
		return nil
	}
	s := t.Unix()
	return &s
}

func toUserView(u store.User, usage []store.NodeBytes, devices int) userView {
	if usage == nil {
		usage = []store.NodeBytes{}
	}
	if u.Groups == nil {
		u.Groups = []string{}
	}
	return userView{
		ID: u.ID, Name: u.Name, CreatedAt: u.CreatedAt.Unix(), ExpiresAt: unixPtr(u.ExpiresAt),
		QuotaBytes: u.Quota, UsedBytes: u.Used, LastSeen: unixPtr(u.LastSeen),
		Status: u.Status, UsageByNode: usage, Groups: u.Groups, DeviceLimit: u.DeviceLimit, Devices: devices,
	}
}

// currentUsage is this month's per-node usage, keyed by user.
func (p *Panel) currentUsage(ctx context.Context) (map[string][]store.NodeBytes, error) {
	return p.Store.UsageByNode(ctx, p.now().UTC().Format("2006-01"))
}

// writeUser answers with u and its per-node usage.
func (p *Panel) writeUser(w http.ResponseWriter, r *http.Request, status int, u store.User) {
	usage, err := p.currentUsage(r.Context())
	if err != nil {
		p.fail(w, "usage by node", err)
		return
	}
	devices, err := p.Store.ListDevices(r.Context(), u.ID)
	if err != nil {
		p.fail(w, "list devices", err)
		return
	}
	writeJSON(w, status, toUserView(u, usage[u.ID], len(devices)))
}

func (p *Panel) handleListUsers(w http.ResponseWriter, r *http.Request) {
	list, err := p.Store.ListUsers(r.Context())
	if err != nil {
		p.fail(w, "list users", err)
		return
	}
	usage, err := p.currentUsage(r.Context())
	if err != nil {
		p.fail(w, "usage by node", err)
		return
	}
	out := make([]userView, 0, len(list))
	for _, u := range list {
		devices, err := p.Store.ListDevices(r.Context(), u.ID)
		if err != nil {
			p.fail(w, "list devices", err)
			return
		}
		out = append(out, toUserView(u, usage[u.ID], len(devices)))
	}
	writeJSON(w, http.StatusOK, out)
}

// newKeyPair returns a fresh client key pair: the public half as base64 and
// the private half sealed for storage.
func (p *Panel) newKeyPair() (pubB64 string, privSealed []byte, err error) {
	kp, err := crypto.GenerateKeypair()
	if err != nil {
		return "", nil, err
	}
	sealed, err := Seal(p.Secret, kp.Private)
	if err != nil {
		return "", nil, err
	}
	return base64.StdEncoding.EncodeToString(kp.Public), sealed, nil
}

func validQuota(q *int64) bool { return q == nil || *q >= 0 }

func (p *Panel) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string   `json:"name"`
		QuotaBytes  *int64   `json:"quota_bytes"`
		ExpiresAt   *int64   `json:"expires_at"`
		Groups      []string `json:"groups"`
		DeviceLimit *int     `json:"device_limit"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if !validQuota(req.QuotaBytes) {
		writeError(w, http.StatusBadRequest, "quota_bytes cannot be negative")
		return
	}
	if !p.checkGroupsAndLimit(w, r.Context(), req.Groups, req.DeviceLimit) {
		return
	}
	pub, sealed, err := p.newKeyPair()
	if err != nil {
		p.fail(w, "generate user key", err)
		return
	}
	u := store.User{Name: req.Name, PubkeyB64: pub, PrivkeySealed: sealed, Quota: req.QuotaBytes, Groups: req.Groups, DeviceLimit: req.DeviceLimit}
	if req.ExpiresAt != nil {
		t := time.Unix(*req.ExpiresAt, 0)
		u.ExpiresAt = &t
	}
	// Settled as an edit is: a user created past expiry or at quota is not
	// admitted until maintenance runs.
	u.Status = store.SettleStatus(u, p.now())
	u, err = p.Store.CreateUser(r.Context(), u)
	if errors.Is(err, store.ErrDuplicateName) {
		writeError(w, http.StatusConflict, "a user with this name already exists")
		return
	}
	if err != nil {
		p.fail(w, "create user", err)
		return
	}
	p.writeUser(w, r, http.StatusCreated, u)
}

func (p *Panel) handlePatchUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Status      *users.Status `json:"status"`
		QuotaBytes  *int64        `json:"quota_bytes"`
		ClearQuota  bool          `json:"clear_quota"`
		ExpiresAt   *int64        `json:"expires_at"`
		ClearExpiry bool          `json:"clear_expiry"`

		Groups           []string `json:"groups"`
		DeviceLimit      *int     `json:"device_limit"`
		ClearDeviceLimit bool     `json:"clear_device_limit"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.Status != nil && *req.Status != users.StatusActive && *req.Status != users.StatusRevoked {
		writeError(w, http.StatusBadRequest, `status must be "active" or "revoked"`)
		return
	}
	if !validQuota(req.QuotaBytes) {
		writeError(w, http.StatusBadRequest, "quota_bytes cannot be negative")
		return
	}
	if !p.checkGroupsAndLimit(w, r.Context(), req.Groups, req.DeviceLimit) {
		return
	}
	id := r.PathValue("id")
	// Groups are set first and on their own: UpdateUser's callback cannot
	// change them. Both inputs are checked above, so the edit that follows
	// does not refuse.
	if req.Groups != nil {
		if !p.storeOK(w, "set user groups", p.Store.SetUserGroups(r.Context(), id, req.Groups)) {
			return
		}
	}
	u, err := p.Store.UpdateUser(r.Context(), id, p.now(), func(u *store.User) error {
		if req.Status != nil {
			u.Status = *req.Status
		}
		switch {
		case req.ClearQuota:
			u.Quota = nil
		case req.QuotaBytes != nil:
			u.Quota = req.QuotaBytes
		}
		switch {
		case req.ClearExpiry:
			u.ExpiresAt = nil
		case req.ExpiresAt != nil:
			t := time.Unix(*req.ExpiresAt, 0)
			u.ExpiresAt = &t
		}
		switch {
		case req.ClearDeviceLimit:
			u.DeviceLimit = nil
		case req.DeviceLimit != nil:
			u.DeviceLimit = req.DeviceLimit
		}
		return nil
	})
	if !p.storeOK(w, "update user", err) {
		return
	}
	p.writeUser(w, r, http.StatusOK, u)
}

func (p *Panel) handleResetKey(w http.ResponseWriter, r *http.Request) {
	pub, sealed, err := p.newKeyPair()
	if err != nil {
		p.fail(w, "generate user key", err)
		return
	}
	u, err := p.Store.UpdateUser(r.Context(), r.PathValue("id"), p.now(), func(u *store.User) error {
		u.PubkeyB64, u.PrivkeySealed = pub, sealed
		return nil
	})
	if !p.storeOK(w, "reset user key", err) {
		return
	}
	p.writeUser(w, r, http.StatusOK, u)
}

func (p *Panel) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	if p.storeOK(w, "delete user", p.Store.DeleteUser(r.Context(), r.PathValue("id"))) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// --- nodes ---

// GET /api/nodes lists joined nodes, then the join tokens no node has
// redeemed yet as nodes "waiting" for their first connection. A waiting
// node's ID is its join token's ID, which starts with "join-" (see
// store.IsJoinTokenID), so it never collides with a joined node's.

// A node's state in the list.
const (
	stateOnline  = "online"  // polled within onlineWithin
	stateOffline = "offline" // joined, but has not polled lately
	stateWaiting = "waiting" // a join command no node has used yet
)

type nodeView struct {
	ID         string              `json:"id"`
	Name       string              `json:"name"`
	State      string              `json:"state"`
	CreatedAt  int64               `json:"created_at"`
	LastPoll   *int64              `json:"last_poll,omitempty"`
	RemoteAddr string              `json:"remote_addr"`
	Info       *panelsync.NodeInfo `json:"info,omitempty"`
	RateBps    float64             `json:"rate_bps"`
	UsedMonth  int64               `json:"used_month"`
	GroupID    string              `json:"group_id"`
}

type waitingNodeView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	State     string `json:"state"`
	ExpiresAt int64  `json:"expires_at"`
	GroupID   string `json:"group_id"`
}

// online reports whether the node polled recently. A poll in the future,
// left by the clock stepping back, does not count.
func (p *Panel) online(n store.Node) bool {
	if n.LastPoll == nil {
		return false
	}
	age := p.now().Sub(*n.LastPoll)
	return age >= 0 && age <= onlineWithin
}

// allNodes returns every node the Nodes page lists: the joined ones, and the
// join tokens still waiting for theirs.
func (p *Panel) allNodes(ctx context.Context) ([]store.Node, []store.JoinToken, error) {
	nodes, err := p.Store.ListNodes(ctx)
	if err != nil {
		return nil, nil, err
	}
	pending, err := p.Store.PendingJoinTokens(ctx, p.now())
	return nodes, pending, err
}

func (p *Panel) toNodeView(n store.Node) nodeView {
	state := stateOffline
	if p.online(n) {
		state = stateOnline
	}
	if n.Info != nil && n.Info.Transports == nil {
		n.Info.Transports = []panelsync.Transport{} // the client maps over it
	}
	return nodeView{
		ID: n.ID, Name: n.Name, State: state, CreatedAt: n.CreatedAt.Unix(), LastPoll: unixPtr(n.LastPoll),
		RemoteAddr: n.RemoteAddr, Info: n.Info, RateBps: n.RateBps, UsedMonth: n.UsedMonth, GroupID: n.GroupID,
	}
}

func (p *Panel) handleListNodes(w http.ResponseWriter, r *http.Request) {
	nodes, pending, err := p.allNodes(r.Context())
	if err != nil {
		p.fail(w, "list nodes", err)
		return
	}
	out := make([]any, 0, len(nodes)+len(pending))
	for _, n := range nodes {
		out = append(out, p.toNodeView(n))
	}
	for _, jt := range pending {
		out = append(out, waitingNodeView{ID: jt.ID, Name: jt.Name, State: stateWaiting, ExpiresAt: jt.ExpiresAt.Unix(), GroupID: jt.GroupID})
	}
	writeJSON(w, http.StatusOK, out)
}

// writeJoinCommand answers with a join token for secret and the command that
// joins a node with it.
func (p *Panel) writeJoinCommand(w http.ResponseWriter, status int, secret string, expires time.Time) {
	token := panelsync.JoinToken{URL: p.PublicURL, PinSHA256: p.PinSHA256, Secret: secret}.Encode()
	writeJSON(w, status, struct {
		Token     string `json:"token"`
		Command   string `json:"command"`
		ExpiresAt int64  `json:"expires_at"`
	}{token, joinCommand + token, expires.Unix()})
}

func (p *Panel) handleCreateNode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name    string `json:"name"`
		GroupID string `json:"group_id"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if req.GroupID == "" {
		writeError(w, http.StatusBadRequest, errGroupRequired)
		return
	}
	now := p.now()
	secret, err := p.Store.CreateJoinToken(r.Context(), req.Name, req.GroupID, joinTokenTTL, now)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusBadRequest, errUnknownGroup)
		return
	}
	if err != nil {
		p.fail(w, "create join token", err)
		return
	}
	p.writeJoinCommand(w, http.StatusCreated, secret, now.Add(joinTokenTTL))
}

// handleNewJoinCommand re-issues a waiting node's join token: the command
// given out before stops working. Joined nodes and expired tokens are 404.
func (p *Panel) handleNewJoinCommand(w http.ResponseWriter, r *http.Request) {
	jt, secret, err := p.Store.ReissueJoinToken(r.Context(), r.PathValue("id"), joinTokenTTL, p.now())
	if p.storeOK(w, "reissue join token", err) {
		p.writeJoinCommand(w, http.StatusOK, secret, jt.ExpiresAt)
	}
}

// handleDeleteNode removes a joined node, or a waiting node's join token.
func (p *Panel) handleDeleteNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	remove := p.Store.DeleteNode
	if store.IsJoinTokenID(id) {
		remove = p.Store.DeleteJoinToken
	}
	if p.storeOK(w, "delete node", remove(r.Context(), id)) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// --- overview ---

type ratePoint struct {
	T   int64   `json:"t"`
	Bps float64 `json:"bps"`
}

// rateRing keeps the last rateSeriesLen samples of the fleet's throughput. The
// zero value is ready to use.
type rateRing struct {
	mu  sync.Mutex
	pts []ratePoint
}

func (r *rateRing) add(pt ratePoint) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pts = append(r.pts, pt)
	if extra := len(r.pts) - rateSeriesLen; extra > 0 {
		r.pts = r.pts[extra:]
	}
}

func (r *rateRing) snapshot() []ratePoint {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]ratePoint{}, r.pts...)
}

// fleetRate sums the throughput of the online nodes.
func (p *Panel) fleetRate(nodes []store.Node) (online int, bps float64) {
	for _, n := range nodes {
		if p.online(n) {
			online++
			bps += n.RateBps
		}
	}
	return online, bps
}

// isStateChanging reports whether method is one the API treats as a write,
// and so guards against cross-site requests.
func isStateChanging(method string) bool {
	return method == http.MethodPost || method == http.MethodPatch || method == http.MethodPut || method == http.MethodDelete
}

// RunSampler records the fleet's throughput every sampleInterval, for the
// overview's rate chart, until ctx is done.
func (p *Panel) RunSampler(ctx context.Context) {
	ticker := time.NewTicker(sampleInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			nodes, err := p.Store.ListNodes(ctx)
			if err != nil {
				if ctx.Err() == nil {
					p.logger().Error("rate sampler", "err", err)
				}
				continue
			}
			_, bps := p.fleetRate(nodes)
			p.rates.add(ratePoint{T: p.now().Unix(), Bps: bps})
		}
	}
}

func (p *Panel) handleOverview(w http.ResponseWriter, r *http.Request) {
	list, err := p.Store.ListUsers(r.Context())
	if err != nil {
		p.fail(w, "list users", err)
		return
	}
	// Waiting nodes count among all nodes, as the Nodes page lists them; they
	// are never online.
	nodes, waiting, err := p.allNodes(r.Context())
	if err != nil {
		p.fail(w, "list nodes", err)
		return
	}
	ov := struct {
		UsersTotal     int         `json:"users_total"`
		UsersActive    int         `json:"users_active"`
		UsersWithQuota int         `json:"users_with_quota"`
		UsersAtQuota   int         `json:"users_at_quota"`
		BytesUsedMonth int64       `json:"bytes_used_month"`
		NodesTotal     int         `json:"nodes_total"`
		NodesOnline    int         `json:"nodes_online"`
		RateBps        float64     `json:"rate_bps"`
		RateSeries     []ratePoint `json:"rate_series"`
	}{UsersTotal: len(list), NodesTotal: len(nodes) + len(waiting), RateSeries: p.rates.snapshot()}
	for _, u := range list {
		if u.Status == users.StatusActive {
			ov.UsersActive++
		}
		if u.Quota != nil {
			ov.UsersWithQuota++
			if u.Used >= *u.Quota {
				ov.UsersAtQuota++
			}
		}
		ov.BytesUsedMonth += u.Used
	}
	ov.NodesOnline, ov.RateBps = p.fleetRate(nodes)
	writeJSON(w, http.StatusOK, ov)
}
