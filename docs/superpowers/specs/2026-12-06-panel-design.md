# Veil panel: one console for many nodes

Status: approved by the owners, 2026-12-06.

## Why

Today every Veil server (a node) carries its own user database (SQLite,
`internal/users`) and its own admin web page (`internal/admin`, one
hand-written HTML file). An operator with three nodes manages three user
lists, issues three links per person, and adds up usage by hand. The
owners want what panels like Remnawave give: one console that holds the
people and the nodes, with nodes connecting to it.

The old admin page also has a bug that matters for the rewrite: every
data refresh rebuilds the whole view (`renderView` clears `#main`), so
scroll, focus and the chart reset on each tick.

## Goals

- One panel holds users, quotas, expiries and the list of nodes; a change
  there reaches every node without touching the nodes.
- A node connects out to the panel. It opens no new listening port, so it
  looks no different from a node without a panel.
- A node keeps serving its users on the last state it received while the
  panel is unreachable, and reports the usage it counted once it is back.
- Usage and quotas are counted across all nodes: a 50 GB quota is 50 GB in
  total, not 50 GB per node.
- The panel's interface follows the approved mockups
  (`C:/tmp/veil-admin-mock`, to be copied into the repo with the
  implementation): users table as the main screen with live numbers above
  it, a Nodes page in place of the old Server page, light and dark
  themes, phone layout.
- Live numbers update in place; nothing re-renders a whole page on a
  timer.

## Non-goals (for this project)

- Clients that switch between nodes. A user's link keeps naming one
  node's endpoints in step 1; multi-node links come in step 2, client
  failover across nodes in step 3 (see Steps).
- Several operators with roles. One operator account, as today.
- Billing, payments, Telegram bots, subscription storefronts.
- Remote node install. Adding a node means running `veil serve` with a
  join token; installing the binary stays with the installer.

## Anti-goals

- A panel that can lock users out of every node when it goes down.
- A control port on the node that a scanner can find.
- A second user database on the node that drifts from the panel's
  without anyone noticing.

## Decided (owners, 2026-12-06)

1. Build the panel now, instead of first shipping a redesign of the
   single-node admin page.
2. The node connects to the panel, not the other way round.
3. The panel is the same `veil` binary run in a panel role. It can run
   on its own host or next to a node on the same host.

Earlier in the same conversation: frontend in Preact + TypeScript, built
with Vite+ (`vp`), TanStack Query for server state, zustand for UI state,
the `@interfere/landmines` Oxlint rules on top of Vite+'s lint. The
approved mockups set the look. Share links are not printed in full in
the UI: QR, a shortened link and a copy button.

## Approaches considered

**A. Central panel, node keeps a local replica (chosen).** The panel owns
the user list. Each node keeps its SQLite store, but only as a replica
the panel writes into through the sync channel. Authentication and usage
counting on the node stay exactly as they are (`auth.StoreBackend`,
`users.Accountant`), so a node with no panel reachable still works.
Costs: a sync protocol and replica bookkeeping.

**B. Node asks the panel on every handshake.** No replica; the node calls
the panel to verify each client key. Simple, but every connection
depends on the panel being reachable, which breaks goal 3 and adds a
round trip to each handshake.

**C. Keep per-node admin, add a thin aggregator.** The panel only reads
each node's admin API. Cheapest now, but users still live per node,
quotas cannot be global, and the node must expose its admin API to the
panel, which contradicts decision 2.

## Design

### Roles

- `veil panel` — new subcommand. Serves the panel UI and its JSON API for
  the operator, and the node-sync endpoint for nodes. Owns a SQLite
  database: users, nodes, per-node usage, admin account.
- `veil serve` — unchanged when run alone. With a `panel:` section in its
  config (panel URL, panel's TLS pin or CA, node credential) it runs a
  sync agent next to the listeners.

### Sync channel (node → panel)

- HTTPS from the node to the panel's sync endpoint. The panel serves TLS
  with its own certificate (ACME support already exists in
  `internal/acme`); the node pins the panel by certificate or public key
  from its join token.
- Joining: the operator clicks "Add node" in the panel and gets a one-time
  join token (panel URL, pin, a secret). `veil serve --join <token>` (or
  the config) exchanges it once for a long-lived node credential, which
  the node stores next to its config.
- The node polls: every few seconds it sends one request carrying what it
  counted since the last acknowledged request (per-user byte deltas),
  its health (version, uptime, active sessions) and, on change, what
  clients need to reach it (public host, transports, server static key).
  The response carries the user changes since the node's last applied
  revision, or a full snapshot when the node is too far behind or new.
- Polling over plain HTTPS keeps the node stateless between requests,
  survives NAT and proxies, and needs no streaming protocol. User changes
  reach nodes within one poll interval.
- Usage deltas are idempotent by sequence number, so a retried request
  after a timeout never counts bytes twice.

### Users and quotas

- The panel is the only writer of users. On the node, `veil user`
  commands that change users refuse to run while the node is joined to a
  panel and say why.
- A user's key pair is the same on every node: the panel sends each node
  the public keys it should accept.
- Quota is global. The panel sums usage across nodes and sends each node
  the user's current total with every change; the node's accountant adds
  what it counted locally since. When a user crosses the quota on any
  node, the panel marks them over quota and every node refuses them on
  its next poll. A user can overrun by at most what one poll interval of
  traffic carries; that is accepted.
- The monthly reset happens on the panel and reaches nodes as a change.

- Changes reach sessions that are already open (my call). Today status
  is checked only at the handshake and the quota is read once per
  session, so a revoked or over-quota user keeps an open session. The
  node keeps a registry of live sessions by user and closes a user's
  sessions when a sync turns them revoked, expired or over quota; the
  one-poll overrun bound above depends on this.
- Quota periods are calendar months in UTC (my call): the UI says
  "Usage in December" and operators think in months. Today the store
  counts a rolling 30 days per user and never calls
  `ResetMonthlyQuotas`; the panel replaces that with a reset on the 1st.
- Expiry is enforced by the panel (my call): nothing sets `expired`
  today. The panel marks users expired at their `expires_at` and that
  reaches nodes like any other change.

### Bridges (my call)

A bridge is not a panel node in this project. Bridges and exits stay
configured as today; a bridge's login to its exit is an ordinary panel
user, and its traffic counts like any user's (the bridge's own users are
not separately visible to the panel). Links through a bridge in tunnel
mode are still made by hand. Folding bridges into the panel is a later
project once multi-node links exist.

### Links

- Step 1: a link names one node, chosen by the operator in the link
  dialog (default: the first healthy node). Same `veil://` format as
  today, built by the panel from what the node reported.
- Step 2 needs a link format that carries several nodes, each with its
  own server static key: `ClientConfig` holds one `ServerStaticKeyB64`
  today, so the format gains a per-server key. Old clients must reject
  such a link with a clear message, not misread it.

### Panel frontend

- Lives in `core/internal/panel/web/` (Preact, TypeScript, Vite+). `vp
  build` writes `web/dist`, which `go:embed` serves. `dist` is committed
  so `go build`, the Dockerfile, release builds and `go install` need no
  Node; CI rebuilds it and fails when it differs from the commit.
- Data through TanStack Query with `refetchInterval`; structural sharing
  means a component re-renders only when its data changed.
- Pages: Users (live strip + table), Nodes (health, version, transports,
  last poll, add node / join token, remove node), sign-in. The mockups
  draw a single-node Server page; the Nodes page is designed in the same
  system (my call) and shown to the owners before it is built.

### What happens to the old admin page

Removed together with `veil admin` in the release that ships the panel
(decision 7); standalone nodes keep `veil user` on the command line.

## Steps (each ships something that works)

1. Panel with the new UI, one or more nodes joined and syncing users and
   usage; links name one node.
2. Multi-node links: one link per person that carries every node.
3. Clients fall back across the nodes in a link when one is blocked.

## Decided after review (owners, 2026-12-06)

4. The panel keeps users' private keys, encrypted at rest with a panel
   secret, so a link can be issued again for any node without rotating
   the key. The link dialog copy changes accordingly.
5. The panel host has an open HTTPS port and looks like an ordinary
   site: a real certificate, 404 on unknown paths. Running the panel on
   its own host is the recommended setup; the operator UI can be bound to
   localhost only. Hiding the panel behind a node's listener is later
   work.
6. Multi-node links (step 2) start as a static link carrying every node;
   a subscription URL may come later as an option.
7. The single-node admin page and `veil admin` are removed in the
   release that ships the panel. Standalone nodes keep `veil user`.

## Left to the builder

Poll interval, the exact sync message shapes, the panel database schema,
how the join secret is exchanged for the node credential, the UI
component structure, and test seams, within the decisions above.

## Groups, multi-node links and device limits (owners, 2026-12-08)

Steps 2 and 3 above, plus server groups and a per-user device limit,
ship together in one release. Decided with the owners in a design
interview; the "my call" items are the builder's.

### Russian apps and IP-check services

- The Android preset of apps that bypass the VPN (`RU_APPS`) grows by
  the FNS apps («Мой налог» `com.gnivts.selfemployed`, «Налоги ФЛ»,
  «ЛК предпринимателя», ...), Госуслуги Авто / Дом / Госключ, Почта
  России and the banks confirmed in Google Play or RuStore. The list is
  ours, curated by hand, with legiz-ru/mihomo-rule-sets
  `ru-app-list.yaml` as the reference. Entries added to the preset
  later are added once to existing installs; an app the user unticked
  stays unticked.
- IP-check and geo-IP services (what-is-my-IP pages, IP echo APIs,
  VPN-detection services) join the `ru` preset: the client sends them
  direct, the exit refuses them. Apps that look up "their" IP see the
  Russian one, and the exit's address does not leak through them. The
  list is generated at build time from v2fly domain-list-community
  `category-ip-geo-detect` (MIT), minus a short list of general tools
  (bgp.he.net, httpbin.org and the like), as `route/rugen` generates
  the RU networks.

### Groups

- A group is a set of nodes, as Remnawave's squads: "Germany",
  "Finland". A node is in exactly one group; a user can be in several.
- A node only knows the users of its group. The panel sends a node the
  users in its group; a user leaving the group reaches that node as a
  deletion, and a node moved to another group gets a full snapshot.
- The panel gains a Groups page: create, rename, delete (only when no
  node is in it), and the panel-wide defaults: the group new users get
  and the default device limit (my call: defaults live on this page,
  the panel has no Settings page). The Add node dialog picks the
  node's group; the node page can move it. The user editor picks the
  user's groups.
- Migration: a "Default" group holding every node and every user, and
  set as the default for new users, so nothing changes until the
  operator makes more groups.

### Multi-node links

- A link carries every node of the user's groups: for each, its name,
  its group, its server static key and its endpoints, plus the user's
  one key, which every node accepts. `ClientConfig` gains `Nodes`; a
  config with the old top-level `Servers` and `ServerStaticKeyB64` is
  one unnamed node, so YAML profiles and old links keep working.
- Old apps cannot read the new links and show their existing "this
  link has no server key" error. Accepted: there are almost no users,
  and the device limit needs a new app anyway.
- Links stay current without a subscription URL: once connected to any
  node, the client asks it for the current node list of its groups and,
  when it changed, the app stores the new link in place of the old one.
  The panel stays closed to users.

### Choosing a node

- The user picks Auto or a group, not a node. Inside a group the client
  measures each node's latency and takes the least loaded of the nodes
  within an acceptable latency of the best (my call: best + 50% or
  +40 ms), at random among equals so clients spread out. Load is the
  node's live session count, which the panel passes with the node
  list.
- The client stays on its node while it works. When the node cannot be
  reached on any transport, its handshake times out, or its sessions
  freeze or are closed soon after connecting (as by a node that no
  longer knows the user), the client moves to the next node in the
  group (step 3). The transport choice applies within a node.
- Auto does the same across all the user's groups, preferring the
  lowest latency.
- Pinning one node is in advanced settings, for diagnosis.

### Device limit

- As Remnawave's HWID limit: each user has a limit on devices, a
  panel-wide default with a per-user override or "unlimited".
- A device is identified by a stable platform ID: ANDROID_ID on
  Android, a random ID kept in the Keychain on iOS (it survives a
  reinstall), the OS machine ID on desktop. Core sends a hash of it
  with the user's public key, so the same phone is not linkable across
  subscriptions, together with a display name (model, OS, app version).
  It travels in handshake msg3 as a new caps flag and section; older
  nodes ignore it.
- A known device connects as usual. An unknown one takes a free slot.
  When there is none, the node admits it to a limited session that
  carries no traffic, only the control requests below, and the app
  shows "Device limit reached" with the user's devices and Remove
  buttons. The same Devices screen is in the app's settings.
- The user removes a device from the app, the operator from the user's
  page in the panel. Removing frees the slot and closes that device's
  sessions on every node within one poll; it is not a ban, the device
  can take a free slot again. A device held at the limit asks every
  30 s and reconnects once a slot is free, whoever freed it.
- The limit is per user across all nodes. Two new devices on two nodes
  within the same poll interval can exceed it by one; the panel keeps
  the earlier and drops the later on the next sync, which closes its
  session. Accepted, as for quotas.
- An app that sends no device ID cannot connect as a user who has a
  limit; users without a limit are not affected.

### Control requests

The client and the node exchange small requests over a control stream
inside the session (a new stream type), so they work wherever the VPN
does: the session state (full or limited by the device limit), the
current node list, the user's devices, and removing a device. Hosts
reach them through new libveil calls and events.

### Process

Spec, then a plan; one PR with a commit per part; TDD at the agreed
seams; the app and panel screens designed with the interface-design,
frontend-design, impeccable and better-ui skills; make-native before a
two-axis review; then a release and new app builds. Deploying nodes is
asked for separately.
