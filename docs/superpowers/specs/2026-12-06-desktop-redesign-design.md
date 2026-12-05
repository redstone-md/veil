# Desktop client redesign (VEIL-22, desktop part)

## Why

The desktop client still wears the old look: a Linear-style dark theme
with a purple accent, Inter Tight and JetBrains Mono, a status orb with
glows, a throughput chart and stat tiles shown even when nothing is
connected. VEIL-22 calls this cheap and AI-looking and asks for one
visual language across the apps. The mobile app already moved to
direction D1 (one screen, Material 3 parts, the whole screen turns green
when connected); the desktop takes the same language.

## Goals

- The D1 language on a desktop window: system font, theme that follows
  the system, neutral palette, colour only for "connected".
- A wide window that uses its width, and a narrow window that is the
  phone layout.
- Every working desktop feature keeps a place: servers, SOCKS5 or TUN,
  networks that bypass the VPN, Russian sites bypass, cover traffic,
  traffic shaping, autostart, the live log and its export, updates.

## Non-goals and anti-goals

- No change to connection logic, the Tauri commands, the store's data or
  the events from core.
- No framework change: the client stays vanilla JS over the zustand
  store and query-core it already uses.
- Not a release: the work lands on main without a tag.
- Failure even if it works: purple glows, orbs, mono caps labels,
  decorative tiles, a chart, or any setting that does nothing.

## Approaches

1. **Narrow window only** — the phone layout in a 400 px window, as
   Mullvad does. Rejected by the owner: on a desktop it is just the phone.
2. **Wide window with a sidebar**, the current shape restyled. Keeps a
   second design apart from mobile.
3. **Wide window with a fixed connect column and tabs, narrow window as
   the phone** (chosen). The connect column is the D1 main screen and the
   signal; the right pane holds what the phone opens as pages.

## The design

Mockups: `.veil-design/e-desktop/` outside the repo (overview-dark.png,
overview-light.png, png/), built by `node tools/desktop.mjs`.

- **Window.** Native Windows/macOS frame (decorations on); closing hides
  to the tray as today. Default 960×640. Below about 720 px wide the
  layout switches to narrow; the minimum width drops to fit it.
- **Connect column (wide: left, 360 px, a rounded pane).** State title
  (Not connected, Connecting with core's stage and a progress bar,
  Connected with the session timer and transport, Couldn't connect with
  core's text and Export log), then download, upload and latency while
  connected, the current server, one full-width button. Connected turns
  this pane green, light and dark as on mobile.
- **Right pane (wide).** Tabs Servers, Settings, Log.
  - Servers: radio list (name; address and transports), a menu per row
    with Edit and Delete; "Paste from clipboard" and "Enter a link or
    config" (a dialog taking a veil:// link or YAML). With no servers:
    "Add your first server" with a veil:// field and Add.
  - Settings: Connection (start at sign-in; Russian sites bypass the VPN;
    "What goes through the VPN": All apps or Only proxy apps, with the
    admin and SOCKS5 note; Networks that bypass the VPN, opening a page
    with a list, remove buttons and an add field). Traffic (cover
    traffic; traffic shaping Off/Browsing/Video/Messaging). About
    (update row with Restart and update when one is available, else
    the version and Check; Source on GitHub; Privacy policy).
  - Log: the live log in a monospace block, Copy and Export log.
  - A failed connect switches to the Log tab.
- **Narrow.** The connect column alone with the app bar (Veil, gear);
  the server row opens Servers, the gear opens Settings, each as a page
  with a back arrow, as on the phone.
- **Removed.** "Adaptive transport" (transports follow the link order
  since VEIL-32) and "Show notifications" (nothing sends them); the
  status orb, chart, stat tiles, pills, the onboarding and update
  full-screen shells, the custom titlebar.
- **Fonts and icons.** System font stack; Material Symbols as inline SVG
  for the few icons used, no icon font; monospace only for the log and
  CIDRs.

## Left to the builder

Module split of the UI, the exact breakpoint, dialog markup, keyboard
focus order, and how the edit dialog validates a config.
