package nodesync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/session"
	"github.com/redstone-md/veil/core/internal/users"
)

// fakePanel plays the panel over TLS and records the polls it gets.
type fakePanel struct {
	srv *httptest.Server

	mu     sync.Mutex
	polls  []panelsync.PollRequest
	auths  []string
	status int    // 0 = 200
	body   string // sent with a non-200 status instead of the default text
	reply  func(panelsync.PollRequest) panelsync.PollResponse
}

func newFakePanel(t *testing.T) *fakePanel {
	t.Helper()
	p := &fakePanel{}
	p.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if r.URL.Path != panelsync.PollPath {
			http.NotFound(w, r)
			return
		}
		var req panelsync.PollRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		p.polls = append(p.polls, req)
		p.auths = append(p.auths, r.Header.Get("Authorization"))
		if p.status != 0 {
			if p.body != "" {
				w.WriteHeader(p.status)
				_, _ = w.Write([]byte(p.body))
				return
			}
			http.Error(w, "unavailable", p.status)
			return
		}
		_ = json.NewEncoder(w).Encode(p.reply(req))
	}))
	t.Cleanup(p.srv.Close)
	return p
}

func (p *fakePanel) cred() panelsync.Credential {
	sum := sha256.Sum256(p.srv.Certificate().RawSubjectPublicKeyInfo)
	return panelsync.Credential{URL: p.srv.URL, PinSHA256: hex.EncodeToString(sum[:]), NodeID: "n1", NodeSecret: "sec"}
}

func (p *fakePanel) setStatus(code int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.status = code
}

func (p *fakePanel) poll(i int) panelsync.PollRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.polls[i]
}

func newAgent(t *testing.T, p *fakePanel) *Agent {
	t.Helper()
	store, err := users.Open(filepath.Join(t.TempDir(), "users.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	sessions := users.NewSessions()
	return &Agent{
		Store:     store,
		Sessions:  sessions,
		Devices:   users.NewDevices(sessions),
		Directory: &Directory{},
		Cred:      p.cred(),
		Info:      func() panelsync.NodeInfo { return panelsync.NodeInfo{Version: "test"} },
	}
}

func rec(id, status string) panelsync.UserRecord {
	return panelsync.UserRecord{ID: id, Name: id, PubkeyB64: "key-" + id, Status: status}
}

func TestPollAppliesUsersAndAcksUsage(t *testing.T) {
	ctx := context.Background()
	p := newFakePanel(t)
	a := newAgent(t, p)
	if _, err := a.Store.ApplyReplica(ctx, true, []users.ReplicaUser{{ID: "u1", Name: "u1", PubkeyB64: "key-u1", Status: users.StatusActive}}, nil, 1); err != nil {
		t.Fatal(err)
	}
	a.Store.AccumulateBytes("u1", 500)
	if _, err := a.Store.FlushAccumulator(ctx); err != nil {
		t.Fatal(err)
	}
	p.reply = func(req panelsync.PollRequest) panelsync.PollResponse {
		return panelsync.PollResponse{
			AckedSeq: req.Seq, Revision: 2, Full: true, PollAfterS: 7,
			Users: []panelsync.UserRecord{rec("u1", "active")},
		}
	}

	next, err := a.PollOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.poll(0); got.Usage["u1"] != 500 || got.Seq == 0 || got.Revision != 1 {
		t.Fatalf("poll carried %+v", got)
	}
	if p.auths[0] != "Bearer n1.sec" {
		t.Fatalf("auth header %q", p.auths[0])
	}
	if next.Seconds() != 7 {
		t.Fatalf("next = %v, want 7s", next)
	}
	if u, err := a.Store.GetUserByPubkey(ctx, "key-u1"); err != nil || u.ID != "u1" {
		t.Fatalf("u1 not found: %v", err)
	}
	if rev, _ := a.Store.Revision(ctx); rev != 2 {
		t.Fatalf("revision %d, want 2", rev)
	}
	batch, err := a.Store.TakeUsageBatch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if batch.Bytes != nil || batch.Seq == p.poll(0).Seq {
		t.Fatalf("batch not acked: %+v", batch)
	}
}

func TestPollFailureKeepsBatchAndUsers(t *testing.T) {
	ctx := context.Background()
	p := newFakePanel(t)
	a := newAgent(t, p)
	if _, err := a.Store.ApplyReplica(ctx, true, []users.ReplicaUser{{ID: "u1", Name: "u1", PubkeyB64: "key-u1", Status: users.StatusActive}}, nil, 1); err != nil {
		t.Fatal(err)
	}
	a.Store.AccumulateBytes("u1", 500)
	if _, err := a.Store.FlushAccumulator(ctx); err != nil {
		t.Fatal(err)
	}
	p.reply = func(req panelsync.PollRequest) panelsync.PollResponse {
		return panelsync.PollResponse{AckedSeq: req.Seq, Revision: 2, Full: true, Users: []panelsync.UserRecord{rec("u2", "active")}}
	}

	p.setStatus(http.StatusServiceUnavailable)
	if _, err := a.PollOnce(ctx); err == nil {
		t.Fatal("503 poll succeeded")
	}
	if rev, _ := a.Store.Revision(ctx); rev != 1 {
		t.Fatalf("revision moved to %d", rev)
	}
	if _, err := a.Store.GetUserByPubkey(ctx, "key-u1"); err != nil {
		t.Fatalf("u1 lost: %v", err)
	}

	p.setStatus(0)
	if _, err := a.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	first, second := p.poll(0), p.poll(1)
	if first.Seq == 0 || first.Seq != second.Seq || second.Usage["u1"] != 500 {
		t.Fatalf("batch changed across failure: %+v then %+v", first, second)
	}
}

func TestPollClosesSessionsOfRevokedUser(t *testing.T) {
	ctx := context.Background()
	p := newFakePanel(t)
	a := newAgent(t, p)
	if _, err := a.Store.ApplyReplica(ctx, true, []users.ReplicaUser{{ID: "u1", Name: "u1", PubkeyB64: "key-u1", Status: users.StatusActive}}, nil, 1); err != nil {
		t.Fatal(err)
	}
	sessCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer a.Sessions.Add("u1", "", cancel)()
	p.reply = func(panelsync.PollRequest) panelsync.PollResponse {
		return panelsync.PollResponse{Revision: 2, Users: []panelsync.UserRecord{rec("u1", "revoked")}}
	}

	if _, err := a.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-sessCtx.Done():
	default:
		t.Fatal("revoked user's session still live")
	}
}

// A session open across the monthly reset counts from last month's figure,
// so the poll that brings the reset closes it and the user reconnects with
// the fresh one.
func TestPollUsageResetClosesOpenSession(t *testing.T) {
	ctx := context.Background()
	p := newFakePanel(t)
	a := newAgent(t, p)
	quota := int64(1000)
	user := panelsync.UserRecord{ID: "u1", Name: "u1", PubkeyB64: "key-u1", Status: "active", Quota: &quota, Used: 900}
	if _, err := a.Store.ApplyReplica(ctx, true, []users.ReplicaUser{
		{ID: "u1", Name: "u1", PubkeyB64: "key-u1", Status: users.StatusActive, QuotaBytesPerMonth: &quota, UsedBytes: 900},
	}, nil, 1); err != nil {
		t.Fatal(err)
	}
	sessCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer a.Sessions.Add("u1", "", cancel)()

	user.Used = 0
	p.reply = func(panelsync.PollRequest) panelsync.PollResponse {
		return panelsync.PollResponse{Revision: 2, Users: []panelsync.UserRecord{user}}
	}
	if _, err := a.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-sessCtx.Done():
	default:
		t.Fatal("session from before the reset still live")
	}
}

func TestJoinSavesCredential(t *testing.T) {
	var gotSecret string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req panelsync.JoinRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		gotSecret = req.Secret
		if r.URL.Path != panelsync.JoinPath {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(panelsync.JoinResponse{NodeID: "n7", NodeSecret: "s7"})
	}))
	defer srv.Close()
	sum := sha256.Sum256(srv.Certificate().RawSubjectPublicKeyInfo)
	pin := hex.EncodeToString(sum[:])

	cred, err := Join(context.Background(), panelsync.JoinToken{URL: srv.URL, PinSHA256: pin, Secret: "tok"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := panelsync.Credential{URL: srv.URL, PinSHA256: pin, NodeID: "n7", NodeSecret: "s7"}
	if cred != want || gotSecret != "tok" {
		t.Fatalf("got %+v (secret %q), want %+v", cred, gotSecret, want)
	}
}

func TestJoinRejectedSurfacesMessage(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "token already used", http.StatusGone)
	}))
	defer srv.Close()
	sum := sha256.Sum256(srv.Certificate().RawSubjectPublicKeyInfo)

	_, err := Join(context.Background(), panelsync.JoinToken{URL: srv.URL, PinSHA256: hex.EncodeToString(sum[:]), Secret: "tok"}, nil)
	if err == nil || !strings.Contains(err.Error(), "token already used") {
		t.Fatalf("got %v, want the panel's message", err)
	}
}

// The panel answers an unknown join token with an empty 404, so the node
// has to say what that means.
func TestJoinUnknownTokenSaysSo(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	sum := sha256.Sum256(srv.Certificate().RawSubjectPublicKeyInfo)

	_, err := Join(context.Background(), panelsync.JoinToken{URL: srv.URL, PinSHA256: hex.EncodeToString(sum[:]), Secret: "tok"}, nil)
	if err == nil || !strings.Contains(err.Error(), "does not know this join token") {
		t.Fatalf("got %v, want an explanation of the 404", err)
	}
}

func TestPollConflictRebasesUsageNumbering(t *testing.T) {
	ctx := context.Background()
	p := newFakePanel(t)
	a := newAgent(t, p)
	if _, err := a.Store.ApplyReplica(ctx, true, []users.ReplicaUser{{ID: "u1", Name: "u1", PubkeyB64: "key-u1", Status: users.StatusActive}}, nil, 1); err != nil {
		t.Fatal(err)
	}
	a.Store.AccumulateBytes("u1", 500)
	if _, err := a.Store.FlushAccumulator(ctx); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	p.status, p.body = http.StatusConflict, `{"last_seq": 41}`
	p.mu.Unlock()
	if _, err := a.PollOnce(ctx); err == nil {
		t.Fatal("conflict poll returned no error")
	}

	p.mu.Lock()
	p.status, p.body = 0, ""
	p.mu.Unlock()
	p.reply = func(req panelsync.PollRequest) panelsync.PollResponse {
		return panelsync.PollResponse{AckedSeq: req.Seq, Revision: 1, PollAfterS: 5}
	}
	if _, err := a.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if got := p.poll(1); got.Seq != 42 || got.Usage["u1"] != 500 {
		t.Fatalf("retry carried seq %d usage %v, want seq 42 with 500 bytes", got.Seq, got.Usage)
	}
}

// A node removed in the panel has its credential refused: an empty 404 from
// this panel, a 401 from older ones. With no join token to fall back on the
// poll fails with ErrRemoved, so Run can tell the operator what to do.
func TestPollRejectedCredentialIsErrRemoved(t *testing.T) {
	for _, code := range []int{http.StatusUnauthorized, http.StatusNotFound} {
		p := newFakePanel(t)
		a := newAgent(t, p)
		p.setStatus(code)
		if _, err := a.PollOnce(context.Background()); !errors.Is(err, ErrRemoved) {
			t.Errorf("status %d: err = %v, want ErrRemoved", code, err)
		}
	}
}

// A node removed and added again comes back with the new join token: the
// panel refuses the saved credential, the agent joins with the token, and the
// same poll goes through with the new credential. The token is tried once;
// a spent one would be refused on every poll after.
func TestPollRejectedCredentialRejoinsOnce(t *testing.T) {
	ctx := context.Background()
	p := newFakePanel(t)
	a := newAgent(t, p)
	p.setStatus(http.StatusNotFound)
	p.reply = func(panelsync.PollRequest) panelsync.PollResponse {
		return panelsync.PollResponse{Revision: 1, Full: true, Users: []panelsync.UserRecord{rec("u1", "active")}}
	}
	joins := 0
	a.Rejoin = func(context.Context) (panelsync.Credential, error) {
		joins++
		p.setStatus(0)
		c := p.cred()
		c.NodeID, c.NodeSecret = "n2", "sec2"
		return c, nil
	}
	if _, err := a.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if got := p.auths[len(p.auths)-1]; got != "Bearer n2.sec2" || joins != 1 {
		t.Fatalf("last poll authenticated as %q after %d joins; want the new credential after 1", got, joins)
	}
	if _, err := a.Store.GetUserByPubkey(ctx, "key-u1"); err != nil {
		t.Fatalf("users from the rejoined panel not applied: %v", err)
	}

	p.setStatus(http.StatusUnauthorized)
	if _, err := a.PollOnce(ctx); !errors.Is(err, ErrRemoved) || joins != 1 {
		t.Fatalf("second rejection: err = %v after %d joins; want ErrRemoved and no new join", err, joins)
	}
}

// A token that cannot bring the node back (spent, expired) leaves it removed,
// and the error says why the join failed too.
func TestPollRejoinFailureIsErrRemoved(t *testing.T) {
	p := newFakePanel(t)
	a := newAgent(t, p)
	p.setStatus(http.StatusUnauthorized)
	a.Rejoin = func(context.Context) (panelsync.Credential, error) {
		return panelsync.Credential{}, errors.New("token already used")
	}
	_, err := a.PollOnce(context.Background())
	if !errors.Is(err, ErrRemoved) || !strings.Contains(err.Error(), "token already used") {
		t.Fatalf("err = %v, want ErrRemoved carrying the join failure", err)
	}
}

// Enroll trades the token for a credential, starts the replica over so the
// first poll is a full snapshot, and saves the credential.
func TestEnrollStartsReplicaOverAndSavesCredential(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(panelsync.JoinResponse{NodeID: "n7", NodeSecret: "s7"})
	}))
	defer srv.Close()
	sum := sha256.Sum256(srv.Certificate().RawSubjectPublicKeyInfo)
	token := panelsync.JoinToken{URL: srv.URL, PinSHA256: hex.EncodeToString(sum[:]), Secret: "tok"}

	store, err := users.Open(filepath.Join(t.TempDir(), "users.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.ApplyReplica(ctx, true, nil, nil, 7); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "panel.json")
	cred, err := Enroll(ctx, token, store, path)
	if err != nil {
		t.Fatal(err)
	}
	if saved, err := panelsync.LoadCredential(path); err != nil || saved != cred || cred.NodeID != "n7" {
		t.Fatalf("saved %+v, %v; returned %+v", saved, err, cred)
	}
	if rev, _ := store.Revision(ctx); rev != 0 {
		t.Fatalf("revision = %d, want 0 so the first poll is full", rev)
	}
}

// A panel answering with a redirect does not get the join secret sent on to
// wherever it points: a 307 would replay the POST body there.
func TestJoinDoesNotFollowRedirects(t *testing.T) {
	var followed bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == panelsync.JoinPath {
			http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
			return
		}
		followed = true
		_ = json.NewEncoder(w).Encode(panelsync.JoinResponse{NodeID: "n7", NodeSecret: "s7"})
	}))
	defer srv.Close()
	sum := sha256.Sum256(srv.Certificate().RawSubjectPublicKeyInfo)
	token := panelsync.JoinToken{URL: srv.URL, PinSHA256: hex.EncodeToString(sum[:]), Secret: "tok"}

	if _, err := Join(context.Background(), token, nil); err == nil {
		t.Fatal("join through a redirect succeeded")
	}
	if followed {
		t.Fatal("the join request followed the redirect")
	}
}

// limitedReplica stores u1 with a device limit of 2 and the given devices.
func limitedReplica(t *testing.T, a *Agent, devices ...string) *users.User {
	t.Helper()
	ctx := context.Background()
	r := users.ReplicaUser{ID: "u1", Name: "u1", PubkeyB64: "key-u1", Status: users.StatusActive}
	r.DeviceLimit, r.Devices = 2, devices
	if _, err := a.Store.ApplyReplica(ctx, true, []users.ReplicaUser{r}, nil, 1); err != nil {
		t.Fatal(err)
	}
	u, err := a.Store.GetUser(ctx, "u1")
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func limitedRec(devices ...string) panelsync.UserRecord {
	r := rec("u1", "active")
	r.DeviceLimit, r.Devices = 2, devices
	return r
}

// liveSession registers a session of u1 on device id and returns its context.
func liveSession(t *testing.T, a *Agent, id string) context.Context {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	t.Cleanup(a.Sessions.Add("u1", id, cancel))
	return ctx
}

func testDevice(b byte, name string) *session.Device {
	d := &session.Device{Name: name}
	d.ID[0] = b
	return d
}

// A new device is reported in the poll; the panel finds no free slot for it
// and rejects it, and the device's sessions on this node end.
func TestRejectedDeviceSessionsClose(t *testing.T) {
	ctx := context.Background()
	p := newFakePanel(t)
	a := newAgent(t, p)
	u := limitedReplica(t, a)
	dev := testDevice(1, "phone")
	id := users.DeviceHex(dev)
	if got := a.Devices.Admit(u, dev); got != users.AdmitFull {
		t.Fatalf("Admit = %v, want full", got)
	}
	sess := liveSession(t, a, id)
	p.reply = func(req panelsync.PollRequest) panelsync.PollResponse {
		return panelsync.PollResponse{Revision: 1, RejectedDevices: []panelsync.DeviceRef{{UserID: "u1", ID: id}}}
	}
	if _, err := a.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if got := p.poll(0).Devices; len(got) != 1 || got[0].ID != id || got[0].Name != "phone" || got[0].UserID != "u1" {
		t.Fatalf("poll reported devices %+v, want the phone", got)
	}
	if sess.Err() == nil {
		t.Fatal("rejected device's session still live")
	}
}

// A device removed in the panel, or on another node, drops out of the user's
// record: its sessions here end and the user's other devices stay.
func TestDeviceDroppedFromReplicaClosesSessions(t *testing.T) {
	ctx := context.Background()
	p := newFakePanel(t)
	a := newAgent(t, p)
	devA, devB := testDevice(0xaa, "phone"), testDevice(0xbb, "laptop")
	idA, idB := users.DeviceHex(devA), users.DeviceHex(devB)
	u := limitedReplica(t, a, idA, idB)
	for _, dev := range []*session.Device{devA, devB} {
		if got := a.Devices.Admit(u, dev); got != users.AdmitFull {
			t.Fatalf("Admit = %v, want full", got)
		}
	}
	gone, kept := liveSession(t, a, idA), liveSession(t, a, idB)
	a.Devices.Seen() // an earlier poll reported both
	p.reply = func(panelsync.PollRequest) panelsync.PollResponse {
		return panelsync.PollResponse{Revision: 2, Users: []panelsync.UserRecord{limitedRec(idB)}}
	}
	if _, err := a.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if got := p.poll(0).Devices; len(got) != 0 {
		t.Fatalf("connected devices reported again: %+v; the panel would re-add a removed one", got)
	}
	if gone.Err() == nil {
		t.Fatal("dropped device's session still live")
	}
	if kept.Err() != nil {
		t.Fatal("the user's other device lost its session")
	}
}

// A removal made here reaches the panel even when the poll that first
// carried it failed.
func TestPollResendsRemovalsAfterFailure(t *testing.T) {
	ctx := context.Background()
	p := newFakePanel(t)
	a := newAgent(t, p)
	limitedReplica(t, a, "aa")
	a.Devices.Remove("u1", "aa")
	p.reply = func(panelsync.PollRequest) panelsync.PollResponse {
		return panelsync.PollResponse{Revision: 2, Users: []panelsync.UserRecord{limitedRec()}}
	}
	p.setStatus(http.StatusServiceUnavailable)
	if _, err := a.PollOnce(ctx); err == nil {
		t.Fatal("503 poll succeeded")
	}
	p.setStatus(0)
	if _, err := a.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	want := panelsync.DeviceRef{UserID: "u1", ID: "aa"}
	for i := range 2 {
		if got := p.poll(i).RemovedDevices; len(got) != 1 || got[0] != want {
			t.Fatalf("poll %d removed %v, want %v", i, got, want)
		}
	}
	if _, err := a.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if got := p.poll(2).RemovedDevices; len(got) != 0 {
		t.Fatalf("removal sent again after it landed: %v", got)
	}
}

// The node keeps the directory and load the panel sends and echoes the
// directory's digest, so the panel resends it only when it changed. A new
// digest without a directory is an empty one: the encoding drops empty maps.
func TestPollKeepsDirectory(t *testing.T) {
	ctx := context.Background()
	p := newFakePanel(t)
	a := newAgent(t, p)
	n1 := config.ClientNode{ID: "n1", Name: "Frankfurt"}
	replies := []panelsync.PollResponse{
		{Revision: 1, Directory: map[string][]config.ClientNode{"g1": {n1}}, DirectoryDigest: "d1", Load: map[string]int{"n1": 3}},
		{Revision: 1, DirectoryDigest: "d1", Load: map[string]int{"n1": 4}},
		{Revision: 1, DirectoryDigest: "d2"},
	}
	if _, ok := a.Directory.Nodes([]string{"g1"}); ok {
		t.Fatal("directory known before the first poll")
	}
	for i, reply := range replies {
		p.reply = func(panelsync.PollRequest) panelsync.PollResponse { return reply }
		if _, err := a.PollOnce(ctx); err != nil {
			t.Fatal(err)
		}
		nodes, ok := a.Directory.Nodes([]string{"g1"})
		switch i {
		case 0, 1:
			if !ok || len(nodes) != 1 || nodes[0].ID != "n1" {
				t.Fatalf("poll %d: nodes %v, %v; want n1", i, nodes, ok)
			}
			if got := a.Directory.Load()["n1"]; got != 3+i {
				t.Fatalf("poll %d: load %d, want %d", i, got, 3+i)
			}
		case 2:
			if !ok || len(nodes) != 0 {
				t.Fatalf("poll %d: nodes %v, %v; want an empty directory", i, nodes, ok)
			}
		}
	}
	if got := []string{p.poll(0).DirectoryDigest, p.poll(1).DirectoryDigest, p.poll(2).DirectoryDigest}; got[0] != "" || got[1] != "d1" || got[2] != "d1" {
		t.Fatalf("polls echoed digests %q, want \"\", d1, d1", got)
	}
}

// A user who gets a device limit loses the sessions of clients that sent no
// device: admission refuses those now.
func TestNewDeviceLimitClosesSessionsWithoutDevice(t *testing.T) {
	ctx := context.Background()
	p := newFakePanel(t)
	a := newAgent(t, p)
	if _, err := a.Store.ApplyReplica(ctx, true, []users.ReplicaUser{{ID: "u1", Name: "u1", PubkeyB64: "key-u1", Status: users.StatusActive}}, nil, 1); err != nil {
		t.Fatal(err)
	}
	sess := liveSession(t, a, "")
	p.reply = func(panelsync.PollRequest) panelsync.PollResponse {
		return panelsync.PollResponse{Revision: 2, Users: []panelsync.UserRecord{rec("u1", "active")}}
	}
	if _, err := a.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if sess.Err() != nil {
		t.Fatal("unlimited user's session without a device closed")
	}
	p.reply = func(panelsync.PollRequest) panelsync.PollResponse {
		return panelsync.PollResponse{Revision: 3, Users: []panelsync.UserRecord{limitedRec()}}
	}
	if _, err := a.PollOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if sess.Err() == nil {
		t.Fatal("session without a device survived the new limit")
	}
}
