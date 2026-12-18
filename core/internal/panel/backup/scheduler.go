package backup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// Scheduler timing: how often Run checks whether a snapshot is due, and how
// long it waits after a failed one before trying again.
var (
	checkEvery = time.Minute
	retryAfter = time.Hour
)

// ErrUnavailable: the scheduler has no directory to write snapshots to.
var ErrUnavailable = errors.New("backup: no directory for the panel's snapshots")

// Status is the outcome of the scheduler's latest attempt.
type Status struct {
	LastAttempt time.Time
	LastError   string
}

// Scheduler takes the panel's snapshots into Dir on the schedule stored in
// the database (store.BackupSettings) and keeps the newest of them. A
// SQLite or PostgreSQL panel alike gets a SQLite snapshot (see Create). It
// takes no key: snapshots never hold the sealing key. Failed is called
// after each failed scheduled attempt (see tick), to notify. Only the
// leading replica runs it, but each replica lists, serves and takes the
// snapshots in its own Dir.
type Scheduler struct {
	Store  *store.Store
	Dir    string
	Now    func() time.Time
	Logger *slog.Logger
	Failed func(ctx context.Context, err error)

	mu       sync.Mutex // one snapshot at a time
	statusMu sync.Mutex // guards status, so reading it never waits for a snapshot
	status   Status
}

// Available reports whether the scheduler can take snapshots: it has a
// directory for them.
func (s *Scheduler) Available() bool { return s.Dir != "" }

// Status returns the outcome of the latest scheduled or manual attempt.
func (s *Scheduler) Status() Status {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	return s.status
}

// record sets the status to the outcome of an attempt at at. An attempt
// cut short by ctx, as on shutdown or a lost leadership, is not recorded:
// it is no failure to wait out.
func (s *Scheduler) record(ctx context.Context, at time.Time, err error) {
	if err != nil && ctx.Err() != nil {
		return
	}
	st := Status{LastAttempt: at}
	if err != nil {
		st.LastError = err.Error()
	}
	s.statusMu.Lock()
	s.status = st
	s.statusMu.Unlock()
}

// Run takes due snapshots until ctx is done. Without a directory it logs
// that scheduled snapshots are off and returns.
func (s *Scheduler) Run(ctx context.Context) {
	if !s.Available() {
		s.logger().Info("scheduled panel backups are off: no backup directory")
		return
	}
	ticker := time.NewTicker(checkEvery)
	defer ticker.Stop()
	for {
		if err := s.tick(ctx); err != nil && ctx.Err() == nil {
			s.logger().Error("panel backup failed", "dir", s.Dir, "err", err)
			if s.Failed != nil {
				s.Failed(ctx, err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// tick takes a snapshot when one is due: scheduled snapshots are on and
// the newest is at least the interval old. After a failure, of the
// snapshot or of reading the schedule, it does nothing until retryAfter
// has passed, so Run announces each failure once per retry window.
func (s *Scheduler) tick(ctx context.Context) error {
	now := s.now()
	if st := s.Status(); st.LastError != "" && now.Sub(st.LastAttempt) < retryAfter {
		return nil
	}
	due, err := s.due(ctx, now)
	if err != nil {
		s.record(ctx, now, err)
		return err
	}
	if !due {
		return nil
	}
	_, err = s.BackUp(ctx)
	return err
}

// due reports whether a scheduled snapshot is due at now.
func (s *Scheduler) due(ctx context.Context, now time.Time) (bool, error) {
	set, err := s.Store.GetBackupSettings(ctx)
	if err != nil || !set.Enabled {
		return false, err
	}
	files, err := List(s.Dir)
	if err != nil {
		return false, err
	}
	return len(files) == 0 || now.Sub(files[0].CreatedAt) >= time.Duration(set.IntervalHours)*time.Hour, nil
}

// BackUp takes a snapshot now and then deletes the ones past the number
// kept.
func (s *Scheduler) BackUp(ctx context.Context) (File, error) {
	if !s.Available() {
		return File{}, ErrUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	f, err := s.backUp(ctx, now)
	s.record(ctx, now, err)
	return f, err
}

func (s *Scheduler) backUp(ctx context.Context, now time.Time) (File, error) {
	set, err := s.Store.GetBackupSettings(ctx)
	if err != nil {
		return File{}, err
	}
	name := FileName(now)
	if _, err := Create(ctx, s.Store, filepath.Join(s.Dir, name), Options{Now: now}); err != nil {
		return File{}, err
	}
	info, err := os.Stat(filepath.Join(s.Dir, name))
	if err != nil {
		return File{}, fmt.Errorf("backup: %w", err)
	}
	gone, err := Prune(s.Dir, set.Keep)
	if err != nil {
		return File{}, err
	}
	s.logger().Info("panel backup written", "file", name, "bytes", info.Size(), "pruned", len(gone))
	return File{Name: name, Size: info.Size(), CreatedAt: now.UTC().Truncate(time.Second)}, nil
}

// List returns the snapshots in Dir, newest first.
func (s *Scheduler) List() ([]File, error) { return List(s.Dir) }

// Open opens the snapshot called name for reading; fs.ErrNotExist for a
// name that is not a snapshot's or not there.
func (s *Scheduler) Open(name string) (*os.File, error) {
	if !ValidName(name) {
		return nil, fs.ErrNotExist
	}
	return os.Open(filepath.Join(s.Dir, name))
}

// Delete removes the snapshot called name; fs.ErrNotExist when there is
// none.
func (s *Scheduler) Delete(name string) error {
	if !ValidName(name) {
		return fs.ErrNotExist
	}
	return os.Remove(filepath.Join(s.Dir, name))
}

func (s *Scheduler) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Scheduler) logger() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}
