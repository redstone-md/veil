package nodectl

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/redstone-md/veil/core/internal/panelsync"
)

// state is what a node keeps across restarts: the node it was kept for
// (Controller.Joined), the profile the panel last assigned, the revision
// that failed to apply, whether it drains, and the command results the
// panel has not acknowledged yet. A restart command's result is written
// here before the process restarts, so the panel learns of it from the
// restarted node.
type state struct {
	Node    string                    `json:"node,omitempty"`
	Profile *panelsync.Profile        `json:"profile,omitempty"`
	Failed  *panelsync.ProfileStatus  `json:"failed,omitempty"`
	Drained bool                      `json:"drained,omitempty"`
	Results []panelsync.CommandResult `json:"results,omitempty"`
}

func loadState(path string) (state, error) {
	var st state
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, fmt.Errorf("node state: %w", err)
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return st, fmt.Errorf("node state %s: %w", path, err)
	}
	return st, nil
}

// save writes st owner-only through a temporary file and a rename, so a
// crash leaves the old state or the new one.
func (st state) save(path string) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".node-state-*")
	if err != nil {
		return fmt.Errorf("node state: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("node state: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("node state: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("node state: %w", err)
	}
	return nil
}

// sameProfile reports whether a and b name the same profile revision, or
// are both none.
func sameProfile(a *panelsync.Profile, id string, rev int64) bool {
	if a == nil {
		return id == "" && rev == 0
	}
	return a.ID == id && a.Revision == rev
}
