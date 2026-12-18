package store

import (
	"slices"
	"strings"
)

// Scope is the set of workspaces a query may see: every workspace
// (AllWorkspaces), or the ones InWorkspaces lists. The zero Scope sees
// none, so a query given no scope returns nothing rather than everything.
type Scope struct {
	all bool
	ids []string
}

// AllWorkspaces is the scope of the panel itself and of panel-wide admins.
func AllWorkspaces() Scope { return Scope{all: true} }

// InWorkspaces is the scope of the given workspaces.
func InWorkspaces(ids ...string) Scope {
	return Scope{ids: slices.Compact(slices.Sorted(slices.Values(ids)))}
}

// All reports whether s sees every workspace, including panel-level rows
// that belong to none (audit entries of panel settings, panel channels).
func (s Scope) All() bool { return s.all }

// IDs lists the workspaces of a scope that is not All, sorted.
func (s Scope) IDs() []string { return slices.Clone(s.ids) }

// Contains reports whether s sees workspace id. Only All sees "", the
// panel itself.
func (s Scope) Contains(id string) bool { return s.all || (id != "" && slices.Contains(s.ids, id)) }

// Empty reports whether s sees nothing.
func (s Scope) Empty() bool { return !s.all && len(s.ids) == 0 }

// Narrow returns the part of s that is workspace id: that workspace alone
// when s contains it, else the empty scope.
func (s Scope) Narrow(id string) Scope {
	if s.Contains(id) {
		return InWorkspaces(id)
	}
	return Scope{}
}

// where returns a condition that holds for the rows whose column col is a
// workspace of s, and its arguments. All matches every row, NULL included.
func (s Scope) where(col string) (string, []any) {
	switch {
	case s.all:
		return `1 = 1`, nil
	case len(s.ids) == 0:
		return `1 = 0`, nil
	}
	args := make([]any, len(s.ids))
	for i, id := range s.ids {
		args[i] = id
	}
	return col + ` IN (` + strings.TrimSuffix(strings.Repeat(`?, `, len(s.ids)), `, `) + `)`, args
}
