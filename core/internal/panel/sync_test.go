package panel

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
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
