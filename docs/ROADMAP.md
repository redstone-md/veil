# Roadmap and project status

**Alpha. Under active development. Not audited, not ready for production use.**

Where we are on the [roadmap](../PRD.md#18-roadmap):

- [x] **Phase 0** — Foundation: spec, threat model, ADRs, QUIC + Noise XK skeleton.
- [x] **Phase 1** — Core MVP: VWP/1 frames, multiplexed sessions, SOCKS5 client,
      end-to-end TCP forwarding, Docker Compose deploy.
- [x] **Phase 2** — Anti-DPI layer: WebSocket-over-TLS transport, uTLS browser
      fingerprint mimicry, multi-transport listener / fall-back dialer, dynamic
      SNI pool, cover-traffic decoy engine.
- [x] **Phase 2.5** — TLS-Reality transport: client embeds an HMAC-derived
      auth tag in the TLS SessionID; server verifies against the per-deployment
      secret derived from its static Noise XK key. Probe traffic (anything
      without a valid tag) is transparently spliced to the configured target
      origin so probes see a real, third-party TLS response (real cert, real
      content). Authenticated clients get a forged TLS cert whose SAN names
      the target SNI, then run a Noise XK + VWP/1 session inside.
- [x] **Phase 3** — Self-host UX (CLI half): SQLite-backed user store with
      quotas / expiry / status flags, `veil user` CRUD subcommands, an
      embedded admin HTTP API protected by HTTP Basic auth backed by an
      `admin_users` table, a minimal HTML dashboard served from the same
      binary (both since replaced by the panel), and an
      [INSTALL guide](INSTALL.md) walking through end-to-end bring-up.
- [x] **Phase 3.5** — Operator polish: caddyserver/certmagic-backed
      ACME (Let's Encrypt) for WSS/Reality, per-user quota enforcement
      in the data path (in-flight cutoff, monthly reset), polished
      Web admin UI (sortable / filterable table, inline quota and
      expiry editors), and a Tauri installer **scaffold** with the
      Docker compose generator workflow wired up. SSH and edge
      installer paths land in the next milestone.
- [x] **Phase 3.6 (installer SSH workflow + real-world bring-up)** —
      The Tauri installer's SSH workflow is now functional: connect,
      upload the bundled `veil` binary, write `/etc/veil/server.yaml`
      and a systemd unit, enable + start the service, tail the
      logs back to the operator. Backed by `russh` (ring crypto
      backend, no NASM dependency on Windows) wrapped in two
      `#[tauri::command]` handlers (`ssh_probe`, `ssh_install`).
      [docs/REAL_WORLD_VERIFICATION.md](REAL_WORLD_VERIFICATION.md)
      captures the first end-to-end run against a real Lithuania
      VPS — three transports (Reality, WSS, QUIC) bound at once,
      30-stream multiplex, throughput numbers vs direct, Reality
      probe behaviour.
- [x] **Phase 3.7 (installer release + edge bundle generator)** —
      a tag-triggered cross-platform installer build matrix
      (`.github/workflows/installer.yml`) producing
      `.AppImage` / `.deb` / `.dmg` / `.app` / `.msi` artefacts
      and attaching them to the matching GitHub Release.
      Plus the installer's Edge workflow is now functional:
      pick Deno Deploy or Fly.io, fill in origin host/port/path,
      hit Generate, and the GUI emits a complete folder of
      worker source + provider config + DEPLOY recipe that the
      operator runs through `deployctl deploy` / `fly deploy`.
- [x] **Phase 3.8 (auto-fetch + codesigning hooks)** — the
      installer's SSH workflow now auto-detects the remote
      architecture, downloads the matching `veil` binary from
      the latest GitHub Release, and uploads it without an
      operator file-pick step. The installer CI workflow gains
      opt-in macOS / Windows codesigning hooks (`APPLE_*`,
      `WINDOWS_*`, `TAURI_SIGNING_*` secrets) — missing secrets
      fall back to an unsigned build, present secrets sign +
      notarise. `docs/RELEASING.md` walks operators through
      the secret setup.
- [x] **Phase 3.9 (direct edge deploy)** — installer pushes the
      generated edge bundle straight to the provider's API via a
      paste-in personal-access token. `installer/src-tauri/src/edge_deploy.rs`
      drives Deno Deploy (`POST /v1/projects` + `/deployments`) and
      Fly.io Machines (`POST /v1/apps` + `/machines`); two Tauri
      commands (`edge_deploy_deno`, `edge_deploy_fly`) surface the
      flow to the GUI, which adds a token + app input + deploy
      button to the existing edge form. Token stays in process
      memory for the duration of one API call (never written to
      disk) — operator revokes from the provider dashboard after.
- [x] **Phase 6.5 (distribution channels)** — release.yml now
      builds + pushes a multi-arch (`linux/amd64,linux/arm64`)
      Veil server image to `ghcr.io/redstone-md/veil:vX.Y.Z` and
      `:latest` on every tag, with cosign-keyless signing of the
      image manifest. Homebrew formula skeleton at
      `deploy/homebrew/veil.rb` and Scoop manifest at
      `deploy/scoop/veil.json` (with checkver / autoupdate blocks)
      land alongside docs walking maintainers through the per-
      release update of the tap and bucket repos.
- [x] **Phase 4 (CLI/SDK half)** — Refactor of the connect path into
      a reusable `internal/client.Client`, a CGO-built libveil shared
      library exposing a stable C ABI (`core/pkg/cgo` +
      `core/pkg/cgo/include/veil.h`), a safe Rust crate over that ABI
      at `sdks/veil-rs`, a ctypes Python package at `sdks/veil-py`,
      and a `veil://` share-link URI scheme so client configs can be
      distributed as a single one-line string (printed by
      `veil user show-config`, accepted by `veil connect --link`).
- [x] **Phase 4.5 (desktop client scaffold)** — `clients/desktop/`
      Tauri 2 app linking the safe `veil-rs` SDK; `veil_start` /
      `veil_stop` / `veil_metrics_json` Tauri commands drive an
      in-process Veil session and forward every runtime event to
      the JS frontend via the `"veil-event"` channel. Status panel
      with status dot, transport label, byte counters, last-event
      line, and a paste-in config text-area persisting through
      `localStorage`. The libveil shared library ships next to the
      binary (built from `core/pkg/cgo`).
- [x] **Phase 4.7 (desktop polish)** — system tray with
      Connect/Disconnect/Show/Quit menu and click-to-restore;
      close-to-tray (window hide instead of process exit); OS
      notifications on connect/error/transport-switch via
      `tauri-plugin-notification`; launch-at-login toggle via
      `tauri-plugin-autostart` (LSSharedFileList / xdg autostart /
      Windows Run key); profile manager (multi-config dropdown with
      add/delete/save) plus a settings panel (autostart, mimicry,
      decoy, notifications), persisted through `tauri-plugin-store`;
      in-app update check + apply that delegates to the bundled
      `veil update` CLI (new `--json` flag on `veil update check`).
- [x] **Phase 4.6 (mobile + Node bindings, scaffold)** —
      `sdks/veil-node/` napi-rs crate that wraps `veil-rs` to ship
      a `@veil/node` package (Veil class with start/stop/metrics +
      ThreadsafeFunction-bridged event callback);
      `clients/mobile/` Expo bare React Native app sharing the
      desktop UX (status, profiles, settings, log) over a thin
      `src/veil.js` native-bridge module;
      `clients/mobile/android/` Kotlin `VeilVpnService` + RN
      `VeilBridgeModule` handling the `VpnService.prepare()`
      consent dance and forwarding events to JS;
      `clients/mobile/ios/PacketTunnelProvider/` Swift
      `NEPacketTunnelProvider` + `VeilSession` wrapper over the C
      ABI through a bridging header. The platform-side `cgo` entry
      points (`jni_android.go`, `ne_ios.go`) for TUN ingestion are
      pending; tracked in the per-platform READMEs.
- [x] **Phase 5 (hardening half)** — statistical mimicry profiles
      (browse / video / messaging / search) wired into the data path
      via packet padding + inter-arrival jitter; multi-listen per
      transport so a single config entry can bind several IPs/ports;
      Go-native fuzz tests for the binary parsers (frame codec,
      Reality ClientHello, share-link) plus a nightly `fuzz.yml`
      workflow; an `AUDIT_PREP.md` checklist that scopes the
      upcoming external review.
- [x] **Phase 5.5 (auto-update + skeletons)** — `veil update`
      subcommand: GitHub releases query, platform asset download,
      SHA-256 checksum verification, atomic binary replace
      (Unix rename / Windows aside-stage). MASQUE transport
      skeleton + ADR-0003 documenting the design. Edge-backend
      reference Deno Deploy worker (`deploy/edge/deno/`) +
      ADR-0004 documenting the trust model and Fly.io variant
      plan.
- [x] **Phase 5.6 (auto-update + edge polish)** — Sigstore
      cosign-keyless signature verification on auto-updates
      (`veil update apply --cosign`), a Fly.io edge worker
      (`deploy/edge/fly/`) functionally equivalent to the Deno
      Deploy reference but suitable for operators who need the
      regions / bandwidth / container debuggability Fly offers,
      and a deeper ADR-0003 update with the concrete `masque-go`
      v0.3 API findings + nested-QUIC architecture sketch.
- [x] **Phase 5.7 (functional MASQUE)** — wired
      `github.com/quic-go/masque-go` v0.3 into `transport/masquetr`
      as a real listener + dialer pair. Server is an HTTP/3 endpoint
      whose CONNECT-UDP handler forwards every datagram to a
      configured loopback inner-QUIC listener; client composes
      outer-QUIC + HTTP/3 + CONNECT-UDP + inner-QUIC in one Dial and
      returns the inner stream. Outer `EnableDatagrams` plus a
      1350-byte `InitialPacketSize` are required so the inner QUIC's
      1200 MTU survives the proxy hop. End-to-end roundtrip test in
      `roundtrip_test.go`.
- [x] **Phase 6 (release machinery)** — tag-triggered cross-platform
      `release.yml` workflow that builds the full asset matrix,
      signs every artefact with cosign keyless via the workflow's
      GitHub OIDC identity, generates per-binary SBOMs via syft,
      and uploads everything to a GitHub Release. CHANGELOG in the
      Keep a Changelog 1.1 format covering every shipped phase.
      `docs/RELEASING.md` operator process, `docs/LAUNCH_CHECKLIST.md`
      pre-GA verification checklist.
- [x] **Phase 6.6a** — tagged releases end-to-end through the full
      release pipeline (v0.1.0-alpha.1 onward; latest v0.1.1).
- [x] **Panel, step 1** — `veil panel serve`: one web console for
      users, quotas and nodes. Nodes join with `veil serve --join`,
      poll the panel over HTTPS and keep serving on their last state
      when it is down; usage and quotas count across nodes. Replaces
      the per-node admin page and its CLI command.
- [ ] **Panel, step 2** — one link per user that carries every node.
- [ ] **Panel, step 3** — clients fall back across the nodes in a link
      when one is blocked.
- [ ] **Phase 6.6b** — external security audit kickoff (depends on
      funding).

APIs, configuration formats, and the wire protocol are unstable and will
change without notice until the v1.0 release.
