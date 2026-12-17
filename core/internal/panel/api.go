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

// apiRoute is one operator API endpoint: a ServeMux pattern and its
// handler. Each pattern needs an entry in routeRules or publicRoutes.
type apiRoute struct {
	pattern string
	handler http.HandlerFunc
}

// apiRoutes lists every operator API endpoint.
func (p *Panel) apiRoutes() []apiRoute {
	return append([]apiRoute{
		{"POST /api/login", p.handleLogin},
		{"POST /api/logout", p.handleLogout},
		{"GET /api/version", p.handleVersion},
		{"GET /api/me", p.handleMe},
		{"POST /api/me/password", p.handleChangeOwnPassword},
		{"GET /api/roles", p.handleRoles},
		{"GET /api/admins", p.handleListAdmins},
		{"POST /api/admins", p.handleCreateAdmin},
		{"PATCH /api/admins/{username}", p.handlePatchAdmin},
		{"POST /api/admins/{username}/password", p.handleResetAdminPassword},
		{"DELETE /api/admins/{username}", p.handleDeleteAdmin},
		{"GET /api/tokens", p.handleListTokens},
		{"POST /api/tokens", p.handleCreateToken},
		{"DELETE /api/tokens/{id}", p.handleDeleteToken},
		{"GET /api/workspaces", p.handleListWorkspaces},
		{"POST /api/workspaces", p.handleCreateWorkspace},
		{"PATCH /api/workspaces/{id}", p.handlePatchWorkspace},
		{"DELETE /api/workspaces/{id}", p.handleDeleteWorkspace},
		{"GET /api/overview", p.handleOverview},
		{"GET /api/usage", p.handleUsage},
		{"GET /api/usage/top", p.handleTopUsers},
		{"GET /api/users", p.handleListUsers},
		{"POST /api/users", p.handleCreateUser},
		{"GET /api/users/export", p.handleExportUsers},
		{"POST /api/users/import", p.handleImportUsers},
		{"PATCH /api/users/{id}", p.handlePatchUser},
		{"POST /api/users/{id}/reset-key", p.handleResetKey},
		{"POST /api/users/{id}/reset-usage", p.handleResetUsage},
		{"DELETE /api/users/{id}", p.handleDeleteUser},
		{"GET /api/users/{id}/link", p.handleUserLink},
		{"GET /api/users/{id}/devices", p.handleListDevices},
		{"DELETE /api/users/{id}/devices/{device}", p.handleRemoveDevice},
		{"GET /api/groups", p.handleListGroups},
		{"POST /api/groups", p.handleCreateGroup},
		{"PATCH /api/groups/{id}", p.handleRenameGroup},
		{"DELETE /api/groups/{id}", p.handleDeleteGroup},
		{"GET /api/defaults", p.handleGetDefaults},
		{"PUT /api/defaults", p.handlePutDefaults},
		{"GET /api/nodes", p.handleListNodes},
		{"POST /api/nodes", p.handleCreateNode},
		{"PATCH /api/nodes/{id}", p.handlePatchNode},
		{"PUT /api/nodes/{id}/details", p.handleSetNodeDetails},
		{"GET /api/nodes/billing", p.handleNodeBilling},
		{"DELETE /api/nodes/{id}", p.handleDeleteNode},
		{"POST /api/nodes/{id}/join-command", p.handleNewJoinCommand},
		{"PUT /api/nodes/{id}/profile", p.handleSetNodeProfile},
		{"GET /api/nodes/{id}/commands", p.handleListCommands},
		{"POST /api/nodes/{id}/commands", p.handleQueueCommand},
		{"GET /api/nodes/{id}/commands/{command}", p.handleGetCommand},
		{"POST /api/nodes/commands", p.handleBulkCommand},
		{"GET /api/node-profiles", p.handleListProfiles},
		{"POST /api/node-profiles", p.handleCreateProfile},
		{"PATCH /api/node-profiles/{id}", p.handlePatchProfile},
		{"DELETE /api/node-profiles/{id}", p.handleDeleteProfile},
		{"GET /api/audit", p.handleListAudit},
		{"GET /api/audit/export", p.handleExportAudit},
		{"GET /api/notifications/channels", p.handleListChannels},
		{"POST /api/notifications/channels", p.handleCreateChannel},
		{"PATCH /api/notifications/channels/{id}", p.handlePatchChannel},
		{"DELETE /api/notifications/channels/{id}", p.handleDeleteChannel},
		{"POST /api/notifications/channels/{id}/secret", p.handleRotateSecret},
		{"POST /api/notifications/channels/{id}/test", p.handleTestChannel},
		{"GET /api/notifications/channels/{id}/attempts", p.handleListAttempts},
		{"GET /api/notifications/events", p.handleEventTypes},
		{"GET /api/notifications/settings", p.handleGetNotifySettings},
		{"PUT /api/notifications/settings", p.handlePutNotifySettings},
	}, append(p.backupRoutes(), p.signInRoutes()...)...)
}

// apiHandler serves the operator JSON API. Anything that is not a known
// route and method answers 404 with an empty body. Every route but login and
// version needs credentials (401 without), and then the permission its
// entry in routeRules names (403 without), in the workspace of the object
// the route names (see guardObject); see ADR-0006 and ADR-0009. Successful writes,
// sign-ins and refusals go to the audit log (see serveAudited).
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
	for _, rt := range p.apiRoutes() {
		mux.HandleFunc(rt.pattern, p.guardObject(rt.pattern, rt.handler))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Answers carry user data and private-key links; errors too stay
		// out of every cache.
		w.Header().Set("Cache-Control", "no-store")
		// Handler only matches; mux.ServeHTTP below re-matches and fills in the path values.
		_, pattern := mux.Handler(r)
		if pattern == "" { // unknown path, or a known path with the wrong method
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if publicRoutes[pattern] {
			if isStateChanging(r.Method) && !isJSON(r) {
				writeError(w, http.StatusUnsupportedMediaType, "requests must be sent as application/json")
				return
			}
			p.serveAudited(mux, w, r, pattern, principal{})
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
		case !allowed(pr, pattern):
			p.auditDenied(r, pr, pattern)
			forbid(w)
		default:
			p.serveAudited(mux, w, r.WithContext(context.WithValue(r.Context(), principalKey{}, pr)), pattern, pr)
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
