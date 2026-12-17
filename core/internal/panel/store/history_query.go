package store

import (
	"context"
	"fmt"
	"time"
)

// UsageScope is what a usage series counts: the whole fleet, one node or one
// user.
type UsageScope string

// The usage scopes.
const (
	UsageFleet UsageScope = "fleet"
	UsageNode  UsageScope = "node"
	UsageUser  UsageScope = "user"
)

// Valid reports whether s is a known scope.
func (s UsageScope) Valid() bool { return s == UsageFleet || s == UsageNode || s == UsageUser }

// UsageBucket is the bytes counted in one bucket, which starts at T (unix
// seconds, UTC).
type UsageBucket struct {
	T     int64 `json:"t"`
	Bytes int64 `json:"bytes"`
}

// RateSample is one stored throughput sample.
type RateSample struct {
	T   int64   `json:"t"`
	Bps float64 `json:"bps"`
}

// UserUsage is one user's bytes over a range.
type UserUsage struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

// bucketSource is the union of usage rows a query reads at a step: hourly
// buckets alone at an hourly step; at a daily step, the rolled-up days and,
// for the days not rolled up yet, the hourly buckets summed by day. Its
// columns are scope, id, t and bytes; it takes the arguments bucketArgs
// returns.
func bucketSource(step time.Duration) string {
	if step < day {
		return `SELECT scope, id, hour AS t, bytes FROM usage_hourly WHERE hour >= ?`
	}
	return `SELECT scope, id, day AS t, bytes FROM usage_daily WHERE day >= ? AND day < ?
UNION ALL
SELECT scope, id, hour - hour % 86400 AS t, bytes FROM usage_hourly WHERE hour >= ?`
}

func (s *Store) bucketArgs(ctx context.Context, step time.Duration, since int64) ([]any, error) {
	if step < day {
		return []any{since}, nil
	}
	wm, err := rolledDay(ctx, s.db)
	if err != nil {
		return nil, err
	}
	return []any{since, wm, max(since, wm)}, nil
}

// UsageSeries returns the bytes of scope (and id, for a node or a user) in
// buckets of step (an hour or a day) from since until now. since is aligned
// down to the step; every bucket is listed, empty ones with 0 bytes.
func (s *Store) UsageSeries(ctx context.Context, scope UsageScope, id string, since, now time.Time, step time.Duration) ([]UsageBucket, error) {
	return s.usageSeries(ctx, since, now, step, func(args []any) (string, []any) { return scopeFilter(scope, id, args) })
}

// WorkspaceUsageSeries is UsageSeries for the bytes of the workspaces in
// sc together: what their users moved, including users since removed.
func (s *Store) WorkspaceUsageSeries(ctx context.Context, sc Scope, since, now time.Time, step time.Duration) ([]UsageBucket, error) {
	return s.usageSeries(ctx, since, now, step, func(args []any) (string, []any) {
		where, ids := sc.where("id")
		return `scope = 'w' AND ` + where, append(args, ids...)
	})
}

// usageSeries runs a series query; filter appends its WHERE clause over
// bucketSource's rows and its arguments.
func (s *Store) usageSeries(ctx context.Context, since, now time.Time, step time.Duration,
	filter func(args []any) (string, []any)) ([]UsageBucket, error) {
	secs := int64(step / time.Second)
	from := since.Unix() - since.Unix()%secs
	args, err := s.bucketArgs(ctx, step, from)
	if err != nil {
		return nil, err
	}
	where, args := filter(args)
	rows, err := s.db.QueryContext(ctx, `SELECT t - t % ?, SUM(bytes) FROM (`+bucketSource(step)+`) b WHERE `+where+
		` GROUP BY 1`, append([]any{secs}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("panel store: usage series: %w", err)
	}
	defer rows.Close()
	got := map[int64]int64{}
	for rows.Next() {
		var t, b int64
		if err := rows.Scan(&t, &b); err != nil {
			return nil, fmt.Errorf("panel store: scan usage series: %w", err)
		}
		got[t] = b
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("panel store: usage series: %w", err)
	}
	out := make([]UsageBucket, 0, (now.Unix()-from)/secs+1)
	for t := from; t <= now.Unix(); t += secs {
		out = append(out, UsageBucket{T: t, Bytes: got[t]})
	}
	return out, nil
}

// scopeFilter is the WHERE clause over bucketSource's rows that selects a
// scope; the fleet is the sum of every node, including deleted ones.
func scopeFilter(scope UsageScope, id string, args []any) (string, []any) {
	switch scope {
	case UsageUser:
		return `scope = 'u' AND id = ?`, append(args, id)
	case UsageNode:
		return `scope = 'n' AND id = ?`, append(args, id)
	default:
		return `scope = 'n'`, args
	}
}

// TopUsers returns up to limit existing users of the workspaces in sc with
// the most bytes since since, at step resolution (see UsageSeries), most
// first.
func (s *Store) TopUsers(ctx context.Context, sc Scope, since time.Time, step time.Duration, limit int) ([]UserUsage, error) {
	secs := int64(step / time.Second)
	args, err := s.bucketArgs(ctx, step, since.Unix()-since.Unix()%secs)
	if err != nil {
		return nil, err
	}
	where, ids := sc.where("u.workspace_id")
	rows, err := s.db.QueryContext(ctx, `
SELECT b.id, u.name, SUM(b.bytes) AS total FROM (`+bucketSource(step)+`) b
JOIN users u ON u.id = b.id
WHERE b.scope = 'u' AND `+where+` GROUP BY b.id, u.name HAVING SUM(b.bytes) > 0 ORDER BY total DESC, u.name LIMIT ?`,
		append(append(args, ids...), limit)...)
	if err != nil {
		return nil, fmt.Errorf("panel store: top users: %w", err)
	}
	defer rows.Close()
	out := []UserUsage{}
	for rows.Next() {
		var u UserUsage
		if err := rows.Scan(&u.ID, &u.Name, &u.Bytes); err != nil {
			return nil, fmt.Errorf("panel store: scan top users: %w", err)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// RateSeries returns the stored per-minute throughput of a node, or of the
// fleet when nodeID is "", since since.
func (s *Store) RateSeries(ctx context.Context, nodeID string, since time.Time) ([]RateSample, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT at, bps FROM rate_samples WHERE node_id = ? AND at >= ? ORDER BY at`, nodeID, since.Unix())
	if err != nil {
		return nil, fmt.Errorf("panel store: rate series: %w", err)
	}
	defer rows.Close()
	out := []RateSample{}
	for rows.Next() {
		var r RateSample
		if err := rows.Scan(&r.T, &r.Bps); err != nil {
			return nil, fmt.Errorf("panel store: scan rate series: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
