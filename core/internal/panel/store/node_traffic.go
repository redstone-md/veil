package store

import (
	"context"
	"fmt"
	"math"
	"time"
)

// CapPeriodStart returns the start, at 00:00 UTC on resetDay, of the
// node cap period that holds now. resetDay 1 makes it the calendar month.
func CapPeriodStart(resetDay int, now time.Time) time.Time {
	now = now.UTC()
	start := time.Date(now.Year(), now.Month(), resetDay, 0, 0, 0, 0, time.UTC)
	if now.Before(start) {
		start = start.AddDate(0, -1, 0) // resetDay <= 28, so no day overflow
	}
	return start
}

// NextRenewal returns the next date, at or after now's UTC day, that falls
// on day of the month, and how many days away it is (0 for today).
func NextRenewal(day int, now time.Time) (time.Time, int) {
	now = now.UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	next := time.Date(now.Year(), now.Month(), day, 0, 0, 0, 0, time.UTC)
	if next.Before(today) {
		next = next.AddDate(0, 1, 0)
	}
	return next, int(next.Sub(today).Hours()) / 24
}

// CapUsedAt returns the node's raw bytes in the cap period holding now.
// A count from an earlier period, left while the node did not poll, is 0.
func (n Node) CapUsedAt(now time.Time) int64 {
	if n.CapPeriod != CapPeriodStart(n.Details.TrafficResetDay, now).Unix() {
		return 0
	}
	return n.CapUsed
}

// CapReached reports whether the node has a traffic cap and has moved at
// least that much in the current cap period.
func (n Node) CapReached(now time.Time) bool {
	c := n.Details.TrafficCapBytes
	return c != nil && n.CapUsedAt(now) >= *c
}

// CapPercent returns the share of the cap used in the current period, in
// whole percent, and false for a node without a cap.
func (n Node) CapPercent(now time.Time) (int, bool) {
	c := n.Details.TrafficCapBytes
	if c == nil || *c <= 0 {
		return 0, false
	}
	return int(float64(n.CapUsedAt(now)) / float64(*c) * 100), true
}

// nodeCap is a node's cap counter as stored.
type nodeCap struct {
	resetDay   int
	used       int64
	period     int64
	multiplier float64
}

// advance adds total raw bytes to the counter. When now has left the
// stored period, or none was stored yet, the new period's bytes are
// counted from the node's usage history instead, which already holds this
// batch.
func (c *nodeCap) advance(ctx context.Context, tx *sqlTx, nodeID string, total int64, now time.Time) error {
	start := CapPeriodStart(c.resetDay, now).Unix()
	if c.period == start {
		c.used = satAdd(c.used, total)
		return nil
	}
	used, err := nodeBytesSince(ctx, tx, nodeID, start)
	if err != nil {
		return err
	}
	c.used, c.period = used, start
	return nil
}

// nodeBytesSince sums a node's usage history from since, a day boundary.
func nodeBytesSince(ctx context.Context, tx *sqlTx, nodeID string, since int64) (int64, error) {
	wm, err := rolledDay(ctx, tx)
	if err != nil {
		return 0, err
	}
	var n int64
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(bytes), 0) FROM (`+bucketSource(day)+`) b WHERE scope = 'n' AND id = ?`,
		since, wm, max(since, wm), nodeID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("panel store: node bytes since: %w", err)
	}
	return n, nil
}

// charged returns the bytes n counts as toward a user's quota through a
// node with multiplier m, rounded and capped at math.MaxInt64.
func charged(n int64, m float64) int64 {
	if m == 1 {
		return n
	}
	v := math.Round(float64(n) * m)
	if v >= math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(v)
}
