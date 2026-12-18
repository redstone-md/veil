package panel

import (
	"context"
	"encoding/csv"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

type auditPage struct {
	Items      []auditView `json:"items"`
	NextCursor *string     `json:"next_cursor"`
}

func (f *apiFixture) audit(t *testing.T, query string) auditPage {
	t.Helper()
	var page auditPage
	mustDecode(t, f.call("GET", "/api/audit?"+query, nil), http.StatusOK, &page)
	return page
}

// Every route that changes state records an action, so a new route cannot
// slip past the audit log, and the table names no route that is not served.
func TestEveryWriteRouteIsAudited(t *testing.T) {
	code := regexp.MustCompile(`^[a-z]+\.[a-z0-9_]+$`)
	served := map[string]bool{}
	for _, rt := range (&Panel{}).apiRoutes() {
		served[rt.pattern] = true
		method, _, _ := strings.Cut(rt.pattern, " ")
		if _, ok := auditActions[rt.pattern]; isStateChanging(method) && !ok {
			t.Errorf("%s changes state but has no audit action", rt.pattern)
		}
	}
	for pattern, a := range auditActions {
		if !served[pattern] {
			t.Errorf("audit action for %s, which no handler serves", pattern)
		}
		if !code.MatchString(a.action) {
			t.Errorf("%s: action %q is not area.verb", pattern, a.action)
		}
	}
}

func TestCreateUserIsAudited(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var u userView
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice", "quota_bytes": 1000}), http.StatusCreated, &u)

	page := f.audit(t, "action=user.*")
	if len(page.Items) != 1 {
		t.Fatalf("user entries = %+v, want one", page.Items)
	}
	e := page.Items[0]
	if e.Action != "user.create" || e.Actor != "root" || e.IP == "" || e.Target == nil ||
		e.Target.ID != u.ID || e.Target.Label != "alice" || !strings.Contains(string(e.Detail), `"quota_bytes":{"from":null,"to":1000}`) {
		t.Errorf("entry = %+v detail %s", e, e.Detail)
	}
	if got := f.audit(t, "target="+u.ID).Items; len(got) != 1 {
		t.Errorf("target filter: %d entries, want 1", len(got))
	}
}

func TestFailedLoginAndDenialAreAudited(t *testing.T) {
	failedLoginDelay = 0
	t.Cleanup(func() { failedLoginDelay = time.Second })
	f := newAPIFixture(t)
	if rec := f.call("POST", "/api/login", map[string]string{"username": "root", "password": "wrong"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad login: %d", rec.Code)
	}
	viewer := withCookie(f.signIn(t, "vera", authz.RoleViewer))
	if rec := f.send("POST", "/api/users", map[string]any{"name": "x"}, viewer); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer create: %d", rec.Code)
	}
	if rec := f.send("GET", "/api/audit", nil, viewer); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer reads audit: %d, want 403", rec.Code)
	}
	f.login(t)

	failed := f.audit(t, "action=auth.login_failed").Items
	if len(failed) != 1 || failed[0].Actor != "" || failed[0].Target == nil || failed[0].Target.ID != "root" {
		t.Errorf("failed sign-ins = %+v", failed)
	}
	denied := f.audit(t, "action=access.denied&actor=vera").Items
	if len(denied) != 2 || !strings.Contains(string(denied[1].Detail), "POST /api/users") {
		t.Errorf("denials = %+v", denied)
	}
}

// Passwords and token secrets never reach the log, only the fact that one
// was set.
func TestAuditHoldsNoSecrets(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	var tok struct {
		Secret string `json:"secret"`
	}
	mustDecode(t, f.call("POST", "/api/tokens", map[string]any{"name": "crm", "scopes": []string{"users:write"}}), http.StatusCreated, &tok)
	mustDecode(t, f.call("POST", "/api/admins", map[string]any{"username": "ann", "password": "first-secret-pw", "role": "operator"}), http.StatusCreated, nil)
	mustDecode(t, f.call("POST", "/api/admins/ann/password", map[string]any{"password": "second-secret-pw"}), http.StatusOK, nil)
	var reset passwordAnswer
	mustDecode(t, f.call("POST", "/api/admins/ann/password", map[string]any{}), http.StatusOK, &reset)
	if rec := f.send("POST", "/api/users", map[string]any{"name": "bob"}, withToken(tok.Secret)); rec.Code != http.StatusCreated {
		t.Fatalf("token create user: %d", rec.Code)
	}

	rec := f.call("GET", "/api/audit/export?format=csv", nil)
	body := rec.Body.String()
	for _, secret := range []string{tok.Secret, "first-secret-pw", "second-secret-pw", reset.Password, "hunter2"} {
		if secret == "" || strings.Contains(body, secret) {
			t.Errorf("export holds a secret %q:\n%s", secret, body)
		}
	}
	for _, want := range []string{"token.create", "admin.create", "admin.reset_password", "user.create"} {
		if !strings.Contains(body, want) {
			t.Errorf("export lacks %s", want)
		}
	}
	byToken := f.audit(t, "actor="+tok.Secret[4:20]).Items
	if len(byToken) != 1 || byToken[0].Actor != "root" || byToken[0].Token == nil || byToken[0].Token.Name != "crm" {
		t.Errorf("entries by token = %+v", byToken)
	}
}

func TestAuditPagination(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": name}), http.StatusCreated, nil)
	}
	var names []string
	query := "action=user.create&limit=2"
	for range 4 {
		page := f.audit(t, query)
		for _, e := range page.Items {
			names = append(names, e.Target.Label)
		}
		if page.NextCursor == nil {
			break
		}
		query = "action=user.create&limit=2&cursor=" + *page.NextCursor
	}
	if got := strings.Join(names, ""); got != "edcba" {
		t.Errorf("pages = %q, want newest first without repeats", got)
	}
}

// A sign-in name is written to the log before anyone is authenticated, so
// the CSV export must keep every cell that a spreadsheet would run as a
// formula as text, not only the labels operators type.
func TestAuditCSVExportEscapesFormulas(t *testing.T) {
	failedLoginDelay = 0
	t.Cleanup(func() { failedLoginDelay = time.Second })
	f := newAPIFixture(t)
	const evil = `=HYPERLINK("http://evil.example","x")`
	if rec := f.call("POST", "/api/login", map[string]string{"username": evil, "password": "wrong"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad login: %d", rec.Code)
	}
	f.login(t)

	rec := f.call("GET", "/api/audit/export?format=csv", nil)
	recs, err := csv.NewReader(rec.Body).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, rec := range recs[1:] {
		for i, cell := range rec {
			if cell != "" && strings.ContainsRune("=+-@\t\r", rune(cell[0])) {
				t.Errorf("column %s starts a formula: %q", auditCSVColumns[i], cell)
			}
			found = found || cell == "'"+evil
		}
	}
	if !found {
		t.Errorf("the export lacks the escaped sign-in name:\n%v", recs)
	}
}

// cancelOnWrite cancels the request at its first byte of answer, as a
// client that hangs up mid-download does.
type cancelOnWrite struct {
	*httptest.ResponseRecorder
	cancel context.CancelFunc
}

func (c cancelOnWrite) Write(b []byte) (int, error) {
	c.cancel()
	return c.ResponseRecorder.Write(b)
}

// An export longer than a page holds every entry, newest first, in either
// format, and is written page by page: a client gone after the first page
// stops the reading of the rest.
func TestAuditExportStreamsPages(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t) // one entry, the oldest
	ctx := context.Background()
	const added = store.MaxAuditPage + 10
	for i := range added {
		if err := f.p.Store.AddAudit(ctx, store.AuditEntry{At: f.now, Actor: "root", Action: "user.create", TargetID: strconv.Itoa(i)}); err != nil {
			t.Fatal(err)
		}
	}

	var all []auditView
	mustDecode(t, f.call("GET", "/api/audit/export", nil), http.StatusOK, &all)
	if len(all) != added+1 || all[0].Target.ID != strconv.Itoa(added-1) || all[len(all)-1].Action != "auth.login" {
		t.Fatalf("JSON export: %d entries, want %d newest first", len(all), added+1)
	}
	recs, err := csv.NewReader(f.call("GET", "/api/audit/export?format=csv", nil).Body).ReadAll()
	if err != nil || len(recs) != added+2 {
		t.Fatalf("CSV export: %d rows, %v; want %d and a header", len(recs), err, added+1)
	}

	for _, format := range []string{"json", "csv"} {
		rctx, cancel := context.WithCancel(ctx)
		req := httptest.NewRequestWithContext(rctx, "GET", "/api/audit/export?format="+format, nil)
		req.AddCookie(f.cookie)
		w := cancelOnWrite{httptest.NewRecorder(), cancel}
		f.h.ServeHTTP(w, req)
		cancel()
		if n := strings.Count(w.Body.String(), "user.create"); n > store.MaxAuditPage {
			t.Errorf("%s: %d entries written after the client left, want at most a page", format, n)
		}
	}
}
