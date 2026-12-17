# ADR-0006: Panel authorization: roles, a route table and API tokens

**Status:** Accepted
**Date:** 2026-12-16
**Deciders:** Rxflex

## Context

The panel had one kind of login: every admin could do everything, and a
session did not record who opened it. A fleet is run by several people
(on-call operators, support, finance) and by programs (a shop that sells
subscriptions, monitoring). Each needs a different slice of the API, and
the panel must say who did what before the audit log can.

## Decision

### Permissions and roles

`core/internal/panel/authz` defines the permissions (`area:verb`) and
the built-in roles that grant them. It is the only copy of the matrix:
the API enforces it and the console reads it from `GET /api/roles`.

| Permission | owner | admin | operator | viewer | billing |
|---|---|---|---|---|---|
| `overview:read`, `users:read`, `groups:read`, `nodes:read`, `settings:read` | ✓ | ✓ | ✓ | ✓ | ✓ |
| `users:links` (connection links hold private keys) | ✓ | ✓ | ✓ | | |
| `users:billing` (quota, expiry, on-hold, reset strategy, traffic reset) | ✓ | ✓ | ✓ | | ✓ |
| `users:write` (everything else about a user), `users:delete` | ✓ | ✓ | ✓ | | |
| `groups:write`, `nodes:write` | ✓ | ✓ | ✓ | | |
| `nodes:manage` (node profiles, restart, update, drain, node logs) | ✓ | ✓ | ✓ | | |
| `settings:write` | ✓ | ✓ | | | |
| `admins:manage`, `tokens:manage` | ✓ | ✓ | | | |
| `owners:manage` (grant owner, change or remove an owner) | ✓ | | | | |
| `audit:read` (read and export the audit log) | ✓ | ✓ | | | |
| `metrics:read` (scrape `/metrics`) | ✓ | ✓ | | | |
| `notifications:manage` (webhooks and Telegram) | ✓ | ✓ | | | |
| `workspaces:manage` (create workspaces, set their limits, delete) | ✓ | ✓ | | | |
| `backups:manage` (schedule, take, download and delete database snapshots) | ✓ | | | | |

Writing implies reading, and `users:write` implies `users:billing`.

### Enforcement

`apiRoutes` lists every endpoint; `routeRules` maps each route pattern to
the permission it needs, and whether an API token may call it at all.
`apiHandler` matches the pattern, authenticates, and checks the rule
before any handler runs. A pattern with no rule is refused (403), and a
test fails when a served route has no rule or a rule names no route.
Finer checks stay rare and go through one helper, `can`: the user edit
route admits `users:billing` and asks for `users:write` when the request
touches other fields; the admin routes ask for `owners:manage` when the
target is, or would become, an owner.

ADR-0010 adds two things here: a rule can admit an enrollment session
(one that must add a second factor first), and sessions of any other
stage are refused on rules that do not. The sign-in steps under
`/api/auth/` (second factor, passkey, OIDC start and callback, the
methods list) are public routes; their settings and
`POST /api/admins/{username}/2fa/reset` need `owners:manage` at the
console, panel-wide.

### Admins

Admins have a role, a disabled flag, a creation time and a last sign-in.
Migration v7 makes every existing admin an owner. Sessions (in memory,
in the database since ADR-0008) carry the admin and role; changing an admin's role, disabling,
removing or resetting their password ends their sessions. An admin
cannot change, disable, reset or remove themselves through the admin
routes (`/api/me/password` changes one's own password), and the store
refuses any change that leaves no enabled owner. `veil panel admin
create --role` sets the role; without it the first admin is an owner.

### API tokens

`Authorization: Bearer vpt_<id>_<secret>`. The panel stores the
SHA-256 of the secret, as for node secrets, and shows the token once.
A token has a name, scopes (permissions, or a role that stands for its
permissions), an optional expiry, its creator, and its last use (time
and address, written at most once a minute).

- A token acts for its creator: its permissions are its scopes within
  what the creator's role grants now. Demoting the creator narrows the
  token; disabling or removing the creator stops it (removal deletes it).
- Scopes cannot exceed the creator's role at creation.
- `admins:manage`, `owners:manage`, `tokens:manage` and
  `notifications:manage` are never granted to a token, and the admin,
  token, notification and own-password routes refuse tokens
  outright. A leaked token cannot mint access or lock admins out.
- Bearer requests skip the rule that writes are `application/json`. That
  rule exists because a browser sends the session cookie with a
  cross-site form; it never adds an `Authorization` header on its own,
  so a page that could forge a Bearer request already holds the token.

### Audit

Every request runs with its principal, so the audit log records the
admin, and the token when there is one, for each successful write, each
sign-in and each 403. Routes map to action codes in a second table,
`auditActions`, kept complete by a test as `routeRules` is. `audit:read`
stays with owners and admins: the log shows what every admin did. A
token may hold it, so a log collector can export entries. Details are in
[the audit log design](../design/panel/audit.md).

`metrics:read` exists for a Prometheus scrape token: it reads aggregate
counts and nothing about a single user. `/metrics` is outside `/api/`
and checks it in its own handler. `GET /api/usage` has an empty rule and
checks the read permission of the scope asked for in the handler:
`overview:read` for the fleet, `nodes:read` for a node, `users:read` for
a user.

`notifications:manage` configures webhooks and Telegram channels. A
channel holds a signing secret or a bot token and can send panel events
to any address, so tokens cannot hold it and its routes are console-only.
`backups:manage` hands out the whole database (sealed keys, password
hashes), so only owners hold it, never in a workspace; tokens cannot hold
it and its routes are console-only and panel-only.

Letting a webhook reach private networks is finer still: only an owner
may turn it on or change the URL of a webhook that has it, checked in the
handler. Details are in [the notifications
design](../design/panel/notifications.md).

### Workspaces

An admin holds either one of the roles above across the panel or roles
in workspaces ([ADR-0009](ADR-0009-panel-workspaces.md)). A workspace
role grants the role's permissions minus the panel-only ones
(`nodes:write`, `nodes:manage`, `settings:write`, `metrics:read`,
`owners:manage`, `workspaces:manage`, `backups:manage`), and only in that workspace. The
route gate stays as above; lists narrow to the workspaces where the
principal holds the permission, and routes on one user, group or
channel check its workspace in one middleware. `routeRules` gains
`object` (the kind named by `{id}`) and `panelOnly` (refused to
workspace admins).

## Alternatives considered

- **Checks inside each handler.** Easy to miss on a new route; the table
  plus default deny makes a forgotten rule fail closed and fail a test.
- **Custom roles now.** More UI and storage for little gain before
  workspaces; the five roles cover the cases in the research plan.
- **Tokens with their own role, independent of a creator.** A token would
  then outlive the person who made it and could hold more than any
  current admin. Binding it to its creator keeps "who can do what" in
  one place.
- **Signed (JWT) tokens.** Revocation needs a lookup anyway; a random
  secret with a stored hash is simpler and matches node secrets.

## Consequences

- A single-server install changes nothing: its admin is an owner.
- Sessions lived in memory, so a restart signed everyone out; ADR-0008
  moved them to the database.
- An API token request costs a SQLite read (and at most a write a minute).
- The console hides what `GET /api/me` does not permit; the API is still
  the authority and answers 403 with `{"error":"forbidden"}`.
