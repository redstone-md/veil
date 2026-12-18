# Usage history and metrics

The panel keeps traffic per user and per node by hour and by day, the
fleet's and each node's throughput per minute, and exposes its state to
Prometheus.

## Storage (migration v9)

| Table | Key | Written by |
|---|---|---|
| `usage_hourly` | `scope` (`u` user, `n` node, `w` workspace), `id`, `hour` (UTC hour start) | Every poll that carries usage, in the poll's transaction: one upsert per user, per node and per workspace. User and workspace rows count bytes times the node's consumption multiplier; node rows stay raw. |
| `usage_daily` | `scope`, `id`, `day` (UTC day start) | Maintenance, once a UTC day has ended: the day's hourly rows summed. |
| `rate_samples` | `node_id` (`''` = fleet), `at` (minute start) | The rate sampler, once a minute: the fleet's rate and each node's (0 when offline). |

`meta.usage_rolled_day` is the first day not yet summed into
`usage_daily`. Daily reads take `usage_daily` before it and hourly rows
summed by day from it on, so today counts before it ends. Polls only
write the current hour, so a summed day does not change; a clock that
steps back into a summed day writes hourly rows the daily table does not
pick up.

`meta.bytes_total` is every byte ever recorded, the
`veil_panel_bytes_total` counter. The migration seeds it with the
per-node monthly usage kept so far.

The fleet is the sum of node rows, deleted nodes included, so history
does not drop when a node goes. A deleted user's rows stay until
retention removes them; top users list existing users only.

## Retention

Maintenance (every minute) deletes hourly rows older than
`usage_hourly_retention_days` (7–90, default 30) that are already summed,
daily rows older than `usage_daily_retention_days` (30–3650, default
400) and rate samples older than 48 hours. Both settings are in
`GET`/`PUT /api/defaults` and Settings.

## API

`GET /api/usage?scope=fleet|node|user&id=&range=24h|7d|30d|90d|365d`
answers `{scope, id, range, step, series: [{t, bytes}], total_bytes,
rate?}`. `24h` and `7d` are hourly (`step` 3600), longer ranges daily
(86400). Every bucket is listed, oldest first, the last one being the
current hour or day. `rate` (`[{t, bps}]`, per minute) comes with the
fleet and node scopes over `24h`. The scope needs its own read
permission (`overview:read`, `nodes:read`, `users:read`); an unknown
node or user is 404, an unknown scope or range 400.

The fleet scope follows the caller's workspaces (ADR-0009). A workspace
admin, or anyone narrowing with `?workspace=`, gets the traffic of those
workspaces from their per-workspace rows (scope `w`) instead of the node
rows, and no `rate`, since a node's throughput is every tenant's. A node
scope answers 404 to a workspace admin, and a user scope answers 404 for
a user outside the workspaces where the caller reads users.

`GET /api/usage/top?range=&limit=` (`users:read`, limit 1–100, default
10) answers `{range, users: [{id, name, bytes}]}`, most traffic first,
over the users the caller may read.

`GET /api/overview` counts `bytes_used_month` from the node buckets of
usage history for the calendar month, whatever each user's reset
strategy. History outlives a deleted node, so removing one mid-month
leaves the figure as it was. It never answers less than the per-node
monthly counters, which also hold bytes counted before usage history
existed (the month of the upgrade). It reports
on-hold users as `users_on_hold` apart from `users_active`.

## Metrics

`/metrics` uses `github.com/prometheus/client_golang` with its own
registry: a collector that reads the store at scrape time, plus the Go
and process collectors. Polls, sync errors and failed sign-ins are
in-process counters that start at 0 with the process. Access needs
`metrics:read`; where it is served and the scrape configuration are in
[INSTALL.md](../../INSTALL.md#prometheus-metrics).
