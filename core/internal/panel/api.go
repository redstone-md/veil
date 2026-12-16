package panel

import (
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
	mux.HandleFunc("GET /api/users/export", p.handleExportUsers)
	mux.HandleFunc("POST /api/users/import", p.handleImportUsers)
	mux.HandleFunc("PATCH /api/users/{id}", p.handlePatchUser)
	mux.HandleFunc("POST /api/users/{id}/reset-key", p.handleResetKey)
	mux.HandleFunc("POST /api/users/{id}/reset-usage", p.handleResetUsage)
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

// isStateChanging reports whether method is one the API treats as a write,
// and so guards against cross-site requests.
func isStateChanging(method string) bool {
	return method == http.MethodPost || method == http.MethodPatch || method == http.MethodPut || method == http.MethodDelete
}
