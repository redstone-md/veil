# Desktop Redesign Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Rebuild the desktop client's interface in the D1 language: a wide window with a connect column and Servers/Settings/Log tabs that collapses to the phone layout when narrow.

**Architecture:** The client stays vanilla JS over its zustand store (`src/store.js`). Pure logic (formatting, the connect column's words, server summaries, the bypass network list) moves into small tested modules, twins of the mobile ones where mobile has them. The 1,474-line `src/main.js` splits into DOM primitives, one module per view, and a slimmer `main.js` that keeps boot, persistence, connect/disconnect, updates and the event listeners. `style.css` is rewritten on Material 3 neutral tokens.

**Tech Stack:** Tauri 2, Vite 5, vanilla JS (ES modules), zustand/vanilla, `node --test`.

**Spec:** `docs/superpowers/specs/2026-12-06-desktop-redesign-design.md`. Mockups: `D:/bprojects/redstone-md/.veil-design/e-desktop/` (`index.html` holds the exact markup, sizes and colours; `png/` the renders).

## Global Constraints

- Colour only for "connected". Connected pane: light `#c9edd5` / text `#06301a` / variant `#2b5a40` / container `#a8dbb9`; dark `#0d3a22` / `#d4f6df` / `#94cfa8` / `#1f5638`. Neutral tokens as in `.veil-design/shared/m3.css`.
- Theme follows the system (`prefers-color-scheme`), no toggle.
- Fonts: `font-family: system-ui, "Segoe UI Variable Text", "Segoe UI", -apple-system, sans-serif`; monospace (`ui-monospace, "Cascadia Mono", Consolas, monospace`) only in the log and network CIDRs. Nothing loads from the network: drop the Google Fonts links in `index.html`.
- No purple, glows, orbs, charts, stat tiles, pills, uppercase tracked labels, or settings that do nothing.
- Icons: Material Symbols Outlined (weight 400) as inline SVG path data in `src/icons.js`; no icon font, no new runtime dependency.
- Copy is English, sentence case, exactly the mockup's strings unless a task says otherwise.
- No change to Tauri commands, event payloads or stored profile data. Window: `decorations: true`, `width: 960`, `height: 640`, `minWidth: 360`, `minHeight: 560`. Narrow layout below 720 px of window width.
- `clients/mobile/src/format.js` and the desktop copy stay twins; say so in both headers, as `traffic.js` does.

## Review Focus

- A long core error ("no handshake with the server in 45s: …") or long server name wraps inside the 360 px column and never pushes the button off screen. → Task 4 test on `connectView` keeps the full text; the CSS check is in Task 4 step 6.
- Resizing across 720 px while connected keeps the timer and metrics live (the patched nodes are re-created by the new layout). → Task 4 step 6 manual check.
- TUN connect without admin rights still opens the "Restart with admin rights?" dialog, and "Use SOCKS5 instead" still connects. → Task 6 step 5.
- Bypass networks: a stored value from the old textarea (comments, blank lines, CRLF) reads back as the same list; an invalid or duplicate CIDR is refused with a reason. → Task 2 tests.
- Deleting the active server, or the last one, leaves a sensible state: the next server becomes active, or the first-run panel shows and Connect is disabled. → Task 5 step 4.

---

### Task 1: Formatting twin and server summaries

**Files:**
- Create: `clients/desktop/src/format.js`, `clients/desktop/src/format.test.js` (copy of `clients/mobile/src/format.js` and its test, header names the twin)
- Create: `clients/desktop/src/profiles.js`, `clients/desktop/src/profiles.test.js`
- Modify: `clients/mobile/src/format.js` (header line naming the desktop twin)

**Interfaces:**
- Produces: `formatElapsed(seconds) -> string`, `formatRate(bytesPerSecond) -> string`, `formatLatency(ms) -> string` (as mobile).
- Produces: `serverSummary(config: string) -> { address: string, transports: string[] }` — first server's `host:port`, the transport labels in link order (`Reality`, `QUIC`, `WebSocket`, `MASQUE`), for a `veil://` link or YAML; `{ address: "", transports: [] }` when unreadable. `serverHosts(config) -> string[]` — every server's host, for TUN's `server_ips`. These replace `extractHostLine`, `extractTransportTypes`, `extractServerHosts` and `decodeShareLink` in `main.js` (move their logic, don't rewrite it).

- [ ] **Step 1: Copy the format module and its test; run `npm test` in `clients/desktop`** — Expected: the copied tests pass.
- [ ] **Step 2: Write `profiles.test.js`**: a link with servers `[{Type:"reality",Addr:"95.216.14.70:443"},{Type:"quic",Addr:"95.216.14.70:18443"}]` gives `{ address: "95.216.14.70:443", transports: ["Reality", "QUIC"] }`; YAML with `servers:` entries `type: wss` / `addr: vpn.example.net:443` gives `["WebSocket"]`; `"garbage"` gives the empty summary; `serverHosts` of the first link gives `["95.216.14.70"]` (deduplicated).
- [ ] **Step 3: Run, expect FAIL** (`profiles.js` missing).
- [ ] **Step 4: Implement `profiles.js`** from the existing extract/decode functions in `main.js:1376-1412`.
- [ ] **Step 5: `npm test` passes; commit** `feat(desktop): summarise a server's address and transports in one module`.

### Task 2: Networks that bypass the VPN

**Files:**
- Create: `clients/desktop/src/networks.js`, `clients/desktop/src/networks.test.js`

**Interfaces:**
- Produces: `parseNetworks(stored: string) -> string[]` (the setting `bypassCidrs` stays a newline-joined string; comments after `#`, blank lines and `\r` dropped); `addNetwork(stored, input) -> { stored: string } | { error: string }`; `removeNetwork(stored, cidr) -> string`. Stored text is rewritten as the clean list joined by `\n`.

- [ ] **Step 1: Write tests**: `parseNetworks("192.168.0.0/16\r\n# Apex\n\n52.40.0.0/14 # edge\n")` → `["192.168.0.0/16", "52.40.0.0/14"]`; `addNetwork("10.0.0.0/8", "192.168.1.0/24")` → `{ stored: "10.0.0.0/8\n192.168.1.0/24" }`; `addNetwork(x, "10.0.0.0/8")` with it present → `{ error: "Already in the list." }`; `addNetwork(x, "300.1.1.0/24")` and `"10.0.0.0"` → `{ error: "Enter a network like 192.168.1.0/24." }`; IPv6 `"fd00::/8"` accepted; `removeNetwork("10.0.0.0/8\n52.40.0.0/14", "10.0.0.0/8")` → `"52.40.0.0/14"`.
- [ ] **Step 2: Run, expect FAIL.**
- [ ] **Step 3: Implement** with a strict IPv4 check (four octets 0–255, prefix 0–32) and IPv6 (`URL`-free: split on `/`, prefix 0–128, address parsed by `new URL("http://[" + addr + "]")` succeeding).
- [ ] **Step 4: Tests pass; commit** `feat(desktop): keep bypass networks as a checked list`.

### Task 3: Connect column model

**Files:**
- Create: `clients/desktop/src/connectView.js`, `clients/desktop/src/connectView.test.js`

**Interfaces:**
- Consumes: `formatElapsed` etc. from Task 1 (not used inside; views use them).
- Produces: `connectView({ status, message, stage, transport, hasServer }) -> { title, detail, progress: boolean, action: { label, intent: "connect"|"stop", icon: string|null, tonal: boolean, disabled: boolean }, exportLog: boolean }`. `status` is the store's `idle|stopped|connecting|connected|error`; `stage` is the TUN progress label or "".

- [ ] **Step 1: Write tests** for each phase, strings exact: idle/stopped → `Not connected`, action `Connect` icon `power_settings_new`; no server → same with `disabled: true`; connecting → `Connecting`, detail = stage or `Starting`, `progress: true`, action `Cancel` tonal; connected → `Connected`, detail `Over QUIC` for transport `quic` (labels as in Task 1), action `Disconnect` tonal; error → `Couldn't connect`, detail = the full message (a 200-character message comes back whole), `exportLog: true`, action `Try again` icon `refresh`.
- [ ] **Step 2: Run, expect FAIL.**
- [ ] **Step 3: Implement**, mirroring `clients/mobile/src/tunnelStatus.js:96-127`.
- [ ] **Step 4: Tests pass; commit** `feat(desktop): describe the connect column for each tunnel phase`.

### Task 4: Shell, primitives, styles and the connect column

**Files:**
- Create: `clients/desktop/src/icons.js` (path data for: `power_settings_new, refresh, settings, arrow_back, chevron_right, more_vert, dns, content_paste, edit_note, description, content_copy, download, login, language, lan, alt_route, graphic_eq, tune, system_update, code, policy, open_in_new, close, check, delete, edit`; copy each `d` from `@material-symbols/svg-400/outlined/<name>.svg` via `npm pack`, no dependency added)
- Create: `clients/desktop/src/dom.js` (`el`, moved from `main.js:1450`; `icon(name, size = 20)`; `listItem({ icon, lead, headline, support, trail, onClick })`; `switchControl(on, onChange, label)` with `role="switch"` and `aria-checked`; `segmented(options: {value,label}[], value, onChange)` with `aria-pressed`; `textButton(icon, label, onClick)`)
- Create: `clients/desktop/src/views/connect.js` — `renderConnect(host, { narrow })` and `patchLive()` (updates `#timer`, `#rate-down`, `#rate-up`, `#latency` in place)
- Modify: `clients/desktop/src/main.js` — new `render()`: `.window` → `.connect` + `.pane` (wide) or the narrow page stack; layout from `matchMedia("(max-width: 719px)")` change events
- Modify: `clients/desktop/src/store.js` — state `tab: "servers"|"settings"|"log"` (replaces `view`), `subpage: null|"networks"`, `narrowPage: null|"servers"|"settings"|"log"`
- Rewrite: `clients/desktop/src/style.css`; Modify: `clients/desktop/index.html` (drop the Google Fonts links)
- Modify: `clients/desktop/src-tauri/tauri.conf.json` (window values from Global Constraints)

**Interfaces:**
- Consumes: Tasks 1 and 3.
- Produces: `el`, `icon`, `listItem`, `switchControl`, `segmented`, `textButton` from `dom.js`; `renderConnect`, `patchLive` from `views/connect.js`; `state.tab`, `state.subpage`, `state.narrowPage`; a views contract `render<Name>(host)`.

- [ ] **Step 1: Build `icons.js` and `dom.js`.**
- [ ] **Step 2: Rewrite `style.css`** on the mockup's tokens and sizes (`e-desktop/index.html` styles are the reference: pane 360 px, radius 24, headline 600 48/52, timer 400 64/68, button 52 high).
- [ ] **Step 3: Write `views/connect.js`** from `connectView`; the server row shows the active profile (`serverSummary`), in narrow it carries a chevron and opens `narrowPage = "servers"`; the button calls `connect()` or `disconnect()` from `main.js` (pass them in, don't import `main.js`). Live numbers: the rate is `throughput.lastRateRx/Tx` through `formatRate`, latency `liveStats.session?.srtt_ms` through `formatLatency` (check the field name in `veil_metrics_json`), timer `formatElapsed`.
- [ ] **Step 4: New shell in `main.js`**: delete the titlebar, sidebar, home, orb, chart, pills, onboarding and update shells; the 1 s tick and the kind=4 event call `patchLive()` instead of patching old ids. Right pane is a placeholder per tab until Tasks 5–7.
- [ ] **Step 5: `npm test` and `npm run build` pass.**
- [ ] **Step 6: Run `npm run tauri:dev`**, compare with `e-desktop/png/{idle,connecting,connected,error}-{light,dark}.png`; connect to the test node, resize below and above 720 px while connected and check the timer keeps ticking; force a long error (a wrong server key) and check it wraps above the button.
- [ ] **Step 7: Commit** `feat(desktop): rebuild the window around the connect column`.

### Task 5: Servers tab

**Files:**
- Create: `clients/desktop/src/views/servers.js` — `renderServers(host)`
- Create: `clients/desktop/src/dialogs.js` — the restyled modal and toast moved from `main.js:1057-1132` (same `openModal(opts)` contract)
- Modify: `clients/desktop/src/main.js` (profile actions stay here: `selectProfile`, add, edit, delete)

**Interfaces:**
- Consumes: `listItem`, `icon`, `textButton` (Task 4), `serverSummary` (Task 1).
- Produces: `openModal`, `closeModal`, `toast` from `dialogs.js`.

- [ ] **Step 1: List** rows: radio (current = `activeId`), name, `address · Reality, QUIC`; the row selects; `more_vert` opens a menu with Edit (dialog with Name and Configuration fields, replaces the editor view) and Delete (confirm dialog).
- [ ] **Step 2: Add a server**: "Paste from clipboard" reads `navigator.clipboard.readText()` and adds it if it holds a `veil://` link, else toasts `No veil:// link in the clipboard.`; "Enter a link or config" opens the existing add dialog.
- [ ] **Step 3: First run** (no profiles): heading `Add your first server`, the mockup's sentence, a `veil://` field with Add, and Paste from clipboard; Connect in the column is disabled.
- [ ] **Step 4: Check** deleting the active server makes the next one active, deleting the last shows the first-run panel. `npm run build` passes; compare with `png/idle-*.png` and `png/first-*.png`.
- [ ] **Step 5: Commit** `feat(desktop): list and add servers in the Servers tab`.

### Task 6: Settings tab and bypass networks page

**Files:**
- Create: `clients/desktop/src/views/settings.js` — `renderSettings(host)`; `clients/desktop/src/views/networks.js` — `renderNetworks(host)`
- Modify: `clients/desktop/src/store.js` (drop `transport` and `notifications` from the initial settings), `clients/desktop/src/main.js` (drop their uses)

**Interfaces:**
- Consumes: `switchControl`, `segmented`, `listItem` (Task 4); `parseNetworks`, `addNetwork`, `removeNetwork` (Task 2); `patchSettings` in `main.js`.

- [ ] **Step 1: Settings** in the mockup's order and copy: Connection (`Start Veil when you sign in` → `set_autostart`; `Russian sites bypass the VPN`; `What goes through the VPN` segmented `All apps` = `mode: "tun"` / `Only proxy apps` = `mode: "socks5"`, refused with a toast while connected as `modeCard` does now, and the note line; `Networks that bypass the VPN` with `N networks`, opens `subpage = "networks"`, shown only in TUN mode). Traffic (`Cover traffic` = `decoy`; `Traffic shaping` Off/Browsing/Video/Messaging = `mimicry` `""/browse/video/msg`). About (update row, see Task 7; `Source on GitHub`, `Privacy policy` open in the browser).
- [ ] **Step 2: Networks page**: back arrow to Settings, the note line, one row per network with a remove button, an add field with Add showing `addNetwork`'s error under it.
- [ ] **Step 3: `npm test`, `npm run build` pass;** compare with `png/settings-*.png`, `png/settings-end-*.png`, `png/networks-*.png`.
- [ ] **Step 4: Narrow**: the gear opens Settings as a page with a back arrow; compare with `png/narrow-settings-*.png`.
- [ ] **Step 5: TUN without admin**: run unelevated, choose All apps, Connect → the elevation dialog appears; "Use SOCKS5 instead" switches the segment and connects.
- [ ] **Step 6: Commit** `feat(desktop): settings and bypass networks in the D1 layout`.

### Task 7: Log tab, updates and clean-up

**Files:**
- Create: `clients/desktop/src/views/log.js` — `renderLog(host)`
- Modify: `clients/desktop/src/main.js` (error → `tab = "log"`; update row; delete dead code), `clients/desktop/README.md`, `CHANGELOG.md`

- [ ] **Step 1: Log**: the caption `Stays on this computer until you export it`, Copy (`state.log` joined) and Export log (`export_log`), lines in monospace with time first, newest at the bottom and scrolled into view.
- [ ] **Step 2: A failed connect** (status becomes `error`) sets `tab = "log"` in wide and leaves narrow on the connect column (its Export log button covers it).
- [ ] **Step 3: Update row** in About: with `state.update?.update_available`, `Update available`, `<current> → <latest>, signature verified`, button `Restart and update` → `doApplyUpdate()`; otherwise `Version <current>` with a `Check` button → `doCheckUpdate()`. The auto-check prompt keeps the restyled modal.
- [ ] **Step 4: Delete** what nothing calls any more (`throughput.down/up` buffers, chart, orb, pills, `GLYPHS`, `veilMarkSVG`, cipher and streams formatters) and the old CSS; `grep` for each name to prove it.
- [ ] **Step 5: Docs**: `clients/desktop/README.md` layout section; `CHANGELOG.md` [Unreleased] entry: the desktop app is rebuilt in the mobile app's design, a wide window with servers, settings and the log beside the connection, the phone layout when narrow; the transport choice and notifications settings are gone (neither did anything).
- [ ] **Step 6: Verify**: `npm test`, `npm run build`; push and watch the desktop workflow (`gh run list --branch feat/desktop-redesign`) until green; screenshots of every mockup frame from `tauri dev` side by side with `png/`.
- [ ] **Step 7: Commit** `feat(desktop): log tab, update row and removal of the old shell`.
