package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/panelsync"
)

// fixture is a notification service on a fresh store with a clock the test
// moves. Secrets are stored as given: Open is the identity.
type fixture struct {
	t   *testing.T
	ctx context.Context
	st  *store.Store
	svc *Service
	now time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	f := &fixture{t: t, ctx: context.Background(), st: st, now: time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)}
	f.svc = &Service{
		Store: st, Open: func(b []byte) ([]byte, error) { return b, nil }, Now: func() time.Time { return f.now },
		PanelVersion: "v1.2.0",
	}
	return f
}

// channel stores a channel; a webhook's secret is "s3cret".
func (f *fixture) channel(c store.Channel) store.Channel {
	f.t.Helper()
	c.Enabled = true
	if c.SecretSealed == nil {
		c.SecretSealed = []byte("s3cret")
	}
	c, err := f.st.CreateChannel(f.ctx, c, f.now)
	if err != nil {
		f.t.Fatal(err)
	}
	return c
}

// node joins a node and has it poll at the fixture's clock.
func (f *fixture) node(name string) store.Node {
	f.t.Helper()
	d, err := f.st.GetDefaults(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	secret, err := f.st.CreateJoinToken(f.ctx, name, d.GroupID, time.Hour, f.now)
	if err != nil {
		f.t.Fatal(err)
	}
	n, _, err := f.st.RedeemJoinToken(f.ctx, secret, f.now)
	if err != nil {
		f.t.Fatal(err)
	}
	f.poll(n, 0)
	return n
}

func (f *fixture) poll(n store.Node, seq int64) {
	f.t.Helper()
	req := panelsync.PollRequest{Seq: seq, Info: panelsync.NodeInfo{Version: "v1.2.0"}}
	if _, err := f.st.RecordPoll(f.ctx, n.ID, req, "", f.now); err != nil {
		f.t.Fatal(err)
	}
}

// check runs one conditions pass and delivers what it produced.
func (f *fixture) check() {
	f.t.Helper()
	if err := f.svc.CheckConditions(f.ctx); err != nil {
		f.t.Fatal(err)
	}
	if err := f.svc.Dispatch(f.ctx); err != nil {
		f.t.Fatal(err)
	}
}

// received is one request a receiver got.
type received struct {
	path   string
	header http.Header
	body   []byte
}

// receiver is a test endpoint that answers status and keeps what it got.
type receiver struct {
	*httptest.Server
	mu     sync.Mutex
	got    []received
	status int
	answer string
}

func newReceiver(t *testing.T) *receiver {
	rc := &receiver{status: http.StatusOK}
	rc.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		rc.mu.Lock()
		rc.got = append(rc.got, received{r.URL.Path, r.Header.Clone(), body})
		status, answer := rc.status, rc.answer
		rc.mu.Unlock()
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(rc.Close)
	return rc
}

// requests returns what the receiver got so far.
func (rc *receiver) requests() []received {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return append([]received(nil), rc.got...)
}

// reply sets how the receiver answers from now on.
func (rc *receiver) reply(status int, answer string) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	rc.status, rc.answer = status, answer
}

// types lists the event types received, in order.
func (rc *receiver) types(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, g := range rc.requests() {
		var e Event
		if err := json.Unmarshal(g.body, &e); err != nil {
			t.Fatal(err)
		}
		out = append(out, e.Type)
	}
	return out
}
