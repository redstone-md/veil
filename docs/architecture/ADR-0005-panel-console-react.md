# ADR-0005: Panel console in React with shadcn/ui

**Status:** Accepted
**Date:** 2026-12-16
**Deciders:** Rxflex

## Context

The panel's console was written in Preact with hand-made components and
two Web Components from the UI SDK. It was built for one operator with a
few nodes. The panel now has to serve both a single server and a fleet
of many nodes with groups, bulk user actions and a command palette, and
hand-made components were becoming the bulk of the work.

## Decision

The console moves to React 19 with shadcn/ui (Radix primitives) and
Tailwind CSS v4, themed with tweakcn's solar-dusk preset.

- Data: TanStack Query; tables: TanStack Table v8; state: zustand.
- Routing: React Router; pages load lazily so the chart library stays
  out of the first load.
- Fonts (Oxanium, Fira Code) are bundled; the built console loads nothing
  from other hosts, since a panel may sit in a network with no way out.
- Tooling stays on Vite+ (`vp check`, `vp test`, `vp build`), and the
  built `dist/` stays committed so `go build` needs no Node.js.

The console reads the number of joined nodes: one means single mode
(server status, no groups), two or more means fleet mode.

## Alternatives considered

- **Keep Preact.** Smaller runtime, but most curated component sources
  (shadcn/ui, 21st.dev, React Bits) target React, and `preact/compat`
  adds friction to Radix.
- **A full admin framework (Refine, React Admin).** More than the panel's
  API needs, and harder to keep its look.

## Consequences

- The shell is about 210 kB gzipped, up from about 70 kB.
- shadcn components are vendored in `src/shared/ui` and React Bits'
  CountUp in `src/shared/components`; `sidebar.tsx`, `chart.tsx` and
  `count-up.tsx` exceed the project's 300-line file limit as upstream files.
- Mockups in `docs/design/panel/` describe the first console;
  `docs/design/panel/console.md` describes this one.
