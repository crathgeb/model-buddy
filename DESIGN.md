---
name: Atelier Press
description: Industrial-spec dark-mode visual design system for model-buddy's embedded 6-step Web UI — obsidian dark surfaces anchored by a committed dark top shell and surgical International Signal Orange accents.
colors:
  # Dark mode (Atelier Press — data-mode="dark")
  dark-canvas: "#101112"
  dark-canvas-subtle: "#151618"
  dark-surface: "#181a1d"
  dark-surface-hover: "#1f2226"
  dark-surface-well: "#111214"
  dark-border: "#2a2d32"
  dark-border-strong: "#41464f"
  dark-text: "#f2f3f5"
  dark-text-secondary: "#c5c9d0"
  dark-text-muted: "#8b909a"
  dark-signal-orange: "#f25c2a"
  dark-signal-orange-fg: "#111214"
  dark-signal-orange-hover: "#ff6e3d"
  dark-signal-orange-soft: "rgba(242, 92, 42, 0.13)"
  dark-signal-orange-border: "rgba(242, 92, 42, 0.48)"
  dark-harness-claude: "#e0a64b"
  dark-harness-claude-soft: "rgba(224, 166, 75, 0.14)"
  dark-harness-antigravity: "#5b9ef0"
  dark-harness-antigravity-soft: "rgba(91, 158, 240, 0.14)"
  dark-pool-third-party: "#a685e2"
  dark-pool-third-party-soft: "rgba(166, 133, 226, 0.14)"
  dark-status-ok: "#3ec182"
  dark-status-ok-soft: "rgba(62, 193, 130, 0.14)"
  dark-status-warn: "#e5b03d"
  dark-status-warn-soft: "rgba(229, 176, 61, 0.14)"
  dark-status-danger: "#e85858"
  dark-status-danger-soft: "rgba(232, 88, 88, 0.14)"
  # Committed top shell
  shell-bg: "#151618"
  shell-text: "#f3f4f6"
  shell-muted: "#9398a1"
  shell-border: "#282b30"
typography:
  page-title:
    fontFamily: '"Barlow", -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif'
    fontSize: "1.5rem"
    fontWeight: 700
    lineHeight: 1.2
    letterSpacing: "-0.02em"
  section-title:
    fontFamily: '"Barlow", -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif'
    fontSize: "1rem"
    fontWeight: 700
    lineHeight: 1.25
    letterSpacing: "-0.01em"
  dispatch-tuple:
    fontFamily: '"Barlow", -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif'
    fontSize: "1.25rem"
    fontWeight: 700
    lineHeight: 1.25
    letterSpacing: "-0.02em"
  body:
    fontFamily: '"Barlow", -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif'
    fontSize: "0.9375rem"
    fontWeight: 400
    lineHeight: 1.5
    letterSpacing: "0"
  body-compact:
    fontFamily: '"Barlow", -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif'
    fontSize: "0.84375rem"
    fontWeight: 500
    lineHeight: 1.48
    letterSpacing: "0"
  field-label:
    fontFamily: '"JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, monospace'
    fontSize: "0.6875rem"
    fontWeight: 600
    lineHeight: 1.4
    letterSpacing: "0.07em"
    textTransform: "uppercase"
  data-mono:
    fontFamily: '"JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, monospace'
    fontSize: "0.75rem"
    fontWeight: 600
    lineHeight: 1.45
    fontVariantNumeric: "tabular-nums"
  code-block:
    fontFamily: '"JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, monospace'
    fontSize: "0.75rem"
    fontWeight: 400
    lineHeight: 1.55
rounded:
  thumb: "2px"
  sm: "3px"
  md: "4px"
  lg: "5px"
  pill: "4px"
spacing:
  sp-1: "4px"
  sp-2: "8px"
  sp-3: "12px"
  sp-4: "16px"
  sp-5: "20px"
  sp-6: "24px"
  sp-8: "32px"
  container-max: "1020px"
  master-width: "260px"
  telemetry-width: "235px"
components:
  top-shell:
    background: "{colors.shell-bg}"
    color: "{colors.shell-text}"
    borderBottom: "1px solid {colors.shell-border}"
  brand-mark:
    width: "32px"
    height: "32px"
    background: "{colors.dark-signal-orange}"
    stroke: "{colors.dark-signal-orange-fg}"
    borderRadius: "{rounded.md}"
  step-tab-active:
    color: "{colors.shell-text}"
    indicatorColor: "{colors.dark-signal-orange}"
    indexBackground: "{colors.dark-signal-orange}"
    indexForeground: "{colors.dark-signal-orange-fg}"
    indexRadius: "{rounded.sm}"
  primary-cta:
    background: "{colors.dark-signal-orange}"
    hoverBackground: "{colors.dark-signal-orange-hover}"
    color: "{colors.dark-signal-orange-fg}"
    borderRadius: "{rounded.md}"
  panel:
    background: "{colors.dark-surface}"
    wellBackground: "{colors.dark-surface-well}"
    border: "1px solid {colors.dark-border}"
    borderRadius: "{rounded.lg}"
  choice-card-selected:
    background: "{colors.dark-signal-orange-soft}"
    border: "1.5px solid {colors.dark-signal-orange}"
    borderRadius: "{rounded.lg}"
  routing-slip:
    mainBackground: "{colors.dark-surface}"
    telemetryBackground: "{colors.dark-surface-well}"
    divider: "1px solid {colors.dark-border}"
  harness-refresh-btn:
    width: "28px"
    height: "28px"
    background: "{colors.dark-surface-well}"
    border: "1px solid {colors.dark-border}"
    borderRadius: "{rounded.md}"
  detent-slider-thumb:
    width: "12px"
    height: "16px"
    borderRadius: "{rounded.thumb}"
    activeBackground: "{colors.dark-signal-orange}"
  badge-pill:
    borderRadius: "{rounded.pill}"
---

# model-buddy — Visual Design System (`DESIGN.md`)

Authoritative visual design specification for `model-buddy`'s shipped embedded 6-step Web UI (`model-buddy ui`, served via Go `embed.FS`). Live implementation: [internal/ui/assets/](internal/ui/assets/) (`index.html`, `app.css`, `app.js`). *(Historical M0 prototype: [mockups/model-buddy-ui-mock.html](mockups/model-buddy-ui-mock.html).)*

---

## Overview

**Creative North Star: "Atelier Press"** — modern industrial-spec documentation and Braun/Swiss-German utilitarian precision adapted to an Operate developer configurator.

`model-buddy` is an instrument that developers and orchestrators open to verify harnesses, edit routing lanes, choose a quota pacing style, and simulate dispatches before saving `~/.config/model-buddy/config.yaml`. Every surface reads like a printed specification sheet paired with machined mechanical controls: crisp 1px hairlines, tight chamfered geometry, structured vertical rhythm, and zero decorative noise.

### Explicit Anti-References (Never Introduce)

- **No flashy AI-slop:** No neon outer glows, purple/blue gradient fills, glassmorphic frosted blurs, or animated shimmer borders.
- **No sterile enterprise SaaS:** No puffy 12px card stacks inside cards, heavy zebra-striped data grids, or corporate chrome bloat.
- **No literal terminal or cockpit costume:** No fake CRT scanlines, circular bezel gauges, green phosphor glow, or monospace body prose.
- **No playful/mascot styling:** No toy illustrations, emoji badges, or oversized rounded bubbles.

### Key Characteristics

- **Committed Dark Mode (`data-mode="dark"`):** The shipped UI is exclusively dark (`#101112` obsidian canvas, `#181a1d` machined panels, `#111214` recessed wells). Light Mode and theme-toggle controls were intentionally removed to keep the instrument focused and free of redundant chrome.
- **Committed dark top rail:** Sticky `#151618` top shell housing the Signal Orange geometric brand mark, unsaved-changes indicator, primary Save CTA, and segmented `01`–`06` step index rail.
- **Flat hairline architecture:** Zero nested cards-in-cards. Panels subdivide using crisp 1px borders and alternating `--surface` / `--surface-well` bands.
- **Signature moves:** Mechanical detent range sliders (`25% / 50% / 75%` track ticks + machined `12×16px` square thumbs) and Step 5's two-column **Routing Slip** pairing plain-English dispatch explanations with a monospace telemetry strip.
- **Single inline SVG icon vocabulary:** Every glyph uses a unified `1.75px`-stroke inline SVG library (`viewBox="0 0 16 16"`). Zero Unicode glyphs (`↻`, `⋮⋮`, `×`, `←`, `→`, `✓`) are used as icons.

---

## Colors

All colors are defined as CSS custom properties on `:root, [data-mode="dark"]` (`color-scheme: dark`).

### Dark Mode Palette (`data-mode="dark"`)

| Role | CSS Variable | Value | Usage |
|---|---|---|---|
| Canvas | `--bg` | `#101112` | Page background, `<pre>` code backdrop |
| Subtle Band | `--bg-subtle` | `#151618` | Secondary strips (e.g., "More harnesses" footer strip) |
| Surface | `--surface` | `#181a1d` | Primary panels, choice cards, fallback rows |
| Surface Hover | `--surface-hover` | `#1f2226` | Interactive row/button/card hover fill |
| Recessed Well | `--surface-well` | `#111214` | Quota pool bands, setup/polling bands, tag wells, telemetry strip, selects |
| Border | `--border` | `#2a2d32` | Structural 1px hairlines and panel frames |
| Border Strong | `--border-strong` | `#41464f` | Hover borders, dashed triggers, switch tracks |
| Text Primary | `--text` | `#f2f3f5` | Headings, labels, primary values |
| Text Secondary | `--text-secondary` | `#c5c9d0` | Descriptions, spec lists, prose explanations |
| Text Muted | `--muted` | `#8b909a` | Metadata, field labels, placeholders, timestamps |
| Primary / Accent | `--accent`, `--primary-bg` | `#f25c2a` | International Signal Orange (surgical accent & CTA) |
| Primary Foreground | `--primary-fg` | `#111214` | Text/icons on `#f25c2a` CTA (`~6.4:1` contrast) |
| Primary Hover | `--primary-hover` | `#ff6e3d` | Primary CTA hover fill |
| Accent Soft | `--accent-soft` | `rgba(242, 92, 42, 0.13)` | Active choice card fill, active master lane, rank #1 pill |
| Accent Border | `--accent-border` | `rgba(242, 92, 42, 0.48)` | Accent outline buttons, focused input containers |

### Harness, Pool & Semantic Roles

Harness identities are deliberately separated from International Signal Orange so routing ownership never collides with interactive selection or CTAs:

| Role | CSS Variable | Value | Soft Fill |
|---|---|---|---|
| Claude Code | `--claude` / `--claude-soft` | `#e0a64b` | `rgba(224, 166, 75, 0.14)` |
| Antigravity (Gemini) | `--agy` / `--agy-soft` | `#5b9ef0` | `rgba(91, 158, 240, 0.14)` |
| Antigravity 3rd-Party Pool / Other Harnesses | `--pool3` / `--pool3-soft` | `#a685e2` | `rgba(166, 133, 226, 0.14)` |
| Semantic OK | `--ok` / `--ok-soft` | `#3ec182` | `rgba(62, 193, 130, 0.14)` |
| Semantic Warn | `--warn` / `--warn-soft` | `#e5b03d` | `rgba(229, 176, 61, 0.14)` |
| Semantic Danger | `--danger` / `--danger-soft` | `#e85858` | `rgba(232, 88, 88, 0.14)` |

### Named Rules

- **The Surgical Orange Rule:** International Signal Orange (`#f25c2a`) is reserved strictly for active navigation state, selected options, primary CTAs (`Save Configuration`, `Next`), rank `#1` priority, matched tag highlights, `CRITICAL: YES`, focus rings, and the brand mark tile. Never flood large background panels with solid orange or reuse orange as a harness identity color.
- **The Committed Shell Rule:** The sticky top navigation bar and segmented `01`–`06` step rail stay anchored on `--shell-bg: #151618`, `--shell-text: #f3f4f6`, `--shell-border: #282b30`, and `--shell-muted: #9398a1`.

---

## Typography

Two typefaces carry clearly separated jobs:

- **UI Sans (`--sans`):** `Barlow` (Google Fonts weights `400`, `500`, `600`, `700`; fallback `-apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif`). Used for all headings, descriptions, button labels, harness/model names, and plain-English routing explanations.
- **Data / Code Mono (`--mono`):** `JetBrains Mono` (Google Fonts weights `400`, `500`, `600`, `700`; fallback `ui-monospace, SFMono-Regular, Menlo, monospace`). Strictly reserved for structured technical data: step indices (`01`–`06`), fallback ranks (`1st`–`3rd`), latency/cost badges (`~1ms · $0`), CLI commands, effort lists, tag chips, telemetry setup/listening notes, Routing Slip telemetry (`TIME`, `LATENCY`, `POLICY`, `LANE`, `POOL`, `USAGE`, `BURST 5H`, `IN-FLIGHT`, `CRITICAL`, `RESERVED`), and CLI JSON / `config.yaml` output.

### Type Scale & Rules

| Role | Font | Size | Weight | Line Height | Tracking / Features |
|---|---|---|---|---|---|
| Page Title (`h2`) | `Barlow` | `1.5rem` (24px) | `700` | `1.2` | `-0.02em`, `text-wrap: balance` |
| Dispatch Tuple | `Barlow` | `1.25rem` (20px) | `700` | `1.25` | `-0.02em` |
| Lane Heading Input | `Barlow` | `1.125rem` (18px) | `700` | `1.25` | `-0.015em` |
| Card / Harness Title | `Barlow` | `1rem` (16px) | `700` | `1.25` | `-0.01em` |
| Body Copy | `Barlow` | `0.9375rem` (15px) | `400` | `1.5` | `text-wrap: pretty`, max-width `68ch`–`70ch` |
| Compact Body / Spec | `Barlow` | `0.84375rem` (13.5px) | `400`–`600` | `1.48` | `text-wrap: pretty` |
| Field Label / Sub-label | `JetBrains Mono` | `0.6875rem` (11px) | `600`–`700` | `1.4` | `0.07em`–`0.09em`, `uppercase` |
| Telemetry & Badges | `JetBrains Mono` | `0.71875rem` (11.5px) | `600` | `1.45` | `font-variant-numeric: tabular-nums` |
| CLI JSON / YAML | `JetBrains Mono` | `0.75rem` (12px) | `400` | `1.55` | Horizontal scroll container |

Always apply `font-variant-numeric: tabular-nums` on quota percentages, reset countdowns, 5h burst readings, model counts, and timestamps so live slider adjustments and telemetry updates never cause horizontal jitter.

---

## Layout

- **Max Content Width:** `1020px` centered (`margin: 0 auto`), horizontal padding `24px` desktop (`16px` at `≤760px`).
- **Spacing Scale:** `4px` base unit (`--sp-1: 4px`, `--sp-2: 8px`, `--sp-3: 12px`, `--sp-4: 16px`, `--sp-5: 20px`, `--sp-6: 24px`, `--sp-8: 32px`).
- **Persistent Shell:** Sticky top bar (`z-index: 30`) composed of two stacked hairlined rows:
  1. Primary header (`brand` left; `dirtyIndicator` and `saveBtn` right).
  2. Segmented 6-column equal-width step rail (`01 Harnesses` … `05 Try It Out` → `06 Audit Log`), collapsing to horizontally scrollable flex items at `≤840px`.
- **Page Grids:**
  - Step 1 (Harnesses): `grid-template-columns: repeat(2, minmax(0, 1fr))` (`16px` gap), stacking to `1fr` at `≤760px`.
  - Step 2 (Routing Lanes): Master/Detail grid `260px minmax(0, 1fr)` (`16px` gap), stacking to `1fr` at `≤840px`.
  - Step 3 & Step 4 (Quota Policy & Decision Making): 3-column equal grid (`14px` gap), stacking to `1fr` at `≤760px`.
  - Step 5 (Try It Out): Single `.panel` subdivided vertically into 4 flat bands:
    1. `.sim-band` (Task prompt + sample chips)
    2. `.sim-band` (Scenario presets + Critical toggle + flat 3-column `.slider-strip`)
    3. `.result-band` (Two-column `.routing-slip`: `minmax(0, 1fr) 235px`, stacking at `≤840px`)
    4. `.hood-band` (Collapsible `<details>` CLI JSON + YAML readout)
  - Step 6 (Audit Log): Compact hairline-separated summary & filter `.panel` above a Master/Detail grid (`260px minmax(0, 1fr)`, matching Step 2's `.md-layout` proportions) pairing a newest-first request list with a historical **Routing Slip** detail pane (request input band → two-column `.routing-slip` → collapsible raw JSON & CLI command disclosure).
- **Wizard Footer:** Separated by `1px solid var(--border)`, aligning `Back`, monospace `Step 0X of 06`, and primary `Next` / `Save & Finish` controls.

---

## Elevation & Depth

Atelier Press rejects drop shadows and blurred glow stacks. Depth is communicated strictly through **tonal stepping** and **1px structural hairlines**:

1. **Layer 0 — Canvas (`--bg`):** `#101112`.
2. **Layer 1 — Recessed Well (`--surface-well`):** `#111214` for input wells, quota pool bands, telemetry setup/polling bands, slider strips, and telemetry columns.
3. **Layer 2 — Surface (`--surface`):** `#181a1d` bounded by `1px solid var(--border)` for top-level panels and selectable cards.
4. **Layer 3 — Committed Chrome (`--shell-bg`):** `#151618` sticky top rail and fixed status toast (`z-index: 50`, crisp `1px solid var(--ok)` or `--danger` border, no blur shadow).
5. **Active/Selection Emphasis:** Communicated with crisp full-perimeter borders, tinted fills, and square status markers (full `1.5px solid var(--accent)` border + `--accent-soft` fill on selected choice cards; `--accent-soft` fill + `6×6px` square `--accent` indicator dot on active master lane; `--ok-soft` fill + `Active` pill on active System One model; `2px` bottom rail indicator on the flat segmented step tab) — never blurred shadows or one-sided accent stripes on rounded boxes.

---

## Shapes

All corners use tight, machined chamfered radii. Puffy SaaS pills (`999px`) and `12px` card radii are prohibited.

| Token | Value | Usage |
|---|---|---|
| `--r-sm` | `3px` | Inputs, selects, rank badges, icon buttons, step index chips, switches, inline code |
| `--r-md` | `4px` | Buttons, header refresh icon button, brand mark tile, tag wells, fallback list container, slider strip, toast |
| `--r-lg` | `5px` | Top-level panels (`.panel`, `.harness-panel`, `.master-pane`, `.detail-pane`, `.choice-card`, `.spec-panel`) |
| `--r-pill` | `4px` | Status badges, harness pills, tag chips, sample/scenario chips |
| Thumb / Swatch | `2px` | Range slider thumb (`12×16px`), quota meter bar, switch knob, harness color swatches, critical checkbox |

### Brand Mark Specification

- Container: `32×32px` tile, `--r-md` (`4px`) radius, solid `#f25c2a` fill.
- Monogram: Geometric routing-splitter `M` in `#111214` (`stroke-width="2.2"`, `stroke-linecap="square"`, `stroke-linejoin="miter"`) with a centered lower routing detent square (`3.5×3.5px`).

---

## Components

Every interactive control implements **default**, **hover**, **focus-visible** (`outline: 2px solid var(--accent); outline-offset: 2px`), **active/selected**, and **disabled** states, and honors `@media (prefers-reduced-motion: reduce)`.

### 1. Committed Top Bar & Segmented Step Index Rail

- **Default:** `#151618` rail, `1px solid var(--shell-border)` vertical dividers between `01`–`06` tabs; monospace index chip (`#1e2024` bg, muted text).
- **Hover:** Subtle `rgba(255, 255, 255, 0.03)` wash, `--shell-text` label.
- **Active (`aria-current="step"`):** `rgba(242, 92, 42, 0.07)` wash, `2px` bottom `#f25c2a` bar, index chip flips to solid `#f25c2a` with `#111214` text.
- **Unsaved Indicator (`#dirtyIndicator`):** `role="status" aria-live="polite"`, hidden until dirty; amber `#e5b03d` monospace chip with `6×6px` square status marker.
- **Save CTA (`#saveBtn`):** Solid `--primary-bg` (`#f25c2a`), `--primary-fg` (`#111214`) text, hover `--primary-hover` (`#ff6e3d`), active `filter: brightness(0.95)`, disabled `opacity: 0.55`.

### 2. Flat Harness Panel (Step 1)

- Single `.harness-panel` (`--r-lg`) divided into flat hairline-separated bands (`harness-head` → `pool-band`(s) → optional `harness-warnings` → optional `harness-setup-band` → `discovered-band`) with **zero nested bordered cards**.
- **Header Actions (`.harness-head-actions`):**
  - **Icon-Only Refresh Button (`.harness-refresh-btn`):** `28×28px` square button (`--surface-well`, `1px solid var(--border)`, `--r-md`) positioned immediately to the left of the enable/disable switch. Shows the `1.75px`-stroke refresh SVG icon with descriptive `aria-label` and `title` (including last-synced time). While refreshing (`.is-refreshing`), disables and spins smoothly (`ap-spin 0.8s linear infinite`; paused under `prefers-reduced-motion`).
  - **Enable/Disable Switch:** Disabling sets `.harness-panel.off` (`opacity: 0.5`) and shifts the switch knob from `--ok` right-aligned to `--muted` left-aligned.
- **Quota Meter:** `6px` height track (`--border`), `2px` radius fill in harness pool color (`--claude`, `--agy`, `--pool3`), and a `2px` vertical elapsed-time marker (`--tick-color`) extending `3px` above/below the bar.
- **Inline Telemetry Setup & Live Polling Band (`.harness-setup-band` / `.harness-warnings.has-action`):**
  - For harnesses supporting interactive telemetry setup (`claude-code`), surfaces a flat hairline-separated action band:
    - **Not installed:** Inline `Set up telemetry` accent-outline button (`btn-accent-outline`) inside `.harness-warnings.has-action` (when missing-telemetry warnings are present) or `.harness-setup-band`.
    - **Installed:** Flat `--surface-well` `.harness-setup-band` displaying an OK `Telemetry shim installed` pill on the left and a secondary `Uninstall shim` button on the right.
    - **Awaiting first live reading (`source == "none"`):** Displays an inline monospace `.harness-setup-listening` status (`6×6px` pulsing `--ok` square `.listening-dot` + `"Listening for live telemetry..."`) while polling `/api/harnesses` and `/api/quota` every `3s` (pausing when hidden, rechecking immediately on tab visibility/focus).
- **Discovered Models:** Hairline-divided rows with `--surface-hover` highlight and right-aligned monospace effort list (`low · medium · high · max` or `fixed`).

### 3. Master / Detail Lane Editor & Inline Add Lane (Step 2)

- **Master List:** Hairline-divided `<button type="button">` items; active lane gets `--accent-soft` fill and a `6×6px` square `--accent` indicator dot inside `.master-name`.
- **Inline Add Custom Lane:** Clicking `+ Add Custom Lane` swaps the footer button for an inline `<form>` (`#inlineAddLaneForm`) with focused text input (`Enter` adds & selects lane, `Esc` or Cancel restores `#addLaneBtn`). Never use `window.prompt()`.
- **Classification Tags Well:** Recessed `.tags-box` (`--surface-well`) containing monospace `.tag-chip` badges with SVG `x` remove buttons and an inline `<input>` (`Enter` adds lowercased tag). Focus within highlights container border to `--accent-border`.
- **Fallback Stack (Drag + Keyboard):** Hairline-divided `.fb-row` items inside a single `.fb-list` frame. Each row provides:
  - `1.75px`-stroke 6-dot SVG grip handle (`cursor: grab`, `.dragging` opacity `0.4`, `.drag-over` inset `2px` top `--accent` indicator).
  - Monospace rank pill (`1st` highlighted in `--accent-soft` / `--accent`; subsequent ranks in `--surface-well`).
  - Cascading custom SVG-chevron `<select>` controls (`Harness → Model → Effort`; Effort disabled when model has fixed effort).
  - Keyboard **Move Up** and **Move Down** icon buttons (`disabled` at top/bottom bounds, restoring focus cleanly after reorder) plus **Remove** icon button (danger hover when `fallbacks.length > 1`).

### 4. Choice Cards & System One Catalog (Steps 3 & 4)

- Implemented as semantic `<button type="button" class="choice-card" aria-pressed="true|false">`.
- **Default:** `--surface` fill, `1px solid var(--border)`.
- **Hover:** `--surface-hover` fill, `--border-strong`.
- **Selected (`aria-pressed="true"`):** `--accent-soft` fill and full `1.5px solid var(--accent)` perimeter border.
- **Latency/Cost Pills (Step 4):** Monospace squared badges (`~1ms · $0`, `~80ms · $0`, `~1-2s · quota`).
- **System One 3-Model Install List (Step 4):** Flat hairline-separated `.sysone-row` items inside `.spec-panel` for the 3 catalog models:
  1. **`kev`** — *Kev (Qwen3.5 System One)* (`Recommended` OK pill, `~180ms · $0`, `~1.6 GB`)
  2. **`openjev`** — *OpenJev* (`Open weights` muted pill, `~110ms · $0`, `~8 GB`)
  3. **`jev-api`** — *Hosted Jev API (TypeSafe AI)* (`No download` pool3 pill, `~150ms · API $`, `0 MB`)
  - Active installed model uses `--ok-soft` fill paired with health pill (`Running` / `Healthy` in `--ok`, or `Installed · Stopped` / `Needs API Key` in `--warn`) and an `Active` pill.
  - Action controls handle `Install` / `Configure API` → `Installing & downloading...` / `Configuring...` (`disabled`) → `Start` (when active & stopped), `Start & Use` / `Use This` (when installed & inactive), and `Remove`.

### 5. Mechanical Detent Range Sliders (Step 5)

- Housed in a flat 3-column hairline-divided `.slider-strip` (no nested card wrappers).
- **Track:** `4px` tall linear-gradient progress bar colored per pool (`--claude`, `--agy`, `--pool3`) over `--border`, paired with three `1px × 12px` detent tick marks at `25%`, `50%`, and `75%` (`--detent-mark`).
- **Thumb:** Custom `12px × 16px` rectangular chamfered knob (`2px` radius, `cursor: ew-resize`), transitioning to solid `--accent` on hover.
- **Focus-visible:** Standard `2px solid var(--accent)` outline with `2px` offset.

### 6. Two-Column Routing Slip (Step 5)

- Signature output band (`.routing-slip`) inside the Step 5 `.panel`:
  - **Left Column (`.slip-main`):**
    1. Classification breadcrumb (`Classified via [Classifier]` + SVG arrow + Lane pill + matched tag chips + optional `fallback: fast rules` warning badge).
    2. `RECOMMENDED DISPATCH` mono status label (`--ok`, or `--danger` when blocked).
    3. Prominent dispatch tuple: `[Harness pill]` `Model Label` `[effort: X]`.
    4. Plain-English decision rationale (`max-width: 68ch`).
    5. Conditional skipped-fallback and warning traces (`.slip-trace`, dashed top hairline, `SKIP #N` / `WARN` tag + reason).
  - **Right Column (`.slip-telemetry`):**
    - `235px` recessed `--surface-well` column separated by `1px solid var(--border)` (collapses to top-bordered block at `≤840px`).
    - Monospace tabular-nums key-value rows: `LANE`, `POOL`, `USAGE`, `BURST 5H`, and `CRITICAL` (`YES` in `--accent`, `NO` in `--text`).

### 7. Audit Log Master / Detail & Historical Routing Slip (Step 6)

- **Summary & Filter Panel (`.audit-toolbar-panel`):** Flat `.panel` split by a 1px hairline into:
  - `.audit-summary-band` (`--surface-well`): total request count, matching/fallback/error badges, and per-harness / per-lane monospace pills.
  - `.audit-filter-band` (`--surface`): search input (`#auditSearch`), lane & harness `.ap-select` filters, Refresh button (`#auditRefreshBtn`), and an inline two-step Clear confirmation (`Clear` → `Confirm Clear` + `Cancel`, zero `window.confirm()`).
- **Master List (`.master-pane`):** Hairline-divided newest-first `.audit-row` items showing `tabular-nums` timestamp, compact status pills (`FALLBACK`, `FORCED`, `CRITICAL`, `ERROR`), 2-line clamped prompt preview, lane pill, and chosen harness/model summary. Active row uses `--accent-soft` + `6×6px` `--accent` indicator square.
- **Historical Routing Slip (`.detail-pane`):** Reuses Step 5's `.routing-slip` anatomy inside a single flat panel: `.audit-req-band` (prompt + CLI request flag pills) → `.result-band` (classification breadcrumb, dispatch tuple or `Dispatch Blocked`, rationale, `SKIP #N` / `WARN` trace lines, and recessed `235px` telemetry strip with `TIME`, `LATENCY`, `POLICY`, `LANE`, `POOL`, `USAGE`, `BURST 5H`, `IN-FLIGHT`, `CRITICAL`, `RESERVED`) → `.hood-band` collapsible raw JSON & CLI command readout.

### 8. Custom Selects, Switches, Checkboxes & Disclosure

- **Selects (`.ap-select`):** `appearance: none` with data-URI `1.75px`-stroke SVG chevron (`right: 9px`), `padding: 6px 28px 6px 9px`, hover `--border-strong`, focus `--accent`, disabled `opacity: 0.48`.
- **Toggle Switches:** `38×20px` chamfered track (`--r-sm`), `14×14px` square slider (`2px` radius); checked state shifts to `--ok-soft` track + `--ok` border/knob.
- **Critical Checkbox:** `15×15px` custom square box (`2px` radius) filling `--accent` with crisp `1.75px` checkmark on checked.
- **Under-the-Hood Disclosure (`<details>`):** Flat `.hood-band` with rotating `1.75px`-stroke SVG chevron and `#underHood` `<pre>` block on `--bg`.

---

## Do's and Don'ts

Concrete maintenance guardrails for the shipped embedded UI (`internal/ui/assets/`):

### Do

- **Do** keep `data-mode="dark"` as the sole mode and preserve the exact dark CSS custom properties from the frontmatter and Color tables (`#101112` canvas, `#181a1d` surface, `#111214` recessed well, `#151618` committed shell, `#f25c2a` Signal Orange).
- **Do** subdivide panels using flat hairline bands (`border-bottom: 1px solid var(--border)` + `--surface` / `--surface-well` alternation) instead of nesting bordered cards inside cards.
- **Do** use the unified `1.75px`-stroke inline SVG icon set (`viewBox="0 0 16 16"`) for every control icon, and preserve accessible `aria-label` text on icon-only buttons (such as `.harness-refresh-btn`).
- **Do** render all choice cards (`#policyCards`, `#classifierCards`) as `<button type="button">` with `aria-pressed`, mark the active step tab with `aria-current="step"`, and provide keyboard Move Up / Move Down buttons alongside drag-and-drop on fallback rows.
- **Do** use `font-variant-numeric: tabular-nums` and `JetBrains Mono` for step indices (`01`–`06`), fallback ranks, quota metrics, latency pills, and the Routing Slip telemetry strip.
- **Do** keep graceful offline fallbacks for `Barlow` and `JetBrains Mono` (`-apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif` and `ui-monospace, SFMono-Regular, Menlo, monospace`) so `model-buddy ui` remains crisp offline.
- **Do** keep all DOM IDs and data contracts synchronized with the Go HTTP API (`/api/config`, `/api/harnesses`, `/api/harnesses/{id}/refresh`, `/api/harnesses/{id}/setup`, `/api/quota`, `/api/simulate`, `/api/audit`, `/api/system-one`, `/api/system-one/{id}/install`, `/api/system-one/{id}/start`, `DELETE /api/system-one/{id}`).

### Don't

- **Don't** reintroduce Light Mode tokens, theme-switcher buttons, or design-process scaffolding into `internal/ui/assets/`.
- **Don't** nest rounded bordered cards inside `.harness-panel` (Step 1), `.detail-pane` (Step 2), `.spec-panel` (Steps 3–4), or `.panel` (Step 5).
- **Don't** introduce Unicode icon glyphs (`↻`, `⋮⋮`, `×`, `←`, `→`, `✓`, emoji) anywhere in static markup or JS templates.
- **Don't** use `window.prompt()`, `window.confirm()`, or `window.alert()` for lane creation or deletion—always use inline form controls.
- **Don't** add box-shadow glows, multi-color gradients, glassmorphism (`backdrop-filter`), puffy `999px` pills, or `>5px` border radii.
- **Don't** use monospace fonts for narrative prose or step descriptions; keep prose in `Barlow` constrained to `65ch`–`75ch`.
