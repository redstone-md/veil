package panel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/users"
)

const (
	maxImportBody = 8 << 20
	maxImportRows = 10000
)

// Error codes of an import row.
const (
	errNameRequired  = "name_required"
	errDuplicateName = "duplicate_name"
	errBadExpiry     = "bad_expires_at"
	errBadCell       = "bad_cell"
)

// handleExportUsers answers every user as a CSV or JSON file
// (?format=csv|json, JSON by default), without private keys.
func (p *Panel) handleExportUsers(w http.ResponseWriter, r *http.Request) {
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "json"
	}
	if format != "json" && format != "csv" {
		writeError(w, http.StatusBadRequest, "format must be csv or json")
		return
	}
	ctx := r.Context()
	list, err := p.Store.ListUsers(ctx, listScope(r, authz.UsersRead))
	if err != nil {
		p.fail(w, "list users", err)
		return
	}
	names, err := p.groupNames(ctx)
	if err != nil {
		p.fail(w, "list groups", err)
		return
	}
	rows := make([]userRow, 0, len(list))
	for _, u := range list {
		rows = append(rows, exportRow(u, names))
	}
	file := fmt.Sprintf("veil-users-%s.%s", p.now().UTC().Format("20060102"), format)
	w.Header().Set("Content-Disposition", `attachment; filename="`+file+`"`)
	if format == "json" {
		writeJSON(w, http.StatusOK, rows)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	if err := writeCSV(w, rows); err != nil {
		p.logger().Error("write users csv", "err", err)
	}
}

// groupNames maps the IDs of every group to their names.
func (p *Panel) groupNames(ctx context.Context) (map[string]string, error) {
	return p.groupNamesIn(ctx, store.AllWorkspaces())
}

// groupNamesIn maps the IDs of the groups of the workspaces in sc to their
// names.
func (p *Panel) groupNamesIn(ctx context.Context, sc store.Scope) (map[string]string, error) {
	groups, err := p.Store.ListGroups(ctx, sc)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(groups))
	for _, g := range groups {
		out[g.ID] = g.Name
	}
	return out, nil
}

// importResult is one row's outcome; Row counts data rows from 1.
type importResult struct {
	Row   int    `json:"row"`
	Name  string `json:"name"`
	ID    string `json:"id,omitempty"`
	Error string `json:"error,omitempty"`
}

// importRequest is the body of POST /api/users/import: the file, as text,
// in format "csv" or "json".
type importRequest struct {
	Format    string `json:"format"`
	Data      string `json:"data"`
	DryRun    bool   `json:"dry_run"`
	Workspace string `json:"workspace"`
}

// importReport is the answer of an import: each row's outcome, and how many
// users were created.
type importReport struct {
	DryRun  bool           `json:"dry_run"`
	Created int            `json:"created"`
	Rows    []importResult `json:"rows" nullable:"false"`
}

// handleImportUsers creates a user, with a fresh key pair, for each row of a
// CSV or JSON file in the body ({"format", "data", "dry_run", "workspace"})
// in that workspace, whose groups the rows name. Each row stands alone: a
// bad row, or one past the workspace's quota, is reported and the others
// are still created. A dry run checks every row and creates nothing.
func (p *Panel) handleImportUsers(w http.ResponseWriter, r *http.Request) {
	var req importRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxImportBody)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "request body is not valid JSON")
		return
	}
	rows, err := parseRows(req.Format, req.Data)
	switch {
	case errors.Is(err, errBadFile):
		writeError(w, http.StatusBadRequest, err.Error())
		return
	case len(rows) > maxImportRows:
		writeError(w, http.StatusBadRequest, fmt.Sprintf("at most %d users per import", maxImportRows))
		return
	}
	ws, ok := p.newObjectWorkspace(w, r, req.Workspace, authz.UsersWrite)
	if !ok {
		return
	}
	ctx := r.Context()
	ids, err := p.groupIDsByName(ctx, ws)
	if err != nil {
		p.fail(w, "list groups", err)
		return
	}
	// Only names the caller can see are checked up front, so a dry run tells
	// no more about other workspaces than creating the user would.
	taken, err := p.userNames(ctx, listScope(r, authz.UsersRead))
	if err != nil {
		p.fail(w, "list users", err)
		return
	}
	out := importReport{DryRun: req.DryRun, Rows: make([]importResult, 0, len(rows))}
	for i, row := range rows {
		res := importResult{Row: i + 1, Name: row.Name}
		f, code := row.fields(ids)
		switch {
		case code != "":
			res.Error = code
		case taken[row.Name]:
			res.Error = errDuplicateName
		case !req.DryRun:
			res.ID, res.Error = p.importUser(ctx, ws, row, f)
		}
		if res.Error == "" {
			taken[row.Name] = true
			if !req.DryRun {
				out.Created++
			}
		}
		out.Rows = append(out.Rows, res)
	}
	if req.DryRun {
		skipAudit(r)
	}
	auditDetail(r, "format", req.Format)
	auditDetail(r, "created", out.Created)
	auditDetail(r, "failed", len(out.Rows)-out.Created)
	writeJSON(w, http.StatusOK, out)
}

// importUser creates one checked row's user and returns its ID, or an error
// code when the store refuses it.
func (p *Panel) importUser(ctx context.Context, ws string, row userRow, f userFields) (id, code string) {
	var status users.Status
	if row.Status == string(users.StatusRevoked) {
		status = users.StatusRevoked
	}
	u, err := p.createUser(ctx, row.Name, ws, f, status)
	if err == nil {
		return u.ID, ""
	}
	if r, ok := refusalOf(err, refusal{err: store.ErrDuplicateName, code: errDuplicateName}); ok {
		return "", r.code
	}
	p.logger().Error("import user", "err", err)
	return "", errInternal
}

// fields checks a row and turns it into user settings, mapping group names
// to IDs; it returns an error code for a bad row.
func (row userRow) fields(groupIDs map[string]string) (userFields, string) {
	f := userFields{QuotaBytes: row.QuotaBytes, DeviceLimit: row.DeviceLimit, OnHoldDays: row.OnHoldDays, Tags: row.Tags}
	switch {
	case row.Name == "":
		return f, errNameRequired
	case row.badCell != "":
		return f, errBadCell
	}
	if row.Note != "" {
		f.Note = &row.Note
	}
	if row.ResetStrategy != "" {
		rs := store.ResetStrategy(row.ResetStrategy)
		f.ResetStrategy = &rs
	}
	if row.ExpiresAt != "" {
		t, err := time.Parse(time.RFC3339, row.ExpiresAt)
		if err != nil {
			return f, errBadExpiry
		}
		unix := t.Unix()
		f.ExpiresAt = &unix
	}
	for _, name := range row.Groups {
		id, ok := groupIDs[name]
		if !ok {
			return f, errUnknownGroup
		}
		f.Groups = append(f.Groups, id)
	}
	return f, f.validate()
}

// groupIDsByName maps the names of workspace ws's groups to their IDs.
func (p *Panel) groupIDsByName(ctx context.Context, ws string) (map[string]string, error) {
	names, err := p.groupNamesIn(ctx, store.InWorkspaces(ws))
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(names))
	for id, name := range names {
		out[name] = id
	}
	return out, nil
}

// userNames is the set of names in use within sc. Names are unique across
// the panel, since nodes and links know users by name too; the store
// refuses a name taken outside sc when the user is created.
func (p *Panel) userNames(ctx context.Context, sc store.Scope) (map[string]bool, error) {
	list, err := p.Store.ListUsers(ctx, sc)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(list))
	for _, u := range list {
		out[u.Name] = true
	}
	return out, nil
}
