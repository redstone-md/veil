package store

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/users"
)

// strategyUser creates a user over a 100-byte quota whose usage period
// started at start.
func strategyUser(t *testing.T, s *Store, name string, rs ResetStrategy, start time.Time) User {
	t.Helper()
	u, err := s.CreateUser(context.Background(), User{
		Name: name, PubkeyB64: "pk-" + name, PrivkeySealed: []byte("sealed"),
		Quota: ptr[int64](100), Used: 150, Status: users.StatusQuotaExceeded,
		ResetStrategy: rs, PeriodStart: start,
	})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func ptr[T any](v T) *T { return &v }

// Each strategy resets at its own boundary: the next UTC midnight, the next
// Monday, 30 days after the period began; never never does, and month waits
// for the panel-wide rollover. A reset lets the user back in at a new
// revision, and a second pass in the same instant changes nothing.
func TestMaintainResetsEachStrategyAtItsBoundary(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	// Wednesday 2026-12-16 10:00 UTC.
	start := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	if _, err := s.Maintain(ctx, start); err != nil { // records the month
		t.Fatal(err)
	}
	day := strategyUser(t, s, "day", ResetDay, start)
	week := strategyUser(t, s, "week", ResetWeek, start)
	rolling := strategyUser(t, s, "rolling", ResetRolling30, start)
	never := strategyUser(t, s, "never", ResetNever, start)
	month := strategyUser(t, s, "month", ResetMonth, start)

	check := func(at time.Time, wantReset ...string) {
		t.Helper()
		m, err := s.Maintain(ctx, at)
		if err != nil {
			t.Fatal(err)
		}
		for _, u := range []User{day, week, rolling, never, month} {
			got, err := s.GetUser(ctx, AllWorkspaces(), u.ID)
			if err != nil {
				t.Fatal(err)
			}
			want := slices.Contains(wantReset, u.Name)
			if reset := got.Used == 0; reset != want {
				t.Errorf("%s at %s: used = %d, want reset %v", u.Name, at, got.Used, want)
			}
			if want && (got.Status != users.StatusActive || !slices.Contains(m.Changed, u.ID)) {
				t.Errorf("%s at %s: status %s, changed %v; want active and changed", u.Name, at, got.Status, m.Changed)
			}
		}
		if again, err := s.Maintain(ctx, at); err != nil || len(again.Changed) != 0 {
			t.Errorf("second pass at %s changed %v, %v", at, again.Changed, err)
		}
	}
	setUsed := func() {
		t.Helper()
		if _, err := s.db.ExecContext(ctx, `UPDATE users SET used = 150`); err != nil {
			t.Fatal(err)
		}
	}

	check(time.Date(2026, 12, 16, 23, 59, 59, 0, time.UTC))
	check(time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC), "day")
	setUsed()
	check(time.Date(2026, 12, 20, 23, 59, 59, 0, time.UTC), "day") // Sunday: not a new week yet
	setUsed()
	check(time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC), "day", "week") // Monday
	setUsed()
	// The calendar month rolls the month user with everyone else's periods.
	check(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), "day", "week", "month")
	setUsed()
	check(start.Add(30*24*time.Hour-time.Second), "day", "week")
	setUsed()
	check(start.Add(30*24*time.Hour), "rolling")

	got, err := s.GetUser(ctx, AllWorkspaces(), rolling.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := start.Add(60 * 24 * time.Hour); got.PeriodEnd == nil || !got.PeriodEnd.Equal(want) {
		t.Errorf("rolling period ends %v, want %v", got.PeriodEnd, want)
	}
}
