# Remnawave feature review and the Veil fleet plan

Input for the `feature/panel-redesign-multiserver` branch. Sources: `remnawave/backend` 3.4.11,
`remnawave/frontend`, `remnawave/node` and docs.rw, read on 2026-12-16; Veil `main` at 4a17388.

## 1. How Remnawave is built

| Area | Remnawave |
|---|---|
| Parts | NestJS backend (serves the React UI), node (NestJS + Xray-core), separate subscription page service |
| Panel ↔ node | Panel calls the node: REST over mTLS 1.3, panel-issued CA, one `SECRET_KEY` per node, node port firewalled to the panel |
| Storage | PostgreSQL 18 + Valkey (BullMQ queues, cache). No backups built in |
| Scale | `rest-api` and `processor` scale out (pm2 cluster or more containers), `scheduler` is a singleton. Docs: more API instances help "with 40k+ users" |
| Install | Docker compose + `.env` secrets via `openssl rand`, a domain and a reverse proxy are required, panel and node on one host "not recommended" |

## 2. Feature inventory

**Users.** Status `ACTIVE / DISABLED / LIMITED / EXPIRED`; traffic limit with reset strategy
`NO_RESET / DAY / WEEK / MONTH / MONTH_ROLLING`; expiry; HWID device limit (per user, global fallback);
description, tag, Telegram ID, email; free JSON metadata on users and nodes. Actions: enable,
disable, reset traffic, revoke subscription, extend. Bulk actions on a selection, a filter or all
users. Streaming export. Lifecycle events: created, modified, deleted, revoked, disabled, enabled,
limited, expired, traffic_reset, first_connected, usage threshold, not_connected, expiration (hour offsets).

**Nodes.** Country flag, tags, note, provider, order; consumption multiplier (bill 1 GB as N GB);
per-node traffic limit with reset day and alert percentage; CPU, RAM, load, rx/tx, uptime, Xray and
node versions; enable, disable, restart, restart all; hourly node usage and daily user-per-node usage;
live sessions explorer and drop connections; web SSH terminal; nftables plugins (torrent blocker,
ingress and egress filters) with shared IP lists.

**Config profiles.** Full Xray JSON per profile, Monaco editor, snippets reused across profiles.
A node runs one profile and a chosen subset of its inbounds.

**Squads.** Internal squads map users to inbounds (access). External squads override how a user's
subscription looks: templates, headers, host fields, HWID settings, subscription page.

**Subscriptions.** Hosts (one inbound × many nodes, many TLS and transport fields); formats Mihomo,
Clash, Stash, sing-box, Xray JSON, base64, browser page; client detection by User-Agent; ordered
response rules on headers with a tester; custom remarks for expired or limited users; request
history with an inspector.

**Admins.** Effectively one superadmin; roles only `ADMIN` and `API`. Password, passkeys, Telegram
login, OAuth2 (GitHub, PocketID, Yandex, Keycloak, generic OIDC). API tokens with scopes and expiry.
Swagger, Scalar and the queue board.

**Integrations.** Telegram notifications per topic; HMAC-signed webhooks (scopes user, hwid, node,
service, crm, torrent_blocker, errors); Redis Streams export; Prometheus `/metrics` with basic auth;
infra billing (providers, payment dates, reminders); SDKs in TypeScript, Python and Go.

**Dashboard.** Panel host load, users by status, online now / today / week / never, bandwidth today
vs yesterday through year vs year, monthly recap, per-node statistics by date range.

**Known pain points** (docs and issues). Setup needs a domain, reverse proxy and separate node
hosts; the profile → inbound → host → squad chain confuses people; no multi-admin, RBAC or
resellers (requests closed); no backups; much configuration lives in `.env` or mounted YAML
instead of the UI.

## 3. Where Veil stands

Veil already has: global quotas summed across nodes, expiry, device limits with removal, node
groups (many-to-many), single-use join tokens with SPKI pinning, pull-only node sync (no open node
port, nodes keep serving when the panel is down), self-updating client directory with least-loaded
pick and failover, bridges, single binary, SQLite, ACME.

Missing against Remnawave: admin roles and API tokens, 2FA/passkeys/OIDC, webhooks, Telegram
notifications, audit log, Prometheus metrics, usage history beyond 2 minutes, bulk actions and
import/export, reset strategies other than monthly UTC, user notes and tags in the panel, plans
(user templates), node profiles pushed from the panel, remote node restart/update/logs, per-node
traffic limits and multipliers, server cost tracking, Postgres and HA, i18n.

Not applicable: Xray config profiles, hosts and multi-client subscription formats (Veil has one
protocol and its own clients; a `veil://` link plus the control-stream directory replaces them).

## 4. Plan: one product, two sizes

Rule: a single-server install must stay as short as today (one binary, SQLite, no domain for
Reality). Fleet features appear only when they are needed: a second node, a second admin or an
explicit setting. Nothing below adds a required dependency for a small install.

| # | Feature | Single server | Fleet / enterprise | Adopt from Remnawave |
|---|---|---|---|---|
| 1 | Panel + node on one host (`veil serve --panel`) | default | optional | fixes their pain point |
| 2 | Storage driver: SQLite (default) or PostgreSQL | SQLite | Postgres, several panel replicas | adapt |
| 3 | Admins with roles: owner, admin, operator, viewer, billing | one owner | many, per-workspace scopes | improve (they have none) |
| 4 | Workspaces (tenants / resellers) | hidden | many, quotas per workspace | new |
| 5 | API tokens with scopes and expiry + OpenAPI | optional | yes | adopt |
| 6 | Passkeys, TOTP, OIDC login | optional | OIDC/SSO | adopt |
| 7 | Webhooks (HMAC) + Telegram notifications, per-event toggles in the UI | optional | yes | adopt, config in UI not YAML |
| 8 | Audit log | yes | yes, export | new |
| 9 | Prometheus `/metrics`, usage history (hourly/daily rollups) | history | metrics + retention settings | adopt |
| 10 | Users: notes, tags, reset strategies (day/week/month/rolling/none), on-hold status, bulk actions, CSV/JSON import and export | yes | yes | adopt + on-hold |
| 11 | Plans: templates of quota, expiry, devices, groups | optional | yes | adopt |
| 12 | Node profiles: transports and SNI pushed from the panel in the poll response | local YAML still works | yes | adapt to pull sync |
| 13 | Remote node actions: restart, update, logs tail, drain | yes | yes, bulk | adopt via poll commands |
| 14 | Per-node traffic cap, alert %, consumption multiplier, provider and monthly cost | hidden | yes | adopt |
| 15 | Regions on nodes (country), region views | hidden | yes | adopt |
| 16 | Backups: scheduled DB snapshot + restore CLI | yes | yes | new (they lack it) |
| 17 | i18n: English and Russian panel | yes | yes | adopt |

Order: 1, 10, 3+5, 8, 9, 7, 12+13, 2, 4, 14–17. Each step ships behind the redesigned UI once a
design direction is chosen.
