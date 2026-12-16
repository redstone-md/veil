# Veil panel console

The console served by `veil panel` at its UI address. Source: `core/internal/panel/web`. Stack and reasons: [ADR-0005](../../architecture/ADR-0005-panel-console-react.md).

## Modes

| Joined nodes | Mode | What changes |
|---|---|---|
| 0 or 1 | Single server | Nodes section is "Server → Status"; Groups hidden (`/groups` redirects to `/users`); header button is "Add user"; Overview shows the server card and a "Grow when you need to" card. |
| 2 or more | Fleet | Nodes list with an inspector, Groups, per-node traffic; header button is "Add node". |

Waiting nodes (a join command no node has used yet) do not count. While the node list loads the console assumes fleet.

## Layout

- **Sidebar**, two columns between a fixed header and footer: section icons (Overview, Users, Nodes, Settings), then the active section's pages. A red dot on the Nodes icon means a node is offline.
- **Header**: breadcrumb (section › page), search button that opens the palette, the mode's primary action.
- **Command palette** (⌘K / Ctrl+K): users, nodes, pages and commands; `>` limits to commands, `@` to users, `#` to nodes. A preview pane shows the highlighted item.

## Pages

| Path | Page |
|---|---|
| `/` | Overview: throughput now, active users, traffic this month, nodes online or users at their limit; the two-minute throughput chart; nodes or server card; Needs attention. |
| `/users` | Users table. URL parameters: `q`, `status` (`active`, `quota_exceeded`, `expiring`, `expired`, `revoked`), `group`, `user` (opens the side sheet). Selecting rows shows the bulk bar. |
| `/nodes` | Node list and inspector; `?node=<id>` selects one. |
| `/groups` | Groups (fleet only). |
| `/settings` | Defaults for new users: group and device limit. |

New SPA paths must also be added to `spaRoutes` in `core/internal/panel/embed.go`.

## Code layout

```
src/
  app/        shell, routes, mode, navigation, command palette
  domains/    auth, overview, users, nodes, groups — each with api.ts, pages and components/
  shared/     api client and query keys, ui (vendored shadcn), components, lib, state
  test/       test setup and render helpers
```

## Sources

| Part | Source |
|---|---|
| Theme | tweakcn solar-dusk, dark |
| Primitives, sidebar, table, sheet, dialog, chart, command | shadcn/ui |
| Command palette | adapted from 21st.dev component by vovalopuh13 |
| Users table structure | 21st.dev data table (Layro), rebuilt on shadcn table |
| KPI numbers | React Bits CountUp |

## Develop

```bash
cd core/internal/panel/web
npm ci
npx vp dev        # proxies /api to a panel started with --ui-listen 127.0.0.1:8080
npx vp check && npx vp test && npx vp build   # commit dist/ with the change
```
