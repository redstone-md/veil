# Changelog

All notable changes to Veil are recorded in this file.

The format follows [Keep a Changelog 1.1](https://keepachangelog.com/en/1.1.0/),
and the project's published versions follow [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

Unreleased work lives at the top under `## [Unreleased]`. Tagged
releases follow it, newest first, as `## [MAJOR.MINOR.PATCH] – YYYY-MM-DD`.

> **Pre-1.0.** The wire protocol and configuration format may still
> change between minor versions, and no external security audit has
> been completed yet (see [docs/AUDIT_PREP.md](docs/AUDIT_PREP.md)).

---

## [Unreleased]

## [0.9.0] – 2026-12-18

### Added

- `veil serve --panel` runs the panel in the server's process on
  `:8443`. The node joins it on the first start without a join token,
  reuses its credential on later starts and syncs over loopback, so more
  nodes can join the same panel later. The panel's flags carry a
  `panel-` prefix (`--panel-listen`, `--panel-public-url`, ...); the
  public URL defaults to `https://<public_host>:<port>`. It needs only
  `public_host` in `server.yaml`, or a transport's `domain`: the user
  database and the panel credential default to `users.db` and
  `panel.json` beside `static_key_path`. On a panel with no users yet,
  the server's own users move into it on that start with their keys,
  quotas, usage and expiry, on rolling 30-day resets and unlimited
  devices, in the group the node joins. The panel holds only their
  public keys, so their links answer 409 `no_private_key` until their
  key is reset.
- `veil panel serve` logs the `veil panel admin create` command while
  the panel has no admin login.
- Panel: notes and tags on users. A note holds up to 2000 characters; a
  user has up to 10 tags of 1 to 32 characters.
- Panel: a traffic reset strategy per user: `month` (the 1st, 00:00 UTC,
  as before), `day`, `week` (Monday, 00:00 UTC), `rolling_30` (30 days
  after the period began) or `never` (a lifetime quota). New users get
  the default set under Settings; existing users stay on `month`.
  `POST /api/users/{id}/reset-usage` zeroes a user's traffic and starts
  a new period.
- Panel: the on-hold status. A user created with `on_hold_days` has no
  expiry until their first connection, which sets it to that many days
  later. Nodes admit an on-hold user as active.
- Panel: `GET /api/users/export?format=csv|json` and
  `POST /api/users/import` (with `dry_run`). Exports carry no private
  keys; imported users get fresh ones and groups are matched by name. An
  import dry run checks names only against the workspaces the caller can
  see.
- Panel: `POST /api/users/bulk` edits, extends, tags, untags, resets the
  traffic of or deletes up to 1000 users in one request. Each user goes
  through the single route's checks and audit entry and gets its own
  result; `extend` (with `days`), `add_tags` and `remove_tags` (with
  `tags`) change each user from its stored state, so an edit made
  meanwhile is kept. `GET /api/users/count` counts users without listing
  them.
- Panel console: tags as badges and a `tag` filter on the Users page,
  search over tags and notes, an On hold status filter, Export (CSV or
  JSON) and an Import dialog that checks the file first and lists any
  rows the import still refuses, "Reset traffic"
  and "Add tag" in the bulk bar and the user sheet, and the traffic reset
  default under Settings.
- Panel: admin roles `owner`, `admin`, `operator`, `viewer` and
  `billing`, enforced per API route (see ADR-0006). `GET /api/admins`
  and `POST`/`PATCH`/`DELETE /api/admins/{username}` manage admins (with
  a one-time password when none is given), `GET /api/me` answers the
  caller's role and permissions, `POST /api/me/password` changes one's
  own password and `GET /api/roles` the permission matrix. The last
  owner cannot be demoted, disabled or removed.
- Panel: API tokens (`Authorization: Bearer vpt_...`) with a role, whose
  permissions they follow, or a list of scopes, an optional expiry and
  their last use, managed under `/api/tokens`. A token acts within its
  creator's current role, the list shows what each token can do now, and
  no token can manage admins, tokens, notifications or backups.
- Panel: the operator API is described as OpenAPI 3.1 at
  `GET /api/openapi.json`, for any signed-in admin or API token, with
  each operation's permission in `x-veil-permission`.
- `veil panel admin create --role`.
- Panel: an audit log. Every successful write through the console or the
  API, sign-ins, failed sign-ins, requests a role refused, nodes joining
  and the panel's own changes (period resets, on-hold users starting,
  status changes) are recorded with actor, token, address, target and the
  changed fields, never secrets; a webhook's URL is recorded as its
  origin only. `GET /api/audit` pages through it with filters and
  `GET /api/audit/export` streams CSV or JSON; both need
  the new `audit:read` permission (owners and admins; tokens may hold
  it). Entries are kept for `audit_retention_days` (default 365), set
  under Settings or in `PUT /api/defaults`.
- Panel console: Organization → Audit log with actor, action and date
  filters, an entry sheet and Export; Recent activity in the user sheet.
- Panel: usage history. Every poll adds its bytes to hourly buckets per
  user and per node; finished UTC days are summed into daily buckets and
  throughput is sampled per minute for 48 hours. Hourly history is kept
  for `usage_hourly_retention_days` (default 30) and daily history for
  `usage_daily_retention_days` (default 400), set under Settings or in
  `PUT /api/defaults`. `GET /api/usage?scope=fleet|node|user&id=&range=`
  answers a series and its total for 24 h, 7, 30, 90 or 365 days with
  the scope's read permission; `GET /api/usage/top` lists the users with
  the most traffic.
- Panel: Prometheus metrics at `/metrics` on the console's address (and
  on the public address with `--public-metrics`), for an API token with
  the new `metrics:read` permission: users by status, nodes online and
  total, per-node throughput and monthly bytes, all-time bytes, polls,
  sync errors, failed sign-ins and build info. See docs/INSTALL.md for a
  scrape configuration.
- Panel console: a range switch on the Overview throughput chart (2 min,
  24 h, 7 and 30 days), a Top users card, a traffic history chart in the
  node inspector, 30 days of traffic in the user sheet and traffic
  history retention under Settings.
- Panel: webhooks and Telegram notifications for user (created, deleted,
  expiring, expired, quota warning and reached, hold ended), node
  (joined, offline, back online, outdated) and failed sign-in burst
  events. Webhooks get a versioned JSON body signed with HMAC-SHA256 in
  `Veil-Signature`; Telegram channels send plain-text messages to one or
  more chats. Deliveries go through a persistent outbox, are retried
  after 1 m, 5 m, 30 m, 2 h and 12 h and are logged per channel. Webhooks
  refuse private, loopback and link-local addresses unless an owner
  allows private networks. Configured under `/api/notifications/*` with
  the new `notifications:manage` permission (owners and admins; tokens
  cannot hold it). See docs/design/panel/notifications.md.
- Panel console: Settings → Notifications with Webhooks and Telegram tabs:
  each channel's last delivery, Send test, a delivery log, pause, a new
  signing secret (shown once) and an add and edit dialog with events
  grouped by domain; a Warnings card sets the expiry, quota and node
  offline thresholds.
- Panel console: Organization → Admins, API tokens and Roles. One-time
  passwords and new tokens are shown once with a copy button. The
  sidebar footer shows the signed-in admin and role and changes their
  password. Actions outside the admin's role are hidden, and a 403 shows
  a toast.
- Panel: node profiles. A profile sets transports, listen ports, the
  Reality target, the WSS path and deny lists for the nodes it is
  assigned to (`/api/node-profiles`, `PUT /api/nodes/{id}/profile`). A
  node applies it over its YAML by rebinding its listeners, falls back
  to the YAML when a listener does not bind, and reports the revision it
  runs; a revision that fails the node's checks leaves it on the profile
  it had. The node list shows the profile as applied, pending, failed or
  unsupported. A node's profile, drain flag and pending results belong
  to its node ID and are dropped when it joins as another node. See
  docs/architecture/ADR-0007-node-profiles.md.
- Panel: remote node commands: restart (the node re-executes itself),
  update (installs a newer release whose checksum and Sigstore signature
  verify, then restarts), logs (the node's newest log lines, with client
  addresses and credentials redacted), drain and undrain, per node
  (`/api/nodes/{id}/commands`) or on many nodes at once
  (`POST /api/nodes/commands`). Commands ride in poll answers, results
  in the next poll; a command expires after 10 minutes without a poll.
  A refused command answers a `code` beside the `error`. Draining nodes
  leave the client directory. A failed command raises the
  `node.action_failed` notification.
- Panel: the `nodes:manage` permission for profiles and commands, held
  by owners, admins and operators.
- Console: Nodes → Profiles (fleet) lists, adds, edits and deletes
  profiles with a typed editor. The node inspector picks a node's
  profile and shows its state, an Actions menu (Restart, Update, Drain,
  Undrain, View logs in a sheet with Refresh) and the command history;
  selected nodes in the list take bulk commands. A single server keeps
  Restart, Update and View logs.
- Sync protocol version 2, additive over version 1: node capabilities
  and draining, profiles and commands. Old nodes and old panels keep
  working. See docs/design/panel/sync.md.
- Panel: PostgreSQL as an alternative to SQLite, for several panels
  behind a load balancer. `--db` (and `--panel-db`) takes a
  `postgres://` URL as well as a file path, also from `VEIL_PANEL_DB`.
  One panel leads and runs maintenance, notifications, rate samples and
  scheduled backups; another takes over within about 5 seconds when it
  stops, and within about 15 to 20 seconds when its host vanishes. Each
  schema has its own leader, so two panels can share a database. SQLite
  stays the default. See docs/INSTALL.md and ADR-0008.
- `veil panel migrate-db --from <sqlite file> --to <postgres URL>` copies
  a stopped panel's database, which it leaves unchanged, into an empty
  PostgreSQL database in one transaction and checks every table's row
  count. It refuses a source at another schema version, and a target a
  panel is running on.
- Panel: workspaces for resellers and teams. Each workspace has its own
  users, groups, admins, audit entries and notification channels, with
  optional limits on users, monthly traffic (as users are charged for
  it), devices per user and groups; nodes stay shared. A user on the
  panel default device limit stays on it, capped by the workspace, and
  users carry `effective_device_limit`, which the console shows. Admins
  hold a panel-wide role or roles in workspaces, and a workspace admin
  sees nothing outside them; of a node they see its state and location
  only. New API:
  `/api/workspaces` and the `workspaces:manage` permission. The console
  shows workspace controls only once a second workspace exists. See
  docs/INSTALL.md and ADR-0009.
- Panel: node details for fleets. A node records its country (ISO
  3166-1) and a region or city, a monthly traffic cap with an alert
  share and its own reset day, a consumption multiplier (0.1-10) that
  scales the usage its users are charged, and its provider, monthly cost
  in an ISO 4217 currency, renewal day and notes. A node at its cap
  leaves the client directory until the period resets. New events
  `node.traffic_alert`, `node.traffic_cap_reached` and
  `node.renewal_due`. The console edits them in the node inspector,
  shows cap usage, flags and a country and region filter in the node
  list, and on Overview the nodes by country and region and a Billing
  card (monthly cost per
  currency, cost per TB served this month, renewals within 7 days).
  Workspace admins see no costs. API: `PUT /api/nodes/{id}/details`
  (`nodes:manage`), `GET /api/nodes/billing`.
- Panel backups. The panel snapshots its database daily into
  `backups/` next to it (`--backup-dir`; beside the key on PostgreSQL,
  where the leader takes them) and keeps the newest 7, with no
  setup: a consistent copy taken while it runs, as
  `veil-panel-<UTC time>.tar.gz`, skipped when the disk is short of
  space. Owners set the schedule (on or off, every 6 hours to weekly,
  1-365 kept), take a snapshot now, download or delete one under
  Settings → Backups (`/api/backups`, new permission `backups:manage`:
  owners only, never for API tokens). A failed scheduled snapshot sends
  the new `backup.failed` notification, at most once an hour. Snapshots
  never hold `panel.key`. A PostgreSQL panel is snapshotted as a SQLite
  copy in the same archive.
- `veil panel backup --out FILE` writes a snapshot of a running panel,
  on SQLite or PostgreSQL (as a SQLite copy), optionally with the key
  (`--include-key`, with a warning) and encrypted with a passphrase
  (`--encrypt`, age). `veil panel restore --from FILE` checks a snapshot
  (schema version, integrity) and copies it into a stopped panel's
  database in place, holding its lock throughout and keeping the old one
  as `.bak` (`--force` to replace an existing one). With a `postgres://`
  `--db` it restores into PostgreSQL in one transaction, keeping the old
  data as `panel-postgres.<time>.bak` beside the key. See
  docs/INSTALL.md.
- Client directory entries carry the node's `Country` when the panel
  has one; it is left out otherwise, so existing directories, digests
  and links are unchanged. A client names the optional node fields it
  keeps in hello's new `fields`; an older client, which names none, gets
  its nodes without `Country`, so its digest still matches and it is
  not sent the whole list on every hello.
- Panel: two-step verification. An admin sets up an authenticator app
  (TOTP, with ten single-use recovery codes) or passkeys on the new
  Account page; password sign-ins then ask for a code or the passkey.
  Owners can require it of every admin (admins without a factor must
  set one up before anything else) and reset another admin's factors.
  Wrong codes, including the one that confirms a new authenticator, and
  wrong passwords when changing one's own count against the sign-in
  limits; renewing recovery codes needs a sign-in in the last 15
  minutes. See ADR-0010.
- Panel: passkey sign-in without a password, on a console served over
  https:// with a domain name or on localhost. `--ui-url`
  (`--panel-ui-url`) names the console's address behind a reverse
  proxy.
- Panel: OpenID Connect sign-in (Keycloak, Authentik, Google and other
  providers) under Settings → Sign-in: linked accounts, allowed email
  domains, roles from groups (panel-wide or per workspace) and optional
  creation of admins on first sign-in. An ID token without
  `email_verified: true` is refused when email domains are restricted.
  Owners can turn password sign-in off once an owner has a passkey or a
  linked account; while it is off, no change may leave every owner
  without a way in (`409 no_owner_sign_in`).
- `veil panel admin allow-password-login` and `veil panel admin
  reset-2fa` restore access from the panel host when the other ways in
  are lost.
- Panel console: English and Russian. The language follows the browser
  until one is picked in the sidebar footer, on the sign-in page or under
  Account; the choice is kept in the browser. Dates, numbers, sizes and
  currencies follow the language, and Russian loads only when picked.
- Panel: a message language per Telegram channel, `en` or `ru`
  (`language` in the channel API). Existing channels stay in English;
  webhook payloads do not change.
- Installer: the server install can run the panel in the server, with
  the console on loopback for an SSH tunnel, and
  `deploy/docker/compose.panel.yml` does the same with Docker. The
  installer keeps the binary in `/opt/veil/bin`, linked from
  `/usr/local/bin`, and its unit may write that directory, so a panel's
  remote update can replace the binary.
- Installer: the VPS wizard installs the server over SSH. It downloads
  the latest release for the server's architecture and checks it against
  the release's `checksums.txt`, writes `server.yaml` from the chosen
  transports (Reality on TCP 443, QUIC on UDP 443, WSS on 443 or 2053
  beside Reality), the optional domain and Let's Encrypt email, writes
  and starts the systemd unit, and succeeds only once the service stays
  active. Each step shows as it runs; a failed step shows its error and
  can be retried. The wizard shows the server's host key fingerprint
  before it signs in, and once the operator confirms it, accepts no
  other key. The done screen shows the host, release, listeners and
  how to add users, or to reach the panel when the server runs one.

### Changed

- Panel: a new console in React with shadcn/ui and the solar-dusk theme.
  A two-column sidebar (sections, then their pages), a breadcrumb header
  and a command palette (⌘K) on cmdk that finds users, nodes, pages and
  commands. The server serves the console for any page path, so
  reloading a nested page works, and an unknown address shows a
  not-found page.
- Panel: the console follows the number of joined nodes. With one server
  it shows that server's status and hides groups; from the second node on
  it shows the node list, groups and per-node traffic.
- Panel: an Overview page with live throughput, monthly traffic, node
  health and a list of what needs attention (offline nodes, users at their
  limit or about to expire, nodes on an older release).
- Panel: the users table filters by status and group from the URL, selects
  many users at once and extends, moves, enables, disables or deletes the
  ones the filters show, reporting each refused user. A side sheet shows
  a user's link, QR code and devices.
- Panel: adding a node is a three-step dialog that waits for the node to
  connect and opens it once it joins.
- Panel: defaults for new users moved to Settings → Defaults (`/settings`).
- Panel: existing admins become owners. Sessions record the admin who
  signed in and end when that admin is disabled, removed, given another
  role or has their password reset. Disabled admins cannot sign in.
- Panel: a request outside the caller's role answers 403
  `{"error":"forbidden"}`.
- Panel: Overview's monthly traffic counts every byte of the calendar
  month across all users and nodes, whatever each user's reset strategy,
  from usage history, so removing a node mid-month no longer lowers it,
  and `GET /api/overview` reports on-hold users as `users_on_hold`
  instead of leaving them out of every count.
- `veil update apply` prints one progress line for the download and its
  checks.
- Panel: migration v13 (v2 on PostgreSQL) puts every existing user and
  group in the built-in Default workspace. Audit entries record their
  workspace (a new CSV column), and `GET /api/me` lists the caller's
  workspaces.
- Panel: sign-in sessions are kept in the database (migration v12), so a
  panel restart no longer signs admins out and every panel sharing a
  PostgreSQL database accepts them. Only a hash of the session token is
  stored.
- Panel: Change password moved from the sidebar footer to the Account
  page, which the footer now opens. `auth.login` audit entries record
  the sign-in method.
- Panel: listing users and answering a node's poll read every user's
  devices in one query instead of one per user.

### Fixed

- Panel: on a PostgreSQL server in another language, a duplicate name
  answers 409 instead of 500.
- Panel: notifications on PostgreSQL no longer skip audit events
  committed out of order.
- Panel: a failing backup check alerts once per retry window instead of
  every minute, the backup list no longer hangs while a snapshot is
  taken, and restarts and leadership changes no longer use up webhook
  retries.
- Panel: a restore refuses a snapshot whose key or manifest is larger
  than an archive may hold, instead of restoring a cut-off key.
- Panel: importing a revoked user creates it revoked in one write.
- Panel: the node list answers an error when profiles cannot be read
  instead of showing them pending.
- Panel SSO: an issuer configured with a trailing slash is kept as
  written, so discovery matches it; group rules for several workspaces
  no longer revoke the admin's other sessions on every sign-in; a failed
  sign-in step always answers with a reason and is audited; the first
  sign-in creates the admin and its link together; a slow provider no
  longer queues every SSO sign-in behind one request.
- Panel: a session that still has to enroll a second factor can no
  longer scrape `/metrics`.
- Panel: a node command's error output cut to its size limit stays valid
  UTF-8, so PostgreSQL stores it.
- Node: remote logs show the whole server log, commands are no longer
  lost when the node fails to store its users, and a panel update works
  on nodes without a writable home directory.
- Panel console: toasts show on the login and enrollment pages; a failed
  write is reported once; an expired session no longer shows the
  previous admin's data; a console that cannot load offers a retry
  instead of a blank page; the copy button reports a blocked clipboard;
  a stale workspace filter is dropped on mobile too; the audit export
  follows the workspace filter; dialogs reopen without the last error;
  workspace admins can open Nodes and Overview; Add workspace no longer
  submits the admin form; a default device limit that is not a number
  is refused instead of saved as the old one.
- Client: removing its own device no longer fails, and the client no
  longer reconnects to take the slot back, when the node ends the session
  before the request's write returns.
- `veil update apply` no longer installs an older release than the one
  running (a development build needs `--force`), and `--cosign` verifies
  the Sigstore bundles releases publish instead of failing on every
  input.
- Installer: the VPS wizard's probe works (it sent the SSH user under the
  wrong name), and the app loads in a plain browser (`npm run dev`)
  instead of failing on the missing desktop window.

### Security

- Panel: CSV exports of users and of the audit log write a text cell
  starting with `=`, `+`, `-`, `@`, a tab, a carriage return or `'`
  behind a `'`, so a spreadsheet does not run it as a formula; a failed
  sign-in records whatever username was typed. Import removes the quote.
- Node: a profile's Reality target must be a public address. The node
  resolves the target when a profile arrives and its listeners check
  every connection they splice, so a name pointed at the node later
  cannot expose loopback services, cloud metadata or the local network.
  Targets in the YAML stay unrestricted.
- Node: client egress, like webhooks and Reality targets, refuses IPv6
  addresses that carry an IPv4 one a gateway would reach unchecked
  (6to4, Teredo, local-use NAT64 and IPv4-compatible), and well-known
  NAT64 addresses whose IPv4 address is not public, unless
  `allow_private_targets` is on.
- Node: a remote update installs only a newer release whose checksum and
  Sigstore signature by the release workflow verify, and remote logs
  redact every client address (but loopback and wildcard) and the value
  of any key ending in `secret`, `token` or `password`.
- Panel: guesses at the code that confirms a new authenticator app count
  against the sign-in limits.
- Panel: workspace admins see no node's address, load, traffic, setup,
  multiplier or cap, and no node rate on the overview.
- Panel: the audit log records a webhook's URL as its origin only,
  since services such as Slack and Discord put a token in the path, and
  `audit:read` can be given to API tokens.
- Panel: the last second factor is checked in the transaction that
  removes one, so two removals at once cannot leave an admin without a
  factor while the panel requires one, and requiring two-step
  verification signs out the admins without a factor in the same write.
- Panel: the audit log records changes to the OIDC provider's name,
  scopes and claims; the client secret only as changed.

## [0.8.1] – 2026-12-09

### Fixed

- Desktop: switching tabs no longer flashes the previous tab over the
  new one; the old tab fades out and stays out before the new one fades
  in. The connect column in a narrow window holds the same way.
- Mobile: moving between screens no longer flashes the light window
  background between the outgoing and incoming screen.

## [0.8.0] – 2026-12-08

### Added

- Desktop: the window moves between its states. Connecting washes the
  connect column green, the tab underline slides to the chosen tab,
  pages slide in and back out, and dialogs, menus, the server picker
  and the snackbar fade and scale in and out. With reduced motion only
  the fades are left; a webview without view transitions switches at
  once as before.
- Mobile: screens slide in from the side they are opened from, the
  connect screen washes green as the tunnel comes up, the timer, stats
  and device list fade in and out with the tunnel's state, and the
  segmented buttons' selection fades across. The system's reduce-motion
  setting is followed.
- Panel: a tab's page fades in when opened, and the underline grows
  under the new tab.

### Changed

- Panel: the Nodes table's column is named Groups.

## [0.7.0] – 2026-12-08

### Added

- Panel: a node can be in several groups and serves the users of each.
  The Nodes page edits a node's groups in a dialog; the API takes and
  returns `group_ids` for nodes instead of `group_id`. Apps list such a
  node once and show it under each of its groups; apps before 0.7.0
  show it under its first group only. Update the panel and
  the nodes together: a node older than the panel lists a shared node
  twice to the apps.

## [0.6.0] – 2026-12-08

Update the apps before the nodes and the panel. The default limit of 3
devices applies to existing users too, and an app that predates it
announces no device, so a node with a limit refuses it. For the same
reason, update bridges before the exits they connect to.

### Added

- Panel: server groups. A node belongs to one group and a user to
  several; the migration puts every node and user into "Default". The
  Groups page also holds the panel's defaults (the group for new users
  and the device limit), and a node's group can be chosen and changed on
  the Nodes page.
- Panel: a device limit per user, a number, unlimited, or the panel's
  default (3). Each user has a list of devices with Remove. The
  selects and date pickers are now the UI SDK's, not the browser's.
- Links: a `veil://` link carries every node of the user's groups, and
  the list refreshes over the connection. An old single-node link keeps
  working and upgrades itself the first time it connects to a panel
  node.
- Device limit: apps announce a device ID, a hash of the platform ID and
  the user's key, so the platform ID never leaves the device. A device
  over the limit gets a limited session with no traffic and can list and
  remove devices; removing the current one signs it out, and a device
  waiting at the limit gets in within 30 seconds of a slot freeing up
  anywhere. The tunnel keeps capturing traffic meanwhile, so IPv4
  traffic is paused rather than leaking; the desktop tunnel does not
  capture IPv6. A bridge announces itself to its exit as one device,
  "<hostname> · bridge".
- Apps: a group picker (Auto or one group, with an optional pinned
  node). The client picks a node by latency and load, fails over to the
  next, and shows a "no servers" state when the list is empty. Settings
  has a Devices page.
- libveil and the Rust SDK: `veil_set_device`, `veil_list_devices`,
  `veil_remove_device` and `veil_last_error_code`, the events
  DeviceLimit (7), ProfileUpdate (8) and NoNodes (9), and group and node
  traffic options.
- Android's default excluded apps now include tax, government and more
  bank apps, such as "Мой налог", so they see the user's real address.

### Changed

- A link now names every node, so apps from before this release cannot
  read a new multi-node link and report "no server key". Users need to
  update the app.
- Desktop: routes around the tunnel are added only for literal IPv4
  addresses; a server's hostname is resolved to /32 routes.

### Fixed

- Desktop and mobile: sign-out forgets the saved start request, and a
  late device-limit answer no longer sticks after the device is admitted.

### Security

- A profile update carries the user's key, so the apps, libveil and the
  CLI keep it out of their logs.

## [0.5.0] – 2026-12-07

### Added

- Apps: a Transport choice in Settings for servers that offer more
  than one (Auto, Reality, QUIC). Auto races them as before; a choice
  connects over that transport only.

### Fixed

- Client: a server that accepts the connection and then never answers
  no longer leaves the app on "Connecting" for good. The handshake now
  gives up after 10 seconds with "no answer from the server".
- Client: a transport that connects but then carries nothing, as QUIC
  does on some Russian mobile networks, no longer wins every reconnect.
  It is tried only after the other transports fail, until a session
  stays up.
- Bridges: the link from a bridge to its exit holds back a silent
  transport the same way.

## [0.4.1] – 2026-12-07

### Fixed

- Opening the panel while signed out no longer shows the empty
  Users page before the sign-in form. The panel now sends a signed-out
  visitor to `/login` and a signed-in one from `/login` to the Users
  page, so the first screen is the right one.

## [0.4.0] – 2026-12-07

### Added

- The panel, `veil panel serve`: one web console for many nodes. It
  holds the users with their keys, quotas and expiry dates, and the
  list of nodes. Usage is added up across nodes, so a 50 GB quota is
  50 GB in total, and quotas reset on the first of each month (UTC).
  The Users page shows live throughput and the month's usage, and
  gives each user's `veil://` link and QR code for the node you pick;
  the Nodes page shows each node's health, version and last poll. The
  interface comes in light and dark with a phone layout, and loads
  nothing from other hosts. Sign-ins are managed with
  `veil panel admin create` and `admin passwd`, and each address gets
  5 sign-in attempts a minute, with failed sign-ins from all addresses
  paced to 2 a second. The panel takes its
  certificate from Let's Encrypt (`--acme-email`) or from files
  (`--tls-cert`, `--tls-key`), or makes a self-signed one that nodes
  pin, and `--ui-listen` keeps the interface on a local address. Users'
  private keys are encrypted at rest with a key the panel creates on
  first start.
- Nodes join a panel. The panel's Add node dialog gives a join command
  that works once within 24 hours, and `veil serve --join <token>` (or
  `VEIL_JOIN_TOKEN`) trades it for a credential saved at the new
  `panel_credential_path`. Later starts keep the saved credential and
  use the token only if the panel refuses that credential, which is how
  a node removed and added again comes back, or if the token names
  another panel, which moves the node there. A joined
  node polls the panel over HTTPS every few seconds and opens no new
  port. It keeps serving on the last state it received while the panel
  is unreachable, and closes a user's open sessions when the
  panel revokes them, expires them or finds them over quota, and when
  the monthly reset arrives, so they reconnect counting from the new
  month. Only the panel changes a joined node's users, their status
  included. The new
  `public_host` names the host links point at when a transport listens
  on a wildcard address. Once a node has joined a panel,
  `veil user` commands that change users refuse to run.
- Installer: the SSH install command takes an optional panel join
  token. It writes the token to a root-only file the systemd unit loads
  as `VEIL_JOIN_TOKEN`, so the token stays off the command line, and
  adds `panel_credential_path` to `server.yaml`; a blank token installs
  a standalone node. The wizard does not run the SSH install yet, so it
  shows no field for the token.

### Removed

- `veil admin` and the per-node admin page it served, together with
  the installer's screens for managing a deployed server. To move over,
  run `veil panel serve`, add your users there, and join each node
  with the command from Add node (`docs/INSTALL.md`, steps 2b and 2d).
  On its first sync a node replaces its own users with the panel's, and
  the panel issues every user a new key, so hand out the new links.
  Nodes that stay standalone keep `veil user`.

## [0.3.1] – 2026-12-06

### Changed

- The desktop, iOS and Android apps have an icon of their own: a V cut
  into bands, each slightly shifted, on a dark tile. Android gets an
  adaptive icon with a themed variant, and its splash screen shows the
  mark centred instead of a stretched image. The source SVGs are in
  `docs/assets/brand/`.

### Fixed

- Desktop: the connect state no longer shows a scrollbar for a short
  heading such as "Not connected".

## [0.3.0] – 2026-12-06

### Added

- libveil keeps a session log on the device, in memory and, once the
  host names a file, in that file across runs (`veil_set_log_path`,
  `veil_log_snapshot`); the host adds its own lines with
  `veil_log_message`. It never holds private keys, share links or
  the destinations of user traffic. `veil_last_error` tells the host
  why a config was rejected or a session did not start. libveil no
  longer writes its log to stderr.
- libveil sends `VEIL_EVENT_STOPPED` (6) when a session ends on its own
  rather than through `veil_stop`, with the reason in its message and
  in `veil_last_error`, so the host can take its tunnel down.
- Mobile: a server is added from a `veil://` link opened from another
  app, from the clipboard ("Paste from clipboard", which replaces the
  text field) or from the admin panel's QR code ("Scan QR code"). The
  app lists every address the link dials, says when another app opened
  it, and asks before adding it; a damaged link (including one that
  names a field twice in different case), one without the user's
  private key or an old `veil://reality?…` link is refused with the
  reason.
- Desktop keeps the session log in its app data directory, and
  Settings → Export log saves it to a file you pick.
- `veil_set_traffic_options` (Rust SDK: `Veil::set_traffic_options`)
  sets the user's traffic shaping (mimicry profile) and cover traffic
  (decoy) on a handle, over the profile's own.
- Mobile: while traffic flows, the session log gets one line every
  10 s with the tunnel's packet and byte rates, the process's CPU use,
  Go GC and memory figures, and the transport path's RTT, windows and
  retransmissions (TCP_CONNECTION_INFO, TCP_INFO or quic-go), naming
  no address.
- The session log's "transport cipher" line gives the device's AES-GCM
  speed (`aes_gcm_mb_s`), measured once per process, which shows
  whether crypto runs in hardware.

### Changed

- Server TCP transports (Reality, WSS) ask for BBR on every connection
  and stop taking writes once about 128 KiB sit unsent in the kernel
  (`TCP_NOTSENT_LOWAT`). One TCP connection carries a whole session,
  and on a Wi-Fi path with 0.3% loss cubic held it at 50 Mbit/s where
  the line gave 300; BBR reaches the line. Data queued behind a
  download no longer delays every other stream by up to the 4 MiB send
  buffer. The server logs which algorithm its connections get and
  warns when the kernel offers no BBR (load `tcp_bbr`). Clients tune
  their outer connection the same way: the unsent threshold on iOS,
  macOS, Android and Linux, and BBR where the Linux or Android kernel
  allows it, so an upload no longer queues megabytes ahead of
  everything else the phone sends.
- iOS: libveil reads and writes the packet tunnel's utun socket itself,
  as WireGuard for iOS does, instead of taking every packet through a
  Swift callback; `veil_mobile_start_with_tun` serves iOS as well as
  Android. On both, the netstack's MTU is the tunnel's 1380 instead of
  1500.
- The client no longer starts every transport at once and keeps the
  quickest handshake, which made QUIC (one round trip) beat the faster
  Reality almost every time. It now tries them in link order, Happy
  Eyeballs style: the next transport starts 250 ms after the previous
  one, or at once when an attempt fails, and the first to connect
  carries the session.
- The desktop app is rebuilt in the mobile app's design. A wide window
  keeps the connection on the left, in a pane that turns green while
  connected, with servers, settings and the session log in tabs beside
  it; below 720 px wide it becomes the phone layout. It uses the
  system's font and follows the system's light or dark theme, and the
  window has the system's own title bar. Networks that bypass the VPN
  are a list you add to and remove from, checked as you type them.

### Removed

- libveil: `veil_ne_start`, `veil_ne_ingest_packet` and
  `VeilEmitPacketCallback`, the iOS packet-callback API.
- Desktop: the transport choice and Show notifications settings. The
  transport choice only changed a label, and nothing sent
  notifications.

### Changed

- Mobile: a new interface built from Material 3 parts, in light and
  dark after the system. One screen replaces the tabs: the state in
  large type (Not connected, Connecting with its stage, Connected with
  the session time, or Couldn't connect with core's reason and Export
  log), then speed and latency, the server, and one button. While
  connected the whole screen turns green. The gear opens Settings and
  the server row opens Profiles, where a server is chosen, deleted from
  its menu or added. On Android, "Connect automatically" opens the
  system's VPN settings for Always-on VPN, which reconnects with the
  server and settings of the last connect. Headers no longer slide
  under the status bar, and the broken icon on Android is gone.

### Fixed

- `veil user show-config` prints a share link only with
  `--client-key-b64`: a link without the user's key is one libveil and
  the apps refuse.
- iOS: the app no longer asks for VPN permission at launch, only on the
  first connect.
- A mobile session whose server connects but never completes the
  handshake now ends at the 45-second limit instead of hanging.

- iOS: AES-GCM (TLS and the AES transport cipher) runs on the CPU's AES
  instructions. Go detects no CPU features on iOS, so it fell back to
  software AES and one core capped the tunnel; the iOS build now uses a
  copy of Go whose feature detection covers iOS
  (`clients/mobile/scripts/go-ios-cpu-detect.sh`).
- macOS and iOS: the Reality and WSS connection asks for 4 MiB socket
  buffers before connecting (halving down to 1 MiB if the kernel
  refuses). iOS kept the receive window of the Network Extension's
  socket at a few hundred KB, which capped the tunnel at that window
  per round trip. The session log gives the buffer sizes each session
  gets ("transport socket buffers"); Linux, Android and Windows keep
  their own autotuning.
- Desktop and mobile: the Traffic shaping and Cover traffic settings
  reach the core; before, they were saved and ignored. Both default to
  off, and settings saved before this start with both off once. The
  "msg" choice is the core's "messaging" profile. Mobile drops the
  Auto-connect and Notifications switches, which did nothing.
- A `veil://` link carries only the server's endpoints and key and the
  user's inline key. A link that also set the SOCKS listener, a key
  file path, decoy or mimicry no longer imposes them on the client, and
  links no longer export them. `veil connect --link` keeps the key in
  `veil-client.key` when the link has no inline key.
- Android: a TUN that tun2socks cannot start on no longer exits the
  app; the start fails with the reason.
- Android: the app says "Connected" only once the server handshake is
  done, instead of staying on "Connecting…"; it shows the connect stage,
  core's error text while retrying, and speed, transport and latency
  once connected. Disconnect also cancels a connect.
- Android: a session that fails to start or ends on its own takes the
  VPN down and shows why, instead of leaving a VPN up that traffic
  bypasses. Another VPN app taking over shows "VPN was turned off:
  another VPN app took over".
- Android: Export log shares the session log, and the libveil version is
  reported.
- Desktop: a rejected link or a failed start shows libveil's reason
  instead of a bare "create: invalid config"; veil-rs errors carry
  that text.
- The session log file moves to `<path>.1` as soon as it reaches 1 MiB,
  not only when it is opened, so a tunnel that runs for days no longer
  grows it without bound. A file that stops taking lines is noted once
  in the in-memory log.
- An old `veil://reality?…` link is refused with "this is an
  old-format link; ask for a new one" on every client, instead of a
  base64 error.
- Android: a connect that gets no handshake with the server in 45 s
  gives up and shows core's last retry error, as iOS does, instead of
  retrying forever. libveil now ends such a mobile session itself.

## [0.2.1] – 2026-12-04

### Added

- Releases carry a signed Android app, `veil-android.apk`, built from the
  tag and signed with the Veil release key, with a cosign bundle. Its
  version is the tag's (v0.2.0 → 0.2.0, version code 2000).

### Fixed

- Admin panel: share links work. The panel built `veil://reality?addr=…`
  links that no client parses and that lacked the user's private key, so
  clients failed with "invalid config". A link is now built by the server
  in the `veil://` format the clients read and shown once, when the user
  is added; "Share link" issues a new one by rotating the user's key.

## [0.2.0] – 2026-12-04

### Added

- Android: an "Apps that bypass the VPN" settings page lists the installed
  apps with a search; the apps switched on are passed to `start` as
  `excludedApps` and kept out of the VPN with `addDisallowedApplication`,
  independently of the Russian-sites setting. On first launch the installed
  apps from a built-in list of popular Russian apps (Ozon, Wildberries,
  Sber, T-Bank, VTB, Alfa, Gosuslugi, VK, Yandex, Avito, Mail.ru, MAX and
  others) are switched on; later launches leave the user's choice alone.
  Apps are listed through a `<queries>` launcher intent, not
  `QUERY_ALL_PACKAGES`.
- Android: a "Russian sites bypass the VPN" setting, on by default, sends
  `preset:ru` to the core, which routes the TUN flows of Russian networks,
  and of Russian names in TLS SNI or HTTP Host, around the tunnel. Direct
  sockets are handed to `VpnService.protect` before they connect; one the
  VPN refuses to protect takes the tunnel. No OS routes are added, so it
  works the same below Android 13. The setting is locked on while the server
  requires Russian sites direct.
- iOS: Russian sites bypass the VPN. The Packet Tunnel extension routes its
  TUN flows through the client router, so flows to Russian networks, or whose
  TLS SNI or HTTP Host is a Russian domain, leave from the extension's own
  sockets, which iOS keeps out of the tunnel. The app's `start(configText,
  { ruDirect })` stores the toggle in the tunnel's provider configuration
  (on by default) and the extension adds `preset:ru` to the direct rules.
- The mobile client builds: `clients/mobile` now carries the Android Gradle
  project and the iOS Xcode project (app plus Packet Tunnel extension), and
  the `Mobile` workflow compiles libveil from core for both platforms, builds
  a debug APK (uploaded as an artifact) and an unsigned iOS app on every
  change to the app or core. The app moves to Expo SDK 58.
- `preset:ru` now also works in network lists: it expands to the IPv4 and
  IPv6 networks RIPE NCC has allocated or assigned to Russia (about 8,700
  and 2,200 aggregated CIDRs). A bridge with `direct_cidrs: [preset:ru]`
  sends Russian IPs direct. The list is generated from RIPE NCC
  delegated-extended stats by `core/internal/route/rugen` and refreshed
  before each release; address lookups binary-search it.
- Servers can refuse destinations: `deny_domains` and `deny_cidrs` (top
  level of the server config, `preset:ru` supported in both) list domain
  suffixes and networks the server never dials, so services that
  blacklist foreign IPs never see the exit's address. Networks are checked
  on every address a name resolves to and every address the server is
  about to connect to, even with `allow_private_targets` on, so neither a
  raw IP nor a name on any TLD leads it into a denied network; a name with
  any address in a denied network is refused whole. Matching TCP and UDP streams,
  including those of sessions a bridge tunnels in, are closed at once and
  logged at info level with the user, the matching rule and, for a name,
  the target; addresses go to the debug level only. Rule matching ignores any number of trailing dots and IPv6
  zones, so `test.ru..` cannot slip past `ru`. An unknown preset or a
  malformed network stops the server at startup; both lists are empty by
  default.
- `client.yaml` takes a `routing` block with `direct_domains` and
  `direct_cidrs` (presets such as `preset:ru` included). The SOCKS5
  proxy dials matching CONNECT targets and UDP ASSOCIATE destinations
  itself, from the user's own address, instead of sending them through
  the tunnel; everything else goes through the tunnel as before. Each
  UDP destination is routed on its own, so one association can mix
  direct and tunnelled traffic. `veil://` links never carry the
  block, and a bad rule stops the client at startup. See
  [docs/INSTALL.md](docs/INSTALL.md#3e-send-some-sites-around-the-tunnel-optional).
- The desktop client has a "Russian sites bypass the VPN" switch under
  Settings → Routing, on by default. While it is on, a connection hands
  the core `preset:ru` for both direct lists, so in SOCKS5 mode Russian
  sites open from the user's own address. A change takes effect on the
  next connect. Embedders get the same through the new libveil call
  `veil_add_direct_rules` (Rust SDK: `Veil::add_direct_rules`), which adds
  rules to a profile, `veil://` link or YAML, before `veil_start`.
- A server now tells clients its `deny_domains` and `deny_cidrs` in the
  handshake (a new message 2 capability, PROTOCOL.md §3.7). For every
  preset the client knows among them (`preset:ru`), the client always dials
  the preset's targets itself, on top of its own `routing` rules, so they
  work instead of being refused. The server's own domains and networks
  never steer the client, so a hostile server cannot pull traffic out of
  the tunnel; those targets are only refused. No setting turns the presets
  off: in the desktop client the "Russian sites bypass the VPN" switch
  shows as on and locked while connected to such a server, and
  `veil_get_metrics` reports `direct_required`. A relay bridge advertises
  its own lists; a tunnel bridge passes the exit's through. Older clients
  ignore the lists and are still refused by the exit. The lists must fit
  the handshake (about 2.9 KB), so a server with a longer one refuses to
  start and suggests presets.
- Windows TUN mode honours the direct rules too, decided in the core
  rather than by OS routes. Connections to direct networks open directly
  at once. TCP connections to web ports (80, 443, 8080, 8443) wait up to
  300 ms for their first bytes and go direct when the TLS SNI or HTTP/1
  `Host` matches a direct domain, so a `.ru` site behind Cloudflare sees
  the user's own address; anything unparsed takes the tunnel. Every other
  port, and UDP, is routed by address at once. Direct sockets are bound
  (`IP_UNICAST_IF`) to the interface holding the best default route
  outside the Wintun adapter.

### Changed

- uTLS moves to current `master`: the default ClientHello is now Chrome 155
  (was 133), and `firefox` / `safari` are Firefox 148 / Safari 26.3 (were
  120 / 16.0), all with the X25519MLKEM768 key share current browsers send.
- `fingerprint: rotate` picks only from those three; it no longer draws
  Edge 85 or iOS 14. `edge` is now an alias of `chrome` (Edge sends
  Chrome's hello). `ios` is still iOS 14: uTLS has nothing newer.
- HTTP requests sent over these connections (WSS upgrade, decoy traffic,
  the browser-like fetch on a spoofed Reality handshake) carry the
  User-Agent of the browser the ClientHello imitates, derived from the
  uTLS preset, instead of hard-coded Chrome 126 / 133 strings.
- The `core` module now requires Go 1.27 or newer (was 1.26), which
  matters to anyone importing `core/pkg/vtransport`. The current uTLS
  presets need it.

### Fixed

- The Android JNI `nativeStop` binding no longer exports two C parameters
  named `_`, which stopped `jni_android.go` from compiling.
- `veil user show-config > client.yaml` writes a valid config. The share
  link used to follow the YAML on stdout as a bare `veil://…` line, so
  `veil connect` failed with "could not find expected ':'". The link now
  goes to stderr and still shows in the terminal.
- The release workflow no longer fails at signing when the Docker job
  finishes first: it downloads only the `veil-*` and `libveil-*`
  artefacts, not the Docker build record it cannot extract.
- Every signed file reaches the release. Overlapping upload globs sent
  each `.sigstore` bundle and SBOM twice in parallel, and the replacing
  upload could delete the first: v0.1.2 at first lacked the bundles for
  `veil-linux-amd64` and `libveil-windows-amd64.dll` and every SBOM.
- CI and release runs that GitHub cancels for lack of a hosted runner
  ("The job was not acquired by Runner", mostly macOS arm64) are
  rerun automatically, at most twice. Before, they stayed red, and a
  release could ship without one platform's desktop assets.
- A SOCKS5 UDP association now ends as soon as its control connection
  closes or the client stops, instead of up to 90 seconds later, and a
  flow to one destination closes after 90 seconds without traffic, as
  documented. Before, flows stayed open for the whole association.
- Replies from an IP destination of a SOCKS5 UDP association keep
  naming that destination after the association has sent elsewhere;
  before, the next datagram to another destination could overwrite it.

## [0.1.2] – 2026-12-03

### Fixed

- Desktop bundles now carry the release tag's version. v0.1.1 shipped
  bundles still versioned `0.1.0-alpha.6`, so the in-app updater kept
  offering 0.1.1 to installs that already had it.
- Windows desktop builds no longer fail on pre-release tags: the MSI gets
  a numeric version (`0.1.0-alpha.6` → `0.1.0.6`). This is why v0.1.1
  had no Windows desktop assets.
- Linux desktop builds ship `libveil.so`: the AppImage bundles it and the
  deb/rpm install it to `/usr/lib`. Before, AppImage bundling failed (no
  Linux desktop assets in v0.1.1) and the deb would not have started.
- Sessions on Windows over a LAN or loopback never got an RTT sample: the
  round trip fit inside one tick of Go's coarse Windows monotonic clock,
  read as 0 and was discarded. The client showed no latency, and bridges
  could not rank such upstreams by RTT.
- macOS desktop builds ship `libveil.dylib` in `Contents/Frameworks`. The
  v0.1.1 app referenced a bare `libveil.dylib` that was not in the bundle,
  so it could not start on a machine without that library installed.
- Each tag builds the desktop client once: the superseded
  `desktop-client.yml` workflow, which uploaded stale-version bundles
  next to the real ones, is gone.

### Security

- Builds use Go 1.27.4 (`toolchain` in `core/go.mod`; CI and the Docker
  image follow it). Go 1.25.0, which CI used before, carried reachable
  vulnerabilities in `net/http` and `crypto/x509`, among others.
- Upgraded modules with reachable vulnerabilities: `x/net`, `x/text`,
  `quic-go`, `grpc`, `brotli`, `klauspost/compress`, the sigstore/TUF
  update-verification chain and `gorilla/websocket` (via tun2socks).

### Changed

- The `core` module now requires Go 1.26 or newer (was 1.25), which
  matters to anyone importing `core/pkg/vtransport`.

## [0.1.1] – 2026-11-30

### README, screenshots, infographics

- New README: banner, highlights, real screenshots of the desktop client and
  the admin web UI, infographics (benchmarks vs Xray, single-flow vs RTT,
  bridges vs L4 forwarding, anti-DPI matrix, architecture). The long phase
  list moved to [docs/ROADMAP.md](docs/ROADMAP.md).
- `tools/readme-art/generate.py` regenerates the SVGs (light + dark themes,
  CVD-checked palette); `tools/screenshots/` renders the UIs headlessly
  (the desktop app against a mocked Tauri runtime).

### Fixed — clients and admin UI (found while taking the screenshots)

- Desktop: the throughput chart was always pinned to the ceiling. Every new
  rate was normalised against already-normalised samples, so each sample was
  its own peak.
- Mobile: throughput was clamped to 10 MB/s, both in the chart and in the
  number on screen.
- Admin web UI: the "Aggregate throughput" chart showed one-second spikes
  every 30 s and an invented upload series (18 % of download). It now averages
  each persisted usage batch; usage is flushed every 10 s instead of 30 s.
  "Active sessions" was really active users and is relabelled. Byte figures
  used binary maths with GB/TB labels: a 300 GB quota read "279.4 GB". They
  are now decimal (SI).
- Docs referred to a non-existent `veil user link`; the command is
  `veil user show-config`.

### Bridges — see [docs/BRIDGES.md](docs/BRIDGES.md)

- **Native bridges with multiplexed upstreams.** A server with
  `upstreams` keeps `connections` (default 2) long-lived sessions to
  each exit and carries every user flow as a stream inside them —
  30 users cost 2 bridge→exit TCP connections instead of 30 with an
  L4 forwarder (nginx stream / socat / DNAT).
- **tunnel mode** (blind bridge): whole client sessions are forwarded
  still encrypted end to end as TUNNEL streams (new stream type 0x03);
  the exit authenticates users, and the bridge sees neither keys nor
  destinations. On Reality the bridge tells clients of different exits
  (and its own local clients) apart by their auth secret.
- **relay mode** (terminating bridge): flows go on to the exit, with
  `routing.direct_domains` / `direct_cidrs` (incl. `preset:ru`) dialed
  straight from the bridge.
- Strategies `least-rtt` (default), `failover` and `round-robin` across
  exits; per-session reconnect with backoff and stall detection;
  failover of new flows to surviving sessions or exits.
- Security: servers no longer let clients reach loopback, private,
  link-local (cloud metadata) or CGNAT addresses — checked after DNS
  resolution (`allow_private_targets: true` restores the old
  behaviour). Target addresses are no longer logged at WARN.

### Anti-detection (TSPU, Russia) — see [docs/RUSSIA.md](docs/RUSSIA.md)

- **Reality certificate shaping:** the certificate shown to
  authenticated clients now matches the real target's key type and
  chain size (it was a 0.5 KB ECDSA certificate whose length gave the
  server away). TLS 1.3 only, ALPN h2.
- **Active-spoofing defence:** the forged certificate is bound to the
  deployment secret. If a middlebox answers the handshake with the real
  site's certificate, the client behaves like a browser (plain
  `GET /`) instead of sending Veil bytes.
- **Handshake padding:** the three Noise XK messages are randomly
  padded. They used to have fixed 34 / 50 / 66-byte lengths.
- **Early-frame padding** of each stream's first frames in both
  directions against TLS-in-TLS fingerprinting.
- **Stall detector:** the TSPU "16-20 KB" TCP block (connection
  silently frozen) is detected in ~8-10 s instead of 60 s. The client
  explains the likely cause.
- `fingerprint: rotate` for Reality (random realistic browser per
  connection); `random`/`randomized` rejected for Reality — 75% of
  randomised hellos lack TLS 1.3.
- All changes are wire-compatible with earlier releases in both
  directions.

### Performance — data path overhaul

Measured with [`tools/bench`](tools/bench/README.md) on loopback; see
[docs/PERFORMANCE.md](docs/PERFORMANCE.md) for methodology and the
full comparison with Xray VLESS + REALITY + Vision.

- **Zero-allocation record path.** Frames are sealed and opened in
  place inside pooled buffers; the per-record allocations of the old
  path (decrypt output, frame struct, nonce slice inside flynn/noise)
  are gone — 0 allocs/op in the session benchmarks, down from 33–53.
- **Group-commit write coalescing.** Concurrent streams' records are
  batched into one transport write without a Nagle timer; on Reality
  the TLS records of a batch go out in one syscall ("cork").
- **AES-256-GCM transport cipher** negotiated inside the Noise XK
  handshake when both peers have hardware AES (ChaCha20-Poly1305
  otherwise). Wire-compatible with earlier releases in both
  directions — see [PROTOCOL.md §3.7](docs/PROTOCOL.md).
- **Flow control that scales with the path.** WINDOW_UPDATE is sent
  per quarter window instead of per data frame, and each stream's
  window auto-tunes from 256 KiB up to 16 MiB using keep-alive RTT
  measurements. Single-flow throughput through a 50 ms RTT path went
  from ~40 Mbit/s (the old window never actually grew) to ~1.4 Gbit/s.
- **Lazy receive buffers.** The per-stream 256 KiB ring that was
  allocated up front is replaced by an on-demand chunk queue with
  zero-copy hand-off of large payloads; idle streams hold no buffers.
- **Idle connections hold no read buffers** (new `internal/relay`):
  server forwarder and client SOCKS5 front-end read through a pooled
  buffer that is released before parking on the netpoller.
- **TUN mode skips the loopback SOCKS5 hop**: tun2socks flows (Android,
  iOS, Windows Wintun) open session streams in-process.
- Per-connection INFO logs on the server data path demoted to DEBUG.

### Added

- Keep-alive PING with RTT measurement and dead-peer detection
  (sessions silent for 60 s are torn down and the client reconnects).
- Live client metrics in `veil_get_metrics` / SDKs: `connected`,
  `transport`, `remote`, `cipher`, `rtt_ms`, `uptime_s`, `streams`,
  `reconnects`, `rate_tx_bps`, `rate_rx_bps`.
- Desktop client shows real latency, open-stream count and the
  negotiated cipher (previously placeholder values).
- `veil connect --stats 10s` prints a periodic status line; the
  once-per-second traffic event no longer floods the CLI log.
- `authorized_keys` is hot-reloaded — adding a client no longer needs
  a server restart.
- `VEIL_PPROF_ADDR` (loopback pprof) and `VEIL_LOG_LEVEL` for the CLI;
  `VEIL_CIPHER=chacha|aes` to force the transport cipher.
- Stream read/write deadlines (`net.Conn` semantics).
- `tools/bench` reproducible benchmark harness.
- Installer: optional kernel network tuning (BBR + fq, 16 MiB socket
  buffer ceilings) in `/etc/sysctl.d/99-veil.conf`.

### Fixed

- The session dispatcher could end up flushing other streams' queued
  writes (via PONG / STREAM_CLOSE), stop reading the socket meanwhile,
  and — with a peer doing the same and both TCP buffers full —
  deadlock. Dispatcher control frames now never block or flush inline.
- Keep-alive dead-peer detection stalled during a wedged upload
  (PING waited behind the full write queue).
- `Stream.Write` blocked forever when a peer advertised a window
  smaller than the silly-window floor.
- Bytes relayed after a session's final quota flush were not persisted.
- QUIC listener failures are sticky instead of leaving `Accept` blocked.
- Client reconnect loop retried with no backoff when the server
  completed the handshake and then closed the session (e.g. a key not
  yet in `authorized_keys`): hundreds of attempts per second.
- QUIC listener: one client that completed the QUIC handshake but
  never opened a stream blocked the accept loop, and its error then
  stopped the transport permanently.
- Fan-in and Reality listeners stopped accepting forever after a
  single transient `Accept` error (e.g. EMFILE); they now back off
  and retry.
- No handshake timeout on the server (Noise XK and Reality TLS):
  stalled connections pinned goroutines indefinitely.
- A peer overrunning its flow-control window could stall the shared
  frame dispatcher for every stream; now only that stream is aborted.
  Hostile `Initial Window` values are clamped.
- Session teardown surfaced to stream readers as a clean EOF, so
  relays could hang on the other direction.
- Datagram length prefix overflowed for a 65 536-byte datagram.
- STREAM_OPEN IPv4/IPv6 targets aliased the receive buffer.
- Data race on the per-user accountant's flush timestamp; per-byte
  accounting no longer takes a global mutex.
- Reality transport ignored the configured uTLS `fingerprint`.
- README quick start and `deploy/docker/server.example.yaml` used a
  configuration format the server no longer accepts.

## [core/v0.1.0] – 2026-07-12

### Added

- `core/pkg/vtransport`: public, stable facade over the Reality
  transport (uTLS ClientHello with an HMAC auth tag in the SessionID,
  probe splicing to a real origin), so other Go modules can front their
  own protocol with it.

## [0.1.0-alpha.2 – 0.1.0-alpha.6] – 2026-05-12

Release-pipeline iterations on top of alpha.1.

### Added

- Desktop: in-app updates via `tauri-plugin-updater` with signed
  bundles and a `latest.json` manifest.
- Desktop: system-wide TUN is the default mode; SOCKS5 stays available
  as a fallback.

### Fixed

- Session stream ring capped at 256 KiB and grown on demand up to 1 MiB.
- Release CI: libveil asset names, manifest built from partial
  platform matrices, live version label in the desktop client.

## [0.1.0-alpha.1] – 2026-05-12

### Added — protocol and transports

- **VWP/1 wire protocol** with binary frame codec (`internal/frame`),
  AEAD-secured channel over Noise XK (`internal/session/secure`),
  multiplexed streams with per-stream flow control
  (`internal/session/{session,stream}`).
- **QUIC transport adapter** (`internal/transport/quictr`) — the
  Phase 0/1 default; uses `quic-go/quic-go` as a dependency.
- **WebSocket-over-TLS transport** (`internal/transport/wsstr`) —
  TCP+TLS+websocket carrying VWP/1; the natural pair for uTLS
  fingerprint mimicry and for CDN-fronted deployments.
- **TLS-Reality transport** (`internal/transport/realitytr`) —
  client embeds an HMAC-derived auth tag in the TLS SessionID;
  server proxies all unauthenticated traffic transparently to a
  configured target SNI so probes see the real third-party site;
  authenticated clients short-circuit into a Noise XK session
  inside a forged-cert TLS termination.
- **HTTP/3 MASQUE transport** (`internal/transport/masquetr`) —
  functional implementation backed by `quic-go/masque-go` v0.3.
  Server is an HTTP/3 endpoint whose CONNECT-UDP handler forwards
  every datagram to a configured loopback inner-QUIC listener;
  client composes outer-QUIC + HTTP/3 + CONNECT-UDP + inner-QUIC
  in one Dial. End-to-end roundtrip test in
  `roundtrip_test.go`.
- **Multi-listen per transport** — one `transports[*]` entry can
  bind several IPs/ports via `listens: []string`.

### Added — anti-DPI layer

- **Dynamic regional SNI pool** (`internal/dpi/snipool`) of
  hand-curated top-rank domains across six regions, with
  Zipf-weighted selection and per-user FNV shards so distinct
  Veil clients on the same network draw distinct subsets.
- **uTLS browser ClientHello mimicry** (`internal/dpi/utlsdial`)
  for TCP-based transports, covering Chrome, Firefox, Safari,
  iOS, Android (OkHttp), Edge, plus randomized ALPN.
- **Cover-traffic decoy engine** (`internal/dpi/decoy`) — periodic
  real HTTPS GETs to the SNI pool from a uTLS-shaped client.
- **Statistical mimicry** (`internal/dpi/mimicry`) — outbound
  STREAM_DATA frames padded to a chosen profile's
  packet-size distribution and delayed by the profile's
  inter-arrival cadence (browse / video / messaging / search).

### Added — operator surface

- **SQLite-backed user store** (`internal/users`) with quotas,
  status flags, and admin-login table; pure-Go via
  `modernc.org/sqlite` (no CGO).
- **`veil user` CRUD subcommand** with add / list / revoke /
  restore / regen / delete / set-quota / set-expiry / show-config.
- **Embedded admin HTTP API + Web UI** (`internal/admin`) — REST
  endpoints over the user store, HTTP Basic auth backed by the
  admin_users table, vanilla-JS dashboard with sortable table and
  inline quota / expiry editors.
- **`veil admin serve` + `admin user-create` / `user-passwd`**.
- **`veil:// share-link URI`** (`internal/sharelink`) — one-line
  base64-of-JSON client config; printed by `veil user
  show-config`, accepted by `veil connect --link`.
- **Pluggable Authenticator** (`internal/auth`) — file or SQLite
  backend, selected by which config field the operator sets.
- **Per-user byte accounting and quota enforcement**
  (`internal/users/accountant` + `internal/forward`) — in-flight
  cutoff once a user crosses their monthly cap; status flips to
  `quota_exceeded`.
- **caddyserver/certmagic ACME** integration (`internal/acme`):
  declare a domain on a TLS-terminating transport plus a server
  `acme:` block, get auto-renewing Let's Encrypt certs.
- **`veil update` self-installer** (`internal/update` +
  `internal/cli/update`): GitHub Releases lookup, platform asset
  download, SHA-256 checksum verify, atomic binary replace
  (Unix rename / Windows aside-stage). `--cosign` flag adds
  Sigstore keyless signature verification on top of the
  checksum.

### Added — SDKs and libraries

- **C ABI** (`core/pkg/cgo` + hand-written
  `core/pkg/cgo/include/veil.h`): `veil_create / start / stop /
  destroy / get_metrics / version_string / free_string` with an
  event callback hook.
- **Rust SDK** (`sdks/veil-rs`) — RAII handle, typed enums,
  closure callbacks, hand-written FFI bindings (libc + serde +
  thiserror only).
- **Python SDK** (`sdks/veil-py`) — pure ctypes wrapper, no third-
  party deps, `with`-syntax context manager.

### Added — deployment

- **Docker Compose recipe** (`deploy/docker/`) — multi-stage
  distroless build, non-root user, persistent state volume, health
  check.
- **Deno Deploy edge worker** (`deploy/edge/deno/`) — TypeScript
  WSS-to-origin proxy in ~80 lines.
- **Fly.io edge worker** (`deploy/edge/fly/`) — Go in a distroless
  container; functionally equivalent to the Deno variant for
  operators who need the regions / bandwidth / debuggability Fly
  offers.

### Added — installer and clients

- **Tauri v2 installer** (`installer/`) — Vite + vanilla JS
  frontend on a Rust host. Three operator paths:
  - Docker compose generator: native file-save dialog emits a
    ready-to-`docker compose up` YAML.
  - SSH workflow: connect, auto-detect remote arch, fetch the
    matching `veil` binary from the latest GitHub Release, write
    `/etc/veil/server.yaml` and a systemd unit, enable + start
    + tail logs back. Backed by `russh` (ring crypto, no NASM
    on Windows).
  - Edge bundle generator: pick Deno Deploy or Fly.io; emit a
    folder of worker source + provider config + DEPLOY recipe,
    OR push the bundle straight to the provider's API via a
    paste-in personal-access token (`installer/src-tauri/src/edge_deploy.rs`).
- **Desktop client** (`clients/desktop/`) — Tauri 2 app linking
  the safe `veil-rs` SDK in-process. System tray, OS notifications,
  launch-at-login (`tauri-plugin-autostart`), profile manager
  (`tauri-plugin-store`), settings panel (autostart, mimicry,
  decoy, notifications), in-app update via the bundled
  `veil update --json` CLI. Close-to-tray rather than exit.
- **Mobile clients** (`clients/mobile/`, scaffold) — React Native
  (Expo bare) UI sharing the desktop UX, on top of platform-
  specific tunnel implementations:
  - Android: Kotlin `VeilVpnService` + JNI bridge in
    `core/pkg/cgo/jni_android.go`. The TUN fd
    `VpnService.Builder.establish()` returns is handed to
    `xjasonlyu/tun2socks/v2/engine`, which dials each TCP/UDP
    flow through the per-session SOCKS5 listener for full
    system-traffic interception.
  - iOS: Swift `NEPacketTunnelProvider` + host-app
    `VeilBridge` (`NETunnelProviderManager` wrapper) +
    `core/pkg/cgo/mobile.go` ingest/emit callbacks. The iOS
    pipe builds its own gVisor netstack via tun2socks's
    `core.CreateStack` with a `channel.Endpoint` LinkEndpoint;
    Ingest/emit hop between the netstack and packetFlow.

### Added — language SDKs

- **Node NAPI bindings** (`sdks/veil-node/`) — `@veil/node`
  package built with `napi-rs`. Wraps the safe Rust SDK; the
  libveil event callback is bridged through napi-rs's
  ThreadsafeFunction so the Go reporter goroutine can hand
  events to the Node event loop without touching the JS engine
  directly.

### Added — security and verification

- **Hand-written threat model** (`docs/THREAT_MODEL.md`) covering
  six adversaries, nine assets, and per-asset / per-adversary
  mitigations.
- **Architecture Decision Records** (`docs/architecture/`) for
  the initial tech choices, Reality, MASQUE, and edge backends.
- **Audit-prep document** (`docs/AUDIT_PREP.md`) — scope,
  primitives, code map, posture, prior-reviews ledger.
- **Go-native fuzz tests** for the binary parsers (frame codec,
  Reality ClientHello, share-link) plus a nightly CI fuzz job.
- **govulncheck** runs in CI on every PR.

### Added — release machinery

- **Tag-triggered release pipeline** (`.github/workflows/release.yml`)
  builds the cross-platform asset matrix (`linux/amd64,arm64`,
  `darwin/amd64,arm64`, `windows/amd64`), signs every artefact
  with cosign keyless via the workflow's GitHub OIDC identity,
  generates per-binary SBOMs via syft, and uploads everything to
  the matching GitHub Release.
- **Multi-arch container image** at
  `ghcr.io/redstone-md/veil:vX.Y.Z` and `:latest` published on
  every tag, with cosign signature on the manifest.
- **Distribution channels** — Homebrew formula skeleton at
  `deploy/homebrew/veil.rb` and Scoop manifest at
  `deploy/scoop/veil.json` (with checkver / autoupdate blocks);
  per-release update process documented in `docs/RELEASING.md`.
- **Tag-only triggers** for the heavy `installer.yml` matrix;
  main-branch pushes only run the cheap `ci.yml` lane to keep
  the project's CI minute budget bounded.

### Added — documentation

- **Product Requirements Document** (`PRD.md`) describing scope,
  phases, success metrics, and risks.
- **Protocol specification** (`docs/PROTOCOL.md`) — VWP/1 wire
  format, frame layout, transport adapters, mimicry profiles.
- **Install guide** (`docs/INSTALL.md`) — end-user walkthrough
  from build to first SOCKS5 tunnel.

### Changed

- Server config schema is multi-transport (`transports: [...]`)
  rather than single-transport. Each transport entry can bind
  several addresses via `listens: []`.
- Client config is multi-server (`servers: [...]`) with declarative
  fall-back order; the dialer probes entries in declaration order.
- The `connect` CLI is a thin wrapper over the embeddable
  `internal/client.Client`, which is also the substrate of the
  C ABI and the SDK bindings.
- Server transport choice extended to recognise `reality` and
  `masque` (the latter returns `ErrNotImplemented` until the
  Phase 5.7 functional ship).

### Security

- Default WSS / Reality TLS termination uses self-signed certs
  in development; production deployments are expected to set
  cert/key files or enable ACME. The startup logs warn loudly
  when self-signed mode is in use.
- Admin HTTP endpoint defaults to `127.0.0.1`; binding `0.0.0.0`
  is allowed but logs a loud warning recommending SSH local-
  forward instead.
- Cosign signature verification on auto-updates lands behind an
  opt-in `--cosign` flag; the default integrity check is SHA-256
  against the release's `checksums.txt`.

### Tests

- Unit tests in every implementation package that warrants one.
- `-race` enabled in CI on Linux/macOS/Windows.
- Fuzz harness in CI (nightly), failing inputs uploaded as
  artefacts.

---

[Unreleased]: https://github.com/redstone-md/veil/compare/v0.9.0...HEAD
[0.9.0]: https://github.com/redstone-md/veil/compare/v0.8.1...v0.9.0
[0.8.1]: https://github.com/redstone-md/veil/compare/v0.8.0...v0.8.1
[0.8.0]: https://github.com/redstone-md/veil/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/redstone-md/veil/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/redstone-md/veil/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/redstone-md/veil/compare/v0.4.1...v0.5.0
[0.4.1]: https://github.com/redstone-md/veil/compare/v0.4.0...v0.4.1
[0.4.0]: https://github.com/redstone-md/veil/compare/v0.3.1...v0.4.0
[0.3.1]: https://github.com/redstone-md/veil/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/redstone-md/veil/compare/v0.2.1...v0.3.0
[0.2.1]: https://github.com/redstone-md/veil/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/redstone-md/veil/compare/v0.1.2...v0.2.0
[0.1.2]: https://github.com/redstone-md/veil/compare/v0.1.1...v0.1.2
[0.1.1]: https://github.com/redstone-md/veil/compare/core/v0.1.0...v0.1.1
[core/v0.1.0]: https://github.com/redstone-md/veil/compare/v0.1.0-alpha.6...core/v0.1.0
[0.1.0-alpha.2 – 0.1.0-alpha.6]: https://github.com/redstone-md/veil/compare/v0.1.0-alpha.1...v0.1.0-alpha.6
[0.1.0-alpha.1]: https://github.com/redstone-md/veil/releases/tag/v0.1.0-alpha.1
