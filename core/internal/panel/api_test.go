package panel

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/panel/store/storetest"
	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/sharelink"
	"github.com/redstone-md/veil/core/internal/users"
)

type apiFixture struct {
	p      *Panel
	h      http.Handler
	now    time.Time
	cookie *http.Cookie
}

func newAPIFixture(t *testing.T) *apiFixture {
	t.Helper()
	s := storetest.Open(t)
	if err := s.CreateAdmin(context.Background(), "root", "hunter2", "owner"); err != nil {
		t.Fatal(err)
	}
	f := &apiFixture{now: time.Now()}
	f.p = &Panel{
		Store:  s,
		Secret: bytes.Repeat([]byte{7}, secretSize),
		Now:    func() time.Time { return f.now },
	}
	f.h = f.p.apiHandler()
	return f
}

// call sends a JSON request, with the session cookie when signed in.
func (f *apiFixture) call(method, path string, body any) *httptest.ResponseRecorder {
	var rd bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = *bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, &rd)
	req.Header.Set("Content-Type", "application/json")
	if f.cookie != nil {
		req.AddCookie(f.cookie)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec
}

func (f *apiFixture) login(t *testing.T) {
	t.Helper()
	rec := f.call("POST", "/api/login", map[string]string{"username": "root", "password": "hunter2"})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("login status %d", rec.Code)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie {
			f.cookie = c
			return
		}
	}
	t.Fatal("login set no session cookie")
}

// addNode joins a node through the store and has it poll with info, so it is
// online at the fixture's clock.
func (f *apiFixture) addNode(t *testing.T, name string, info panelsync.NodeInfo, rate float64) store.Node {
	t.Helper()
	ctx := context.Background()
	secret, err := f.p.Store.CreateJoinToken(ctx, name, defaultGroup(t, f.p.Store), time.Hour, f.now)
	if err != nil {
		t.Fatal(err)
	}
	n, _, err := f.p.Store.RedeemJoinToken(ctx, secret, f.now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.p.Store.RecordPoll(ctx, n.ID, panelsync.PollRequest{Info: info}, "203.0.113.5:40000", f.now); err != nil {
		t.Fatal(err)
	}
	return n
}

func realityNode() panelsync.NodeInfo {
	return panelsync.NodeInfo{
		PublicHost:      "nl1.example",
		StaticPubkeyB64: "c2VydmVyLXN0YXRpYy1rZXk=",
		Transports:      []panelsync.Transport{{Type: "reality", Addr: ":443", SNI: "example.com"}},
	}
}

func mustDecode(t *testing.T, rec *httptest.ResponseRecorder, want int, out any) {
	t.Helper()
	decode(t, rec, want, out)
}

func TestAPIRequiresSession(t *testing.T) {
	f := newAPIFixture(t)
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/logout"},
		{"GET", "/api/overview"},
		{"GET", "/api/users"},
		{"POST", "/api/users"},
		{"PATCH", "/api/users/x"},
		{"POST", "/api/users/x/reset-key"},
		{"DELETE", "/api/users/x"},
		{"GET", "/api/users/x/link"},
		{"GET", "/api/nodes"},
		{"POST", "/api/nodes"},
		{"DELETE", "/api/nodes/x"},
		{"POST", "/api/nodes/x/join-command"},
	} {
		rec := f.call(c.method, c.path, nil)
		if rec.Code != http.StatusUnauthorized || rec.Body.Len() != 0 {
			t.Errorf("%s %s: status %d body %q, want empty 401", c.method, c.path, rec.Code, rec.Body)
		}
	}
	if rec := f.call("GET", "/api/version", nil); rec.Code != http.StatusOK {
		t.Errorf("version without session: %d", rec.Code)
	}
}

// A refusal's body is the documented error JSON, the sentence or code alone.
func TestRefusalBody(t *testing.T) {
	rec := httptest.NewRecorder()
	writeError(rec, http.StatusBadRequest, errBadTags)
	if got, want := rec.Body.String(), `{"error":"bad_tags"}`+"\n"; got != want {
		t.Errorf("body %q, want %q", got, want)
	}
}

func TestLoginCookieAttributes(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	c := f.cookie
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.MaxAge != 12*3600 {
		t.Errorf("cookie attributes: %+v", c)
	}
	rec := f.call("POST", "/api/logout", nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout: %d", rec.Code)
	}
	if rec := f.call("GET", "/api/users", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("session survived logout: %d", rec.Code)
	}
}

func TestSessionExpires(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	f.now = f.now.Add(11 * time.Hour)
	if rec := f.call("GET", "/api/users", nil); rec.Code != http.StatusOK {
		t.Fatalf("live session rejected: %d", rec.Code)
	}
	f.now = f.now.Add(2 * time.Hour)
	if rec := f.call("GET", "/api/users", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("expired session accepted: %d", rec.Code)
	}
}

func TestBadLogin401(t *testing.T) {
	failedLoginDelay = 0
	t.Cleanup(func() { failedLoginDelay = time.Second })
	f := newAPIFixture(t)
	rec := f.call("POST", "/api/login", map[string]string{"username": "root", "password": "nope"})
	if rec.Code != http.StatusUnauthorized || rec.Body.Len() != 0 {
		t.Errorf("status %d body %q", rec.Code, rec.Body)
	}
}

// loginFrom signs in from ip with password.
func (f *apiFixture) loginFrom(ip, password string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]string{"username": "root", "password": password})
	req := httptest.NewRequest("POST", "/api/login", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = net.JoinHostPort(ip, "40000")
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec
}

// Guessing is bounded per address, and a refused attempt never reaches
// bcrypt. A flood from some addresses does not spend the budget of others,
// so it cannot lock the operator out from theirs. The limit lifts once the window passes.
func TestLoginAttemptsAreLimitedPerAddress(t *testing.T) {
	failedLoginDelay = 0
	t.Cleanup(func() { failedLoginDelay = time.Second })
	f := newAPIFixture(t)

	for i := range loginAttemptsPerIP {
		if rec := f.loginFrom("198.51.100.1", "nope"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status %d, want 401", i+1, rec.Code)
		}
	}
	for range 3 * loginAttemptsPerIP { // the flood goes on, refused
		f.loginFrom("198.51.100.1", "nope")
	}
	rec := f.loginFrom("198.51.100.1", "hunter2")
	if rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), `"error"`) {
		t.Fatalf("over the per-address limit: %d %q, want 429 with an error", rec.Code, rec.Body)
	}
	for i := range 30 { // many addresses guessing at once, at the global pace
		f.now = f.now.Add(time.Second / loginFailRate)
		f.loginFrom("203.0.113."+strconv.Itoa(i), "nope")
	}
	if rec := f.loginFrom("198.51.100.2", "hunter2"); rec.Code != http.StatusNoContent {
		t.Fatalf("the operator's address during a flood: %d, want 204", rec.Code)
	}

	f.now = f.now.Add(loginWindow)
	if rec := f.loginFrom("198.51.100.1", "hunter2"); rec.Code != http.StatusNoContent {
		t.Fatalf("after the window: %d, want 204", rec.Code)
	}
}

// One IPv6 host usually holds a whole /64, so the /64 is one address for the
// limit; another /64 is not.
func TestLoginLimitGroupsIPv6By64(t *testing.T) {
	failedLoginDelay = 0
	t.Cleanup(func() { failedLoginDelay = time.Second })
	f := newAPIFixture(t)
	for i := range loginAttemptsPerIP {
		f.loginFrom("2001:db8:1:2::"+strconv.Itoa(i+1), "nope")
	}
	if rec := f.loginFrom("2001:db8:1:2:ffff::9", "hunter2"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("same /64: %d, want 429", rec.Code)
	}
	if rec := f.loginFrom("2001:db8:1:3::1", "hunter2"); rec.Code != http.StatusNoContent {
		t.Fatalf("next /64: %d, want 204", rec.Code)
	}
}

// At most verifySlots password checks run at once; a request that cannot get
// a slot waits until its context ends.
func TestVerifySlotsBoundConcurrentChecks(t *testing.T) {
	var v verifySlots
	ctx := context.Background()
	for range maxConcurrentVerifies {
		if !v.acquire(ctx) {
			t.Fatal("slot refused below the limit")
		}
	}
	done, cancel := context.WithCancel(ctx)
	cancel()
	if v.acquire(done) {
		t.Fatal("slot granted over the limit")
	}
	v.release()
	if !v.acquire(ctx) {
		t.Fatal("released slot not reusable")
	}
}

func TestMutationNeedsJSONContentType(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/users"}, {"DELETE", "/api/users/x"}, {"POST", "/api/users/x/reset-key"},
	} {
		req := httptest.NewRequest(c.method, c.path, strings.NewReader(`{"name":"a"}`))
		req.Header.Set("Content-Type", "text/plain")
		req.AddCookie(f.cookie)
		rec := httptest.NewRecorder()
		f.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnsupportedMediaType || !strings.Contains(rec.Body.String(), `"error"`) {
			t.Errorf("%s %s: status %d body %q, want 415 with error", c.method, c.path, rec.Code, rec.Body)
		}
	}
}

func TestPatchRejectsUnknownStatus(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var u userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice"}), http.StatusCreated, &u)
	rec := f.call("PATCH", "/api/users/"+u.ID, map[string]any{"status": "quota_exceeded"})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"error"`) {
		t.Errorf("status %d body %q", rec.Code, rec.Body)
	}
	mustDecode(t, f.call("PATCH", "/api/users/"+u.ID, map[string]any{"status": "revoked", "quota_bytes": 100}), http.StatusOK, &u)
	if u.Status != "revoked" || u.QuotaBytes == nil || *u.QuotaBytes != 100 {
		t.Errorf("patched user: %+v", u)
	}
	var cleared userView
	mustDecode(t, f.call("PATCH", "/api/users/"+u.ID, map[string]any{"clear_quota": true}), http.StatusOK, &cleared)
	if cleared.QuotaBytes != nil {
		t.Errorf("quota not cleared: %+v", cleared)
	}
	if rec := f.call("PATCH", "/api/users/nope", map[string]any{"status": "active"}); rec.Code != http.StatusNotFound || rec.Body.Len() != 0 {
		t.Errorf("unknown id: %d %q", rec.Code, rec.Body)
	}
}

func TestDuplicateUserName409(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice"}), http.StatusCreated, nil)
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice"}), http.StatusConflict, nil)
}

func TestCreateUserThenLinkForNode(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	f.addNode(t, "nl1", realityNode(), 0)

	var u userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice"}), http.StatusCreated, &u)
	if strings.Contains(f.call("GET", "/api/users", nil).Body.String(), "priv") {
		t.Error("user list leaks key material")
	}

	var res struct {
		Link  string `json:"link"`
		QRPNG []byte `json:"qr_png"`
	}
	mustDecode(t, f.call("GET", "/api/users/"+u.ID+"/link", nil), http.StatusOK, &res)
	if !bytes.HasPrefix(res.QRPNG, []byte("\x89PNG")) {
		t.Fatalf("qr %d bytes", len(res.QRPNG))
	}
	cfg, err := sharelink.Decode(res.Link)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Nodes) != 1 || len(cfg.Nodes[0].Servers) != 1 || cfg.Nodes[0].Servers[0].Addr != "nl1.example:443" || cfg.Nodes[0].Servers[0].SNI != "example.com" {
		t.Errorf("nodes: %+v", cfg.Nodes)
	}
	priv, err := base64.StdEncoding.DecodeString(cfg.StaticKeyInlineB64)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdh.X25519().NewPrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := f.p.Store.GetUser(context.Background(), store.AllWorkspaces(), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := base64.StdEncoding.EncodeToString(key.PublicKey().Bytes()); got != stored.PubkeyB64 {
		t.Errorf("link private key does not match user public key")
	}
}

// A link too long for a QR code is still served as text, and the failure is
// logged without the link: it carries the user's private key.
func TestOversizedLinkKeepsKeyOutOfLog(t *testing.T) {
	f := newAPIFixture(t)
	var log bytes.Buffer
	f.p.Logger = slog.New(slog.NewTextHandler(&log, nil))
	f.login(t)
	info := realityNode()
	for range 40 {
		info.Transports = append(info.Transports, panelsync.Transport{Type: "wss", Addr: ":443", SNI: "cdn.example.net", Path: "/ws/" + strings.Repeat("x", 40)})
	}
	f.addNode(t, "nl1", info, 0)
	var u userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "carol"}), http.StatusCreated, &u)

	var res struct {
		Link  string `json:"link"`
		QRPNG []byte `json:"qr_png"`
	}
	mustDecode(t, f.call("GET", "/api/users/"+u.ID+"/link", nil), http.StatusOK, &res)
	if res.Link == "" || res.QRPNG != nil {
		t.Fatalf("want the link without a QR, got link=%d bytes, qr=%d bytes", len(res.Link), len(res.QRPNG))
	}
	cfg, err := sharelink.Decode(res.Link)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log.String(), "link QR code failed") {
		t.Fatalf("QR failure not logged: %q", log.String())
	}
	if strings.Contains(log.String(), res.Link[len(res.Link)-40:]) || strings.Contains(log.String(), cfg.StaticKeyInlineB64) {
		t.Fatalf("log leaks the link or key: %s", log.String())
	}
}

func TestLinkWithoutNodes409(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var u userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice"}), http.StatusCreated, &u)

	check := func() {
		t.Helper()
		var e struct{ Error string }
		mustDecode(t, f.call("GET", "/api/users/"+u.ID+"/link", nil), http.StatusConflict, &e)
		if e.Error != "no_nodes" {
			t.Errorf("error %q", e.Error)
		}
	}
	check()

	// A node that never reported transports cannot serve links either.
	secret, _ := f.p.Store.CreateJoinToken(context.Background(), "bare", defaultGroup(t, f.p.Store), time.Hour, f.now)
	f.p.Store.RedeemJoinToken(context.Background(), secret, f.now)
	check()

	// A node of a group the user is not in does not count.
	g := f.newGroup(t, "elsewhere")
	f.addNodeIn(t, "far", g.ID, realityNode())
	check()
}

// A user a server handed over when it started running its panel came
// without a private key: their link is refused with a code that says to
// reset the key, and the reset gives them one.
func TestLinkOfImportedUserAsksForAKeyReset(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	f.addNode(t, "nl1", realityNode(), 0)
	ctx := context.Background()
	local := []*users.User{{ID: "u-carol", Name: "carol", PubkeyB64: "pk-carol", CreatedAt: f.now, QuotaPeriodStart: f.now,
		Status: users.StatusActive}}
	if err := f.p.Store.ImportLocalUsers(ctx, local, defaultGroup(t, f.p.Store), f.now); err != nil {
		t.Fatal(err)
	}

	var e struct{ Error string }
	mustDecode(t, f.call("GET", "/api/users/u-carol/link", nil), http.StatusConflict, &e)
	if e.Error != errNoPrivateKey {
		t.Fatalf("error %q, want %q", e.Error, errNoPrivateKey)
	}
	mustDecode(t, f.call("POST", "/api/users/u-carol/reset-key", nil), http.StatusOK, nil)
	mustDecode(t, f.call("GET", "/api/users/u-carol/link", nil), http.StatusOK, nil)
}

// The common support case: a user hits their quota and the operator raises
// it. The user is back in at once, not on the 1st; un-revoking a user who is
// over quota or past expiry never admits them, even briefly.
func TestPatchSettlesStatus(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var u userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice", "quota_bytes": 100}), http.StatusCreated, &u)
	n := f.addNode(t, "nl1", realityNode(), 0)
	if _, err := f.p.Store.RecordPoll(context.Background(), n.ID,
		panelsync.PollRequest{Seq: 1, Usage: map[string]int64{u.ID: 150}}, "203.0.113.5:40000", f.now); err != nil {
		t.Fatal(err)
	}

	patch := func(body map[string]any, want string) {
		t.Helper()
		var got userView
		mustDecode(t, f.call("PATCH", "/api/users/"+u.ID, body), http.StatusOK, &got)
		if string(got.Status) != want {
			t.Fatalf("PATCH %v: status %s, want %s", body, got.Status, want)
		}
	}
	patch(map[string]any{"status": "revoked"}, "revoked")
	patch(map[string]any{"status": "active"}, "quota_exceeded")
	patch(map[string]any{"quota_bytes": 200}, "active")
	patch(map[string]any{"quota_bytes": 100}, "quota_exceeded")
	patch(map[string]any{"clear_quota": true}, "active")
	patch(map[string]any{"status": "revoked", "expires_at": f.now.Add(-time.Hour).Unix()}, "revoked")
	patch(map[string]any{"status": "active"}, "expired")
	patch(map[string]any{"clear_expiry": true}, "active")
}

// A user created already past expiry, or with a quota of zero, is settled
// at once like an edited one: nodes must not admit them until maintenance.
func TestCreateSettlesStatus(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	for _, c := range []struct {
		body map[string]any
		want users.Status
	}{
		{map[string]any{"name": "past", "expires_at": f.now.Add(-time.Hour).Unix()}, users.StatusExpired},
		{map[string]any{"name": "zero", "quota_bytes": 0}, users.StatusQuotaExceeded},
		{map[string]any{"name": "fresh", "expires_at": f.now.Add(time.Hour).Unix()}, users.StatusActive},
	} {
		var u userView
		mustDecode(t, f.call("POST", "/api/users", c.body), http.StatusCreated, &u)
		stored, err := f.p.Store.GetUser(context.Background(), store.AllWorkspaces(), u.ID)
		if err != nil {
			t.Fatal(err)
		}
		if u.Status != c.want || stored.Status != c.want {
			t.Errorf("%v: status answered %s, stored %s; want %s", c.body, u.Status, stored.Status, c.want)
		}
	}
}

func TestResetKeyChangesPubkeyAndRevision(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var u userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice"}), http.StatusCreated, &u)
	before, _ := f.p.Store.GetUser(context.Background(), store.AllWorkspaces(), u.ID)

	mustDecode(t, f.call("POST", "/api/users/"+u.ID+"/reset-key", nil), http.StatusOK, &u)
	after, _ := f.p.Store.GetUser(context.Background(), store.AllWorkspaces(), u.ID)
	if after.PubkeyB64 == before.PubkeyB64 || after.Revision <= before.Revision {
		t.Errorf("pubkey or revision unchanged: %+v -> %+v", before, after)
	}
	if bytes.Equal(after.PrivkeySealed, before.PrivkeySealed) {
		t.Error("sealed key unchanged")
	}
}

func TestUnknownPath404(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	for _, c := range []struct{ method, path string }{
		{"GET", "/admin"}, {"GET", "/api/nope"}, {"GET", "/.env"},
		{"PUT", "/api/users"}, {"GET", "/api/login"}, {"GET", "/api/users/x/reset-key"},
	} {
		rec := f.call(c.method, c.path, nil)
		if rec.Code != http.StatusNotFound || rec.Body.Len() != 0 {
			t.Errorf("%s %s: status %d body %q, want empty 404", c.method, c.path, rec.Code, rec.Body)
		}
	}
}

// After the panel's clock steps back, a node's last poll lies in the future.
// That proves nothing about the node, so it is offline until it polls again.
func TestNodePolledInTheFutureIsOffline(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	f.addNode(t, "nl1", realityNode(), 0)
	f.now = f.now.Add(-time.Hour)

	var nodes []nodeView
	mustDecode(t, f.call("GET", "/api/nodes", nil), http.StatusOK, &nodes)
	if len(nodes) != 1 || nodes[0].State != stateOffline {
		t.Fatalf("nodes: %+v, want the one node offline", nodes)
	}
}

func TestNodesAndOverview(t *testing.T) {
	f := newAPIFixture(t)
	f.p.PublicURL = "https://panel.example"
	f.login(t)
	f.addNode(t, "nl1", realityNode(), 0)

	var created struct {
		Token, Command string
		ExpiresAt      int64 `json:"expires_at"`
	}
	mustDecode(t, f.call("POST", "/api/nodes", map[string]string{"name": "de1", "group_id": defaultGroup(t, f.p.Store)}), http.StatusCreated, &created)
	jt, err := panelsync.DecodeJoinToken(created.Token)
	if err != nil || jt.URL != "https://panel.example" {
		t.Fatalf("token %q: %+v %v", created.Token, jt, err)
	}
	if want := "veil serve --config /etc/veil/server.yaml --join " + created.Token; created.Command != want {
		t.Errorf("command %q", created.Command)
	}

	var nodes []nodeView
	mustDecode(t, f.call("GET", "/api/nodes", nil), http.StatusOK, &nodes)
	if len(nodes) != 2 || nodes[0].State != "online" || nodes[0].Info == nil || nodes[0].RemoteAddr == "" {
		t.Fatalf("nodes: %+v", nodes)
	}
	if nodes[1].Name != "de1" || nodes[1].State != "waiting" {
		t.Fatalf("the new node is not waiting: %+v", nodes[1])
	}

	f.p.rates.add(ratePoint{T: f.now.Unix(), Bps: 5})
	var ov struct {
		NodesTotal  int         `json:"nodes_total"`
		NodesOnline int         `json:"nodes_online"`
		RateSeries  []ratePoint `json:"rate_series"`
	}
	mustDecode(t, f.call("GET", "/api/overview", nil), http.StatusOK, &ov)
	if ov.NodesTotal != 2 || ov.NodesOnline != 1 || len(ov.RateSeries) != 1 {
		t.Errorf("overview: %+v", ov)
	}
	f.now = f.now.Add(time.Minute)
	mustDecode(t, f.call("GET", "/api/overview", nil), http.StatusOK, &ov)
	if ov.NodesOnline != 0 {
		t.Errorf("stale node counted online: %+v", ov)
	}
	mustDecode(t, f.call("GET", "/api/nodes", nil), http.StatusOK, &nodes)
	if nodes[0].State != "offline" {
		t.Errorf("stale node: %+v", nodes[0])
	}

	if rec := f.call("DELETE", "/api/nodes/"+nodes[0].ID, nil); rec.Code != http.StatusNoContent {
		t.Errorf("delete node: %d", rec.Code)
	}
	if rec := f.call("DELETE", "/api/nodes/"+nodes[0].ID, nil); rec.Code != http.StatusNotFound {
		t.Errorf("delete node twice: %d", rec.Code)
	}
}

// listNodes returns GET /api/nodes item by item, as raw JSON objects.
func (f *apiFixture) listNodes(t *testing.T) []map[string]json.RawMessage {
	t.Helper()
	var items []map[string]json.RawMessage
	mustDecode(t, f.call("GET", "/api/nodes", nil), http.StatusOK, &items)
	return items
}

func joinSecret(t *testing.T, token string) string {
	t.Helper()
	jt, err := panelsync.DecodeJoinToken(token)
	if err != nil {
		t.Fatal(err)
	}
	return jt.Secret
}

func TestWaitingNodes(t *testing.T) {
	f := newAPIFixture(t)
	f.p.PublicURL = "https://panel.example"
	f.login(t)
	joined := f.addNode(t, "ams-1", realityNode(), 0)
	var first joinCommandView
	mustDecode(t, f.call("POST", "/api/nodes", map[string]string{"name": "waw-1", "group_id": defaultGroup(t, f.p.Store)}), http.StatusCreated, &first)

	items := f.listNodes(t)
	if len(items) != 2 {
		t.Fatalf("nodes: %v", items)
	}
	waiting := items[1]
	keys := slices.Sorted(maps.Keys(waiting))
	if !slices.Equal(keys, []string{"expires_at", "group_ids", "id", "name", "state"}) {
		t.Fatalf("waiting item keys %v", keys)
	}
	var id, state string
	var group []string
	var expires int64
	_ = json.Unmarshal(waiting["id"], &id)
	_ = json.Unmarshal(waiting["state"], &state)
	_ = json.Unmarshal(waiting["expires_at"], &expires)
	// The group the node joins, so the list can show it before the node connects.
	if _ = json.Unmarshal(waiting["group_ids"], &group); !slices.Equal(group, []string{defaultGroup(t, f.p.Store)}) {
		t.Errorf("waiting item group_ids %v", group)
	}
	if !strings.HasPrefix(id, "join-") || id == joined.ID || state != "waiting" || expires < first.ExpiresAt-5 {
		t.Fatalf("waiting item %s %s %d, created expiring %d", id, state, expires, first.ExpiresAt)
	}

	// A new join command revokes the old one and keeps the row.
	f.now = f.now.Add(time.Hour)
	var again joinCommandView
	mustDecode(t, f.call("POST", "/api/nodes/"+id+"/join-command", nil), http.StatusOK, &again)
	if again.Token == first.Token || again.Command != joinCommand+again.Token || again.ExpiresAt != f.now.Add(joinTokenTTL).Unix() {
		t.Fatalf("new join command: %+v", again)
	}
	ctx := context.Background()
	if _, _, err := f.p.Store.RedeemJoinToken(ctx, joinSecret(t, first.Token), f.now); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("old command after re-issue: %v", err)
	}
	if items := f.listNodes(t); len(items) != 2 || string(items[1]["id"]) != `"`+id+`"` {
		t.Fatalf("after re-issue: %v", items)
	}
	for _, other := range []string{joined.ID, "join-nope", "nope"} {
		if rec := f.call("POST", "/api/nodes/"+other+"/join-command", nil); rec.Code != http.StatusNotFound {
			t.Errorf("join command for %s: %d", other, rec.Code)
		}
	}

	// Removing the waiting node removes its token.
	if rec := f.call("DELETE", "/api/nodes/"+id, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete waiting node: %d", rec.Code)
	}
	if items := f.listNodes(t); len(items) != 1 {
		t.Fatalf("after delete: %v", items)
	}
	if _, _, err := f.p.Store.RedeemJoinToken(ctx, joinSecret(t, again.Token), f.now); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted command still joins: %v", err)
	}
	if rec := f.call("DELETE", "/api/nodes/"+id, nil); rec.Code != http.StatusNotFound {
		t.Errorf("delete waiting node twice: %d", rec.Code)
	}
}

func TestExpiredJoinCommandIsNotListed(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var created joinCommandView
	mustDecode(t, f.call("POST", "/api/nodes", map[string]string{"name": "late", "group_id": defaultGroup(t, f.p.Store)}), http.StatusCreated, &created)
	redeemed := f.addNode(t, "joined", realityNode(), 0)
	if items := f.listNodes(t); len(items) != 2 {
		t.Fatalf("fresh: %v", items)
	}
	f.now = f.now.Add(joinTokenTTL + time.Hour)
	f.login(t) // the session from before has expired
	items := f.listNodes(t)
	if len(items) != 1 || string(items[0]["id"]) != `"`+redeemed.ID+`"` {
		t.Fatalf("after expiry: %v", items)
	}
}

// A join command expires a day after the panel's clock, not the host's: the
// panel lists and redeems tokens by its own clock.
func TestJoinCommandExpiresByThePanelClock(t *testing.T) {
	f := newAPIFixture(t)
	f.now = time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	f.login(t)
	var created joinCommandView
	mustDecode(t, f.call("POST", "/api/nodes", map[string]string{"name": "waw-1", "group_id": defaultGroup(t, f.p.Store)}), http.StatusCreated, &created)
	want := f.now.Add(24 * time.Hour).Unix()
	if created.ExpiresAt != want {
		t.Errorf("created expires_at %d, want %d", created.ExpiresAt, want)
	}
	items := f.listNodes(t)
	if len(items) != 1 || string(items[0]["expires_at"]) != strconv.FormatInt(want, 10) {
		t.Fatalf("listed: %v, want expires_at %d", items, want)
	}
}

// The overview counts waiting nodes among all nodes, as the Nodes page lists
// them, but never as online. A join command that expired is not a node.
func TestOverviewCountsWaitingNodes(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	ctx := context.Background()
	if _, err := f.p.Store.CreateJoinToken(ctx, "lapsed", defaultGroup(t, f.p.Store), time.Hour, f.now.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	f.addNode(t, "stale", realityNode(), 0)
	f.now = f.now.Add(time.Minute) // "stale" stops polling
	f.addNode(t, "live", realityNode(), 0)
	mustDecode(t, f.call("POST", "/api/nodes", map[string]string{"name": "waiting", "group_id": defaultGroup(t, f.p.Store)}), http.StatusCreated, nil)

	var ov struct {
		NodesTotal  int `json:"nodes_total"`
		NodesOnline int `json:"nodes_online"`
	}
	mustDecode(t, f.call("GET", "/api/overview", nil), http.StatusOK, &ov)
	if ov.NodesTotal != 3 || ov.NodesOnline != 1 {
		t.Errorf("overview: %+v, want 1 online of 3", ov)
	}
}

func TestRateRingKeepsLast24(t *testing.T) {
	var r rateRing
	for i := range 30 {
		r.add(ratePoint{T: int64(i)})
	}
	got := r.snapshot()
	if len(got) != rateSeriesLen || got[0].T != 6 || got[23].T != 29 {
		t.Errorf("ring: %d points, first %d last %d", len(got), got[0].T, got[len(got)-1].T)
	}
}

func TestUserListShowsUsageByNode(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var u userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice"}), http.StatusCreated, &u)
	n := f.addNode(t, "nl1", realityNode(), 0)
	req := panelsync.PollRequest{Seq: 1, Usage: map[string]int64{u.ID: 500}, Info: realityNode()}
	if _, err := f.p.Store.RecordPoll(context.Background(), n.ID, req, "203.0.113.5:1", f.now); err != nil {
		t.Fatal(err)
	}
	var list []userView
	mustDecode(t, f.call("GET", "/api/users", nil), http.StatusOK, &list)
	if len(list) != 1 || list[0].UsedBytes != 500 || len(list[0].UsageByNode) != 1 ||
		list[0].UsageByNode[0] != (store.NodeBytes{NodeID: n.ID, Bytes: 500}) {
		t.Errorf("list: %+v", list)
	}
}

// A node that reports no transports (an old or malformed one) is listed with
// an empty list, which the web client maps over, never null.
func TestNodeWithoutTransportsListsAnEmptyList(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	f.addNode(t, "bare", panelsync.NodeInfo{Version: "old"}, 0)
	rec := f.call("GET", "/api/nodes", nil)
	var nodes []struct {
		Info struct {
			Transports json.RawMessage `json:"transports"`
		} `json:"info"`
	}
	mustDecode(t, rec, http.StatusOK, &nodes)
	if len(nodes) != 1 || string(nodes[0].Info.Transports) != "[]" {
		t.Fatalf("transports = %s, want []", rec.Body)
	}
}

func (f *apiFixture) newGroup(t *testing.T, name string) groupView {
	t.Helper()
	var g groupView
	mustDecode(t, f.call("POST", "/api/groups", map[string]string{"name": name}), http.StatusCreated, &g)
	return g
}

// addNodeIn is addNode into group groupID.
func (f *apiFixture) addNodeIn(t *testing.T, name, groupID string, info panelsync.NodeInfo) store.Node {
	t.Helper()
	n := f.addNode(t, name, info, 0)
	if err := f.p.Store.SetNodeGroups(context.Background(), n.ID, []string{groupID}); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestGroupsCRUD(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	def := defaultGroup(t, f.p.Store)
	f.addNode(t, "n1", realityNode(), 0)
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice"}), http.StatusCreated, nil)

	g := f.newGroup(t, "Germany")
	if g.ID == "" || g.Name != "Germany" {
		t.Fatalf("created %+v", g)
	}
	mustDecode(t, f.call("POST", "/api/groups", map[string]string{"name": "Germany"}), http.StatusConflict, nil)
	mustDecode(t, f.call("POST", "/api/groups", map[string]string{"name": ""}), http.StatusBadRequest, nil)

	var list []groupView
	mustDecode(t, f.call("GET", "/api/groups", nil), http.StatusOK, &list)
	counts := map[string]groupView{}
	for _, x := range list {
		counts[x.ID] = x
	}
	if len(list) != 2 || counts[def].Nodes != 1 || counts[def].Users != 1 || counts[g.ID].Nodes != 0 || counts[g.ID].Users != 0 {
		t.Errorf("list %+v", list)
	}

	mustDecode(t, f.call("PATCH", "/api/groups/"+g.ID, map[string]string{"name": "DE"}), http.StatusOK, &g)
	if g.Name != "DE" {
		t.Errorf("renamed %+v", g)
	}
	mustDecode(t, f.call("PATCH", "/api/groups/"+def, map[string]string{"name": "DE"}), http.StatusConflict, nil)
	if rec := f.call("PATCH", "/api/groups/nope", map[string]string{"name": "x"}); rec.Code != http.StatusNotFound {
		t.Errorf("unknown group: %d", rec.Code)
	}

	var e struct{ Error string }
	mustDecode(t, f.call("DELETE", "/api/groups/"+def, nil), http.StatusConflict, &e)
	if e.Error != "default_group" {
		t.Errorf("deleting the default: %q", e.Error)
	}
	if rec := f.call("DELETE", "/api/groups/"+g.ID, nil); rec.Code != http.StatusNoContent {
		t.Errorf("delete empty group: %d", rec.Code)
	}
	other := f.newGroup(t, "NL")
	f.addNodeIn(t, "n2", other.ID, realityNode())
	mustDecode(t, f.call("DELETE", "/api/groups/"+other.ID, nil), http.StatusConflict, &e)
	if e.Error != "group_not_empty" {
		t.Errorf("deleting a group with nodes: %q", e.Error)
	}
}

func TestDefaultsRoundTrip(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	g := f.newGroup(t, "Germany")

	var d struct {
		GroupID     string `json:"group_id"`
		DeviceLimit int    `json:"device_limit"`
	}
	mustDecode(t, f.call("GET", "/api/defaults", nil), http.StatusOK, &d)
	stored, err := f.p.Store.GetDefaults(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if d.GroupID != stored.GroupID || d.DeviceLimit != stored.DeviceLimit {
		t.Fatalf("defaults %+v", d)
	}
	mustDecode(t, f.call("PUT", "/api/defaults", map[string]any{"group_id": g.ID, "device_limit": 7}), http.StatusOK, &d)
	if d.GroupID != g.ID || d.DeviceLimit != 7 {
		t.Errorf("after PUT %+v", d)
	}
	var e struct{ Error string }
	mustDecode(t, f.call("PUT", "/api/defaults", map[string]any{"group_id": g.ID, "device_limit": -1}), http.StatusBadRequest, &e)
	if e.Error != "bad_limit" {
		t.Errorf("negative limit: %q", e.Error)
	}
	mustDecode(t, f.call("PUT", "/api/defaults", map[string]any{"group_id": "nope", "device_limit": 1}), http.StatusBadRequest, &e)
	if e.Error != "unknown_group" {
		t.Errorf("unknown group: %q", e.Error)
	}
}

func TestUserGroupsAndDeviceLimit(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	def := defaultGroup(t, f.p.Store)
	g := f.newGroup(t, "Germany")

	var u userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice"}), http.StatusCreated, &u)
	if !slices.Equal(u.Groups, []string{def}) || u.DeviceLimit != nil || u.Devices != 0 {
		t.Errorf("new user %+v", u)
	}
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "bob", "groups": []string{g.ID}, "device_limit": 2}), http.StatusCreated, &u)
	if !slices.Equal(u.Groups, []string{g.ID}) || u.DeviceLimit == nil || *u.DeviceLimit != 2 {
		t.Errorf("created with groups %+v", u)
	}

	var e struct{ Error string }
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "eve", "groups": []string{"nope"}}), http.StatusBadRequest, &e)
	if e.Error != "unknown_group" {
		t.Errorf("create with unknown group: %q", e.Error)
	}
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "eve", "device_limit": -1}), http.StatusBadRequest, &e)
	if e.Error != "bad_limit" {
		t.Errorf("create with negative limit: %q", e.Error)
	}

	mustDecode(t, f.call("PATCH", "/api/users/"+u.ID, map[string]any{"groups": []string{def, g.ID}}), http.StatusOK, &u)
	if len(u.Groups) != 2 {
		t.Errorf("patched groups %+v", u.Groups)
	}
	mustDecode(t, f.call("PATCH", "/api/users/"+u.ID, map[string]any{"groups": []string{"nope"}}), http.StatusBadRequest, &e)
	if e.Error != "unknown_group" {
		t.Errorf("patch unknown group: %q", e.Error)
	}
	// The refused patch changed nothing.
	stored, _ := f.p.Store.GetUser(context.Background(), store.AllWorkspaces(), u.ID)
	if len(stored.Groups) != 2 {
		t.Errorf("groups after refused patch: %v", stored.Groups)
	}
	mustDecode(t, f.call("PATCH", "/api/users/"+u.ID, map[string]any{"device_limit": 5}), http.StatusOK, &u)
	if u.DeviceLimit == nil || *u.DeviceLimit != 5 || len(u.Groups) != 2 {
		t.Errorf("patched limit %+v", u)
	}
	mustDecode(t, f.call("PATCH", "/api/users/"+u.ID, map[string]any{"device_limit": -1}), http.StatusBadRequest, &e)
	if e.Error != "bad_limit" {
		t.Errorf("patch negative limit: %q", e.Error)
	}
	mustDecode(t, f.call("PATCH", "/api/users/"+u.ID, map[string]any{"clear_device_limit": true}), http.StatusOK, &u)
	if u.DeviceLimit != nil {
		t.Errorf("limit not cleared: %v", *u.DeviceLimit)
	}
}

func TestUserDevices(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	n := f.addNode(t, "n1", realityNode(), 0)
	var u userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice"}), http.StatusCreated, &u)
	if _, err := f.p.Store.RecordDevices(context.Background(), n.ID, []panelsync.DeviceSeen{{UserID: u.ID, ID: "d1", Name: "Pixel"}}, f.now); err != nil {
		t.Fatal(err)
	}

	var devs []struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		FirstSeen int64  `json:"first_seen"`
		LastSeen  int64  `json:"last_seen"`
		LastNode  string `json:"last_node"`
	}
	mustDecode(t, f.call("GET", "/api/users/"+u.ID+"/devices", nil), http.StatusOK, &devs)
	if len(devs) != 1 || devs[0].ID != "d1" || devs[0].Name != "Pixel" || devs[0].LastNode != n.ID || devs[0].LastSeen == 0 {
		t.Fatalf("devices %+v", devs)
	}
	var users []userView
	mustDecode(t, f.call("GET", "/api/users", nil), http.StatusOK, &users)
	if users[0].Devices != 1 {
		t.Errorf("device count %d", users[0].Devices)
	}

	if rec := f.call("DELETE", "/api/users/"+u.ID+"/devices/nope", nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown device: %d", rec.Code)
	}
	if rec := f.call("DELETE", "/api/users/"+u.ID+"/devices/d1", nil); rec.Code != http.StatusNoContent {
		t.Errorf("remove: %d", rec.Code)
	}
	mustDecode(t, f.call("GET", "/api/users/"+u.ID+"/devices", nil), http.StatusOK, &devs)
	if len(devs) != 0 {
		t.Errorf("devices after removal: %+v", devs)
	}
	if rec := f.call("GET", "/api/users/nope/devices", nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown user: %d", rec.Code)
	}
}

func TestNodeGroupRoutes(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	def := defaultGroup(t, f.p.Store)
	g := f.newGroup(t, "Germany")
	n := f.addNode(t, "n1", realityNode(), 0)

	var nodes []nodeView
	mustDecode(t, f.call("GET", "/api/nodes", nil), http.StatusOK, &nodes)
	if len(nodes) != 1 || !slices.Equal(nodes[0].GroupIDs, []string{def}) {
		t.Fatalf("nodes %+v", nodes)
	}
	both := map[string][]string{"group_ids": {def, g.ID}}
	mustDecode(t, f.call("PATCH", "/api/nodes/"+n.ID, both), http.StatusOK, &nodes[0])
	// Groups created the same second come in ID order, so compare as sets.
	if !slices.Equal(slices.Sorted(slices.Values(nodes[0].GroupIDs)), slices.Sorted(slices.Values(both["group_ids"]))) {
		t.Errorf("patched %+v", nodes[0])
	}
	var e struct{ Error string }
	mustDecode(t, f.call("PATCH", "/api/nodes/"+n.ID, map[string][]string{"group_ids": {g.ID, "nope"}}), http.StatusBadRequest, &e)
	if e.Error != "unknown_group" {
		t.Errorf("unknown group: %q", e.Error)
	}
	mustDecode(t, f.call("PATCH", "/api/nodes/"+n.ID, map[string][]string{"group_ids": {}}), http.StatusBadRequest, &e)
	if e.Error != "group_required" {
		t.Errorf("no group: %q", e.Error)
	}
	if rec := f.call("PATCH", "/api/nodes/nope", map[string][]string{"group_ids": {g.ID}}); rec.Code != http.StatusNotFound {
		t.Errorf("unknown node: %d", rec.Code)
	}

	mustDecode(t, f.call("POST", "/api/nodes", map[string]string{"name": "n2"}), http.StatusBadRequest, &e)
	if e.Error != "group_required" {
		t.Errorf("create without group: %q", e.Error)
	}
	mustDecode(t, f.call("POST", "/api/nodes", map[string]string{"name": "n2", "group_id": "nope"}), http.StatusBadRequest, &e)
	if e.Error != "unknown_group" {
		t.Errorf("create in unknown group: %q", e.Error)
	}
	mustDecode(t, f.call("POST", "/api/nodes", map[string]string{"name": "n2", "group_id": g.ID}), http.StatusCreated, nil)
}

func TestLinkCarriesEveryNodeOfTheUsersGroups(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	g1, g2 := f.newGroup(t, "G1"), f.newGroup(t, "G2")
	n1 := f.addNodeIn(t, "n1", g1.ID, realityNode())
	n2 := f.addNodeIn(t, "n2", g1.ID, realityNode())
	n3 := f.addNodeIn(t, "n3", g2.ID, realityNode())
	var u userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice", "groups": []string{g1.ID}}), http.StatusCreated, &u)

	var res struct {
		Link string `json:"link"`
	}
	mustDecode(t, f.call("GET", "/api/users/"+u.ID+"/link", nil), http.StatusOK, &res)
	cfg, err := sharelink.Decode(res.Link)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, n := range cfg.Nodes {
		ids = append(ids, n.ID)
		if n.ServerStaticKeyB64 != realityNode().StaticPubkeyB64 || len(n.Servers) != 1 || n.Group != "G1" {
			t.Errorf("node %+v", n)
		}
	}
	want := []string{n1.ID, n2.ID}
	slices.Sort(want)
	if !slices.Equal(ids, want) || slices.Contains(ids, n3.ID) {
		t.Errorf("link nodes %v, want %v", ids, want)
	}
	if len(cfg.Servers) != 0 || cfg.ServerStaticKeyB64 != "" || cfg.StaticKeyInlineB64 == "" {
		t.Errorf("top level %+v", cfg)
	}
}
