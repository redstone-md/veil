package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/redstone-md/veil/core/internal/users"
)

// Limits on the operator's own data about a user.
const (
	MaxNoteLen    = 2000 // characters
	MaxTagLen     = 32   // characters
	MaxTags       = 10
	MaxOnHoldDays = 3650
)

// Errors returned for invalid user metadata.
var (
	ErrBadNote     = errors.New("panel store: note is too long")
	ErrBadTags     = errors.New("panel store: invalid tags")
	ErrBadStrategy = errors.New("panel store: unknown traffic reset strategy")
	ErrBadHold     = errors.New("panel store: invalid on-hold days")
)

// StatusOnHold is a panel-only status: the user's expiry clock has not
// started and starts at their first connection. Nodes are sent such a user as
// active (see the sync handler), so the first connection can happen and older
// nodes, which reject unknown statuses, keep working.
const StatusOnHold users.Status = "on_hold"

// ResetStrategy says when a user's Used goes back to zero.
type ResetStrategy string

// Reset strategies. Month is the panel-wide calendar month reset Maintain has
// always done; the others keep a per-user period in PeriodStart/PeriodEnd.
const (
	ResetMonth     ResetStrategy = "month"      // 1st of each month, 00:00 UTC
	ResetDay       ResetStrategy = "day"        // every day, 00:00 UTC
	ResetWeek      ResetStrategy = "week"       // every Monday, 00:00 UTC
	ResetRolling30 ResetStrategy = "rolling_30" // 30 days after the period started
	ResetNever     ResetStrategy = "never"      // a lifetime quota
)

const rollingPeriod = 30 * 24 * time.Hour

// Valid reports whether r is a known strategy.
func (r ResetStrategy) Valid() bool {
	switch r {
	case ResetMonth, ResetDay, ResetWeek, ResetRolling30, ResetNever:
		return true
	}
	return false
}

// period returns the period of r current at now. A rolling period counts in
// whole 30-day steps from anchor, the start of the user's last period. End is
// nil when the user has no reset of their own: month users reset with the
// panel-wide rollover and never users not at all.
func (r ResetStrategy) period(anchor, now time.Time) (start time.Time, end *time.Time) {
	now = now.UTC()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	switch r {
	case ResetDay:
		start = day
		e := start.AddDate(0, 0, 1)
		return start, &e
	case ResetWeek:
		// time.Weekday counts from Sunday; weeks here start on Monday.
		start = day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
		e := start.AddDate(0, 0, 7)
		return start, &e
	case ResetRolling30:
		start = anchor
		if steps := now.Sub(anchor) / rollingPeriod; steps > 0 {
			start = anchor.Add(steps * rollingPeriod)
		}
		e := start.Add(rollingPeriod)
		return start, &e
	default:
		return now, nil
	}
}

// NextReset returns when u's Used next goes back to zero, or nil for a
// lifetime quota.
func NextReset(u User, now time.Time) *time.Time {
	switch u.ResetStrategy {
	case ResetNever:
		return nil
	case ResetMonth, "":
		now = now.UTC()
		t := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1, 0)
		return &t
	default:
		return u.PeriodEnd
	}
}

// NormalizeTags trims each tag, drops duplicates (ignoring case) and checks
// the limits: 1 to MaxTagLen characters each, at most MaxTags.
func NormalizeTags(tags []string) ([]string, error) {
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		t = strings.TrimSpace(t)
		n := utf8.RuneCountInString(t)
		if n == 0 || n > MaxTagLen {
			return nil, fmt.Errorf("%w: each tag is 1 to %d characters", ErrBadTags, MaxTagLen)
		}
		if !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, t) }) {
			out = append(out, t)
		}
	}
	if len(out) > MaxTags {
		return nil, fmt.Errorf("%w: at most %d tags", ErrBadTags, MaxTags)
	}
	return out, nil
}

// CheckMeta validates and normalizes the operator's data on u: note, tags,
// reset strategy and on-hold days. An on-hold user has no expiry yet.
func CheckMeta(u *User) error {
	if utf8.RuneCountInString(u.Note) > MaxNoteLen {
		return ErrBadNote
	}
	tags, err := NormalizeTags(u.Tags)
	if err != nil {
		return err
	}
	u.Tags = tags
	if !u.ResetStrategy.Valid() {
		return ErrBadStrategy
	}
	if u.OnHoldDays != nil {
		if *u.OnHoldDays < 1 || *u.OnHoldDays > MaxOnHoldDays {
			return ErrBadHold
		}
		u.ExpiresAt = nil
	}
	return checkLimit(u.DeviceLimit)
}

func encodeTags(tags []string) string {
	if len(tags) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(tags) // a []string always encodes
	return string(b)
}

func decodeTags(s string) ([]string, error) {
	var tags []string
	if err := json.Unmarshal([]byte(s), &tags); err != nil {
		return nil, fmt.Errorf("panel store: decode tags: %w", err)
	}
	return tags, nil
}
