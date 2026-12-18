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
	"time"

	"github.com/swaggest/jsonschema-go"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// maxBulkUsers bounds the IDs one bulk user request may name. The console
// splits a larger selection into requests of this size (BULK_LIMIT in
// web/src/domains/users/api.ts).
const maxBulkUsers = 1000

// bulkUsersRequest is the body of POST /api/users/bulk: an action, the
// users it applies to, and what the action takes: for "patch" the body
// PATCH /api/users/{id} takes, for "extend" the days to add, for
// "add_tags" and "remove_tags" the tags.
type bulkUsersRequest struct {
	Action string     `json:"action"`
	IDs    []string   `json:"ids"`
	Patch  *userPatch `json:"patch,omitempty"`
	Days   *int       `json:"days,omitempty"`
	Tags   []string   `json:"tags,omitempty"`
}

// PrepareJSONSchema puts maxBulkUsers in the OpenAPI document. The
// reflector also prepares the type for the request's parameters, where it
// has no properties.
func (bulkUsersRequest) PrepareJSONSchema(s *jsonschema.Schema) error {
	if ids, ok := s.Properties["ids"]; ok && ids.TypeObject != nil {
		ids.TypeObject.WithMaxItems(maxBulkUsers)
	}
	return nil
}

// params names the action parameters the request carries.
func (req bulkUsersRequest) params() []string {
	var given []string
	if req.Patch != nil {
		given = append(given, "patch")
	}
	if req.Days != nil {
		given = append(given, "days")
	}
	if req.Tags != nil {
		given = append(given, "tags")
	}
	return given
}

// check returns what is wrong with the request's action parameter,
// whichever it is, or "".
func (req bulkUsersRequest) check() string {
	switch {
	case req.Patch != nil:
		return req.Patch.check()
	case req.Days != nil && (*req.Days < 1 || *req.Days > store.MaxOnHoldDays):
		return fmt.Sprintf("days must be 1 to %d", store.MaxOnHoldDays)
	case req.Tags != nil:
		if tags, err := store.NormalizeTags(req.Tags); err != nil || len(tags) == 0 {
			return errBadTags
		}
	}
	return ""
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
// stands for, whose rule and audit action each user gets; the request
// parameter it takes ("" for none); a permission it needs beside the
// route's ("" for none); and its write on one user, answering as that
// route does but without the user.
type bulkUserAction struct {
	route route
	param string
	perm  authz.Permission
	write http.HandlerFunc
}

// handler is act's write behind act's own permission, which can checks
// in the user's workspace.
func (act bulkUserAction) handler() http.HandlerFunc {
	if act.perm == "" {
		return act.write
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if can(w, r, act.perm) {
			act.write(w, r)
		}
	}
}

// bulkUserActions are the bulk route's actions by name, for req. Extending
// and tagging are edits as PATCH /api/users/{id} records them, but each
// works from the user as stored when it is written, so two requests at
// once both take effect.
func (p *Panel) bulkUserActions(req bulkUsersRequest) map[string]bulkUserAction {
	routes := p.userWriteRoutes()
	var patchPerm authz.Permission
	if req.Patch != nil && req.Patch.beyondBilling() {
		patchPerm = authz.UsersWrite
	}
	edit := func(e func(*store.User)) http.HandlerFunc {
		return answerNothing(func(w http.ResponseWriter, r *http.Request) (store.User, bool) {
			return p.updateUser(w, r, e)
		})
	}
	return map[string]bulkUserAction{
		"patch": {routes.patch, "patch", patchPerm, answerNothing(p.patchUser)},
		"extend": {routes.patch, "days", "", edit(func(u *store.User) {
			extend(u, *req.Days, p.now())
		})},
		"add_tags": {routes.patch, "tags", authz.UsersWrite, edit(func(u *store.User) {
			// CheckMeta drops the ones the user has, in any case.
			u.Tags = slices.Concat(u.Tags, req.Tags)
		})},
		"remove_tags": {routes.patch, "tags", authz.UsersWrite, edit(func(u *store.User) {
			u.Tags = slices.DeleteFunc(slices.Clone(u.Tags), func(have string) bool {
				return slices.ContainsFunc(req.Tags, func(t string) bool { return strings.EqualFold(strings.TrimSpace(t), have) })
			})
		})},
		"reset_usage": {routes.resetUsage, "", "", answerNothing(p.resetUsage)},
		"delete":      {routes.delete, "", "", p.handleDeleteUser},
	}
}

// extend gives u days more: an on-hold user more days from the first
// connection, any other an expiry days of 24 hours later, counted from now
// when the current one has passed or there is none, so extending never
// shortens.
func extend(u *store.User, days int, now time.Time) {
	if u.OnHoldDays != nil {
		held := *u.OnHoldDays + days
		u.OnHoldDays = &held
		return
	}
	from := now
	if u.ExpiresAt != nil && u.ExpiresAt.After(now) {
		from = *u.ExpiresAt
	}
	until := from.Add(time.Duration(days) * 24 * time.Hour)
	u.ExpiresAt = &until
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
	actions := p.bulkUserActions(req)
	act, ok := actions[req.Action]
	switch {
	case !ok:
		writeError(w, http.StatusBadRequest, "action must be one of "+strings.Join(slices.Sorted(maps.Keys(actions)), ", "))
		return
	case len(req.IDs) == 0 || len(req.IDs) > maxBulkUsers:
		writeError(w, http.StatusBadRequest, fmt.Sprintf("ids must name 1 to %d users", maxBulkUsers))
		return
	case act.param == "" && len(req.params()) > 0:
		writeError(w, http.StatusBadRequest, req.Action+" takes only ids")
		return
	case act.param != "" && !slices.Equal(req.params(), []string{act.param}):
		writeError(w, http.StatusBadRequest, req.Action+" takes ids and "+act.param+", and nothing else")
		return
	}
	if msg := req.check(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	var body []byte
	if req.Patch != nil {
		var err error
		if body, err = json.Marshal(req.Patch); err != nil {
			p.fail(w, "encode user patch", err)
			return
		}
	}
	// Refused here, rather than once per user (each an access.denied
	// entry), when the caller may not do it in any workspace.
	pr := principalFrom(r.Context())
	if !allowed(pr, act.route.rule) || (act.perm != "" && !pr.Perms.Has(act.perm)) {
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
	one.Method = act.route.method
	one.Body, one.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
	one.SetPathValue("id", id)
	var answer itemRecorder
	p.serveAudited(p.guardObject(act.route.rule, act.handler()), &answer, one, act.route, principalFrom(r.Context()))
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
	var answer errorBody
	if w.status >= 500 || json.Unmarshal(w.body.Bytes(), &answer) != nil || answer.Error == "" {
		return errInternal
	}
	return answer.Error
}
