package panel

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// userRow is one user in an export or import file. Groups are by name, so a
// file moves between panels; times are RFC 3339. Private keys never leave the
// panel: an imported user gets a fresh key pair. On import, id, status (bar
// "revoked"), used_bytes and created_at are ignored.
type userRow struct {
	ID            string   `json:"id,omitempty"`
	Name          string   `json:"name"`
	Status        string   `json:"status,omitempty"`
	QuotaBytes    *int64   `json:"quota_bytes"`
	UsedBytes     int64    `json:"used_bytes"`
	ExpiresAt     string   `json:"expires_at"` // "" = never
	Groups        []string `json:"groups"`
	Tags          []string `json:"tags"`
	Note          string   `json:"note"`
	DeviceLimit   *int     `json:"device_limit"` // null = the panel default
	ResetStrategy string   `json:"reset_strategy"`
	OnHoldDays    *int     `json:"on_hold_days"`
	CreatedAt     string   `json:"created_at,omitempty"`

	badCell string // a CSV column that did not parse
}

// csvColumns is the CSV header, in the order export writes it. Import finds
// columns by name and ignores unknown ones.
var csvColumns = []string{
	"id", "name", "status", "quota_bytes", "used_bytes", "expires_at", "groups",
	"tags", "note", "device_limit", "reset_strategy", "on_hold_days", "created_at",
}

// csvListSep joins a list (groups, tags) in one CSV cell. A list with an
// item holding the separator is written as a JSON array instead, which import
// recognises by its leading "[".
const csvListSep = ";"

func joinList(items []string) string {
	for _, it := range items {
		if strings.Contains(it, csvListSep) || strings.HasPrefix(it, "[") {
			b, _ := json.Marshal(items) // a []string always encodes
			return string(b)
		}
	}
	return strings.Join(items, csvListSep)
}

func formatTime(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func optInt[T int | int64](v *T) string {
	if v == nil {
		return ""
	}
	return strconv.FormatInt(int64(*v), 10)
}

// formulaStart lists the characters a spreadsheet reads as the start of a
// formula. A text cell starting with one, or with the quote itself, is
// written behind a "'" so opening an export (users or audit log) never
// runs what someone typed; user import takes that quote off again.
const formulaStart = "=+-@\t\r'"

func escapeCell(s string) string {
	if s != "" && strings.ContainsRune(formulaStart, rune(s[0])) {
		return "'" + s
	}
	return s
}

func unescapeCell(s string) string {
	if len(s) > 1 && s[0] == '\'' && strings.ContainsRune(formulaStart, rune(s[1])) {
		return s[1:]
	}
	return s
}

func (r userRow) csvRecord() []string {
	return []string{
		r.ID, escapeCell(r.Name), r.Status, optInt(r.QuotaBytes), strconv.FormatInt(r.UsedBytes, 10), r.ExpiresAt,
		escapeCell(joinList(r.Groups)), escapeCell(joinList(r.Tags)), escapeCell(r.Note),
		optInt(r.DeviceLimit), r.ResetStrategy, optInt(r.OnHoldDays), r.CreatedAt,
	}
}

func writeCSV(w io.Writer, rows []userRow) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(csvColumns); err != nil {
		return err
	}
	for _, r := range rows {
		if err := cw.Write(r.csvRecord()); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// errBadFile is a file that cannot be read as rows at all.
var errBadFile = errors.New("bad import file")

// parseRows reads an import file: a JSON array of rows, or CSV with a header
// line naming the columns.
func parseRows(format, data string) ([]userRow, error) {
	switch format {
	case "json":
		var rows []userRow
		if err := json.Unmarshal([]byte(data), &rows); err != nil {
			return nil, fmt.Errorf("%w: %v", errBadFile, err)
		}
		return rows, nil
	case "csv":
		return parseCSV(data)
	default:
		return nil, fmt.Errorf("%w: format must be csv or json", errBadFile)
	}
}

func parseCSV(data string) ([]userRow, error) {
	cr := csv.NewReader(bytes.NewReader(bytes.TrimPrefix([]byte(data), []byte("\ufeff"))))
	cr.FieldsPerRecord = -1
	recs, err := cr.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errBadFile, err)
	}
	if len(recs) == 0 {
		return nil, nil
	}
	col := map[string]int{}
	for i, h := range recs[0] {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	if _, ok := col["name"]; !ok {
		return nil, fmt.Errorf("%w: the header has no name column", errBadFile)
	}
	rows := make([]userRow, 0, len(recs)-1)
	for _, rec := range recs[1:] {
		cell := func(name string) string {
			if i, ok := col[name]; ok && i < len(rec) {
				return unescapeCell(strings.TrimSpace(rec[i]))
			}
			return ""
		}
		r := userRow{
			Name: cell("name"), Status: cell("status"), ExpiresAt: cell("expires_at"),
			Note: cell("note"), ResetStrategy: cell("reset_strategy"),
		}
		var bad []string
		r.Groups = splitList(cell("groups"), "groups", &bad)
		r.Tags = splitList(cell("tags"), "tags", &bad)
		r.QuotaBytes = parseOpt[int64](cell("quota_bytes"), "quota_bytes", &bad)
		r.DeviceLimit = parseOpt[int](cell("device_limit"), "device_limit", &bad)
		r.OnHoldDays = parseOpt[int](cell("on_hold_days"), "on_hold_days", &bad)
		if len(bad) > 0 {
			r.badCell = bad[0]
		}
		rows = append(rows, r)
	}
	return rows, nil
}

// splitList reads a list cell written by joinList; a malformed JSON array is
// noted in bad.
func splitList(s, name string, bad *[]string) []string {
	if s == "" {
		return nil
	}
	if strings.HasPrefix(s, "[") {
		var items []string
		if err := json.Unmarshal([]byte(s), &items); err != nil {
			*bad = append(*bad, name)
		}
		return items
	}
	return strings.Split(s, csvListSep)
}

// parseOpt parses an optional integer cell; an unparsable one is noted in bad.
func parseOpt[T int | int64](s, name string, bad *[]string) *T {
	if s == "" {
		return nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		*bad = append(*bad, name)
		return nil
	}
	v := T(n)
	return &v
}

// exportRow turns a stored user into a file row, naming its groups.
func exportRow(u store.User, groupNames map[string]string) userRow {
	r := userRow{
		ID: u.ID, Name: u.Name, Status: string(u.Status), QuotaBytes: u.Quota, UsedBytes: u.Used,
		ExpiresAt: formatTime(u.ExpiresAt), Groups: []string{}, Tags: u.Tags, Note: u.Note,
		DeviceLimit: u.DeviceLimit, ResetStrategy: string(u.ResetStrategy), OnHoldDays: u.OnHoldDays,
		CreatedAt: formatTime(&u.CreatedAt),
	}
	if r.Tags == nil {
		r.Tags = []string{}
	}
	for _, id := range u.Groups {
		r.Groups = append(r.Groups, groupNames[id])
	}
	return r
}
