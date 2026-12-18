# ADR-0009: Workspaces split the panel between tenants; nodes stay shared

**Status:** Accepted
**Date:** 2026-12-17
**Deciders:** Rxflex

## Context

One panel often serves more than one party: a provider who resells
access, a company with several teams, a family next to a small shop.
Each party should manage its own users under limits the panel owner
sets, and must not see the others. Until now every admin role
(ADR-0006) covered the whole panel. Running a panel per party would
duplicate the nodes, which are the expensive part.

Small installs must not pay for this: one server, one admin, no new
words in the console.

## Decision

### Model

- A `workspaces` table (migration v13 on SQLite, v2 on PostgreSQL) with
  a built-in `default` workspace named "Default". The migration puts
  every existing user and group in it; nothing else changes for an
  existing panel.
- Every user and every group belongs to exactly one workspace
  (`workspace_id`, default `default`). A user joins only groups of its
  own workspace. Users and groups do not move between workspaces.
- Nodes are shared panel infrastructure. A node serves any groups, so
  one node can carry users of several workspaces. Only panel-wide roles
  add, change, profile or control nodes.
- User and group names stay unique across the whole panel, so links,
  exports and the audit log keep naming one thing.
- Audit entries, notification events and notification channels carry an
  optional workspace. A channel with a workspace receives only that
  workspace's events; one without receives every event, as before.

### Quotas

Each workspace has four optional limits, checked by the store inside the
write's transaction, so concurrent creates cannot overshoot:

| Limit | Enforced on | Error code |
|---|---|---|
| `max_users` | user create and import | `workspace_user_limit` (409) |
| `max_traffic_bytes` (per UTC month) | user create and import | `workspace_traffic_limit` (409) |
| `max_device_limit` | user create, import and edit | `workspace_device_limit` (400) |
| `max_groups` | group create | `workspace_group_limit` (409) |

- **Traffic** is the sum the workspace's users moved this UTC month, as
  they are charged for it: bytes through a node count its consumption
  multiplier times. It is recorded per workspace in the usage history
  (scope `w`), next to the per-user rows, so deleting users does not hand
  the traffic back.
  Past the cap the workspace cannot add users; its existing users keep
  working, each within their own limit. Cutting off every user of a
  tenant mid-month on one figure is too blunt; per-user quotas already
  stop a single user, and the owner sees the figure in the console.
- **Device cap**: a user who follows the panel default stays on it and
  gets the smaller of the default and the cap, worked out whenever the
  user is read; the user API answers it as `effective_device_limit`, and
  nodes apply the same figure. An explicit limit of 0 (unlimited) or
  above the cap is refused, while going back to the default is allowed.
  Changing the cap, and only a change (a rename leaves limits alone),
  clamps explicit limits that are unlimited or above it at once.
- **Allowed groups**: a workspace may use only its own groups, and at
  most `max_groups` of them. A user created without groups joins the
  panel default group when it is in the workspace, else the workspace's
  oldest group; a workspace with no group answers `group_required`.

### Admins and scope

- An admin holds either a panel-wide role (`admins.role`, as in
  ADR-0006) or roles in one or more workspaces
  (`admin_workspace_roles`), never both. A workspace role is one of
  admin, operator, viewer or billing, and grants that role's permissions
  minus what only the panel may do: nodes:write, nodes:manage,
  settings:write, metrics:read, owners:manage and the new
  `workspaces:manage`.
- The principal carries the grants. The route gate still checks the
  union of permissions; every list then asks for `principal.scope(perm)`,
  a `store.Scope` holding the workspaces where the principal holds that
  permission. A zero Scope matches nothing, so a forgotten scope fails
  closed.
- Routes that act on one object name its kind in their rule in the route
  registry (`object: user | group | channel`). One middleware, `guardObject`,
  looks up the object's workspace, answers 404 outside the principal's
  workspaces (so existence stays hidden) and 403 inside them without the
  permission, and files the audit entry under that workspace. Routes
  marked `panelOnly` refuse workspace admins outright.
- A workspace admin sees only admins whose grants lie within their own
  workspaces, can hand out only roles their own role covers there, and
  sees and revokes only those admins' tokens. Their tokens inherit the
  same scope, as every token acts for its creator.
- Owners and panel-wide admins see everything. Every list accepts
  `?workspace=` to narrow to one workspace; the console's switcher sets
  it.

### API and console

- `GET /api/workspaces` lists the caller's workspaces with limits and
  usage; `POST`, `PATCH` and `DELETE /api/workspaces/{id}` need
  `workspaces:manage` (owners and panel-wide admins). Default cannot be
  deleted; another workspace can once it has no users, groups or admin
  grants.
- `GET /api/me` returns the caller's workspaces (with their role and
  permissions there for a workspace admin) and `workspace_admin`.
- The console shows workspace controls only when the caller sees more
  than one workspace: a switcher in the sidebar header, a Workspace
  column on users and groups under "All", and a workspace choice in the
  create dialogs. Organization → Workspaces is open to holders of
  `workspaces:manage`, since that is where the second one is created; on
  a single server with one workspace it stays out of the sidebar and is
  reached through the command palette and the breadcrumbs.

## Alternatives considered

- **A panel per tenant.** Full isolation, but every node would run one
  agent per panel, and the owner would manage N panels.
- **Workspace-owned nodes.** Cleaner isolation of node figures, but it
  splits the fleet into islands and forbids the common case of one good
  node serving everyone.
- **A traffic cap that disables users.** Rejected for now; see Quotas.
  It can be added as an opt-in action later without schema changes.
- **Per-workspace unique names.** Would let two tenants each have an
  "alice", but every place that names a user (links, CSV, audit, CLI)
  would need the workspace too.
- **A workspace filter per handler.** Easy to forget on a new route; the
  Scope type plus `guardObject` keep the check in one place.

## Consequences

- An install with one workspace behaves and looks as before; its admins
  are panel-wide.
- The store calls an operator's request makes on users, groups and
  devices take a Scope: getting, listing, counting, editing, deleting
  and resetting users; renaming, deleting and listing groups; listing,
  counting and removing devices; and a workspace's traffic and top
  users. That is more ceremony in the store but makes a cross-tenant
  read a compile error rather than a review finding. The rest take none,
  on purpose: creating a user or group, where the request names the
  workspace and the handler checks it; node sync and polls (changes,
  recorded usage and devices, a user's groups and devices for a node's
  list), which serve a node every user of its groups whatever their
  workspace; metrics and maintenance (status counts, byte totals,
  rollups, pruning), which are the panel's and answer no workspace
  admin; and calls on one object whose workspace the handler has
  already checked: a notification channel behind `guardObject`, and a
  user's traffic history once the user's workspace is found to be the
  caller's. The per-node usage of each user is read for the whole panel
  but handed out only for users fetched in scope.
- Node usage is per node, not per workspace, so a workspace admin sees
  their workspace's traffic and the nodes their groups use, but nothing
  of those nodes that is every tenant's. Their node view holds the ID,
  name, state, join and last poll times, their own groups on it and the
  location; the address, sessions, transports, rate, monthly bytes,
  profile, consumption multiplier, traffic cap and costs are left out,
  a node's usage history answers 404, and the overview gives them no
  node rate.
- Moving a user or group between workspaces is not supported; export
  and import into the other workspace does it.
