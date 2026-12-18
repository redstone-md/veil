# Veil panel design system

> **Superseded** by [console.md](console.md) for the React console. Kept as the record of the first panel's mockups.

Source of truth for the mockups in this folder (`styles.css`, `_tools/build.mjs`, `shots/`). Build the panel from these values; where this file and a screenshot disagree, the screenshot is the bug.

## Direction

- **Who and what.** One operator who runs a few Veil nodes for people they know. They open the panel to answer "who is close to their quota, who expired, is a node down", then add a person or hand out a link. Often on a phone.
- **Feel.** An instrument panel on a night shift: quiet, exact, a little terse. Nothing on the screen sells anything.
- **Focal point.** The table (users, nodes or groups). The live strip above it is a glance, not a dashboard.
- **Palette source.** The app icon: ink `#111418`, paper `#f3f4f6`, orange `#ff5a36`. Neutrals are a graphite ramp between ink and paper. Orange is the only accent.
- **Signature.** The live dot beside "Throughput now" and the throughput bars in 10 s steps (the cadence nodes report usage). The dot is filled orange only while data is fresh; it turns hollow grey when the panel stops answering.
- **Accent budget.** Orange appears on the primary button, the focus ring and the live dot. Nowhere else. Amber and red mean "near a limit" and "blocked or destructive".
- **Rejected defaults.** Sidebar navigation for three pages (top tabs instead). A row of equal stat cards (one borderless strip, throughput wider than the rest). Status pills (dot plus word). A multi-range chart (the data has 10 s batches, so a two-minute bar strip is the honest size).

## Colour tokens

| Token | Light | Dark | Role |
| --- | --- | --- | --- |
| `--bg` | `#f3f4f6` | `#111418` | page |
| `--surface` | `#ffffff` | `#181c21` | top bar, tables, dialogs, inputs |
| `--sunken` | `#eceef1` | `#0d0f12` | read-only values (link, command), segmented track |
| `--hover` | `#f6f7f9` | `#1e2329` | row and button hover |
| `--line` | `#dfe2e7` | `#272c33` | hairlines, table border |
| `--line-strong` | `#c3c8cf` | `#3a414a` | control borders |
| `--text` | `#111418` | `#eceef1` | primary |
| `--text-2` | `#4d5560` | `#aab1bb` | secondary, labels |
| `--text-3` | `#656d79` | `#8b939e` | muted, placeholders, IDs |
| `--accent` / `--on-accent` | `#ff5a36` / `#111418` | same | primary action, focus ring, live dot |
| `--ok` | `#1f7a45` | `#6fca90` | active / online dot |
| `--warn` / `--warn-fill` | `#8a5300` / `#d08a00` | `#ecb548` / `#e0a52c` | text / bar at 90% or more, expiring within 7 days, outdated node, a node offline |
| `--bad` / `--bad-fill` / `--on-bad` | `#b3261e` / `#c8382e` / `#ffffff` | `#ff8b7b` / `#ef6351` / `#111418` | over quota, expired, offline, destructive button |
| `--meter` / `--track` | `#7b838e` / `#e4e7eb` | `#8b939e` / `#2a3037` | usage bar and sparkline fill / bar track |
| `--scrim` | `rgba(17,20,24,.45)` | `rgba(0,0,0,.6)` | behind dialogs |

Theme follows `prefers-color-scheme`. Every text pair above is at least 4.5:1 on every surface it sits on (`_tools/shoot.mjs` prints the ratios). Accent text is never used on light surfaces (3.1:1); the accent button carries ink text (5.9:1). A QR code is always black on a white tile.

## Depth

Borders and surface steps, no shadows on resting elements.

- Page `--bg` → raised `--surface` with a 1px `--line` border (tables, top bar bottom edge).
- Read-only values sit one step down on `--sunken`. Editable inputs stay on `--surface` with a `--line-strong` border, so "can type here" and "can only copy this" look different.
- Only floating layers get a shadow. Dialog and popover, light: `0 1px 2px rgba(17,20,24,.06), 0 12px 32px rgba(17,20,24,.14)`. Dark: `0 0 0 1px #2f353d, 0 16px 40px rgba(0,0,0,.5)` (a ring does the work; the shadow barely reads).
- Radius scale: 2 (bars), 8 (buttons, inputs, popover, QR tile, segmented track; its thumb is 5), 12 (tables, notices, empty states), 16 (dialogs).

## Spacing

Base unit 4px; every margin, padding and gap is a multiple of 4 (4, 8, 12, 16, 20, 24, 28, 32, 36, 48, 56, 64). Exceptions, all nudges inside a small control: 2px between a label and its caption, 3px segmented-track padding, and the 1px table and input borders.

- Page: max width 1264, side padding 32 (16 on the phone), top 28, bottom 48.
- Top bar: 56 high. Brand to tabs 36. Tab padding 0 12, active underline 2px in `--text`.
- Live strip: columns `1.5fr 1fr 1fr 1fr 1fr`, cells padded 0 24 with a `--line` divider on the left; label to value 4, value to caption 4, value to unit 8.
- Strip to toolbar 32, toolbar to table 16. Toolbar gap 12.
- Table: header row 40, body row 56, left padding 20, right 8, column gap 24 (users) / 16 (nodes).
- Dialog: padding 24, title to first field 20, between fields 24, label to control 8, control to hint 8, footer 24 above, button gap 8.
- Phone breakpoint: 760px. Rows become blocks with 16 padding; the strip becomes throughput on its own line plus a 2 by 2 grid.

## Type

Scale: 12, 13, 14, 16, 18, 20, 28. From 14 up it steps by roughly 1.125 (a dense-tool ratio) and jumps to 28 for the strip values; 12 and 13 are the two sub-body sizes, told apart by colour as much as size. Inter Tight (variable, shipped, OFL) for the interface; JetBrains Mono (shipped, OFL) only for machine strings: IDs, hosts, keys, commands, the commit hash. `font-variant-numeric: tabular-nums` on the whole document. Sentence case everywhere, no uppercase labels, no italics.

| Role | Size / line | Weight | Colour |
| --- | --- | --- | --- |
| Stat value | 28 / 36, tracking -0.02em | 600 | `--text` |
| Page heading | 20 / 28, tracking -0.015em | 600 | `--text`; count beside it 400 `--text-3` |
| Dialog title | 18 / 24, tracking -0.01em, `text-wrap: balance` | 600 | `--text` |
| Brand, phone row name | 16 / 24 | 600 | `--text` |
| Body, table cells, buttons | 14 / 20 | 400; names and primary buttons 600; buttons and key figures 500 | `--text` |
| Labels, table header, hints | 13 / 20 | 500 labels, 400 hints | `--text-2` |
| Captions under a value | 12 / 16 | 400 | `--text-3`, or `--warn` / `--bad` |
| Mono | 13 / 18 (12 / 16 for IDs and hosts under a name) | 400 | `--text` or `--text-3` |

Hierarchy inside a row comes from weight and colour at one size: name 600, figures 500, the rest 400 in `--text-2`.

## Components

- **Button** — 36 high, padding 0 16, radius 8, 14/500, 1px `--line-strong` on `--surface`; hover `--hover`. Primary: `--accent` fill, `--on-accent` text, 600, hover `--accent-hover` (`#ff6a49`). Destructive: `--bad-fill` fill, `--on-bad` text, 600 (only inside a confirmation). Danger outline: default button with `--bad` text (opens a confirmation). Quiet: no border, `--text-2`. 44 high on the phone. One primary per view. Labels name the result ("Add user", "Copy link", "Copy command", "Reset key"); no icon beside a label.
- **Icon button** — 40 by 40 hit area (44 on the phone), 16px line icon, 1.4 stroke, `--text-2`; hover `--hover` fill and `--text`. Always has `aria-label` and `title`. Used only for row actions. User row: link and QR code, edit, delete. Group row: rename (edit glyph), delete. Device row in Edit user: remove, at once and without a confirmation (the device can connect again). Node row: remove; a node still waiting also gets "New join command" (prompt glyph `>_`), which revokes the old token and opens Add node step 2 with a fresh command. The panel keeps only a hash of the token, so an issued command can never be shown again.
- **Input** — 36 high, padding 0 12, radius 8, `--line-strong` border on `--surface`; placeholder `--text-3`; focus is a 2px `--accent` outline at 1px offset. Unit suffix ("GB") inside the field in `--text-2`. Read-only value: same box on `--sunken` with a `--line` border.
- **Filter field** — input, 240 wide, placeholder "Filter by name or ID", no icon.
- **Segmented control** — track `--sunken`, 1px `--line`, padding 3, radius 8; option padding 4 16, 14/500; selected option `--surface` with a 1px `--line-strong` ring, radius 5.
- **Radio** — 16px circle, 1.5px `--text-3`; selected is a 5px `--text` ring. Label 8 to the right.
- **Checkbox** (groups in Add and Edit user) — 16px square, radius 4, 1.5px `--text-3`; checked fills `--text` with the tick drawn in `--surface`. Label 8 to the right; boxes wrap with 20 between them.
- **Picker** — UI SDK's `ui-select`, no native select: the trigger is an input box (36, radius 8) with the picked name and a 16px chevron in `--text-2`; empty shows an en dash, and a required one left empty turns its border `--bad` once the form is sent. Its list floats (see Floating surface): at least the trigger's width, at most 320 wide and 320 high, then it scrolls; rows 32 high (44 on the phone), padding 6 8, radius 4, a long name wraps; the pointer's row takes `--hover`, the keyboard's also the 2px `--accent` ring inside it; the picked row ends in a 16px check in `--text`. Quiet variant in a table cell (a joined node's group; a waiting node shows its group as plain text, since it moves only once joined): no border, 32 high, padding 0 4 0 8, pulled 8 left so its text lines up with the column, `--hover` fill on hover and while open, chevron `--text-3`.
- **Day picker** (Expiry) — UI SDK's `ui-date-picker`, no native date field: an input box 152 wide holding the typed day, day first in the panel's English (`en-GB`, "12/12/2026"; the calendar's names in English too) and a 28px calendar button, radius 4, `--text-2` glyph, `--hover` on hover and while open. Text that is not a day turns the border `--bad`. Under "Never" the field is disabled at 0.5, keeping its day for a switch back to "On"; until the date picker loads (with the first one shown) it is the empty box, the same size. The calendar floats under the whole box (see Floating surface), padding 12: a header with previous and next icon buttons (32) around the month 14/600, short weekday names 12/500 `--text-3`, then six weeks of 32px days (36 on the phone) 2 apart, radius 5. Days of the next and previous months `--text-3`; today 600 inside a 1px `--line-strong` ring; the picked day filled `--text` with `--surface` text at 600, as a checked box is; hover `--hover`.
- **Floating surface** (the picker's list, the calendar) — `--surface`, radius 8, padding 4 (12 for the calendar), the floating shadow, a transparent 1px border so forced colours still draw an edge, 4 from its trigger.
- **Device limit** — radios Default (N), Unlimited, Up to [count]; the count input is 64 wide, 12 after its radio, and the row wraps when the three do not fit. The panel default offers only Unlimited and Up to.
- **Devices list** (Edit user, after Expiry, before Reset key) — legend-styled title "Devices", rows 48 high between `--line` hairlines: name 14/500 over the last node 12 `--text-3`, last seen 13 `--text-2` right, then the remove icon button pulled 12 right so the glyph meets the dialog's edge. A failed removal shows the reason 12 `--bad` under its row. No devices: "None yet" in `--text-3`.
- **Live strip stat** — label 13 `--text-2`, value 28/600, unit or "of N" 14 `--text-2` 6 to the right. No card, no icon. A value turns `--warn` or `--bad` only when it needs action.
- **Sparkline** — 12 bars, 8 wide, 4 gap, 36 high, radius 1.5, `--meter`; the newest bar `--text`. All zero draws a single 2px baseline.
- **Usage cell** — line 1: used figure 500 plus "of N GB" in `--text-2`, percent right-aligned; line 2: 4px bar on `--track`, 4 below the text. Fill `--meter`, `--warn-fill` at 90% or more, `--bad-fill` at 100%; the percent takes `--warn` / `--bad` at 600. No quota: figure and "No limit" in `--text-3`, no bar. Max width 340.
- **Status** — 8px dot plus word, gap 8. Active / Online: `--ok` dot, plain text. Disabled / Waiting: hollow dot, `--text-2`. Expired / Over quota / Offline: `--bad-fill` dot, `--bad` text 500. API values: `active`, `revoked` ("Disabled"), `expired`, `quota_exceeded` ("Over quota").
- **Table** — `--surface`, 1px `--line`, radius 12, rows separated by `--line`. Header 13/500 `--text-2`. Numeric columns right-aligned. Users columns: `minmax(150px,1.15fr) minmax(220px,1.5fr) 72 124 132 116 120` (devices "2 of 3" in the third, amber at the limit). Nodes columns: `minmax(110px,1fr) 112 188 112 64 96 128 minmax(120px,1.2fr) 88` (group second; 8 apart at their narrowest below 1080). Groups columns: `minmax(160px,1fr) 112 112 88`.
- **Popover** (usage by node) — `--surface`, floating shadow, radius 8, padding 12 16, min width 200, 8 below the usage cell; rows 13/24, name left, figure right. Opens on hover or keyboard focus of the usage cell; not on the phone.
- **Dialog** — `--surface`, radius 16, padding 24, floating shadow, centred on `--scrim`. Widths: 440 (forms, confirmations, both Add node steps), QR side plus 50 (link). Footer right-aligned, cancel then action. A confirmation states the consequence in one or two sentences and its action button repeats the verb in the title.
- **QR** — module count times 3px (quiet zone included) so modules are whole pixels; white tile, radius 8, 1px `--line`.
- **Notice** (panel not answering) — `--surface`, 1px `--line-strong`, radius 12, padding 8 8 8 20, text left, one button right. No coloured edge.
- **Empty state** — table surface, padding 56 20 64, text block 440 wide: 18/600 title, one or two sentences in `--text-2`, primary button 20 below.

## States

- Hover: rows and buttons step to `--hover`. Focus: 2px `--accent` outline, 2px offset, on every interactive element. Disabled controls: 50% opacity, no hover. Pending button: label swaps to the verb in progress ("Saving"), width held.
- Loading: table rows keep their height with `--track` blocks in place of text; the strip shows an en dash for each value.
- Stale: live dot hollow, label gives the time of the last good data, notice above the toolbar with Retry (`shots/users-stale.png`).
- Empty: `shots/users-empty.png`, `shots/nodes-empty.png`.

## Motion

Follows the transitions-dev token scale; install its `_root.css` once and reference the tokens. Only `transform`, `opacity`, `filter` and colours animate. No looping motion anywhere: the live dot does not pulse.

| Where | Pattern | Tokens |
| --- | --- | --- |
| Dialog open | modal open: scale from `--scale-large` (0.96) plus fade, scrim fades with it | `--duration-fast` (250ms), `--ease-smooth-out` |
| Dialog close | modal close: scale to 0.96 plus fade | `--duration-quick` (150ms), `--ease-smooth-out` |
| Add node, step 1 to step 2 | page side-by-side inside the dialog (step 1 slides out left, step 2 in from the right); both steps are 440 wide, height change is not animated | `--duration-fast`, `--ease-smooth-out`, `--distance-base` (8px), `--blur-medium` (3px) |
| Usage-by-node popover | tooltip: 80ms intent delay, fade plus scale from `--scale-small` (0.98), origin top left of the cell; out is near instant | in `--duration-quick` `--ease-out` after `--duration-micro`; out 50ms `--ease-out` |
| Live numbers in the strip, node throughput and sessions | number subtle change: only changed digits cross-fade, rising when the value went up and falling when it went down | 455ms, `--ease-smooth-out`, distance 0.14em, blur 0.042em |
| Sparkline update | on each 10 s sample every bar slides one step left and the new bar grows from the baseline with `transform: scaleY`, origin bottom; the leftmost bar fades out | position change: `--duration-fast`, `--ease-smooth-out`; travel is one bar pitch, 12px (the chart's own geometry, no distance token applies) |
| Picker list, calendar | dropdown: fade plus scale from `--scale-medium` (0.97) out of the trigger; close fades to `--scale-tiny` (0.99) | open `--duration-fast`, close `--duration-quick`, `--ease-smooth-out` |
| Usage bar change | `transform: scaleX` on the fill, origin left | resize: `--duration-fast`, `--ease-smooth-out` |
| Row hover, button hover | background colour only, no movement; hover-out the same | 80ms `ease-out` (raw values: the scale has no hover-colour usage) |
| Button press | `scale(0.97)` while pressed | 100ms `ease-out` (raw values: no matching token usage) |
| Copy success | text states swap on the label: "Copy link" to "Copied", back after 1.6 s; button width held so nothing shifts | `--duration-quick`, `--ease-in-out`, `--distance-micro`, `--blur-small` |
| Live dot, fresh to stale | fill colour cross-fade, no movement | 250ms `ease-in-out` (raw values: no matching token usage) |
| Table rows added or removed by a refetch | none: rows appear in place, so the table never jumps under the pointer | |

Reduced motion (`prefers-reduced-motion: reduce`): dialogs, the popover, the picker's list and the calendar fade only, with no scale; numbers, the copy label and the sparkline switch instantly; colour transitions stay. Each transitions-dev snippet ships its own guard; keep it.

## Copy

- Sentence case. No trailing period on labels, buttons, captions or one-line hints; sentences in dialogs keep theirs.
- One name per thing: "node", "user", "group", "device", "link", "key", "join command", "Usage in December".
- Dates as `12 Dec 2026`; relative time for the last day ("3 min ago", "Yesterday"); sizes in GB with one decimal under 100, TB with two; rates in MB/s with two decimals.
- An empty value is "Never", "No limit" or an en dash, never blank.
