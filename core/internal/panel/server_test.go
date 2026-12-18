package panel

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/redstone-md/veil/core/internal/panelsync"
)

var testWeb = fstest.MapFS{
	"index.html":       {Data: []byte("<title>Veil panel</title>")},
	"assets/app-1.js":  {Data: []byte("console.log(1)")},
	"assets/dir/x.css": {Data: []byte("a{}")},
}

// spa serves testWeb as if the visitor were signed in or out.
func spa(signedIn bool) http.Handler {
	return spaHandler(testWeb, func(*http.Request) bool { return signedIn })
}

func hit(h http.Handler, method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

// joinStatus redeems a fresh join token through h. The sync API answers an
// empty 404 to anyone without a token, so a real one is how to tell it is
// served.
func joinStatus(t *testing.T, p *Panel, h http.Handler) int {
	t.Helper()
	secret, err := p.Store.CreateJoinToken(context.Background(), "probe", defaultGroup(t, p.Store), time.Hour, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(panelsync.JoinRequest{Secret: secret})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, panelsync.JoinPath, bytes.NewReader(body)))
	return rec.Code
}

func TestPublicListenerHidesUIWhenUIListenSet(t *testing.T) {
	p := newMaintainPanel(t)
	public, ui := p.handlers(testWeb, true, false)

	for _, path := range []string{"/", "/api/version", "/assets/app-1.js", "/sync/v1/nope"} {
		if rec := hit(public, "GET", path); rec.Code != 404 || rec.Body.Len() != 0 {
			t.Errorf("public %s = %d %q, want empty 404", path, rec.Code, rec.Body)
		}
	}
	if code := joinStatus(t, p, public); code != http.StatusOK {
		t.Errorf("public sync API: join = %d, want 200", code)
	}

	if rec := hit(ui, "GET", "/api/version"); rec.Code != 200 {
		t.Errorf("ui /api/version = %d", rec.Code)
	}
	if rec := hit(ui, "GET", "/login"); rec.Code != 200 {
		t.Errorf("ui /login = %d", rec.Code)
	}
	if code := joinStatus(t, p, ui); code != http.StatusNotFound {
		t.Errorf("ui serves sync: join = %d", code)
	}
}

func TestCombinedHandlerRoutesAndRefusesUnknownFiles(t *testing.T) {
	p := newMaintainPanel(t)
	h, ui := p.handlers(testWeb, false, false)
	if ui != nil {
		t.Fatal("no ui handler expected without a UI listener")
	}

	for _, path := range []string{"/.env", "/sync/v1/nope", "/api", "/index.html", "/assets/missing.js", "/assets/dir"} {
		if rec := hit(h, "GET", path); rec.Code != 404 || rec.Body.Len() != 0 {
			t.Errorf("%s = %d %q, want empty 404", path, rec.Code, rec.Body)
		}
	}
	if rec := hit(h, "GET", "/api/version"); rec.Code != 200 {
		t.Errorf("/api/version = %d", rec.Code)
	}
	if code := joinStatus(t, p, h); code != http.StatusOK {
		t.Errorf("sync API: join = %d, want 200", code)
	}
}

// The app cannot be framed by another site (clickjacking).
func TestSPAForbidsFraming(t *testing.T) {
	h := spa(true)
	for _, path := range []string{"/", "/users"} {
		rec := hit(h, "GET", path)
		if xfo, csp := rec.Header().Get("X-Frame-Options"), rec.Header().Get("Content-Security-Policy"); xfo != "DENY" || csp != "frame-ancestors 'none'" {
			t.Errorf("%s: X-Frame-Options %q, CSP %q", path, xfo, csp)
		}
	}
}

// API answers carry private keys and user data: no cache may keep them,
// errors included.
func TestAPIAnswersAreNotStored(t *testing.T) {
	f := newAPIFixture(t)
	for _, path := range []string{"/api/version", "/api/users", "/api/nope"} {
		if cc := f.call("GET", path, nil).Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("%s Cache-Control = %q, want no-store", path, cc)
		}
	}
}

// Slow clients cannot hold a connection open indefinitely.
func TestHTTPServerTimeouts(t *testing.T) {
	srv := newHTTPServer(http.NotFoundHandler())
	if srv.ReadTimeout <= 0 || srv.WriteTimeout <= 0 || srv.IdleTimeout <= 0 || srv.ReadHeaderTimeout <= 0 {
		t.Errorf("timeouts: read %v write %v idle %v header %v", srv.ReadTimeout, srv.WriteTimeout, srv.IdleTimeout, srv.ReadHeaderTimeout)
	}
}

// Every page path serves the app, which routes on the client and shows its
// own page for a path it does not know, so the server keeps no copy of the
// console's routes.
func TestSPAPagesServeIndexWithNoCache(t *testing.T) {
	for _, path := range []string{"/", "/users", "/nodes", "/settings/backups", "/some/future/page", "/login"} {
		rec := hit(spa(path != "/login"), "GET", path)
		body, _ := io.ReadAll(rec.Body)
		if rec.Code != 200 || !strings.Contains(string(body), "Veil panel") {
			t.Errorf("%s = %d %q", path, rec.Code, body)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("%s Cache-Control = %q", path, cc)
		}
	}
}

// Paths that belong to the server, or name a file, are never a page: they
// answer an empty 404 even where the app would be served, as on the UI
// listener, which sees sync paths too.
func TestSPARefusesServerPathsAndFiles(t *testing.T) {
	for _, path := range []string{"/api", "/api/nope", "/sync/v1/poll", "/metrics", "/metrics/x", "/.env", "/favicon.ico",
		"/index.html", "/assets/missing.js", "/assets/dir"} {
		if rec := hit(spa(true), "GET", path); rec.Code != 404 || rec.Body.Len() != 0 {
			t.Errorf("%s = %d %q, want empty 404", path, rec.Code, rec.Body)
		}
	}
	if rec := hit(spa(true), "POST", "/users"); rec.Code != 404 {
		t.Errorf("POST /users = %d, want 404", rec.Code)
	}
}

// The page routes follow the session, so the app opens on the right screen
// without a round trip to the API.
func TestSPARoutesFollowTheSession(t *testing.T) {
	cases := []struct {
		signedIn bool
		path     string
		want     string
	}{
		{false, "/", "/login"},
		{false, "/nodes", "/login"},
		{false, "/groups", "/login"},
		{true, "/login", "/"},
	}
	for _, c := range cases {
		rec := hit(spa(c.signedIn), "GET", c.path)
		if loc := rec.Header().Get("Location"); rec.Code != http.StatusFound || loc != c.want {
			t.Errorf("signed in %v, %s = %d to %q, want 302 to %q", c.signedIn, c.path, rec.Code, loc, c.want)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("signed in %v, %s Cache-Control = %q", c.signedIn, c.path, cc)
		}
	}
	// Assets load either way; the sign-in page needs them.
	if rec := hit(spa(false), "GET", "/assets/app-1.js"); rec.Code != 200 {
		t.Errorf("signed out asset = %d", rec.Code)
	}
}

// The cookie a login sets is what the page routes go by.
func TestLoginSessionOpensThePages(t *testing.T) {
	f := newAPIFixture(t)
	f.h, _ = f.p.handlers(testWeb, false, false)
	f.login(t)
	for path, want := range map[string]int{"/": 200, "/nodes": 200, "/login": 302} {
		if rec := f.call("GET", path, nil); rec.Code != want {
			t.Errorf("signed in %s = %d, want %d", path, rec.Code, want)
		}
	}
}

func TestSPAServesAssetsImmutable(t *testing.T) {
	rec := hit(spa(true), "GET", "/assets/app-1.js")
	if rec.Code != 200 || rec.Body.String() != "console.log(1)" {
		t.Fatalf("asset = %d %q", rec.Code, rec.Body)
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Errorf("Cache-Control = %q", cc)
	}
}

// The panel may be reached inside a tailnet with no way out, so the built UI
// must load its scripts, styles and fonts from the panel itself.
func TestBuiltUILoadsNothingFromOtherHosts(t *testing.T) {
	h := spaHandler(WebAssets(), func(*http.Request) bool { return true })
	external := regexp.MustCompile(`(https?:)?//[a-zA-Z0-9.-]+\.[a-z]{2,}`)
	localRef := regexp.MustCompile(`["'(](/assets/[^"')\s]+)`)
	// Licence banners such as Tailwind's name a homepage but load nothing.
	comment := regexp.MustCompile(`(?s)/\*.*?\*/`)

	page := hit(h, "GET", "/").Body.String()
	if !localRef.MatchString(page) {
		t.Fatal("page references no local assets")
	}
	// The page, then each stylesheet it links, whose url()s load the fonts.
	docs := []string{page}
	for i := 0; i < len(docs); i++ {
		if m := external.FindString(comment.ReplaceAllString(docs[i], "")); m != "" {
			t.Errorf("references another host: %s", m)
		}
		for _, ref := range localRef.FindAllStringSubmatch(docs[i], -1) {
			rec := hit(h, "GET", ref[1])
			if rec.Code != 200 || rec.Body.Len() == 0 {
				t.Errorf("GET %s = %d", ref[1], rec.Code)
			}
			if strings.HasSuffix(ref[1], ".css") {
				docs = append(docs, rec.Body.String())
			}
		}
	}
}

func TestAPIAllowsGetWithoutJSONContentType(t *testing.T) {
	f := newAPIFixture(t)
	req := httptest.NewRequest("HEAD", "/api/version", nil)
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("HEAD /api/version = %d", rec.Code)
	}
}

func TestUncleanPathsAre404WithEmptyBody(t *testing.T) {
	p := newMaintainPanel(t)
	combined, _ := p.handlers(testWeb, false, false)
	public, ui := p.handlers(testWeb, true, false)

	paths := []string{"/api//version", "/sync/v1//poll", "/assets/../index.html", "/assets/%2e%2e/index.html"}
	for name, h := range map[string]http.Handler{"combined": combined, "public": public, "ui": ui} {
		for _, path := range paths {
			if rec := hit(h, "GET", path); rec.Code != 404 || rec.Body.Len() != 0 {
				t.Errorf("%s %s = %d %q, want empty 404", name, path, rec.Code, rec.Body)
			}
		}
	}
}
