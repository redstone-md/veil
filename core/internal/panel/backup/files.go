package backup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Scheduled snapshots are named after their UTC time, so their names sort
// by age and say when they were taken.
const (
	namePrefix = "veil-panel-"
	nameSuffix = ".tar.gz"
	nameTime   = "20060102T150405Z"
)

var namePattern = regexp.MustCompile(`^veil-panel-\d{8}T\d{6}Z\.tar\.gz$`)

// File is one snapshot in the backup directory.
type File struct {
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
}

// FileName is the name of a snapshot taken at t.
func FileName(t time.Time) string { return namePrefix + t.UTC().Format(nameTime) + nameSuffix }

// ValidName reports whether name is a snapshot's file name, and so safe to
// join to the backup directory.
func ValidName(name string) bool { return namePattern.MatchString(name) }

// List returns the snapshots in dir, newest first; none when dir does not
// exist. Other files are left out.
func List(dir string) ([]File, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("backup: list %s: %w", dir, err)
	}
	var out []File
	for _, e := range entries {
		if !e.Type().IsRegular() || !ValidName(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue // removed meanwhile
		}
		at, err := time.Parse(nameTime, strings.TrimSuffix(strings.TrimPrefix(e.Name(), namePrefix), nameSuffix))
		if err != nil {
			continue
		}
		out = append(out, File{Name: e.Name(), Size: info.Size(), CreatedAt: at})
	}
	slices.SortFunc(out, func(a, b File) int { return strings.Compare(b.Name, a.Name) })
	return out, nil
}

// Prune deletes all but the keep newest snapshots in dir and returns the
// names it deleted.
func Prune(dir string, keep int) ([]string, error) {
	files, err := List(dir)
	if err != nil || len(files) <= keep {
		return nil, err
	}
	var gone []string
	for _, f := range files[keep:] {
		if err := os.Remove(filepath.Join(dir, f.Name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return gone, fmt.Errorf("backup: prune: %w", err)
		}
		gone = append(gone, f.Name)
	}
	return gone, nil
}

// ErrLowSpace is returned by Create when the target directory lacks room
// for the snapshot and its temporary copy.
var ErrLowSpace = errors.New("backup: not enough free disk space")

// spareBytes is kept free beyond the snapshot's own needs, so a backup
// never fills the disk the panel writes to.
const spareBytes = 64 << 20

// checkSpace fails with ErrLowSpace when dir's file system has less than
// twice need plus spareBytes free: the temporary copy and the archive.
// Where free space cannot be read, it passes.
func checkSpace(dir string, need int64) error {
	free, ok := freeBytes(dir)
	if !ok {
		return nil
	}
	if want := 2*need + spareBytes; free < want {
		return fmt.Errorf("%w in %s: %d MiB free, %d MiB needed", ErrLowSpace, dir, free>>20, want>>20)
	}
	return nil
}
