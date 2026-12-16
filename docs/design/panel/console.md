# Veil panel console

The console served by `veil panel` at its UI address. Source: `core/internal/panel/web`. Stack and reasons: [ADR-0005](../../architecture/ADR-0005-panel-console-react.md).

## Modes

| Joined nodes | Mode | What changes |
|---|---|---|
| 0 or 1 | Single server | Nodes section is "Server → Status"; Groups hidden (`/groups` redirects to `/users`); header button is "Add user"; Overview shows the server card and a "Grow when you need to" card. |
| 2 or more | Fleet | Nodes list with an inspector, Groups, per-node traffic; header button is "Add node". |

Waiting nodes (a join command no node has used yet) do not count. While the node list loads the console assumes fleet.

## Layout

- **Sidebar**, two columns between a fixed header and footer: section icons (Overview, Users, Nodes, Settings, Organization), then the active section's pages. A red dot on the Nodes icon means a node is offline.
- **Header**: breadcrumb (section › page), search button that opens the palette, the mode's primary action.
- **Footer**: the signed-in admin's username and role, the panel version, Change password and Sign out.
- **Command palette** (⌘K / Ctrl+K): users, nodes, pages and commands; `>` limits to commands, `@` to users, `#` to nodes. A preview pane shows the highlighted item.

## Pages

| Path | Page |
|---|---|
| `/` | Overview: throughput now, active users (on-hold users counted apart), traffic this calendar month across all users and nodes, nodes online or users at their limit; the throughput chart with a range switch (2 min live, 24 h of per-minute throughput, 7 days per hour, 30 days per day); Top users (with `users:read`, 24 h, 7 or 30 days); nodes or server card; Needs attention. |
| `/users` | Users table. URL parameters: `q` (name, ID prefix, tag or note), `status` (`active`, `quota_exceeded`, `expiring`, `expired`, `revoked`, `on_hold`), `group`, `tag`, `user` (opens the side sheet). Selecting rows shows the bulk bar: extend 30 days, move to group, add tag, reset traffic, enable, disable, delete. Export (CSV or JSON) and Import buttons sit by Add user. |
| `/nodes` | Node list and inspector; `?node=<id>` selects one. The inspector has a traffic history chart (24 h, 7, 30 or 90 days). With `nodes:manage` it also has an Actions menu (Restart, Update, View logs: the node's newest 500 log lines, redacted, in a monospace sheet with Refresh; Drain and Undrain in fleet mode), a Draining badge, the command history and, in fleet mode, a Profile card that assigns a profile and shows it as applied, pending, failed (with the node's error) or unsupported. Actions a node does not report as a capability are disabled. In fleet mode list rows have checkboxes; the bulk bar queues restart, update, drain or undrain on every selected node and reports the nodes that refused. See [sync.md](sync.md). |
| `/node-profiles` | Profiles (fleet only): name, settings, revision and the nodes using each with their state. With `nodes:manage`, New profile and Edit open a typed editor (transports by type: listen address, Reality target SNI and address, WSS path; deny domains and deny networks, each either kept from the node's YAML or replaced); Delete works only for a profile no node uses. See [ADR-0007](../../architecture/ADR-0007-node-profiles.md). |
| `/groups` | Groups (fleet only). |
| `/settings` | Defaults for new users: group, device limit and traffic reset; how many days the audit log keeps entries; how many days hourly (7–90, default 30) and daily (30–3650, default 400) traffic history is kept. |
| `/notifications` | Settings → Notifications (with `notifications:manage`): tabs Webhooks and Telegram list each channel with its destination, events, last delivery, Send test and a menu (delivery log sheet, edit, pause or resume, new signing secret, remove). The add and edit dialog takes a name, the URL and, for owners, Allow private network (webhooks) or the bot token and chats (Telegram), every event or events picked by domain, and Enabled; a new webhook's signing secret is shown once. The Warnings card sets the expiry warning days, quota warning percent and node offline minutes. See [notifications.md](notifications.md). |
| `/admins` | Admins (with `admins:manage`): role, status, last sign-in. Add admin sets a password or gets a one-time one, shown once. The row menu changes the role, disables or enables sign-in, resets the password (a new one-time password) or removes the admin. Your own row and, without `owners:manage`, owners' rows have no menu. |
| `/api-tokens` | API tokens (with `tokens:manage`): scopes, creator, last use and address, expiry, Revoke. New token takes a name, a role or a list of permissions within your own role, and an expiry; the token is shown once with a `curl` example. |
| `/audit` | Audit log (with `audit:read`): time, actor, action, target, address. Filters by actor, action and UTC dates live in the address (`actor`, `action`, `target`, `from`, `to`); a row opens the entry and its changes in a sheet; Export (CSV or JSON) downloads the filtered log. See [audit.md](audit.md). |
| `/roles` | The permission matrix from `GET /api/roles`, for everyone. |

## Users

| Status | Shown as | Meaning |
|---|---|---|
| `active` | Active | Can connect. |
| `quota_exceeded` | Limited | Used at least the traffic limit in the current period. |
| `expired` | Expired | Past the expiry. |
| `revoked` | Disabled | Turned off by an operator. |
| `on_hold` | On hold | Created with "Expiry: from first connection". The expiry is set to that many days after the first connection a node reports, and the user becomes active. Nodes admit an on-hold user as active. |

The user sheet shows the user's traffic per day over the last 30 days.

Traffic resets (`reset_strategy`), all in UTC: `month` (the 1st, the default), `week` (Monday 00:00), `day` (00:00), `rolling_30` (30 days after the period began; "Reset traffic" starts a new one) and `never` (a lifetime limit). The panel default for new users is set under Settings. Per-node traffic is still kept per calendar month.

Tags (up to 10, 1–32 characters) show as badges in the table and the sheet; the note (up to 2000 characters) only in the sheet. Neither reaches the nodes.

Export and import share one format: `id`, `name`, `status`, `quota_bytes`, `used_bytes`, `expires_at` (RFC 3339, empty for never), `groups` (names), `tags`, `note`, `device_limit` (empty for the panel default), `reset_strategy`, `on_hold_days`, `created_at`. In CSV a list cell joins its items with `;`, or holds a JSON array when an item contains `;`. Private keys are never exported. Import creates a new user with a new key for each row; `id`, `used_bytes`, `created_at` and any `status` but `revoked` are ignored. The dialog runs a dry run first and lists the rows that would fail (duplicate name, unknown group, bad tag and so on).

## Access

The console reads `GET /api/me` and hides what the admin's role does not permit: Add user and Import (`users:write`), the bulk bar (`users:billing`; each action by its own permission), the user link (`users:links`), a user's Recent activity (`audit:read`), node and group changes, node profiles and actions (`nodes:manage`), Save under Settings, and the Organization pages. A page outside the role redirects to `/`. A 403 from the API shows a toast. The matrix and rules are in [ADR-0006](../../architecture/ADR-0006-panel-authorization.md).

New SPA paths must also be added to `spaRoutes` in `core/internal/panel/embed.go`.

## Code layout

```
src/
  app/        shell, routes, mode, navigation, command palette
  domains/    access, audit, auth, notifications, overview, usage, users, nodes, groups — each with api.ts, pages and components/
  shared/     api client and query keys, ui (vendored shadcn), components, lib, state
  test/       test setup and render helpers
```

## Sources

| Part | Source |
|---|---|
| Theme | tweakcn solar-dusk, dark |
| Primitives, sidebar, table, sheet, dialog, chart, command | shadcn/ui |
| Command palette | adapted from 21st.dev component by vovalopuh13 |
| Users table structure | 21st.dev data table (Layro), rebuilt on shadcn table |
| KPI numbers | React Bits CountUp |

## Develop

```bash
cd core/internal/panel/web
npm ci
npx vp dev        # proxies /api to a panel started with --ui-listen 127.0.0.1:8080
npx vp check && npx vp test && npx vp build   # commit dist/ with the change
```
