package panel

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/users"
)

type syncFixture struct {
	p      *Panel
	h      http.Handler
	nodeID string
	bearer string
}

// defaultGroup is the group new users and nodes join unless told otherwise.
func defaultGroup(t *testing.T, s *store.Store) string {
	t.Helper()
	d, err := s.GetDefaults(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return d.GroupID
}

func newSyncFixture(t *testing.T) *syncFixture {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	p := &Panel{Store: s, Secret: []byte("test-secret")}
	f := &syncFixture{p: p, h: p.syncHandler()}

	secret, err := s.CreateJoinToken(context.Background(), "n1", defaultGroup(t, s), time.Hour, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	rec := f.do(t, panelsync.JoinPath, "", panelsync.JoinRequest{Secret: secret})
	var res panelsync.JoinResponse
	decode(t, rec, http.StatusOK, &res)
	f.nodeID = res.NodeID
	f.bearer = "Bearer " + res.NodeID + "." + res.NodeSecret
	return f
}

func (f *syncFixture) do(t *testing.T, path, auth string, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec
}

func (f *syncFixture) poll(t *testing.T, req panelsync.PollRequest) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(t, panelsync.PollPath, f.bearer, req)
}

func decode(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, out any) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status %d (%s), want %d", rec.Code, strings.TrimSpace(rec.Body.String()), wantStatus)
	}
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
}

func (f *syncFixture) addUser(t *testing.T, name string, quota *int64, used int64) store.User {
	t.Helper()
	ctx := context.Background()
	u, err := f.p.Store.CreateUser(ctx, store.User{Name: name, PubkeyB64: "pk-" + name, PrivkeySealed: []byte("x"), Quota: quota})
	if err != nil {
		t.Fatal(err)
	}
	if used > 0 {
		// Count usage through the node path, as it happens in production.
		f.pollOK(t, panelsync.PollRequest{Seq: 1, Usage: map[string]int64{u.ID: used}})
	}
	return u
}

func (f *syncFixture) pollOK(t *testing.T, req panelsync.PollRequest) panelsync.PollResponse {
	t.Helper()
	var resp panelsync.PollResponse
	decode(t, f.poll(t, req), http.StatusOK, &resp)
	return resp
}

func findUser(resp panelsync.PollResponse, id string) *panelsync.UserRecord {
	for i := range resp.Users {
		if resp.Users[i].ID == id {
			return &resp.Users[i]
		}
	}
	return nil
}

func TestPollQuotaCrossingReachesNodeInSameResponse(t *testing.T) {
	f := newSyncFixture(t)
	quota := int64(100)
	u := f.addUser(t, "alice", &quota, 90)

	resp := f.pollOK(t, panelsync.PollRequest{Revision: 1, Seq: 2, Usage: map[string]int64{u.ID: 20}})
	got := findUser(resp, u.ID)
	if got == nil || got.Status != string(users.StatusQuotaExceeded) || got.Used != 110 {
		t.Fatalf("user in response = %+v, want quota_exceeded with 110 used", got)
	}
}

func TestPollRetryAfterTimeoutCountsOnce(t *testing.T) {
	f := newSyncFixture(t)
	u := f.addUser(t, "alice", nil, 0)
	req := panelsync.PollRequest{Seq: 1, Usage: map[string]int64{u.ID: 50}}

	first := f.pollOK(t, req)
	second := f.pollOK(t, req)
	if first.AckedSeq != 1 || second.AckedSeq != 1 {
		t.Fatalf("acked seqs %d, %d; want 1, 1", first.AckedSeq, second.AckedSeq)
	}
	if got := findUser(second, u.ID); got == nil || got.Used != 50 {
		t.Fatalf("used after replay = %+v, want 50 counted once", got)
	}
}

// To anyone without a node credential the sync API looks like any other
// unknown path: an empty 404, so a scanner cannot tell a Veil panel.
func TestPollWithoutValidCredentialIsEmpty404(t *testing.T) {
	f := newSyncFixture(t)
	for _, auth := range []string{"", "Bearer", "Bearer nodot", "Bearer " + strings.TrimPrefix(f.bearer, "Bearer ") + "x", "Basic abc"} {
		if rec := f.do(t, panelsync.PollPath, auth, panelsync.PollRequest{}); rec.Code != http.StatusNotFound || rec.Body.Len() != 0 {
			t.Errorf("auth %q: status %d body %q, want empty 404", auth, rec.Code, rec.Body)
		}
	}
}

func TestJoinSecondUse410(t *testing.T) {
	f := newSyncFixture(t)
	secret, err := f.p.Store.CreateJoinToken(context.Background(), "n2", defaultGroup(t, f.p.Store), time.Hour, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	body := panelsync.JoinRequest{Secret: secret}
	decode(t, f.do(t, panelsync.JoinPath, "", body), http.StatusOK, nil)
	rec := f.do(t, panelsync.JoinPath, "", body)
	if rec.Code != http.StatusGone || strings.TrimSpace(rec.Body.String()) != "token already used" {
		t.Fatalf("second join: %d %q", rec.Code, rec.Body.String())
	}
	rec = f.do(t, panelsync.JoinPath, "", panelsync.JoinRequest{Secret: "nope"})
	if rec.Code != http.StatusNotFound || rec.Body.Len() != 0 {
		t.Fatalf("unknown join: %d %q, want empty 404", rec.Code, rec.Body.String())
	}
}

func TestJoinExpiredToken410(t *testing.T) {
	f := newSyncFixture(t)
	secret, err := f.p.Store.CreateJoinToken(context.Background(), "late", defaultGroup(t, f.p.Store), time.Minute, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	f.p.Now = func() time.Time { return time.Now().Add(time.Hour) }
	rec := f.do(t, panelsync.JoinPath, "", panelsync.JoinRequest{Secret: secret})
	if rec.Code != http.StatusGone || strings.TrimSpace(rec.Body.String()) != "token expired" {
		t.Fatalf("expired join: %d %q", rec.Code, rec.Body.String())
	}
}

func TestPollFullSnapshotWhenNodeIsNewOrAhead(t *testing.T) {
	f := newSyncFixture(t)
	f.addUser(t, "alice", nil, 0)

	first := f.pollOK(t, panelsync.PollRequest{})
	if !first.Full || len(first.Users) != 1 {
		t.Fatalf("first poll: %+v", first)
	}
	caughtUp := f.pollOK(t, panelsync.PollRequest{Revision: first.Revision})
	if caughtUp.Full || len(caughtUp.Users) != 0 {
		t.Fatalf("caught-up poll: %+v", caughtUp)
	}
	ahead := f.pollOK(t, panelsync.PollRequest{Revision: first.Revision + 50})
	if !ahead.Full || len(ahead.Users) != 1 || ahead.Revision != first.Revision {
		t.Fatalf("ahead poll: %+v", ahead)
	}
}

func TestPollSeqBelowLastSeqConflictsWithoutRecording(t *testing.T) {
	f := newSyncFixture(t)
	u := f.addUser(t, "alice", nil, 0)
	f.pollOK(t, panelsync.PollRequest{Seq: 7, Usage: map[string]int64{u.ID: 10}})

	var c panelsync.SeqConflict
	rec := f.poll(t, panelsync.PollRequest{Seq: 3, Usage: map[string]int64{u.ID: 99}})
	decode(t, rec, http.StatusConflict, &c)
	if c.LastSeq != 7 {
		t.Fatalf("last_seq %d, want 7", c.LastSeq)
	}
	resp := f.pollOK(t, panelsync.PollRequest{})
	if got := findUser(resp, u.ID); got == nil || got.Used != 10 {
		t.Fatalf("used after conflict = %+v, want 10", got)
	}
}

func TestPollRejectsNegativeUsage(t *testing.T) {
	f := newSyncFixture(t)
	u := f.addUser(t, "alice", nil, 0)
	rec := f.poll(t, panelsync.PollRequest{Seq: 1, Usage: map[string]int64{u.ID: -5}})
	if rec.Code != http.StatusBadRequest || strings.TrimSpace(rec.Body.String()) != "bad usage" {
		t.Fatalf("negative usage: %d %q", rec.Code, rec.Body.String())
	}
}

// A wrong method, or a join body that is not a token, gets the same empty 404
// as an unknown path.
func TestSyncWrongMethodAndBadJoinBodyAreEmpty404(t *testing.T) {
	f := newSyncFixture(t)
	for _, path := range []string{panelsync.PollPath, panelsync.JoinPath} {
		for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPut} {
			rec := httptest.NewRecorder()
			f.h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
			if rec.Code != http.StatusNotFound || rec.Body.Len() != 0 || rec.Header().Get("Allow") != "" {
				t.Errorf("%s %s: status %d body %q allow %q, want empty 404", method, path, rec.Code, rec.Body, rec.Header().Get("Allow"))
			}
		}
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, panelsync.JoinPath, strings.NewReader("not json")))
	if rec.Code != http.StatusNotFound || rec.Body.Len() != 0 {
		t.Errorf("bad join body: status %d body %q, want empty 404", rec.Code, rec.Body)
	}
}

// addGroup creates a group and returns its ID.
func (f *syncFixture) addGroup(t *testing.T, name string) string {
	t.Helper()
	g, err := f.p.Store.CreateGroup(context.Background(), name, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return g.ID
}

// addMember creates a user in the given groups.
func (f *syncFixture) addMember(t *testing.T, name string, groups ...string) store.User {
	t.Helper()
	u, err := f.p.Store.CreateUser(context.Background(), store.User{Name: name, PubkeyB64: "pk-" + name, PrivkeySealed: []byte("x"), Groups: groups})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func userIDs(resp panelsync.PollResponse) []string {
	out := []string{}
	for _, u := range resp.Users {
		out = append(out, u.ID)
	}
	return out
}

func TestPollSendsOnlyTheNodesGroup(t *testing.T) {
	f := newSyncFixture(t)
	g1, g2 := defaultGroup(t, f.p.Store), f.addGroup(t, "G2")
	u1 := f.addMember(t, "u1", g1)
	f.addMember(t, "u2", g2)

	resp := f.pollOK(t, panelsync.PollRequest{})
	if !resp.Full || !slices.Equal(userIDs(resp), []string{u1.ID}) {
		t.Fatalf("full poll users = %v (full %v), want only %s", userIDs(resp), resp.Full, u1.ID)
	}
	if got := resp.Users[0].Groups; !slices.Equal(got, []string{g1}) {
		t.Errorf("u1 groups = %v, want [%s]", got, g1)
	}
}

func TestUserLeavingGroupIsDeletedOnTheNode(t *testing.T) {
	f := newSyncFixture(t)
	g2 := f.addGroup(t, "G2")
	u1 := f.addMember(t, "u1", defaultGroup(t, f.p.Store))
	first := f.pollOK(t, panelsync.PollRequest{})

	if _, err := f.p.Store.UpdateUser(context.Background(), u1.ID, time.Now(), func(u *store.User) error {
		u.Groups = []string{g2}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	resp := f.pollOK(t, panelsync.PollRequest{Revision: first.Revision})
	if resp.Full || len(resp.Users) != 0 || !slices.Equal(resp.Deleted, []string{u1.ID}) {
		t.Fatalf("after leaving: users %v deleted %v full %v, want u1 deleted", userIDs(resp), resp.Deleted, resp.Full)
	}
}

func TestNodeMovedGroupGetsFullSnapshot(t *testing.T) {
	f := newSyncFixture(t)
	g2 := f.addGroup(t, "G2")
	f.addMember(t, "u1", defaultGroup(t, f.p.Store))
	u2 := f.addMember(t, "u2", g2)
	first := f.pollOK(t, panelsync.PollRequest{})

	if err := f.p.Store.SetNodeGroups(context.Background(), f.nodeID, []string{g2}); err != nil {
		t.Fatal(err)
	}
	moved := f.pollOK(t, panelsync.PollRequest{Revision: first.Revision})
	if !moved.Full || !slices.Equal(userIDs(moved), []string{u2.ID}) {
		t.Fatalf("after move: users %v full %v, want full snapshot of u2", userIDs(moved), moved.Full)
	}
	next := f.pollOK(t, panelsync.PollRequest{Revision: moved.Revision})
	if next.Full || len(next.Users) != 0 {
		t.Fatalf("poll after the snapshot: users %v full %v, want incremental", userIDs(next), next.Full)
	}
}

func TestNodeInTwoGroupsServesBoth(t *testing.T) {
	f := newSyncFixture(t)
	g2 := f.addGroup(t, "G2")
	u1 := f.addMember(t, "u1", defaultGroup(t, f.p.Store))
	u2 := f.addMember(t, "u2", g2)
	first := f.pollOK(t, panelsync.PollRequest{})

	if err := f.p.Store.SetNodeGroups(context.Background(), f.nodeID, []string{defaultGroup(t, f.p.Store), g2}); err != nil {
		t.Fatal(err)
	}
	both := f.pollOK(t, panelsync.PollRequest{Revision: first.Revision})
	want := slices.Sorted(slices.Values([]string{u1.ID, u2.ID}))
	if !both.Full || !slices.Equal(slices.Sorted(slices.Values(userIDs(both))), want) {
		t.Fatalf("after joining G2: users %v full %v, want a full snapshot of u1 and u2", userIDs(both), both.Full)
	}
}

// The full-sync requirement holds until the node confirms the snapshot by
// polling from its revision: a node whose answer was lost asks again from
// its pre-move revision and must get the snapshot again.
func TestLostFullSnapshotIsSentAgain(t *testing.T) {
	f := newSyncFixture(t)
	g2 := f.addGroup(t, "G2")
	f.addMember(t, "u1", defaultGroup(t, f.p.Store))
	u2 := f.addMember(t, "u2", g2)
	first := f.pollOK(t, panelsync.PollRequest{})
	if err := f.p.Store.SetNodeGroups(context.Background(), f.nodeID, []string{g2}); err != nil {
		t.Fatal(err)
	}

	lost := f.pollOK(t, panelsync.PollRequest{Revision: first.Revision})
	retry := f.pollOK(t, panelsync.PollRequest{Revision: first.Revision})
	if !lost.Full || !retry.Full || !slices.Equal(userIDs(retry), []string{u2.ID}) {
		t.Fatalf("retry from the pre-move revision: users %v full %v, want the snapshot again", userIDs(retry), retry.Full)
	}
	confirmed := f.pollOK(t, panelsync.PollRequest{Revision: retry.Revision})
	again := f.pollOK(t, panelsync.PollRequest{Revision: first.Revision})
	if confirmed.Full || len(confirmed.Users) != 0 {
		t.Fatalf("confirming poll: users %v full %v, want incremental", userIDs(confirmed), confirmed.Full)
	}
	if again.Full {
		t.Fatal("a confirmed snapshot was owed again")
	}
}

func TestPollRecordsDevicesAndRejectsOverLimit(t *testing.T) {
	f := newSyncFixture(t)
	ctx := context.Background()
	g1, g2 := defaultGroup(t, f.p.Store), f.addGroup(t, "G2")
	if err := f.p.Store.SetDefaults(ctx, store.Defaults{GroupID: g1, DeviceLimit: 1}); err != nil {
		t.Fatal(err)
	}
	u1 := f.addMember(t, "u1", g1)
	u2 := f.addMember(t, "u2", g2)

	resp := f.pollOK(t, panelsync.PollRequest{Devices: []panelsync.DeviceSeen{
		{UserID: u1.ID, ID: "aa01", Name: "Pixel"},
		{UserID: u1.ID, ID: "aa02", Name: "iPad"},
		{UserID: u1.ID, ID: "", Name: "no id"},
		{UserID: u2.ID, ID: "bb01", Name: "not this node's user"},
	}})
	want := []panelsync.DeviceRef{{UserID: u1.ID, ID: "aa02"}}
	if !slices.Equal(resp.RejectedDevices, want) {
		t.Fatalf("rejected = %v, want %v", resp.RejectedDevices, want)
	}
	rec := findUser(resp, u1.ID)
	if rec == nil || !slices.Equal(rec.Devices, []string{"aa01"}) || rec.DeviceLimit != 1 {
		t.Fatalf("u1 record = %+v, want device aa01 and limit 1", rec)
	}
	if devs, err := f.p.Store.ListDevices(ctx, u2.ID); err != nil || len(devs) != 0 {
		t.Fatalf("u2 devices = %v, %v; another group's node must not record them", devs, err)
	}
}

func TestPollRemovesDevices(t *testing.T) {
	f := newSyncFixture(t)
	u1 := f.addMember(t, "u1", defaultGroup(t, f.p.Store))
	first := f.pollOK(t, panelsync.PollRequest{Devices: []panelsync.DeviceSeen{{UserID: u1.ID, ID: "aa01", Name: "Pixel"}}})
	if rec := findUser(first, u1.ID); rec == nil || !slices.Equal(rec.Devices, []string{"aa01"}) {
		t.Fatalf("u1 record = %+v, want device aa01", rec)
	}

	resp := f.pollOK(t, panelsync.PollRequest{Revision: first.Revision, RemovedDevices: []panelsync.DeviceRef{
		{UserID: u1.ID, ID: "aa01"},
		{UserID: u1.ID, ID: "unknown"},
	}})
	rec := findUser(resp, u1.ID)
	if rec == nil || rec.Devices == nil || len(rec.Devices) != 0 {
		t.Fatalf("u1 record after removal = %+v, want an empty device list", rec)
	}
}

func TestDirectorySentOnlyWhenChanged(t *testing.T) {
	f := newSyncFixture(t)
	info := realityNode()
	info.Sessions = 4
	first := f.pollOK(t, panelsync.PollRequest{Info: info})
	nodes := first.Directory[defaultGroup(t, f.p.Store)]
	if len(nodes) != 1 || nodes[0].ID != f.nodeID || nodes[0].Group != "Default" ||
		nodes[0].ServerStaticKeyB64 != info.StaticPubkeyB64 || len(nodes[0].Servers) != 1 ||
		nodes[0].Servers[0].Addr != "nl1.example:443" {
		t.Fatalf("directory = %+v", first.Directory)
	}
	if first.DirectoryDigest == "" || first.Load[f.nodeID] != 4 {
		t.Fatalf("digest %q load %v", first.DirectoryDigest, first.Load)
	}
	// The digest is that of the directory sent.
	if got := first.Directory.Digest(); got != first.DirectoryDigest {
		t.Fatalf("digest of the decoded directory %q, panel sent %q", got, first.DirectoryDigest)
	}

	again := f.pollOK(t, panelsync.PollRequest{Revision: first.Revision, Info: info, DirectoryDigest: first.DirectoryDigest})
	if again.Directory != nil || again.DirectoryDigest != first.DirectoryDigest || again.Load[f.nodeID] != 4 {
		t.Fatalf("unchanged directory: %+v digest %q load %v", again.Directory, again.DirectoryDigest, again.Load)
	}
}

// A new default device limit reaches nodes for the users who follow the
// default; users with their own limit, and a new default group, change
// nothing there.
func TestDefaultLimitChangeReachesNodes(t *testing.T) {
	f := newSyncFixture(t)
	ctx := context.Background()
	g1, g2 := defaultGroup(t, f.p.Store), f.addGroup(t, "G2")
	follows := f.addMember(t, "follows", g1)
	own := 2
	if _, err := f.p.Store.CreateUser(ctx, store.User{Name: "own", PubkeyB64: "pk-own", PrivkeySealed: []byte("x"), DeviceLimit: &own}); err != nil {
		t.Fatal(err)
	}
	first := f.pollOK(t, panelsync.PollRequest{})

	if err := f.p.Store.SetDefaults(ctx, store.Defaults{GroupID: g1, DeviceLimit: 5}); err != nil {
		t.Fatal(err)
	}
	resp := f.pollOK(t, panelsync.PollRequest{Revision: first.Revision})
	if !slices.Equal(userIDs(resp), []string{follows.ID}) || resp.Users[0].DeviceLimit != 5 {
		t.Fatalf("after a new default limit: %+v, want only %s with limit 5", resp.Users, follows.ID)
	}

	if err := f.p.Store.SetDefaults(ctx, store.Defaults{GroupID: g2, DeviceLimit: 5}); err != nil {
		t.Fatal(err)
	}
	if next := f.pollOK(t, panelsync.PollRequest{Revision: resp.Revision}); len(next.Users) != 0 || len(next.Deleted) != 0 {
		t.Fatalf("after a new default group: users %v deleted %v, want nothing", userIDs(next), next.Deleted)
	}
}
