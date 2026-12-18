# Veil panel console

The console served by `veil panel` at its UI address. Source: `core/internal/panel/web`. Stack and reasons: [ADR-0005](../../architecture/ADR-0005-panel-console-react.md).

## Modes

| Joined nodes | Mode | What changes |
|---|---|---|
| 0 or 1 | Single server | Nodes section is "Server → Status"; Groups hidden (`/groups` redirects to `/users`); header button is "Add user"; Overview shows the server card and a "Grow when you need to" card. |
| 2 or more | Fleet | Nodes list with an inspector, Groups, per-node traffic; header button is "Add node". |

Waiting nodes (a join command no node has used yet) do not count. While the node list loads the console assumes fleet.

### Workspaces

Workspace controls appear only when `GET /api/me` lists more than one workspace for the caller, so a panel with only the built-in Default workspace looks as it did before. Then:

- The sidebar header holds a switcher: All workspaces, or one. The choice is kept in local storage (`veil.workspace`), and the API client adds `?workspace=<id>` to every read, so every list, the overview and the usage charts narrow to it. Switching drops the cached answers and refetches. A stored workspace the caller no longer sees is dropped.
- Under All, the users and groups tables gain a Workspace column.
- Add user and New group ask for a workspace (starting on the filtered one); Add user and Edit offer only that workspace's groups, and the bulk Move to group offers only groups of the selected users' workspace. Import puts the rows in the filtered workspace.
- The palette has a command per workspace to switch to it.

An admin of one workspace sees its name under "Veil panel" and their role there in the footer, with no switcher; an admin of several gets the switcher over their own workspaces. Node profiles are hidden from workspace admins. See [ADR-0009](../../architecture/ADR-0009-panel-workspaces.md).

## Layout

- **Sidebar**, two columns between a fixed header and footer: section icons (Overview, Users, Nodes, Settings, Organization), then the active section's pages. A red dot on the Nodes icon means a node is offline.
- **Header**: breadcrumb (section › page), search button that opens the palette, the mode's primary action.
- **Footer**: the signed-in admin's username and role, the panel version, Account and Sign out.
- **Command palette** (⌘K / Ctrl+K): users, nodes, pages and commands; `>` limits to commands, `@` to users, `#` to nodes. A preview pane shows the highlighted item.

## Pages

| Path | Page |
|---|---|
| `/` | Overview: throughput now, active users (on-hold users counted apart), traffic this calendar month across all users and nodes, nodes online or users at their limit; the throughput chart with a range switch (2 min live, 24 h of per-minute throughput, 7 days per hour, 30 days per day); Top users (with `users:read`, 24 h, 7 or 30 days); nodes or server card; Needs attention; in fleet mode Nodes by country and Billing (see [Node details](#node-details)). |
| `/users` | Users table. URL parameters: `q` (name, ID prefix, tag or note), `status` (`active`, `quota_exceeded`, `expiring`, `expired`, `revoked`, `on_hold`), `group`, `tag`, `user` (opens the side sheet). Selecting rows shows the bulk bar: extend 30 days, move to group, add tag, reset traffic, enable, disable, delete. Export (CSV or JSON) and Import buttons sit by Add user. |
| `/nodes` | Node list and inspector; `?node=<id>` selects one. The inspector has a traffic history chart (24 h, 7, 30 or 90 days). With `nodes:manage` it also has an Actions menu (Restart, Update, View logs: the node's newest 500 log lines, redacted, in a monospace sheet with Refresh; Drain and Undrain in fleet mode), a Draining badge, the command history and, in fleet mode, a Profile card that assigns a profile and shows it as applied, pending, failed (with the node's error) or unsupported. Actions a node does not report as a capability are disabled. In fleet mode the inspector has Details and a Details card (see [Node details](#node-details)), and list rows have checkboxes; the bulk bar queues restart, update, drain or undrain on every selected node and reports the nodes that refused. See [sync.md](sync.md). |
| `/node-profiles` | Profiles (fleet only): name, settings, revision and the nodes using each with their state. With `nodes:manage`, New profile and Edit open a typed editor (transports by type: listen address, Reality target SNI and address, WSS path; deny domains and deny networks, each either kept from the node's YAML or replaced); Delete works only for a profile no node uses. See [ADR-0007](../../architecture/ADR-0007-node-profiles.md). |
| `/groups` | Groups (fleet only). |
| `/settings` | Defaults for new users: group, device limit and traffic reset; how many days the audit log keeps entries; how many days hourly (7–90, default 30) and daily (30–3650, default 400) traffic history is kept. Owners (`backups:manage`) also get the Backups card: the snapshot directory, the schedule (on or off, every 6 hours to weekly, snapshots to keep 1–365), the last failure if the latest attempt failed, Back up now, and the snapshots on disk (time, size) with Download and Delete. On PostgreSQL the card says the panel takes no snapshots and points to `pg_dump`. See [Backups](#backups). |
| `/notifications` | Settings → Notifications (with `notifications:manage`): tabs Webhooks and Telegram list each channel with its destination, events, last delivery, Send test and a menu (delivery log sheet, edit, pause or resume, new signing secret, remove). The add and edit dialog takes a name, the URL and, for owners, Allow private network (webhooks) or the bot token and chats (Telegram), every event or events picked by domain, and Enabled; a new webhook's signing secret is shown once. The Warnings card sets the expiry warning days, quota warning percent and node offline minutes. See [notifications.md](notifications.md). |
| `/admins` | Admins (with `admins:manage`): access (a role, or "Operator in Acme" per workspace), status, last sign-in. Add admin sets a password or gets a one-time one, shown once. With several workspaces it chooses between the whole panel and roles in chosen workspaces (a workspace admin only the latter); the row menu's Change access edits that. The row menu also changes the panel-wide role, disables or enables sign-in, resets the password (a new one-time password), resets two-step verification (owners, when the admin has an app or passkeys) or removes the admin. A Two-step column shows each admin's factors. Your own row and, without `owners:manage`, owners' rows have no menu. |
| `/workspaces` | Organization → Workspaces (with `workspaces:manage`): each workspace's users, traffic this UTC month and groups against its limits, and its device cap per user. New workspace and Edit set the name and the four limits (empty is none); Delete works for an empty workspace other than Default. |
| `/api-tokens` | API tokens (with `tokens:manage`): scopes, creator, last use and address, expiry, Revoke. New token takes a name, a role or a list of permissions within your own role, and an expiry; the token is shown once with a `curl` example. |
| `/audit` | Audit log (with `audit:read`): time, actor, action, target, address. Filters by actor, action and UTC dates live in the address (`actor`, `action`, `target`, `from`, `to`); a row opens the entry and its changes in a sheet; Export (CSV or JSON) downloads the filtered log. See [audit.md](audit.md). |
| `/roles` | The permission matrix from `GET /api/roles`, for everyone. |
| `/account` | Account, for everyone: Change password; Two-step verification (authenticator app: Set up with a QR code and a confirming code, then the ten recovery codes shown once; New recovery codes; Turn off with the password and a code); Passkeys (name, added, last used; Add a passkey, Remove), shown as unavailable when the console URL cannot carry them; and, with OIDC on, the linked provider account (Link, Unlink). Adding or removing a method needs a sign-in in the last 15 minutes. `?error=` shows why a link failed. |
| `/sign-in` | Settings → Sign-in (owners, `owners:manage`, panel-wide): Require two-step verification, Allow password sign-in, and the OIDC provider (redirect URL to copy, button label, issuer, client ID and secret, extra scopes, username claim, allowed email domains, groups claim, roles from groups as `group: role` or `group: role @ workspace ID` lines, create admins on first sign-in). See [ADR-0010](../../architecture/ADR-0010-panel-sign-in-methods.md). |

## Node details

Fleet only. A panel-wide admin with `nodes:manage` opens **Details** in
the node inspector; `PUT /api/nodes/{id}/details` replaces every field
(audited as `node.set_details`, notes recorded by name only).

| Field | Rules |
|---|---|
| `country` | ISO 3166-1 alpha-2, chosen from a list; `""` for none. Goes into the client directory (see [sync.md](sync.md)) |
| `region` | Free label such as a region or city, up to 64 characters |
| `traffic_cap_bytes` | Raw node bytes per cap period; null for no cap. At the cap the node leaves the client directory until the period resets |
| `traffic_alert_pct` | 1–100; `node.traffic_alert` at that share, once per period |
| `traffic_reset_day` | 1–28 (UTC); the cap period starts on that day each month, 1 being the calendar month. Changing it recounts the new period from the node's usage history |
| `consumption_multiplier` | 0.1–10, default 1. User bytes through the node count this many times toward the user's quota, user history and workspace traffic; the node's own figures stay raw |
| `provider`, `notes` | Up to 64 and 2000 characters |
| `monthly_cost`, `currency` | Cost (two decimals, stored in hundredths) in an ISO 4217 currency; a cost needs a currency |
| `billing_day` | 1–28: the day the node renews |

Invalid fields answer 400 `invalid_country`, `invalid_currency`,
`invalid_multiplier`, `invalid_day`, `invalid_traffic`, `invalid_cost` or
`text_too_long`.

The inspector's Details card shows the cap usage bar for the current
period, the location and multiplier and, for those who may see costs,
provider, cost, next renewal and notes. The node list shows each node's
flag and "capped" for a node at its cap, and filters by country.
Overview adds **Nodes by country** (online of total) once a node has a
country, and **Billing**; the node list ends with the fleet cost.

Costs (`billing` on each node of `GET /api/nodes`, and `GET
/api/nodes/billing`) are for panel-wide holders of `nodes:read`.
Workspace admins see the nodes their groups use, with location and
traffic, but `billing` is left out and `/api/nodes/billing` answers 403.
`GET /api/nodes/billing` returns `costs` (per currency: monthly sum,
node count, those nodes' bytes this UTC month, cost per decimal TB, null
before any traffic) and `renewals` within 7 days, soonest first.

A single-server panel shows the server's country among its facts when
one is set, and nothing else from this section.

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

Export and import share one format: `id`, `name`, `status`, `quota_bytes`, `used_bytes`, `expires_at` (RFC 3339, empty for never), `groups` (names), `tags`, `note`, `device_limit` (empty for the panel default), `reset_strategy`, `on_hold_days`, `created_at`. In CSV a list cell joins its items with `;`, or holds a JSON array when an item contains `;`; a text cell starting with `=`, `+`, `-`, `@`, a tab or `'` is written behind a `'` so spreadsheets do not run it, and import removes that quote. Private keys are never exported. Import creates a new user with a new key for each row; `id`, `used_bytes`, `created_at` and any `status` but `revoked` are ignored. The dialog runs a dry run first and lists the rows that would fail (duplicate name, unknown group, bad tag and so on). The dry run checks names only against the workspaces the admin can see; a name taken elsewhere is refused when the row is imported, as it is when creating the user.

## Backups

`GET /api/backups` answers `available` (false on PostgreSQL), `dir`, `settings` (`enabled`, `interval_hours`, `keep`), `last_attempt_at` and `last_error` of the latest attempt since the panel started, and `snapshots` (`name`, `size`, `created_at` in unix seconds), newest first. `PUT /api/backups/settings` takes the three settings (`bad_backup_setting` outside 1–720 hours or 1–365 snapshots). `POST /api/backups` takes a snapshot now (201 with the file; `backups_unavailable` 409 on PostgreSQL, `low_disk_space` 507). `GET /api/backups/{name}` downloads one as `application/gzip`; `DELETE /api/backups/{name}` removes it. Every route needs `backups:manage`, which only owners hold, panel-wide and at the console: no API token can carry it. Audit actions: `backup.settings_update`, `backup.create`, `backup.download`, `backup.delete`. The directory is set with `--backup-dir` on the command line, not in the console: an admin in the browser does not choose where the panel's process writes. Snapshot format and restore: [INSTALL.md](../../INSTALL.md#backups).

## Sign-in

The login page reads the public `GET /api/auth/methods` and shows the password form, Sign in with a passkey and Sign in with <provider> as the panel offers them; `?error=` explains a failed OIDC return. When the password answers `{"next":"2fa"}` the card asks for a code from the authenticator app or a recovery code, or offers Use a passkey. A session that must first add a second factor (`enrollment_required` in `/api/me`) sees only the enrollment page: Use an authenticator app, Add a passkey, Sign out. Passkey ceremonies run through `@simplewebauthn/browser`, loaded on first use.

## Access

The console reads `GET /api/me` and hides what the admin's role does not permit: Add user and Import (`users:write`), the bulk bar (`users:billing`; each action by its own permission), the user link (`users:links`), a user's Recent activity (`audit:read`), node and group changes, node profiles and actions (`nodes:manage`), Save under Settings, and the Organization pages. A page outside the role redirects to `/`. A 403 from the API shows a toast. The matrix and rules are in [ADR-0006](../../architecture/ADR-0006-panel-authorization.md).

New SPA paths must also be added to `spaRoutes` in `core/internal/panel/embed.go`.

## Code layout

```
src/
  app/        shell, routes, mode, navigation, command palette
  domains/    access, audit, auth, backups, notifications, overview, usage, users, nodes, groups, workspaces — each with api.ts, pages and components/
  shared/     api client and query keys, ui (vendored shadcn), components, i18n, lib, state
  locales/    the console's texts, one JSON file per namespace and language
  test/       test setup and render helpers
```

## Languages

The console speaks English and Russian through i18next and react-i18next.
It picks the language saved in `localStorage` (`veil.language`), then the
browser's; the switcher sits in the sidebar footer, on the sign-in page and
under Account. `<html lang>` follows the choice. English ships in the main
bundle; Russian loads as one chunk the first time it is picked.

Texts live in `src/locales/<language>/<namespace>.json`, one namespace per
domain (`users`, `nodes`, ...) plus `common`, `nav` and `errors` (API error
codes). Dates, numbers, sizes and currencies go through
`src/shared/lib/format.ts`, which formats them with `Intl` in the active
language.

To add a text, put its key in `en/<namespace>.json` and `ru/<namespace>.json`
and read it with `useTranslation('<namespace>')` in a component or
`i18n.t('<namespace>:<key>')` elsewhere. Counted texts take `{{count}}` and
plural keys: `_one` and `_other` in English, `_one`, `_few`, `_many` and
`_other` in Russian. Keys are typed from the English files, so a missing
English key fails `vp check`; `locales.test.ts` fails when the languages'
keys differ or a value is empty, and `untranslated.test.ts` when a component
has capitalised text between tags or in a label attribute (its allow list
holds product names and formats).

To add a language, copy `src/locales/en` (with its `index.ts`) to
`src/locales/<code>` and translate it, add the code to `LANGUAGES` in
`src/shared/i18n/index.ts` with its `Intl` locale and let the loader there
import the new folder, and add the language's own name to `LANGUAGE_NAMES`
in `src/shared/components/language-menu.tsx`.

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
