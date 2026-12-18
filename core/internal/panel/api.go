package panel

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/redstone-md/veil/core/internal/buildinfo"
	"github.com/redstone-md/veil/core/internal/panel/store"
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
// route and method answers 404 with an empty body. Every route but login and
// version needs credentials (401 without), and then what its rule asks
// (403 without), in the workspace of the object the route names (see
// guardObject); see ADR-0006 and ADR-0009. Successful writes, sign-ins and
// refusals go to the audit log (see serveAudited). The routes and their
// rules are declared in apiRoutes.
//
// CSRF: a console request (session cookie) that is a POST, PUT, PATCH or
// DELETE must declare Content-Type application/json. A cross-site form
// cannot send that without a CORS preflight, and the session cookie is
// SameSite=Strict, so together they keep other sites from driving the API
// with the operator's session. A request with an API token is exempt: the
// browser never adds an Authorization header on its own, so a cross-site
// page cannot make one without already holding the token.
func (p *Panel) apiHandler() http.Handler {
	mux := http.NewServeMux()
	routes := map[string]route{}
	for _, rt := range p.apiRoutes() {
		routes[rt.pattern()] = rt
		mux.HandleFunc(rt.pattern(), p.guardObject(rt.rule, rt.handler))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Answers carry user data and private-key links; errors too stay
		// out of every cache.
		w.Header().Set("Cache-Control", "no-store")
		// Handler only matches; mux.ServeHTTP below re-matches and fills in the path values.
		_, pattern := mux.Handler(r)
		rt, ok := routes[pattern]
		if !ok { // unknown path, or a known path with the wrong method
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if rt.rule.public {
			if isStateChanging(r.Method) && !isJSON(r) {
				writeError(w, http.StatusUnsupportedMediaType, "requests must be sent as application/json")
				return
			}
			p.serveAudited(mux, w, r, rt, principal{})
			return
		}
		pr, err := p.authenticate(r)
		switch {
		case errors.Is(err, errNoCredentials):
			w.WriteHeader(http.StatusUnauthorized)
		case err != nil:
			p.fail(w, "authenticate", err)
		case !pr.viaToken() && isStateChanging(r.Method) && !isJSON(r):
			writeError(w, http.StatusUnsupportedMediaType, "requests must be sent as application/json")
		case !allowed(pr, rt.rule):
			p.auditDenied(r, pr, pattern)
			forbid(w)
		default:
			p.serveAudited(mux, w, r.WithContext(context.WithValue(r.Context(), principalKey{}, pr)), rt, pr)
		}
	})
}

// errorBody is what the API answers a refused or failed request with:
// error is the code the console turns into a message, or an English
// sentence. Only the routes that refuse with a code beside a sentence fill
// code. 401 and 404 answer with no body.
type errorBody struct {
	Code  string `json:"code,omitempty"`
	Error string `json:"error" required:"true"`
}

// writeError answers status with msg as the error body.
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, errorBody{Error: msg})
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
	writeJSON(w, http.StatusOK, versionView{buildinfo.Commit, buildinfo.Date, buildinfo.Version})
}

// versionView is the panel's build: its commit, build date and version.
type versionView struct {
	Commit  string `json:"commit"`
	Date    string `json:"date"`
	Version string `json:"version"`
}

// isStateChanging reports whether method is one the API treats as a write,
// and so guards against cross-site requests.
func isStateChanging(method string) bool {
	return method == http.MethodPost || method == http.MethodPatch || method == http.MethodPut || method == http.MethodDelete
}
