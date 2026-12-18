package panel

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"unicode/utf8"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// Audit entry limits: a label is cut to maxAuditLabel runes, and a detail
// that encodes to more than maxAuditDetail bytes is replaced by the names
// of its keys, so one request cannot bloat the log.
const (
	maxAuditLabel  = 128
	maxAuditDetail = 4 << 10
)

// Security events, recorded whatever the route.
const (
	actionAccessDenied = "access.denied"
	actionLoginFailed  = "auth.login_failed"
)

// auditRecord collects what a handler knows about the request it serves:
// the target and the detail. serveAudited writes it once the handler is
// done. Handlers reach it through the request context.
type auditRecord struct {
	actor, tokenID, tokenName         string
	targetType, targetID, targetLabel string
	detail                            map[string]any
	// action, when a handler sets it, is recorded whatever the status: a
	// security event such as a failed sign-in.
	action string
	skip   bool
	// workspace is the workspace the request concerned, "" for the panel.
	workspace string
}

type auditKey struct{}

// auditOf returns the request's audit record. Outside serveAudited it is a
// throwaway, so handlers need not check.
func auditOf(r *http.Request) *auditRecord {
	if rec, ok := r.Context().Value(auditKey{}).(*auditRecord); ok {
		return rec
	}
	return &auditRecord{}
}

// auditTarget names what the request acted on.
func auditTarget(r *http.Request, typ, id, label string) {
	rec := auditOf(r)
	rec.targetType, rec.targetID, rec.targetLabel = typ, id, label
}

// auditDetail adds key to the request's audit detail. Never pass a
// password, key, token or other secret.
func auditDetail(r *http.Request, key string, value any) {
	rec := auditOf(r)
	if rec.detail == nil {
		rec.detail = map[string]any{}
	}
	rec.detail[key] = value
}

// auditWorkspace records the workspace the request concerns, so that
// workspace's admins see the entry and its events reach its channels.
func auditWorkspace(r *http.Request, ws string) { auditOf(r).workspace = ws }

// auditEvent records action for this request whatever its status.
func auditEvent(r *http.Request, action string) { auditOf(r).action = action }

// skipAudit leaves a successful request out of the log, for a write that
// changed nothing such as an import dry run.
func skipAudit(r *http.Request) { auditOf(r).skip = true }

// statusWriter remembers the status a handler answered with.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// serveAudited runs h for a route and then records it: its action from
// auditActions when it succeeded, access.denied when it answered 403, or the
// event a handler named. A request whose client went away, and so got no
// answer, is not recorded.
func (p *Panel) serveAudited(h http.Handler, w http.ResponseWriter, r *http.Request, pattern string, pr principal) {
	rec := &auditRecord{actor: pr.Admin, tokenID: pr.TokenID, tokenName: pr.TokenName, workspace: pr.home()}
	sw := &statusWriter{ResponseWriter: w}
	r = r.WithContext(context.WithValue(r.Context(), auditKey{}, rec))
	h.ServeHTTP(sw, r)
	rule, audited := auditActions[pattern]
	switch {
	case rec.action != "":
		p.writeAudit(r, rec, rec.action)
	case sw.status == http.StatusForbidden:
		auditDetail(r, "route", pattern)
		p.writeAudit(r, rec, actionAccessDenied)
	case audited && sw.status >= 200 && sw.status < 300 && !rec.skip:
		if rec.targetType == "" {
			rec.targetType = rule.target
		}
		if rec.targetID == "" && rule.idParam != "" {
			rec.targetID = r.PathValue(rule.idParam)
		}
		p.writeAudit(r, rec, rule.action)
	}
}

// auditDenied records a request apiHandler refused before any handler ran.
func (p *Panel) auditDenied(r *http.Request, pr principal, pattern string) {
	rec := &auditRecord{actor: pr.Admin, tokenID: pr.TokenID, tokenName: pr.TokenName,
		detail: map[string]any{"route": pattern}, workspace: pr.home()}
	p.writeAudit(r, rec, actionAccessDenied)
}

// writeAudit stores rec as action. A failure is logged: the change it
// describes has already happened, so the request still stands.
func (p *Panel) writeAudit(r *http.Request, rec *auditRecord, action string) {
	e := store.AuditEntry{
		At: p.now(), Actor: rec.actor, TokenID: rec.tokenID, TokenName: rec.tokenName, IP: clientIP(r),
		Action: action, TargetType: rec.targetType, TargetID: truncateRunes(rec.targetID, maxAuditLabel),
		TargetLabel: truncateRunes(rec.targetLabel, maxAuditLabel), Detail: encodeDetail(rec.detail),
		Workspace: rec.workspace,
	}
	// The request's context ends with the answer; the entry must not.
	if err := p.Store.AddAudit(context.WithoutCancel(r.Context()), e); err != nil {
		p.logger().Error("write audit entry", "action", action, "err", err)
		return
	}
	// The entry may stand for an event; deliver it now, not at the next tick.
	p.notifications().Wake()
}

// encodeDetail encodes d as JSON within maxAuditDetail.
func encodeDetail(d map[string]any) json.RawMessage {
	if len(d) == 0 {
		return json.RawMessage("{}")
	}
	b, err := json.Marshal(d)
	if err == nil && len(b) <= maxAuditDetail {
		return b
	}
	keys := slices.Sorted(maps.Keys(d))
	b, _ = json.Marshal(map[string]any{"truncated": true, "keys": keys})
	return b
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// auditActor sets who acted, for a request that names them itself, such as
// a sign-in.
func auditActor(r *http.Request, admin string) { auditOf(r).actor = admin }

// auditNodeJoined records a node redeeming its join command. Nodes call
// the sync API, which has no principal, so the panel is the actor.
func (p *Panel) auditNodeJoined(r *http.Request, node store.Node) {
	rec := &auditRecord{actor: store.SystemActor, targetType: "node", targetID: node.ID, targetLabel: node.Name}
	p.writeAudit(r, rec, "node.joined")
}
