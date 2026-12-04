# Kaguya Web Design Guidelines

These guidelines keep the embedded panel consistent and accessible without
over-constraining visualization work. [Kumo](https://kumo-ui.com) owns the base
tokens (palette, type scale, radii, shadows, and standard controls). Shared
class recipes live in `src/ui.ts`; prefer them over ad-hoc borders, fills, or
shadows on standard configuration and status pages.

## Scope: Standard Pages vs. Observe Workspace

- **Standard pages** (Overview, Status, Routing Rules, Settings, Explain): follow
  Kumo surfaces, palette, and vertical page flow strictly.
- **Observe workspace (`#observe/*`, Pancake)**: uses the full viewport width
  within the page gutter for split-pane topology graphs, 2D/3D global traffic
  maps, flow tables, and L7 payload inspectors. Visualization canvases and
  charts may introduce semantic and per-endpoint accent colors, split-pane
  layouts, and pane-local scrolling where needed for data density, as long as
  light and dark contrast stays legible.

## Principles

- **One frame per level (standard pages).** Use spacing, hairline dividers, and
  typography to establish hierarchy before adding borders; avoid framing a block
  inside another frame on configuration cards.
- **The same job looks the same.** Single-choice triggers match Kumo's `Select`;
  section headings share one text role; comparable lists share one row pattern.
- **Scrolling matches the layout.** Standard pages grow vertically (inner
  scrolling limited to menus and long node pickers); Observe split panes scroll
  long flow tables and L7 payloads inside their own panes.
- **Align to the content edge.** Inside a card, titles, disclosure triggers,
  list frames, and code blocks share one left edge.

## Surfaces & Lines

| Surface | Use | Recipe |
| --- | --- | --- |
| Canvas | Page background | Kumo canvas |
| Card | Top-level section | Kumo `LayerCard`: title strip, body `p-4 md:p-5` |
| Frame | Self-contained block in a card (selector tile, login prompt, Explain outcome) | `framed` |
| Framed list | Comparable entries (outbound groups, rules) | `framedList`, rows `px-4` |
| Nested details | Details for the row above | `nested` |
| Code | Fingerprints, expressions, raw values | `codeBlock` |
| Floating | Node menu, chart tooltip | `floating` |

- Lists are one framed list with hairline-divided rows rather than stacked
  individual boxes.
- Standard frames are outlined, not filled, so Kumo's subtle text keeps >= 4.5:1
  contrast on the base surface. Code blocks use the recessed fill with default
  text color.
- State changes on a frame adjust outline color (amber for incomplete, red for
  blocked) plus an icon beside the heading while keeping the base surface.
- Outlines (`ring-kumo-line`) paint outside elements as ring shadows; clipping
  containers (such as `Disclosure` panels) keep a 4px gutter for outlines and
  focus rings. Hairlines (`border-kumo-hairline`) separate internal rows.

## Spacing & Alignment

Spacing follows Tailwind's 4px scale:

| Relation | Space |
| --- | --- |
| Card body padding | 16px (`p-4`); 20px from 768px (`md:p-5`) |
| Between dashboard cards | 12px |
| Subsections in a card | Hairline with 20px above/below (`mt-5 border-t pt-5`) |
| Group label to content / inline description | 12px (`mb-3`) / 6px |
| Controls in a row / stacked fields | 8px (`gap-2`) / 16px (`gap-4`) |
| List rows | 10px vertical (`py-2.5`); 16px horizontal inside a frame |
| Nested details | 2px rule, 16px indent |

- Measure spacing between visible edges; 44px touch rows absorb part of their
  outer margin to keep visual gaps consistent.
- Global navigation and the Observe workspace share a 12px gutter (20px from
  768px).

## Observability Workspace (`#observe/*`)

The administrator **Observe** section provides **Live** (`#observe/topology`)
and **Traffic & Map** (`#observe/traffic`); `#observe/flows` and
`#observe/inspect` open log presets in Live. **Explain** lives at `#explain`.

- **Session & privacy boundaries**: Visible administrator tabs subscribe to
  Moon streams and release them when hidden or navigated away. Tab-local
  summaries stay scoped to the authenticated session and clear immediately on
  logout, identity change, or access loss. HTTP body capture and TLS keylog
  recording remain explicit opt-in controls, with secret material exposed only
  through explicit export.
- **Visual identity on canvases**: Endpoint hues should remain stable across
  updates and rankings; names, icons, and route borders keep endpoints
  distinguishable even when hues repeat.
- **Responsive & keyboard-accessible layouts**: Desktop uses resizable split
  panes with keyboard-accessible pane navigation and canvas controls (zoom,
  pan/rotate, reset). Narrow tablets and phones collapse into focused panes
  with secondary controls grouped cleanly, 44px touch targets, and >= 16px
  search inputs.
- **Strict CSP**: All visualizations render via SVG attributes, Canvas 2D, or
  React/Tailwind markup — zero inline `<style>` tags, zero
  `dangerouslySetInnerHTML`, and zero external CDNs.

## Typography

| Role | Style | Use |
| --- | --- | --- |
| Page title | 18px semibold | Top-level panel title |
| Outcome | 20px semibold | Explain conclusion |
| Metric | 24px semibold, tabular | Status rates and counts |
| Card title | `cardTitle`: 16px semibold | Card strips, Explain Result |
| Group label | `groupLabel`: 13px medium, subtle | Subsection headings |
| Body | 14px | Content and field labels |
| Hint | 13px, subtle | Counts and notes (base surface only) |
| Code | 12px monospace | Code blocks |

- Section/subsection headings use Title Case; prose, field labels, and actions
  use sentence case.
- Warning text keeps default text color (icon carries the amber tone) so light
  mode maintains >= 4.5:1 contrast. Numbers use tabular figures.

## Controls & Accessibility

- Use Kumo primitives (`Button`, `LinkButton`, `Input`, `InputArea`,
  `InputGroup`, `Select`, `Switch`, `Tabs`, `Popover`, `Badge`, `Banner`,
  `Empty`, `Collapsible`, `Toast`) and shared notice helpers (`notice.tsx`).
- Prefer one primary button per form; keep desktop controls >= 36px and touch
  targets >= 44px.
- Every focusable element displays a clear focus ring (add
  `focus-visible:ring-2 focus-visible:ring-kumo-brand` where Kumo only tints).
- Semantic badges: green (available/enabled), blue (running/active), amber
  (warning), red (failure), neutral otherwise.

## Motion & Transitions

- Motion is welcome when it serves a clear purpose: smooth state transitions,
  spatial continuity during layout/camera changes, direct-manipulation feedback
  (dragging, zooming, globe rotation), or data-driven signals (live flow pulses,
  activity highlights).
- Avoid gratuitous looping animations that distract from reading or inflate
  idle CPU/GPU usage.
- **Hard guardrails**:
  - Respect `prefers-reduced-motion: reduce` (disable or simplify non-essential
    motion and continuous loops).
  - Automatically pause live canvas/map animations when the tab is hidden, when
    scrolled out of the viewport, or when the user clicks **Pause**.
  - Transitions must never block or delay user input.

## Checking

`SCREENSHOT_DIR=/tmp/shots make test` saves light and dark screenshots from
320px to 2560px wide. Review changed UI in both color schemes and narrow
viewports, and verify focus rings and frame outlines remain unclipped.
