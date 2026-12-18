package panel

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// Audit API limits: a page holds defaultAuditPage entries unless the client
// asks for up to store.MaxAuditPage, and an export at most maxAuditExport.
const (
	defaultAuditPage = 50
	maxAuditExport   = 100_000
)

type auditTargetView struct {
	Type  string `json:"type"`
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
}

type auditView struct {
	ID        int64            `json:"id"`
	At        int64            `json:"at"`
	Actor     string           `json:"actor"`
	Token     *tokenRef        `json:"token,omitempty"`
	IP        string           `json:"ip"`
	Action    string           `json:"action"`
	Target    *auditTargetView `json:"target,omitempty"`
	Detail    json.RawMessage  `json:"detail"`
	Workspace string           `json:"workspace,omitempty"` // absent for the panel itself
}

func toAuditView(e store.AuditEntry) auditView {
	v := auditView{ID: e.ID, At: e.At.Unix(), Actor: e.Actor, IP: e.IP, Action: e.Action, Detail: e.Detail, Workspace: e.Workspace}
	if e.TokenID != "" {
		v.Token = &tokenRef{e.TokenID, e.TokenName}
	}
	if e.TargetType != "" || e.TargetID != "" {
		v.Target = &auditTargetView{e.TargetType, e.TargetID, e.TargetLabel}
	}
	return v
}

// parseAuditFilter reads ?actor=&action=&target=&since=&until=&cursor=&limit=.
// Times are unix seconds; an action ending in ".*" matches its family. A
// bad value answers 400.
func parseAuditFilter(w http.ResponseWriter, q url.Values) (store.AuditFilter, bool) {
	f := store.AuditFilter{Actor: q.Get("actor"), Action: q.Get("action"), Target: q.Get("target"), Limit: defaultAuditPage}
	ints := map[string]*int64{}
	var since, until, cursor, limit int64
	ints["since"], ints["until"], ints["cursor"], ints["limit"] = &since, &until, &cursor, &limit
	for key, dst := range ints {
		raw := q.Get(key)
		if raw == "" {
			continue
		}
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, key+" must be a non-negative integer")
			return f, false
		}
		*dst = n
	}
	if since > 0 {
		t := time.Unix(since, 0)
		f.Since = &t
	}
	if until > 0 {
		t := time.Unix(until, 0)
		f.Until = &t
	}
	f.Before = cursor
	if limit > 0 {
		f.Limit = int(min(limit, store.MaxAuditPage))
	}
	return f, true
}

// handleListAudit answers one page of audit entries, newest first, and the
// cursor of the next page (null on the last).
func (p *Panel) handleListAudit(w http.ResponseWriter, r *http.Request) {
	f, ok := parseAuditFilter(w, r.URL.Query())
	if !ok {
		return
	}
	f.Scope = listScope(r, authz.AuditRead)
	entries, err := p.Store.ListAudit(r.Context(), f)
	if err != nil {
		p.fail(w, "list audit", err)
		return
	}
	out := struct {
		Items      []auditView `json:"items"`
		NextCursor *string     `json:"next_cursor"`
	}{Items: make([]auditView, 0, len(entries))}
	for _, e := range entries {
		out.Items = append(out.Items, toAuditView(e))
	}
	if len(entries) == f.Limit {
		next := strconv.FormatInt(entries[len(entries)-1].ID, 10)
		out.NextCursor = &next
	}
	writeJSON(w, http.StatusOK, out)
}

var auditCSVColumns = []string{
	"time", "actor", "token_id", "token_name", "ip", "action", "target_type", "target_id", "target_label", "detail", "workspace",
}

// handleExportAudit answers every entry the filters select, newest first,
// as a CSV or JSON file (?format=csv|json, JSON by default), up to
// maxAuditExport entries.
func (p *Panel) handleExportAudit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	format := q.Get("format")
	if format == "" {
		format = "json"
	}
	if format != "json" && format != "csv" {
		writeError(w, http.StatusBadRequest, "format must be csv or json")
		return
	}
	f, ok := parseAuditFilter(w, q)
	if !ok {
		return
	}
	f.Scope = listScope(r, authz.AuditRead)
	var all []store.AuditEntry
	for f.Limit = store.MaxAuditPage; len(all) < maxAuditExport; {
		page, err := p.Store.ListAudit(r.Context(), f)
		if err != nil {
			p.fail(w, "list audit", err)
			return
		}
		all = append(all, page...)
		if len(page) < f.Limit {
			break
		}
		f.Before = page[len(page)-1].ID
	}
	file := fmt.Sprintf("veil-audit-%s.%s", p.now().UTC().Format("20060102"), format)
	w.Header().Set("Content-Disposition", `attachment; filename="`+file+`"`)
	if format == "json" {
		out := make([]auditView, 0, len(all))
		for _, e := range all {
			out = append(out, toAuditView(e))
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	cw := csv.NewWriter(w)
	_ = cw.Write(auditCSVColumns)
	for _, e := range all {
		_ = cw.Write(auditCSVRecord(e))
	}
	if cw.Flush(); cw.Error() != nil {
		p.logger().Error("write audit csv", "err", cw.Error())
	}
}

// auditCSVRecord is e as a CSV row in auditCSVColumns order. Every text
// cell is escaped: a failed sign-in logs the name it was given before
// anyone is authenticated, so any of them may hold a formula.
func auditCSVRecord(e store.AuditEntry) []string {
	row := []string{
		e.Actor, e.TokenID, e.TokenName, e.IP, e.Action,
		e.TargetType, e.TargetID, e.TargetLabel, string(e.Detail), e.Workspace,
	}
	for i := range row {
		row[i] = escapeCell(row[i])
	}
	return append([]string{e.At.UTC().Format(time.RFC3339)}, row...)
}
