# Panel audit log

The panel records who changed what, failed sign-ins and requests a role
refused. Entries live in the `audit_log` table (migration v8) next to the
rest of the panel's data.

## What is recorded

| Source | When | Actor |
|---|---|---|
| Every state-changing API route (`POST`, `PUT`, `PATCH`, `DELETE`) | The handler answered 2xx | The admin; with an API token also its ID and name |
| `POST /api/login`, `POST /api/auth/2fa`, `POST /api/auth/passkey` | Success (`auth.login`, the method in the detail: `password`, `password+totp`, `password+recovery_code`, `password+passkey`, `passkey`), wrong password or passkey (`auth.login_failed`, the username tried as target) and wrong second-step code (`auth.2fa_failed`) | The admin, or empty when unknown |
| `GET /api/auth/oidc/callback` | Sign-in through the provider (`auth.oidc_login`), a linked account (`auth.oidc_linked`), a refused return (`auth.oidc_failed`, the reason in the detail) | The admin, or empty when unknown |
| Any route | The caller lacked the permission: 403 from the route table or a handler (`access.denied`, the route in the detail) | The caller |
| `POST /api/me/password` | Wrong current password (`admin.password_change_failed`) | The caller |
| Sync | A node redeems its join command (`node.joined`) | `system` |
| Sync | A node reports a command failed or unsupported (`node.command_failed`, detail `command_id`, `kind`, `status`, `error`) | `system` |
| Maintenance and polls | A usage period ends (`user.period_reset`), the monthly reset (`users.month_reset`), an on-hold user's first connection starts the expiry (`user.hold_ended`), a user's status changes to expired, limited or back (`user.status_change`) | `system` |

Sign-ins refused by the rate limits (429) and requests without valid
credentials (401) are not recorded: they cost nothing to send, so
recording them would let anyone grow the table.

Each entry has the time (unix seconds), actor, token, client address,
action code, target (type, ID and label at the time), a JSON detail and
the workspace it concerns (empty for panel-wide changes such as nodes
and settings; see ADR-0009). A workspace admin reads only the entries of
their workspaces.
Edits record `{"changes": {"field": {"from": …, "to": …}}}`; a user's
note records only that it changed. Passwords, keys, join and API token
secrets are never put in an entry: password routes record only whether a
one-time password was generated. A label is cut to 128 characters, and a
detail larger than 4 KiB is replaced by `{"truncated": true, "keys": […]}`.

## Action codes

`auth.login`, `auth.login_failed`, `auth.logout`, `access.denied`,
`user.create`, `user.update`, `user.delete`, `user.reset_key`,
`user.reset_usage`, `user.remove_device`, `user.period_reset`,
`user.hold_ended`, `user.status_change`, `users.import`,
`users.month_reset`, `group.create`, `group.update`, `group.delete`,
`node.create`, `node.update`, `node.delete`, `node.join_command`,
`node.joined`, `node.set_details`, `node.set_profile`, `node.command`, `nodes.command`,
`node.command_failed`, `profile.create`, `profile.update`,
`profile.delete`, `defaults.update`, `admin.create`, `admin.update`,
`admin.delete`, `admin.reset_password`, `admin.password_change`,
`admin.password_change_failed`, `token.create`, `token.delete`,
`channel.create`, `channel.update`, `channel.delete`,
`channel.rotate_secret`, `channel.test`,
`notifications.settings_update`, `backup.settings_update`,
`backup.create`, `backup.download`, `backup.delete`,
`auth.2fa_failed`, `auth.2fa_started`, `auth.2fa_enabled`,
`auth.2fa_disabled`, `auth.recovery_codes_renewed`,
`auth.passkey_added`, `auth.passkey_removed`, `auth.oidc_login`,
`auth.oidc_failed`, `auth.oidc_linked`, `auth.oidc_unlinked`,
`auth.settings_update`, `admin.2fa_reset`.

Several entries also become notifications; see
[notifications](notifications.md).

Codes are stable: tools filter on them. A new code is added, never
renamed.

## How it is wired

`auditActions` in `core/internal/panel/audit_routes.go` maps every
state-changing route pattern to its action and target type.
`apiHandler` runs each route through `serveAudited`, which records the
action once the handler answers 2xx. Handlers add the target's label and
the detail with `auditTarget`, `auditDetail` and `auditChanges`; a write
that changed nothing (an import dry run) calls `skipAudit`.
`TestEveryWriteRouteIsAudited` fails when a state-changing route has no
action, so a new route is audited by default. A failure to write an
entry is logged and does not undo the request.

## Retention

`audit_retention_days` (Settings → Audit log, or `audit_retention_days`
in `PUT /api/defaults`; 1 to 3650, default 365). The minute maintenance
pass deletes older entries.

## API

Both need `audit:read`, which owners and admins hold and tokens may
carry; operators, viewers and billing do not see the log, since it
records what every admin does.

- `GET /api/audit?actor=&action=&target=&since=&until=&cursor=&limit=`
  answers `{"items": [...], "next_cursor": "..."}`, newest first.
  `actor` is an admin username or API token ID, `action` a code or
  `family.*` (`user.*`), `target` a target ID, `since` and `until` unix
  seconds (inclusive). `limit` is 50 by default and at most 1000; pass
  `next_cursor` as `cursor` for the next page (`null` on the last).
- `GET /api/audit/export?format=csv|json` with the same filters answers a
  file of up to 100 000 entries. CSV columns: `time` (RFC 3339), `actor`,
  `token_id`, `token_name`, `ip`, `action`, `target_type`, `target_id`,
  `target_label`, `detail` (JSON), `workspace`.
- Both take `workspace=<id>` to narrow to one workspace.

## Console

Organization → Audit log (`/audit`): time, actor, action, target and
address, filtered by actor, action and a UTC date range (`actor`,
`action`, `target`, `from`, `to` in the address). A row opens the entry
in a sheet with its changes; Export downloads the filtered log. A user's
sheet shows their last five entries under Recent activity.
