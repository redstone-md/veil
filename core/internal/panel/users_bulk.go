package panel

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/redstone-md/veil/core/internal/panel/authz"
)

// maxBulkUsers bounds the IDs one bulk user request may name.
const maxBulkUsers = 1000

// bulkUsersRequest is the body of POST /api/users/bulk: an action, the
// users it applies to, and for "patch" the body PATCH /api/users/{id}
// takes.
type bulkUsersRequest struct {
	Action string     `json:"action"`
	IDs    []string   `json:"ids"`
	Patch  *userPatch `json:"patch,omitempty"`
}

// bulkUserResult is one user's outcome: no code when the action was
// applied, else the error code the user's own route answers with, or
// errNotFound or errInternal.
type bulkUserResult struct {
	ID   string `json:"id"`
	Code string `json:"code,omitempty"`
}

// bulkUsersAnswer lists the outcomes in request order.
type bulkUsersAnswer struct {
	Results []bulkUserResult `json:"results"`
}

// bulkUserAction is an action the bulk route applies: the user route it
// stands for, whose rule and audit action each user gets, and that route's
// write without its answer body.
type bulkUserAction struct {
	route route
	write http.HandlerFunc
}

// bulkUserActions are the bulk route's actions by name.
func (p *Panel) bulkUserActions() map[string]bulkUserAction {
	routes := map[string]route{}
	for _, rt := range p.userRoutes() {
		routes[rt.pattern] = rt
	}
	return map[string]bulkUserAction{
		"patch":       {routes["PATCH /api/users/{id}"], answerNothing(p.patchUser)},
		"reset_usage": {routes["POST /api/users/{id}/reset-usage"], answerNothing(p.resetUsage)},
		"delete":      {routes["DELETE /api/users/{id}"], p.handleDeleteUser},
	}
}

// answerNothing serves write with an empty 204 on success.
func answerNothing(write userWrite) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := write(w, r); ok {
			w.WriteHeader(http.StatusNoContent)
		}
	}
}

// handleBulkUsers applies one action to many users, each exactly as the
// user's own route would: the route's permission in the user's workspace,
// its checks and its audit entry. A user outside the caller's workspaces is
// not_found, as on the single route. One user's refusal does not stop the
// others. A malformed request, or a caller who lacks the action's
// permission everywhere, is refused whole.
func (p *Panel) handleBulkUsers(w http.ResponseWriter, r *http.Request) {
	var req bulkUsersRequest
	if !readJSON(w, r, &req) {
		return
	}
	actions := p.bulkUserActions()
	act, ok := actions[req.Action]
	switch {
	case !ok:
		writeError(w, http.StatusBadRequest, "action must be one of "+strings.Join(slices.Sorted(maps.Keys(actions)), ", "))
		return
	case len(req.IDs) == 0 || len(req.IDs) > maxBulkUsers:
		writeError(w, http.StatusBadRequest, fmt.Sprintf("ids must name 1 to %d users", maxBulkUsers))
		return
	case (req.Action == "patch") != (req.Patch != nil):
		writeError(w, http.StatusBadRequest, "patch goes with the patch action, and only with it")
		return
	}
	var body []byte
	if req.Patch != nil {
		if code := req.Patch.check(); code != "" {
			writeError(w, http.StatusBadRequest, code)
			return
		}
		var err error
		if body, err = json.Marshal(req.Patch); err != nil {
			p.fail(w, "encode user patch", err)
			return
		}
	}
	// Refused here, rather than once per user (each an access.denied
	// entry), when the caller may not do it in any workspace.
	pr := principalFrom(r.Context())
	if !allowed(pr, act.route.rule) || (req.Patch != nil && req.Patch.beyondBilling() && !pr.Perms.Has(authz.UsersWrite)) {
		forbid(w)
		return
	}
	out := bulkUsersAnswer{Results: make([]bulkUserResult, 0, len(req.IDs))}
	done, seen := 0, make(map[string]bool, len(req.IDs))
	for _, id := range req.IDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		if r.Context().Err() != nil {
			return // the caller has gone; the rest are not attempted
		}
		res := p.bulkItem(r, act, id, body)
		if res.Code == "" {
			done++
		}
		out.Results = append(out.Results, res)
	}
	auditDetail(r, "action", req.Action)
	auditDetail(r, "users", len(out.Results))
	auditDetail(r, "done", done)
	writeJSON(w, http.StatusOK, out)
}

// bulkItem applies act to user id as act's route would serve it, through
// the route's workspace guard and audit entry, with body as the request
// body, and returns the user's outcome.
func (p *Panel) bulkItem(r *http.Request, act bulkUserAction, id string, body []byte) bulkUserResult {
	one := r.Clone(r.Context())
	one.Method, _, _ = strings.Cut(act.route.pattern, " ")
	one.Body, one.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
	one.SetPathValue("id", id)
	var answer itemRecorder
	p.serveAudited(p.guardObject(act.route.rule, act.write), &answer, one, act.route, principalFrom(r.Context()))
	return bulkUserResult{ID: id, Code: answer.code()}
}

// itemRecorder keeps one bulk item's answer.
type itemRecorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *itemRecorder) Header() http.Header {
	if w.header == nil {
		w.header = http.Header{}
	}
	return w.header
}

func (w *itemRecorder) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}

func (w *itemRecorder) Write(b []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	return w.body.Write(b)
}

// code is the answer's error code: "" for a success, errNotFound for an
// empty 404, errInternal for a failure of the panel's own.
func (w *itemRecorder) code() string {
	switch {
	case w.status >= 200 && w.status < 300:
		return ""
	case w.status == http.StatusNotFound:
		return errNotFound
	}
	var answer struct {
		Error string `json:"error"`
	}
	if w.status >= 500 || json.Unmarshal(w.body.Bytes(), &answer) != nil || answer.Error == "" {
		return errInternal
	}
	return answer.Error
}
