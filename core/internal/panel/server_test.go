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

func get(h http.Handler, method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

// joinStatus redeems a fresh join token through h. The sync API answers an
// empty 404 to anyone without a token, so a real one is how to tell it is
// served.
func joinStatus(t *testing.T, p *Panel, h http.Handler) int {
	t.Helper()
	secret, err := p.Store.CreateJoinToken(context.Background(), "probe", time.Hour, time.Now())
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
	public, ui := p.handlers(testWeb, true)

	for _, path := range []string{"/", "/api/version", "/assets/app-1.js", "/sync/v1/nope"} {
		if rec := get(public, "GET", path); rec.Code != 404 || rec.Body.Len() != 0 {
			t.Errorf("public %s = %d %q, want empty 404", path, rec.Code, rec.Body)
		}
	}
	if code := joinStatus(t, p, public); code != http.StatusOK {
		t.Errorf("public sync API: join = %d, want 200", code)
	}

	if rec := get(ui, "GET", "/api/version"); rec.Code != 200 {
		t.Errorf("ui /api/version = %d", rec.Code)
	}
	if rec := get(ui, "GET", "/"); rec.Code != 200 {
		t.Errorf("ui / = %d", rec.Code)
	}
	if code := joinStatus(t, p, ui); code != http.StatusNotFound {
		t.Errorf("ui serves sync: join = %d", code)
	}
}

func TestCombinedHandlerRoutesAndHidesUnknownPaths(t *testing.T) {
	p := newMaintainPanel(t)
	h, ui := p.handlers(testWeb, false)
	if ui != nil {
		t.Fatal("no ui handler expected without a UI listener")
	}

	for _, path := range []string{"/admin", "/.env", "/sync/v1/nope", "/api", "/index.html", "/assets/missing.js", "/assets/dir"} {
		if rec := get(h, "GET", path); rec.Code != 404 || rec.Body.Len() != 0 {
			t.Errorf("%s = %d %q, want empty 404", path, rec.Code, rec.Body)
		}
	}
	if rec := get(h, "GET", "/api/version"); rec.Code != 200 {
		t.Errorf("/api/version = %d", rec.Code)
	}
	if code := joinStatus(t, p, h); code != http.StatusOK {
		t.Errorf("sync API: join = %d, want 200", code)
	}
}

// The app cannot be framed by another site (clickjacking).
func TestSPAForbidsFraming(t *testing.T) {
	h := spaHandler(testWeb)
	for _, path := range []string{"/", "/users"} {
		rec := get(h, "GET", path)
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

func TestSPARoutesServeIndexWithNoCache(t *testing.T) {
	h := spaHandler(testWeb)
	for _, path := range []string{"/", "/users", "/nodes", "/login"} {
		rec := get(h, "GET", path)
		body, _ := io.ReadAll(rec.Body)
		if rec.Code != 200 || !strings.Contains(string(body), "Veil panel") {
			t.Errorf("%s = %d %q", path, rec.Code, body)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("%s Cache-Control = %q", path, cc)
		}
	}
}

func TestSPAServesAssetsImmutable(t *testing.T) {
	rec := get(spaHandler(testWeb), "GET", "/assets/app-1.js")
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
	h := spaHandler(WebAssets())
	external := regexp.MustCompile(`(https?:)?//[a-zA-Z0-9.-]+\.[a-z]{2,}`)
	localRef := regexp.MustCompile(`["'(](/assets/[^"')\s]+)`)

	page := get(h, "GET", "/").Body.String()
	if !localRef.MatchString(page) {
		t.Fatal("page references no local assets")
	}
	// The page, then each stylesheet it links, whose url()s load the fonts.
	docs := []string{page}
	for i := 0; i < len(docs); i++ {
		if m := external.FindString(docs[i]); m != "" {
			t.Errorf("references another host: %s", m)
		}
		for _, ref := range localRef.FindAllStringSubmatch(docs[i], -1) {
			rec := get(h, "GET", ref[1])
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
	combined, _ := p.handlers(testWeb, false)
	public, ui := p.handlers(testWeb, true)

	paths := []string{"/api//version", "/sync/v1//poll", "/assets/../index.html", "/assets/%2e%2e/index.html"}
	for name, h := range map[string]http.Handler{"combined": combined, "public": public, "ui": ui} {
		for _, path := range paths {
			if rec := get(h, "GET", path); rec.Code != 404 || rec.Body.Len() != 0 {
				t.Errorf("%s %s = %d %q, want empty 404", name, path, rec.Code, rec.Body)
			}
		}
	}
}
