# Groups, multi-node links and device limits Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Server groups, links that carry every node of a user's groups with client balancing and failover, a per-user device limit with a Devices screen, and better bypass of Russian apps and IP-check services.

**Architecture:** The panel owns groups, devices and limits and syncs each node only its group's users, their device lists, and a directory of the nodes in their groups. The client sends a hashed device ID in handshake msg3; the node admits a known device, a new one within the limit, or else a limited session. Client and node talk over a new control stream (hello, devices, remove device); hello also refreshes the profile's node list. The client picks a node per group by latency and load and fails over to the next.

**Tech Stack:** Go 1.25 core (SQLite via `internal/sqlitedb`), Preact + TS panel UI (vite-plus, msw tests, committed `web/dist`), Tauri desktop (plain JS + Rust), React Native mobile (Kotlin, Swift), Rust SDK.

**Spec:** `docs/superpowers/specs/2026-12-06-panel-design.md`, section "Groups, multi-node links and device limits (owners, 2026-12-08)". Code map from the planning session is summarised in each task's Interfaces.

## Global Constraints

- A node is in exactly one group; a user can be in several; a node only knows the users of its group.
- Migration creates group "Default" with every node and user, and makes it the default for new users.
- Panel-wide default device limit: 3. Per-user override: `null` = panel default, `0` = unlimited, `n > 0` = n devices.
- Device ID on the wire = first 16 bytes of SHA-256(`"veil-device-v1"` ‖ platform ID ‖ user static public key). Never send the platform ID itself.
- Device display name ≤ 64 bytes UTF-8 (model, OS, app version), truncated by the client.
- A user with a limit and a client that sends no device ID is refused (session closed after auth); users with limit 0 are unaffected.
- Two nodes admitting in the same poll interval may exceed the limit by one; the panel keeps the earlier device and rejects the later.
- Removing a device frees the slot and closes that device's sessions on every node within one poll; it is not a ban.
- Node choice: Auto, a group or a pinned node. Inside the candidate set: nodes within best latency × 1.5 or best + 40 ms (whichever is larger) are acceptable; among them the lowest load (live sessions) wins; ties are broken at random. Auto applies the same rule across every node of the user's groups (accepted). A chosen group or pinned node the directory no longer has is read as Auto.
- Stay on a node while it works; move to the next node when all its transports fail to dial, its handshake times out, or a session freezes before 30 s (`client.Froze`).
- Links carry `Nodes`; a config with top-level `Servers` + `ServerStaticKeyB64` is one unnamed node. Old apps reading a new link show their existing "no server key" error (accepted).
- IP-check services join `preset:ru` (client direct, exit refuses), generated from v2fly `category-ip-geo-detect` (MIT) minus a hand-kept exclusion list.
- Android `RU_APPS` additions reach existing installs once; apps the user unticked stay unticked.
- UI work (panel pages, desktop and mobile screens) is designed with the interface-design, frontend-design, impeccable and better-ui skills; follow each app's existing design system.
- Commits authored by ForeverInLaw, Conventional Commits, no Claude attribution. One PR for the whole plan.

## Review Focus

1. A user removed from all their groups: every node deletes them and closes their sessions, so their app sees authentication failures rather than "No servers available for this subscription" (accepted) — test in Task 4 and Task 12.
2. The device that is connected removes itself on the Devices screen: its own session closes, and the app shows the limit screen only if the slot is now taken; the row is labelled "This device" — test in Task 9 and Task 12.
3. A node moved to another group: its next poll is a full snapshot and users not in the new group are dropped — test in Task 4.
4. A v0.5 single-node link (and a YAML profile) still connects in the new client and sends a device ID. Connected to a node that holds the panel's directory, a link gets a profile update and becomes multi-node (owner ruling); a node without a directory leaves it as it is, and a profile whose key is in a file keeps its own nodes — test in Task 6 and Task 11.
5. Desktop TUN mode with a multi-node link routes every node's host around the tunnel, not just the first — test in Task 13 (`serverHosts`).

---

### Task 1: IP-check services in `preset:ru`

**Files:**
- Create: `core/internal/route/geodetect/geodetect.go` (generator, `package main`, run by hand like `rugen`)
- Create: `core/internal/route/ru_ipcheck.txt` (generated, committed)
- Modify: `core/internal/route/route.go:44-66` (embed and append)
- Test: `core/internal/route/route_test.go`, `core/internal/route/geodetect/geodetect_test.go`
- Modify: `docs/RELEASING.md` (refresh step next to rugen's)

**Interfaces:**
- Produces: `Presets["ru"].Domains` includes the generated list.

- [ ] **Step 1: Failing tests.** `TestRUPresetCoversIPCheckServices`: `route.Presets["ru"].Domains` contains `"ipify.org"`, `"2ip.io"`, `"whoer.net"`, `"ipinfo.io"`, and does not contain `"bgp.he.net"` or `"httpbin.org"`. `TestParseV2flyList` in geodetect: input lines `domain:a.com`, `full:b.c.com`, `c.org`, `include:ipip`, `keyword:x`, `regexp:.*`, `# comment`, `d.net @cn` → `["a.com","b.c.com","c.org","d.net"]` (include/keyword/regexp dropped, attributes stripped).
- [ ] **Step 2: Run, expect FAIL.** `go test ./internal/route/...`
- [ ] **Step 3: Implement.** `func parse(r io.Reader) []string` and `main` reading the files given as args (the category file and its `include:` targets fetched by the operator with curl, as rugen's comment shows), subtracting `var exclude = []string{"bgp.he.net","bgp.tools","httpbin.org","hackertarget.com", ...}` (fill from a read of the category: general network tools, not IP-echo services), writing sorted unique domains with a header comment naming source, licence (MIT) and date. Run it to produce `ru_ipcheck.txt`. In route.go `//go:embed ru_ipcheck.txt` and append `networkList(ruIPCheck)` to the ru Domains (networkList already skips `#` lines).
- [ ] **Step 4: Run, expect PASS**, plus `go test ./internal/client/... ./internal/forward/...`.
- [ ] **Step 5: Commit** `feat(route): send IP-check services direct with the Russian preset`

### Task 2: Russian apps preset on Android

**Files:**
- Modify: `clients/mobile/src/excludedApps.js` (`RU_APPS`, new `presetAdditions`)
- Modify: `clients/mobile/src/appStore.js:129-148` (first-run prefill → also one-time additions)
- Modify: `clients/mobile/src/store.js` (`DEFAULT_SETTINGS.seenPresetApps: []`)
- Test: `clients/mobile/src/excludedApps.test.js`

**Interfaces:**
- Produces: `presetAdditions(installed: string[], selected: string[], seen: string[]) => { selected: string[], seen: string[] }`.

- [ ] **Step 1: Failing tests.** `RU_APPS` contains `"com.gnivts.selfemployed"`, `"ru.fns.lkfl"`, `"ru.gosuslugi.auto"`, `"ru.sigma.gisgkh"`, `"ru.gosuslugi.goskey"`, `"com.octopod.russianpost.client.android"`. `presetAdditions(["a","b"], ["a"], ["a"])` with `RU_APPS` containing a and b → `{selected:["a","b"], seen:["a","b"]}`; `presetAdditions(["a","b"], [], ["a","b"])` → selected stays `[]` (unticked by the user stays unticked); an RU app that is not installed is not added to `seen` (it is offered once it is installed).
- [ ] **Step 2: Run, expect FAIL.** `npm test` in `clients/mobile`.
- [ ] **Step 3: Implement.** Extend `RU_APPS` with the government/tax apps above and the banks confirmed in Google Play or RuStore (`ru.raiffeisennews`, `ru.rshb.dbo`, `ru.otpbank.mobile`, `ru.ozon.fintech.finance`, `ru.sovcomcard.halva.v1`, `ru.letobank.Prometheus`, `ru.simpls.brs2.mobbank`, `ru.lewis.dbo`, `ru.fns.billchecker`, `ru.gnivc.lkip`, `com.gnivts.ausn`), each with its comment, grouped as today; cross-check against legiz-ru `ru-app-list.yaml`, adding only Russian apps confirmed in a store. Run `presetAdditions` at app start after the first-run prefill (first run sets `seen` to the installed RU apps).
- [ ] **Step 4: Run, expect PASS.**
- [ ] **Step 5: Commit** `feat(mobile): bypass tax, government and more bank apps by default`

### Task 3: Panel store — groups, devices, limits

**Files:**
- Modify: `core/internal/panel/store/schema.go` (migration v4)
- Create: `core/internal/panel/store/groups.go`, `core/internal/panel/store/devices.go`
- Modify: `core/internal/panel/store/store.go` (`User`, `Node`, `CreateUser`, `RedeemJoinToken`, `CreateJoinToken`)
- Test: `core/internal/panel/store/groups_test.go`, `core/internal/panel/store/devices_test.go`

**Interfaces:**
- Consumes: `inTx`, `nextRevision`, `CreateUser`, `UpdateUser`, `CreateJoinToken`, `RedeemJoinToken` (store.go).
- Produces:
  - `type Group struct{ ID, Name string; CreatedAt int64 }`
  - `CreateGroup(ctx, name string, now time.Time) (Group, error)`, `RenameGroup(ctx, id, name string) error`, `DeleteGroup(ctx, id string) error` (returns `ErrGroupNotEmpty` while a node is in it), `ListGroups(ctx) ([]Group, error)`
  - `SetUserGroups(ctx, userID string, groupIDs []string) error` (bumps the user's revision), `UserGroups(ctx, userID) ([]string, error)`
  - `SetNodeGroup(ctx, nodeID, groupID string) error` (owes the node a full snapshot: `nodes.full_sync_rev`, NULL = in sync, 0 = owed, N = answered at revision N, cleared once the node polls from ≥ N)
  - `type Defaults struct{ GroupID string; DeviceLimit int }`, `GetDefaults(ctx) (Defaults, error)`, `SetDefaults(ctx, Defaults) error`
  - `User.DeviceLimit *int`, `User.Groups []string`; `Node.GroupID string`
  - `CreateJoinToken(ctx, name, groupID string, ttl, now)` — the redeemed node gets that group
  - `type Device struct{ UserID, ID, Name, LastNodeID string; FirstSeen, LastSeen int64 }`
  - `ListDevices(ctx, userID) ([]Device, error)`, `RemoveDevice(ctx, userID, deviceID string) error` (bumps revision)
  - `RecordDevices(ctx, nodeID string, seen []panelsync.DeviceSeen, now time.Time) (rejected []panelsync.DeviceRef, err error)`
  - `EffectiveLimit(u User, d Defaults) int` (0 = unlimited)

- [ ] **Step 1: Failing tests.**
  - `TestMigrationPutsEverythingInDefault`: a store with two users and a node created under v3 (apply migrations v1–v3, insert rows, then open) has one group "Default" containing both users and the node, and `GetDefaults` = `{GroupID: <Default id>, DeviceLimit: 3}`.
  - `TestDeleteGroupWithNodesIsRefused`: `errors.Is(err, ErrGroupNotEmpty)`.
  - `TestNewUserGetsDefaultGroup`.
  - `TestRecordDevicesEnforcesLimit`: limit 2; node A reports d1, d2 → none rejected; node B reports d3 → rejected `[{user, d3}]`, `ListDevices` has d1, d2; d1 again with a new name → updates `Name`, `LastSeen`, not rejected.
  - `TestUnlimitedUserTakesAnyDevices`: override 0 → 5 devices, none rejected.
  - `TestRemoveDeviceFreesSlotAndBumpsRevision`.
- [ ] **Step 2: Run, expect FAIL.** `go test ./internal/panel/store/`
- [ ] **Step 3: Implement.** Migration v4 (append only):
  ```sql
  CREATE TABLE groups (id TEXT PRIMARY KEY, name TEXT NOT NULL UNIQUE, created_at INTEGER NOT NULL);
  CREATE TABLE user_groups (user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
      group_id TEXT NOT NULL REFERENCES groups(id), PRIMARY KEY (user_id, group_id));
  ALTER TABLE nodes ADD COLUMN group_id TEXT REFERENCES groups(id);
  ALTER TABLE nodes ADD COLUMN full_sync_rev INTEGER;             -- NULL in sync, 0 owed, N answered at N
  ALTER TABLE join_tokens ADD COLUMN group_id TEXT;
  ALTER TABLE users ADD COLUMN device_limit INTEGER;           -- NULL = panel default, 0 = unlimited
  CREATE TABLE devices (user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
      id TEXT NOT NULL, name TEXT NOT NULL, first_seen INTEGER NOT NULL, last_seen INTEGER NOT NULL,
      last_node TEXT NOT NULL DEFAULT '', PRIMARY KEY (user_id, id));
  CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
  ```
  then insert the Default group (`'grp-' || lower(hex(randomblob(16)))`), assign all users and nodes, and settings `default_group`, `default_device_limit = '3'`. `RecordDevices` runs in one transaction and processes `seen` in order, so the earlier report wins; an accepted new device bumps the user's revision.
- [ ] **Step 4: Run, expect PASS.**
- [ ] **Step 5: Commit** `feat(panel): store groups, devices and device limits`

### Task 4: Sync contract — per-group users, devices, directory

**Files:**
- Modify: `core/internal/panelsync/types.go`
- Modify: `core/internal/config/config.go` (`ClientNode`, `NodesDigest` — needed here by the directory)
- Modify: `core/internal/panel/sync.go:97` (`handlePoll`), `core/internal/panel/store/store.go` (`Changes` gains a node filter)
- Create: `core/internal/panel/directory.go` (node → `config.ClientNode`, moved out of `links.go:30-95`)
- Test: `core/internal/panel/sync_test.go`, `core/internal/config/nodes_test.go`

**Interfaces:**
- Produces (panelsync):
  - `UserRecord` gains `Groups []string json:"groups"`, `DeviceLimit int json:"device_limit"` (effective, 0 = unlimited), `Devices []string json:"devices"` (accepted device IDs, hex).
  - `type DeviceSeen struct{ UserID, ID, Name string; SeenAt int64 }` (json `user_id,id,name,seen_at`), `type DeviceRef struct{ UserID, ID string }`.
  - `PollRequest` gains `Devices []DeviceSeen json:"devices,omitempty"`, `RemovedDevices []DeviceRef json:"removed_devices,omitempty"`, `DirectoryDigest string json:"directory_digest,omitempty"`.
  - `PollResponse` gains `RejectedDevices []DeviceRef json:"rejected_devices,omitempty"`, `Directory map[string][]config.ClientNode json:"directory,omitempty"` (group ID → nodes; sent only when the digest differs), `DirectoryDigest string json:"directory_digest"`, `Load map[string]int json:"load"` (node ID → live sessions).
- Produces (config):
  - `type ClientNode struct{ ID, Name, Group string; ServerStaticKeyB64 string; Servers []ClientServer }` (yaml `id,name,group,server_static_key_b64,servers`; no json tags, like `ClientServer`).
  - `func NodesDigest(nodes []ClientNode) string` — hex of the first 8 bytes of SHA-256 over `json.Marshal(nodes)`.
- Produces (panel): `nodeEntry(n store.Node, groupName string) (config.ClientNode, bool)` (false when the node has not reported info), `(p *Panel) directory(ctx) (map[string][]config.ClientNode, string, error)`.

- [ ] **Step 1: Failing tests** (sync_test.go, with the existing poll test helpers):
  - `TestPollSendsOnlyTheNodesGroup`: users u1 in G1, u2 in G2, node in G1 → full poll lists u1 only.
  - `TestUserLeavingGroupIsDeletedOnTheNode`: after `SetUserGroups(u1, [G2])` an incremental poll from the G1 node has `Deleted` containing u1.
  - `TestNodeMovedGroupGetsFullSnapshot`: `SetNodeGroup` → next poll `Full == true` with G2's users; the poll after is incremental again.
  - `TestPollRecordsDevicesAndRejectsOverLimit`: request `Devices` over the limit → `RejectedDevices`; accepted devices appear in the user's `Devices`.
  - `TestPollRemovesDevices`: `RemovedDevices` → gone from the record.
  - `TestDirectorySentOnlyWhenChanged`: first poll has `Directory`; a poll with the returned digest has none; `Load` is always present.
  - `TestNodesDigestStable` (config): same nodes → same digest; a changed addr → different.
- [ ] **Step 2: Run, expect FAIL.** `go test ./internal/panel/... ./internal/config/`
- [ ] **Step 3: Implement.** `Changes(ctx, since int64, groupID string)`: changed users in the group → `changed`; changed users not in it → `deleted` too; tombstones as before. `handlePoll` uses the node's group, resends a full snapshot while `full_sync_rev` is owed or unconfirmed, calls `RecordDevices` and `RemoveDevice` before `Changes`. Directory covers every group (nodes resolve per user from `Groups`). `linkFor` becomes a thin caller of `nodeEntry` (Task 5 finishes it).
- [ ] **Step 4: Run, expect PASS.**
- [ ] **Step 5: Commit** `feat(panel): sync users, devices and the node directory per group`

### Task 5: Panel API and multi-node links

**Files:**
- Modify: `core/internal/panel/api.go` (routes, views, bodies), `core/internal/panel/links.go`
- Create: `core/internal/panel/groups_api.go`
- Test: `core/internal/panel/api_test.go`, `core/internal/panel/links_test.go`

**Interfaces:**
- Consumes: Task 3 store methods; Task 4 `nodeEntry`, `config.ClientNode`.
- Produces (JSON):
  - `GET/POST /api/groups` (`{id,name,nodes:int,users:int}`; POST `{name}`), `PATCH /api/groups/{id}` `{name}`, `DELETE /api/groups/{id}` (409 `group_not_empty`).
  - `GET/PUT /api/defaults` `{group_id, device_limit}`.
  - `userView` gains `groups: string[]`, `device_limit: number|null`, `devices: number`; create body gains `groups?: string[]`, `device_limit?: number|null`; patch body gains `groups?`, `device_limit?`, `clear_device_limit?`.
  - `GET /api/users/{id}/devices` → `[{id,name,first_seen,last_seen,last_node}]`, `DELETE /api/users/{id}/devices/{device}`.
  - `nodeView` gains `group_id`; `PATCH /api/nodes/{id}` `{group_id}`; create-node body gains `group_id` (required).
  - `GET /api/users/{id}/link` → `{link, qr_png}` carrying every node of the user's groups that has reported (no `?node=`); 409 `no_nodes` when none.
- [ ] **Step 1: Failing tests.** One test per route for the happy path and its refusal (`group_not_empty`, unknown group in a user's `groups` → 400, `no_nodes`). `TestLinkCarriesEveryNodeOfTheUsersGroups`: user in G1 with nodes n1, n2 (G1) and n3 (G2) → decoded link has `Nodes` n1, n2 with their own keys and the user's inline key, no top-level `Servers`.
- [ ] **Step 2: Run, expect FAIL.** `go test ./internal/panel/`
- [ ] **Step 3: Implement.** `linkFor(nodes []config.ClientNode, privB64 string) (string, error)`.
- [ ] **Step 4: Run, expect PASS.**
- [ ] **Step 5: Commit** `feat(panel): groups, defaults, devices and multi-node links in the API`

### Task 6: Client config and links with nodes

**Files:**
- Modify: `core/internal/config/config.go` (`ClientConfig.Nodes`, `NodeList`, `Validate`)
- Modify: `core/internal/sharelink/sharelink.go` (`serverOnly` keeps `Nodes`)
- Modify: `core/internal/upstream/upstream.go:111-118` (bridge uses `NodeList()[0]`)
- Test: `core/internal/config/nodes_test.go`, `core/internal/sharelink/sharelink_test.go`

**Interfaces:**
- Produces: `ClientConfig.Nodes []ClientNode` (yaml `nodes`); `func (c *ClientConfig) NodeList() []ClientNode` — `Nodes` when set, else one node `{Servers: c.Servers, ServerStaticKeyB64: c.ServerStaticKeyB64}`.
- [ ] **Step 1: Failing tests.** `TestNodeListFromOldConfig`; `TestValidateNodes`: each node needs a key and ≥ 1 server with type and addr; `Nodes` together with top-level `Servers` → error "use nodes or servers, not both". `TestLinkRoundTripsNodes`; `TestOldLinkStillDecodes` (the v0.5 `testLink` from `pkg/cgo/traffic_test.go`).
- [ ] **Step 2–4:** FAIL, implement, PASS (`go test ./internal/config/ ./internal/sharelink/ ./internal/upstream/`).
- [ ] **Step 5: Commit** `feat(core): client configs and links that carry several nodes`

### Task 7: Device section in the handshake

**Files:**
- Modify: `core/internal/session/handshake.go` (caps, initiator/responder signatures)
- Create: `core/internal/session/device.go`
- Test: `core/internal/session/device_test.go`, existing handshake tests

**Interfaces:**
- Produces:
  - `type Device struct{ ID [16]byte; Name string }`, `func DeviceID(platformID string, userPub []byte) [16]byte`.
  - `HandshakeAsInitiator(conn, local crypto.Keypair, remoteStatic []byte, device *Device)` (nil = none).
  - `Established.Device *Device` (responder side; nil when the client sent none).
  - `capDevice uint8 = 1 << 2`, msg3 only; section after the flags, before padding: `ID (16 bytes) ‖ u8 name length ‖ name`.
- [ ] **Step 1: Failing tests.** `TestDeviceTravelsInMsg3` (pipe handshake; responder sees ID and name); `TestNoDeviceIsNil`; `TestLongNameIsTruncatedTo64Bytes` (on a UTF-8 boundary); `TestDeviceIDDependsOnUser` (same platform ID, two users → different IDs).
- [ ] **Step 2–4:** FAIL, implement, PASS (`go test ./internal/session/`). Update every caller of `HandshakeAsInitiator` (`client.Handshake`, upstream) to pass the device (upstream: nil).
- [ ] **Step 5: Commit** `feat(session): carry a device ID in the handshake`

### Task 8: Control stream protocol

**Files:**
- Modify: `core/internal/frame/stream_open.go` (`StreamTypeControl StreamType = 0x04`)
- Create: `core/internal/control/control.go`, `core/internal/control/control_test.go`
- Modify: `core/internal/forward/forward.go:159-190` (dispatch control; limited sessions refuse other streams)

**Interfaces:**
- Produces (package `control`):
  - Requests (one JSON object per stream, one JSON answer, then close): `{"op":"hello","nodes_digest":"..."}`, `{"op":"devices"}`, `{"op":"remove_device","id":"<hex>"}`.
  - `type Hello struct{ State string json:"state"; Nodes []config.ClientNode json:"nodes,omitempty"; NodesDigest string json:"nodes_digest"; Load map[string]int json:"load" }` — State `"full"` or `"limited"`; `Nodes` only when the digest differs.
  - `type DeviceInfo struct{ ID, Name string; LastSeen int64; Current bool }` (json `id,name,last_seen,current`).
  - `type Handler interface{ Hello(ctx, digest string) (Hello, error); Devices(ctx) ([]DeviceInfo, error); RemoveDevice(ctx, id string) error }`
  - `func Serve(ctx, st io.ReadWriteCloser, h Handler) error`, `type Client struct{ Open func(ctx) (io.ReadWriteCloser, error) }` with `Hello`, `Devices`, `RemoveDevice` methods.
  - `forward.Options` gains `Control control.Handler` and `Limited bool`.
- [ ] **Step 1: Failing tests.** Round trip of each op over `net.Pipe`; unknown op → error answer `{"error":"unknown op"}`; a request over 4 KiB is refused. forward: `TestLimitedSessionRefusesTraffic` (reliable stream closed, control stream served).
- [ ] **Step 2–4:** FAIL, implement, PASS (`go test ./internal/control/ ./internal/forward/ ./internal/frame/`).
- [ ] **Step 5: Commit** `feat(core): control stream for session state, nodes and devices`

### Task 9: Node — device admission and the control handler

**Files:**
- Modify: `core/internal/users/schema.go` (node migration: `device_limit`, `groups`, `devices` replica), `core/internal/users/store.go` (`ReplicaUser`, `ApplyReplica`)
- Modify: `core/internal/users/sessions.go` (device dimension)
- Create: `core/internal/users/devices.go` (admission state: accepted from the replica, pending local, removals outbox)
- Modify: `core/internal/nodesync/agent.go` (send `Devices`, `RemovedDevices`, `DirectoryDigest`; apply `RejectedDevices`, `Directory`, `Load`)
- Modify: `core/internal/cli/serve/serve.go:348-463` (`handleConn`, `admit`), `core/internal/cli/serve/control.go` (new: `control.Handler` for one session)
- Test: `core/internal/users/devices_test.go`, `core/internal/nodesync/agent_test.go`, `core/internal/cli/serve/admit_test.go`

**Interfaces:**
- Consumes: Task 4 wire types; Task 7 `Established.Device`; Task 8 `control.Handler`, `forward.Options.Limited`.
- Produces:
  - `Sessions.Add(userID, deviceID string, cancel) (remove func())`, `Sessions.CloseDevice(userID, deviceID string) int`.
  - `type Admission int` (`AdmitFull`, `AdmitLimited`, `AdmitRefused`); `(*Devices) Admit(u ReplicaUser, dev *session.Device) Admission` — limit 0 → full; nil device with a limit → refused; known or pending → full; under the limit counting pending → full and pending; else limited.
  - `(*Devices) Seen() []panelsync.DeviceSeen`, `Removed() []panelsync.DeviceRef` (drained into each poll), `Reject(refs)`, `Remove(userID, id string)`.
  - The node keeps the last `Directory` and `Load`; `Hello` builds the user's node list from their `Groups`.
- [ ] **Step 1: Failing tests.** Admission table test covering each branch; `TestRejectedDeviceSessionsClose` (agent applies `RejectedDevices` → `CloseDevice` called); `TestRemoveDeviceClosesItsSessionsAndReports` (control `RemoveDevice` → sessions of that device closed, ref in next poll's `RemovedDevices`; removing the current device closes the current session — Review Focus 2); `TestDeviceDroppedFromReplicaClosesSessions` (a device missing from the new record and not pending); `TestHelloSendsNodesOnlyWhenDigestDiffers`; `TestUserWithoutGroupsGetsEmptyNodeList` (Review Focus 1).
- [ ] **Step 2–4:** FAIL, implement, PASS (`go test ./internal/users/ ./internal/nodesync/ ./internal/cli/serve/`).
- [ ] **Step 5: Commit** `feat(node): enforce device limits and answer control requests`

### Task 10: Client — node selection and failover

**Files:**
- Create: `core/internal/client/nodes.go`, `core/internal/client/nodes_test.go`
- Modify: `core/internal/client/client.go:242-332` (`Run`, `reconnectLoop`), `core/internal/client/dial.go` (`BuildFallback(servers []config.ClientServer, serverPub, logger)`)

**Interfaces:**
- Produces:
  - `type NodePicker struct{ ... }`, `func NewNodePicker(nodes []config.ClientNode, group, pinned string, probe func(ctx, config.ClientNode) (time.Duration, error), rng *rand.Rand) *NodePicker`.
  - `(*NodePicker) Next(ctx) (config.ClientNode, error)` — first call ranks by the Global Constraints rule; later calls return the next node after a failure; a group or pin the directory lacks is read as Auto, and `ErrNoNodes` comes only when no node is left to use.
  - `(*NodePicker) Fail(node string)`, `(*NodePicker) SetLoad(map[string]int)`, `(*NodePicker) SetNodes([]config.ClientNode)`.
  - `probeTCP(ctx, node) (time.Duration, error)` — TCP connect time to the node's first TCP endpoint, else QUIC endpoint via a UDP QUIC handshake attempt bounded by 2 s.
  - `TrafficOptions` (cgo) gains `group`, `node` (Task 11 wires it).
- [ ] **Step 1: Failing tests.** `TestPickerPrefersLeastLoadedWithinLatency` (latencies 20, 25, 90 ms; loads 50, 10, 0 → the 25 ms node); `TestPickerSpreadsTies` (two equal nodes, many seeds → both chosen); `TestPickerFailsOverInOrder`; `TestPickerPinnedNode`; `TestAutoPrefersLatencyAcrossGroups`; `TestReconnectMovesToNextNodeAfterHandshakeTimeout` (synctest, two fake nodes, first silent).
- [ ] **Step 2–4:** FAIL, implement, PASS (`go test ./internal/client/`). The reconnect loop builds a `FallbackDialer` per node (`BuildFallback(node.Servers, key)`), keeps per-node held-back state, and calls `Fail` on the conditions in Global Constraints.
- [ ] **Step 5: Commit** `feat(client): choose a node by latency and load and fail over`

### Task 11: Client — device ID, control requests, libveil and SDK

**Files:**
- Create: `core/internal/client/control.go` (hello after each handshake; devices; remove)
- Modify: `core/internal/client/client.go` (events), `core/pkg/cgo/veil.go`, `core/pkg/cgo/traffic.go`, `core/pkg/cgo/include/veil.h`, `core/pkg/cgo/jni_android.go`
- Modify: `sdks/veil-rs/src/lib.rs`, `sdks/veil-rs/src/ffi.rs`
- Test: `core/internal/client/control_test.go`, `core/pkg/cgo/device_test.go`, `core/pkg/cgo/traffic_test.go`

**Interfaces:**
- Produces:
  - `EventDeviceLimit EventType = 7` (Message: empty), `EventProfileUpdate EventType = 8` (Message: the new `veil://` link, re-encoded with the user's key), `EventNoNodes EventType = 9`.
  - `(*Client) SetDevice(platformID, name string)` (hashes with the user key, Task 7 `DeviceID`), `(*Client) Devices(ctx) ([]control.DeviceInfo, error)`, `(*Client) RemoveDevice(ctx, id string) error` (on a limited session, reconnects after removing).
  - C: `int veil_set_device(VeilHandle, const char* device_json)` (`{"id":"<platform id>","name":"Pixel 8 · Android 15 · Veil 0.6.0"}`, before `veil_start`), `char* veil_list_devices(VeilHandle)` (JSON array; caller frees), `int veil_remove_device(VeilHandle, const char* id)`.
  - Traffic options JSON gains `"group"` (group name, "" = Auto) and `"node"` (node ID pin).
  - Rust: `Veil::set_device(&Device)`, `Veil::devices() -> Result<Vec<DeviceInfo>>`, `Veil::remove_device(&str)`, `TrafficOptions{ group, node }`, `EventType::{DeviceLimit, ProfileUpdate, NoNodes}`.
  - JNI `nativeStart` gains `deviceJson: String`.
- [ ] **Step 1: Failing tests.** `TestHelloLimitedEmitsDeviceLimit`; `TestHelloWithNewNodesEmitsProfileUpdate` (decoded link has the new nodes and the same user key); `TestHelloSameDigestNoUpdate` (Review Focus 4: an old single-node config); `TestEmptyNodeListEmitsNoNodes`; cgo `TestSetDeviceRejectsEmptyID`; traffic `TestGroupAndNodeOptions` (unknown group → error leaving cfg as it was).
- [ ] **Step 2–4:** FAIL, implement, PASS (`go test ./internal/client/ ./pkg/cgo/`; `cargo check` in `sdks/veil-rs` runs in CI — D: has no room for a local build).
- [ ] **Step 5: Commit** `feat(core): device ID, device list and profile updates in libveil`

### Task 12: Panel web UI — groups, defaults, devices

**Files:**
- Create: `core/internal/panel/web/src/pages/groups.tsx`, `pages/groups.test.tsx`, `dialogs/group.tsx`, `components/devices.tsx`
- Modify: `src/app.tsx:36-42` (route `/groups`), `components/top-bar.tsx:8-9` (tab), `core/internal/panel/embed.go` (`spaRoutes` gains `/groups`), `src/api/types.ts`, `src/api/queries.ts`, `src/state/ui.ts` (dialog kinds `add-group`, `rename-group`, `delete-group`), `dialogs/dialogs.tsx`, `dialogs/add-user.tsx`/`edit-user.tsx` (groups multi-select, device limit field next to `QuotaField`), `dialogs/add-node.tsx` (group select), `pages/nodes.tsx` (group column + move), `pages/users.tsx` (devices count), `dialogs/user-link.tsx` (no node picker)
- Rebuild: `web/dist` via `vp build`

**Interfaces:**
- Consumes: Task 5 JSON.
- Produces: queries `useGroups`, `useDefaults`, `useUserDevices(id)`; mutations `useCreateGroup`, `useRenameGroup`, `useDeleteGroup`, `useSetDefaults`, `useRemoveDevice`, `useMoveNode`.
- [ ] **Step 1: Design pass** with interface-design and frontend-design (then impeccable and better-ui on the result): Groups page (group list with node/user counts, defaults block), devices list in the user editor (name, last seen, node, Remove), device-limit field (Default / Unlimited / number). Follow the existing panel tokens and components.
- [ ] **Step 2: Failing tests** (msw): Groups page lists groups and refuses deleting a non-empty one with the server's message; editing a user's groups sends `PATCH {groups}`; device limit "Unlimited" sends `device_limit: 0`, "Default" sends `clear_device_limit: true`; Remove device calls DELETE and the row disappears; Add node requires a group.
- [ ] **Step 3–4:** implement, `vp test` PASS, `vp build`, `go test ./internal/panel/` (embed and SPA routes).
- [ ] **Step 5: Commit** `feat(panel): groups, device limits and devices in the UI`

### Task 13: Desktop app

**Files:**
- Modify: `clients/desktop/src/profiles.js` (`servers()` reads `Nodes`; new `groupsOf(config)`), `src/main.js` (device, group/node in traffic options, events 7–9), `src/store.js` (`settings.group: ""`, `settings.pinnedNode: ""`), `src/views/connect.js` (group picker), `src/views/settings.js` (Devices row → subpage; pinned node in advanced), Create `src/views/devices.js` (list + limit state)
- Modify: `src-tauri/src/lib.rs` (`veil_start`/`tun_start` take `device`; commands `veil_devices`, `veil_remove_device`), `src-tauri/Cargo.toml` (`machine-uid` crate for the platform ID)
- Test: `src/profiles.test.js`, `src/devices.test.js`

**Interfaces:**
- Consumes: Task 11 C/Rust API and events.
- Produces: `groupsOf(config) => {id: string, name: string}[]` (unique groups in link order), `serverHosts` covering every node.
- [ ] **Step 1: Design pass** (interface-design, frontend-design, impeccable, better-ui): group picker on the connect screen, Devices subpage, the "Device limit reached" state on the connect screen with the list and Remove.
- [ ] **Step 2: Failing tests.** `serverHosts` of a two-node link returns both hosts (Review Focus 5); `groupsOf`; a `ProfileUpdate` event replaces the active profile's config and keeps its name; a device-limit event sets `status: "device_limit"`.
- [ ] **Step 3–4:** implement, `npm test` PASS. Rust builds in CI.
- [ ] **Step 5: Commit** `feat(desktop): server groups, devices and the device limit`

### Task 14: Mobile app

**Files:**
- Modify: `clients/mobile/src/shareLink.js` (`parseShareLink` accepts `Nodes`; `transportsOf`, new `groupsOf`), `src/veil.js` (`start(..., {group, node, device})`, events 7–9), `src/store.js` (`group`, `pinnedNode`), `src/screens/ConnectScreen.js` (group picker, limit state), `src/screens/SettingsScreen.js` (Devices row, pinned node in advanced), Create `src/screens/DevicesScreen.js`, `App.js` (`SCREENS.devices`), `src/appStore.js` (`PARENT_SCREEN.devices = "settings"`)
- Modify: `android/.../VeilVpnService.kt` (ANDROID_ID + `Build.MODEL`, `nativeStart(..., deviceJson)`, bridge methods `devices`, `removeDevice`), `ios/PacketTunnelProvider/VeilSession.swift` and the app's Keychain helper (random UUID stored under service `org.veil.device`, survives reinstall), the RN bridge on both platforms
- Test: `src/shareLink.test.js`, `src/devices.test.js`

**Interfaces:**
- Consumes: Task 11 C API (iOS), JNI (Android), events.
- [ ] **Step 1: Design pass** (interface-design, frontend-design, impeccable, better-ui), in the app's existing React Native Paper system.
- [ ] **Step 2: Failing tests.** A multi-node link parses and its `addresses` list every node; an old single-node link still parses; `groupsOf`; a profile update replaces the stored link.
- [ ] **Step 3–4:** implement, `npm test` PASS; Android and iOS build in CI.
- [ ] **Step 5: Commit** `feat(mobile): server groups, devices and the device limit`

### Task 15: Docs and changelog

**Files:**
- Modify: `CHANGELOG.md` (Unreleased: Added groups, multi-node links, device limit, Devices screen, bypass lists; Changed: links name every node, old apps must update), `docs/PROTOCOL.md` (msg3 device section, control stream type 0x04 and its requests), `docs/` panel guide if it describes Add node or links.
- [ ] **Step 1:** update, **Step 2:** commit `docs: groups, devices and multi-node links`

## Execution notes

- Order: 1, 2 (independent) → 3 → 4 → 5 → 6 → 7 → 8 → 9 → 10 → 11 → 12 → 13 → 14 → 15. Tasks 12–14 depend only on the JSON/C contracts above and may run in parallel subagents with disjoint files.
- Before the two-axis review (mattpocock code-review), run make-native over the branch diff.
- Local disk is nearly full: Go tests run locally; Rust, Android and iOS builds are verified in CI.

### Task 16: Panel — UI SDK select and date picker (owner request, 2026-12-08)

**Files:**
- Modify: `core/internal/panel/web/package.json` (`@ui-sdk/web`, `@ui-sdk/core`), `src/components/picker.tsx` (native `<select>` → `ui-select`), `src/dialogs/limit-fields.tsx` (`type="date"` → `ui-date-picker` with calendar), their CSS, tests.

**Interfaces:**
- Consumes: Vercel UI SDK Web Components (`@ui-sdk/web/select`, `@ui-sdk/web/date-picker`): light DOM, unstyled, live `value` properties, non-bubbling `valuechange` events with `detail.value`; date values are ISO `YYYY-MM-DD` strings.
- Produces: the same `Picker` and expiry-field props as today, so callers don't change.

- [ ] **Step 1: Design pass** (interface-design, impeccable, better-ui): style the select popup and the calendar with the panel's tokens (light and dark), keyboard and focus states.
- [ ] **Step 2: Failing tests:** choosing a group in Add node through the custom select sends it; picking an expiry date through the date picker sends the same `expires_at` as before; keyboard selection works.
- [ ] **Step 3–4:** implement (refs + `addEventListener("valuechange")`, properties set after `customElements.whenDefined`), `vp test`, `vp build`, `go test ./internal/panel/`.
- [ ] **Step 5: Commit** `feat(panel): custom select and date picker from UI SDK`
