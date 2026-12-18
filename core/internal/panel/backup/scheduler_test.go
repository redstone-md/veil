package backup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// Every failure of a scheduled check, not only of the snapshot itself,
// waits retryAfter before the next try, so Run announces it once per
// retry window instead of every minute.
func TestFailedChecksWaitTheRetryWindow(t *testing.T) {
	cases := map[string]func(t *testing.T, s *Scheduler){
		"settings unreadable": func(t *testing.T, s *Scheduler) { _ = s.Store.Close() },
		"directory unreadable": func(t *testing.T, s *Scheduler) {
			if err := os.WriteFile(s.Dir, nil, 0o600); err != nil { // a file where the directory goes
				t.Fatal(err)
			}
		},
	}
	for name, breakIt := range cases {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			live := openStore(t, filepath.Join(dir, "panel.db"))
			if err := live.SetBackupSettings(ctx, store.BackupSettings{Enabled: true, IntervalHours: 1, Keep: 2}); err != nil {
				t.Fatal(err)
			}
			now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
			s := &Scheduler{Store: live, Dir: filepath.Join(dir, "backups"), Now: func() time.Time { return now }}
			breakIt(t, s)

			if err := s.tick(ctx); err == nil {
				t.Fatal("first check succeeded")
			}
			if st := s.Status(); st.LastError == "" || !st.LastAttempt.Equal(now) {
				t.Fatalf("status after the failure = %+v", st)
			}
			now = now.Add(retryAfter - time.Minute)
			if err := s.tick(ctx); err != nil {
				t.Fatalf("check within the retry window = %v, want none", err)
			}
			now = now.Add(time.Minute)
			if err := s.tick(ctx); err == nil {
				t.Fatal("check after the retry window succeeded")
			}
		})
	}
}

// The backup list reads the status while a snapshot is being taken.
func TestStatusDoesNotWaitForASnapshot(t *testing.T) {
	s := &Scheduler{}
	s.mu.Lock() // as BackUp holds it for the whole snapshot
	defer s.mu.Unlock()
	done := make(chan Status)
	go func() { done <- s.Status() }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Status waited for the running snapshot")
	}
}
