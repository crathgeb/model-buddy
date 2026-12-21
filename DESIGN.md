---
name: Quiet Utility
description: Calm, high-clarity visual design system for model-buddy's embedded Web UI — permanent left navigation, Stone Light (warm low-glare matte paper) + Soft Graphite Dark themes, slide-out mobile drawer, progressive disclosure guides, an embedded test terminal, and a full-width Audit Log data table with a push-over right inspector.
colors:
  # Stone Light (data-theme="light")
  light-bg-app: "#eae7e0"
  light-bg-sidebar: "#e1ddd4"
  light-bg-surface: "#f4f2ec"
  light-bg-subtle: "#e6e2d9"
  light-bg-hover: "#dcd7cc"
  light-border: "rgba(34, 29, 22, 0.095)"
  light-border-strong: "rgba(34, 29, 22, 0.16)"
  light-text: "#221f1a"
  light-text-2: "#544e46"
  light-text-3: "#726b61"
  light-accent: "#2f5bc7"
  light-accent-hover: "#254cb0"
  light-accent-fg: "#f5f7fc"
  light-accent-soft: "rgba(47, 91, 199, 0.10)"
  light-accent-ring: "rgba(47, 91, 199, 0.28)"
  light-ok: "#1b7843"
  light-warn: "#a4560b"
  light-danger: "#c53030"
  light-claude: "#b26e22"
  light-agy: "#2c60cf"
  light-pool3: "#6c43c2"
  light-bar-track: "#d7d2c7"
  light-code-bg: "#e2dfd7"

  # Soft Graphite Dark (data-theme="dark")
  dark-bg-app: "#181a1e"
  dark-bg-sidebar: "#131519"
  dark-bg-surface: "#1f2228"
  dark-bg-subtle: "#1a1d22"
  dark-bg-hover: "#272b33"
  dark-border: "rgba(255, 255, 255, 0.075)"
  dark-border-strong: "rgba(255, 255, 255, 0.14)"
  dark-text: "#eef1f6"
  dark-text-2: "#adb5c2"
  dark-text-3: "#7c8596"
  dark-accent: "#6c93ff"
  dark-accent-hover: "#82a3ff"
  dark-accent-fg: "#0d1322"
  dark-accent-soft: "rgba(108, 147, 255, 0.14)"
  dark-accent-ring: "rgba(108, 147, 255, 0.35)"
  dark-ok: "#4ade80"
  dark-warn: "#fbbf24"
  dark-danger: "#f87171"
  dark-claude: "#e2a452"
  dark-agy: "#6ba6ff"
  dark-pool3: "#b08cff"
  dark-bar-track: "#2b303a"
  dark-code-bg: "#14161a"

  # Embedded Terminal (always crisp dark surface)
  term-bg-light: "#17191d"
  term-bg-dark: "#111317"
  term-cmd: "#93c5fd"
  term-ok: "#4ade80"
  term-warn: "#fbbf24"
  term-err: "#f87171"
  term-key: "#c4b5fd"
  term-str: "#86efac"
typography:
  page-title:
    fontFamily: '"Inter", -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif'
    fontSize: "23px"
    fontWeight: 600
    lineHeight: 1.25
    letterSpacing: "-0.025em"
  card-title:
    fontFamily: '"Inter", -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif'
    fontSize: "16px"
    fontWeight: 600
    lineHeight: 1.3
    letterSpacing: "-0.015em"
  body:
    fontFamily: '"Inter", -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif'
    fontSize: "14px"
    fontWeight: 400
    lineHeight: 1.55
  compact:
    fontFamily: '"Inter", -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif'
    fontSize: "13px"
    fontWeight: 500
    lineHeight: 1.48
  section-kicker:
    fontFamily: '"Inter", -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif'
    fontSize: "11px"
    fontWeight: 600
    letterSpacing: "0.04em"
    textTransform: "uppercase"
  mono:
    fontFamily: '"JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, monospace'
    fontSize: "12.5px"
    lineHeight: 1.6
    fontVariantNumeric: "tabular-nums"
rounded:
  sm: "7px"
  md: "8px"
  lg: "10px"
  card: "12px"
  pill: "999px"
layout:
  sidebar-width: "244px"
  mobile-breakpoint: "960px"
  mobile-bar-height: "54px"
  settings-max-width: "1080px"
  lanes-master-width: "264px"
  audit-inspector-width: "396px"
---

# model-buddy — Visual Design System (`DESIGN.md`)

Authoritative visual design specification for `model-buddy`'s shipped embedded Web UI (`model-buddy ui`, served via Go `embed.FS`). Live implementation: [internal/ui/assets/](internal/ui/assets/) (`index.html`, `app.css`, `app.js`). *(Supersedes the earlier Atelier Press dark-only 6-step wizard design; [mockups/model-buddy-ui-mock.html](mockups/model-buddy-ui-mock.html) is kept only as a historical M0 artifact.)*

---

## Overview

**Creative North Star: "Quiet Utility"** — calm, low-glare developer ergonomics modeled on refined desktop settings tools. Instead of a loud sequential wizard, `model-buddy ui` is a clean left-navigated workspace where developers inspect live harness quota pools, tune routing lanes and descriptions, compare quota policies and classifiers through progressive disclosure, test dispatches in an embedded terminal, and audit real `model-buddy pick` history in a full-width data table.

### Core Principles

- **Dual Calm Themes (`data-theme="light"` & `data-theme="dark"`):**
  - **Stone Light** uses warm, low-glare matte paper tones (`#eae7e0` canvas, `#f4f2ec` surface, `#221f1a` warm ink) paired with Cobalt Blue (`#2f5bc7`) accents.
  - **Soft Graphite Dark** uses gentle slate-graphite surfaces (`#181a1e` canvas, `#1f2228` surface, `#eef1f6` text) paired with soft periwinkle-blue (`#6c93ff`) accents.
  - Persists user selection in `localStorage` (`model-buddy-theme`), honoring `prefers-color-scheme` on first visit and defaulting to Stone Light.
- **Direct Left Navigation (No Wizard Chrome):** Permanent `244px` sticky left sidebar on desktop (`> 960px`) grouped into **Configure** (`Harnesses`, `Routing Lanes`, `Quota Policy`, `Classification`) and **Inspect & Test** (`Try It Out`, `Audit Log`). On mobile (`≤ 960px`), collapses into a compact `54px` sticky top bar and a smooth slide-out left drawer over a dimmed backdrop without pushing page content down.
- **Contextual Floating Save Bar:** No permanent save clutter. The floating save pill (`Discard` / `Save changes`) slides up only when unsaved config changes exist, while the sidebar footer displays a quiet status dot (`All changes saved` / `Unsaved changes`).
- **Progressive Disclosure:** Conceptual diagrams and comparison matrices (`Read how it works`, `Read how pacing works`, `Read how classification works`) stay collapsed by default until asked for, keeping each page immediately scannable.
- **Clean Inline SVGs:** Every icon uses crisp inline SVGs (`stroke-width: 1.6–1.8`, `viewBox="0 0 16 16"`), with zero Unicode icon glyphs where SVG icons belong.

---

## Color Tokens

Defined on `:root, [data-theme="light"]` and `[data-theme="dark"]` in [internal/ui/assets/app.css](internal/ui/assets/app.css):

| Role | CSS Variable | Stone Light (`light`) | Soft Graphite Dark (`dark`) |
|---|---|---|---|
| App Canvas | `--bg-app` | `#eae7e0` | `#181a1e` |
| Left Sidebar | `--bg-sidebar` | `#e1ddd4` | `#131519` |
| Card Surface | `--bg-surface` | `#f4f2ec` | `#1f2228` |
| Subtle Inset | `--bg-subtle` | `#e6e2d9` | `#1a1d22` |
| Hover Fill | `--bg-hover` | `#dcd7cc` | `#272b33` |
| Border | `--border` | `rgba(34, 29, 22, 0.095)` | `rgba(255, 255, 255, 0.075)` |
| Strong Border | `--border-strong` | `rgba(34, 29, 22, 0.16)` | `rgba(255, 255, 255, 0.14)` |
| Text Primary | `--text` | `#221f1a` | `#eef1f6` |
| Text Secondary | `--text-2` | `#544e46` | `#adb5c2` |
| Text Muted | `--text-3` | `#726b61` | `#7c8596` |
| Accent | `--accent` | `#2f5bc7` | `#6c93ff` |
| Accent Hover | `--accent-hover` | `#254cb0` | `#82a3ff` |
| Accent Foreground | `--accent-fg` | `#f5f7fc` | `#0d1322` |
| Accent Soft | `--accent-soft` | `rgba(47, 91, 199, 0.10)` | `rgba(108, 147, 255, 0.14)` |
| Accent Ring | `--accent-ring` | `rgba(47, 91, 199, 0.28)` | `rgba(108, 147, 255, 0.35)` |
| Status OK | `--ok` | `#1b7843` | `#4ade80` |
| Status Warn | `--warn` | `#a4560b` | `#fbbf24` |
| Status Danger | `--danger` | `#c53030` | `#f87171` |
| Harness: Claude Code | `--claude` | `#b26e22` | `#e2a452` |
| Harness: Antigravity | `--agy` | `#2c60cf` | `#6ba6ff` |
| Harness: 3rd-Party / Codex / Custom | `--pool3` | `#6c43c2` | `#b08cff` |
| Meter Track | `--bar-track` | `#d7d2c7` | `#2b303a` |
| Code Well | `--code-bg` | `#e2dfd7` | `#14161a` |
| Embedded Terminal BG | `--term-bg` | `#17191d` | `#111317` |

---

## Kit A Robot Owl

Use the bordered head tile on the sidebar (30px) and mobile bar (24px). Both share the inline `#robot-owl` symbol and follow the app's `data-theme`. The [favicon](internal/ui/assets/favicon.svg) follows the browser's `prefers-color-scheme` and enlarges the eyes and beak at 16px.

[docs/assets/](docs/assets/) contains matched light and dark SVGs. Use `logo-icon` for the standalone tile, `logo-full` for the perched owl and `logo-lockup` for the horizontal README and webpage header. Keep the full illustration and lockup transparent. Only the top routing lane takes the theme accent.

---

## Typography

- **UI Sans:** `'Inter', -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif` (offline-safe fallback). Base `14px`, `line-height: 1.55`. Page headings `23px` (`font-weight: 600`, `-0.025em`).
- **Monospace (`.mono`):** `'JetBrains Mono', ui-monospace, SFMono-Regular, Menlo, monospace` strictly for CLI commands, terminal output, audit entry IDs, reservation IDs, and JSON/YAML payloads.
- **Tabular Numerals (`.num` / `.mono`):** `font-variant-numeric: tabular-nums` applied to percentages, reset countdowns, badge counts, latencies, and timestamps.

---

## Layout & Page Architecture

- **Shell (`.app-shell`):** `grid-template-columns: 244px minmax(0, 1fr)` on desktop (`> 960px`); single column with `54px` sticky `.mobile-bar` and fixed slide-out `.sidebar` drawer (`transform: translateX(-104%)` → `0`) over `.nav-backdrop` on `≤ 960px`.
- **Page Widths:** Settings pages (`Harnesses`, `Routing Lanes`, `Quota Policy`, `Classification`, `Try It Out`) use `max-width: 1080px`; **Audit Log** (`.page.page-wide`) expands to **full fluid viewport width**.

### Page-by-Page Patterns

1. **Harnesses (`#page-harnesses`):**
   - 2-column grid (`.grid-2`) of `.harness-card` cards plus a header `Refresh all` button and per-card icon-only Refresh button (spinning while active) + enable/disable soft toggle.
   - Rounded `.pool-item` sub-blocks with progress bar, weekly elapsed pace tick (`.meter-pace`), `% used · resets in X.Xd`, and `5h burst X%` (+ in-flight count when `> 0`).
   - **Bottom-anchored footer (`.harness-bottom` with `margin-top: auto`):** Wraps the collapsible `.models-drawer` above `.harness-footer` so `N models discovered ▾` and telemetry status/actions (`Set up telemetry`, `Listening for live telemetry...` with `3s` polling, `Telemetry active` + `Uninstall shim`, or `Built-in telemetry`) always align cleanly at the bottom of every card regardless of pool count.
2. **Routing Lanes (`#page-lanes`):**
   - Progressive disclosure `Read how it works` link revealing a 3-stage connected visual flow diagram (`1 · Input` → `2 · Classify` → `3 · Pace & Pick` with `#1`–`#3` fallback ladder).
   - Unified Master / Detail `.card.lanes-split` (`264px` master list left, detail pane right).
   - Master list displays lane name, `Fallback` badge on `default_lane`, primary model preview (`Model → +N`), tag/choice counts, and inline `+ Add custom lane` form (never `window.prompt()`).
   - Detail pane supports editing `lane.name`, **`lane.description` (`<textarea>`)**, classification tag chips (`Enter` to add, SVG `x` to remove), and vertical drag-and-drop + keyboard `↑`/`↓`/remove cascading fallback rows (`Harness → Model → Effort`).
3. **Quota Policy (`#page-policy`):**
   - Progressive disclosure `Read how pacing works` comparison table (highlighting the active policy column) + 4 always-on safeguard tiles.
   - 3 stacked radio cards (`Spread Load`, `Smart Pace` *(Recommended)*, `Quality First`) with filled checkmark radio circle, solid `Selected` pill, highlighted tint/border, and vertically aligned `0% → 100%` visual zone bars.
4. **Classification (`#page-classification`):**
   - Shares Quota Policy's stacked radio-card structure (`Fast Rules`, `System One`, `Harness LLM`) + progressive disclosure `Read how classification works` comparison matrix.
   - Integrated `.cls-drawer` directly beneath the selected card's trigger button (never nested `<button>` inside `<button>`): synced lane tag index for Fast Rules; live 3-model System One catalog (`kev`, `openjev`, `jev-api`) wired to `/api/system-one*` for System One; fast model `<select>` for Harness LLM.
5. **Try It Out (`#page-simulator`):**
   - 2-column setup (`.sim-setup-grid`): left task prompt composer + sample chips + primary **Go** button (`⌘↵` / `Ctrl+Enter`); right quota conditions card with scenario presets, Critical toggle, and pool sliders.
   - Clicking **Go** invokes real `POST /api/simulate` (never writing `audit.jsonl` or `inflight.json`), opens the dark `.terminal-shell` inside the page, and streams the real decision trace (`[quota]`, `[classify]`, `[evaluate]` `SKIP`/`PICK`/standby, `[warn]`, dispatch command, syntax-highlighted CLI JSON, and collapsible `config.yaml` preview) with `Re-run`, `Copy cmd`, `Clear`, and `Close` controls.
6. **Audit Log (`#page-audit`, `.page-wide`):**
   - Full viewport width with header `Refresh` + inline two-step `Clear log` confirmation (never `window.confirm()`).
   - Filter toolbar: debounced search (`q`), Lane `<select>`, Harness `<select>`, and live entry count.
   - Clean pill-free 6-column data table (`Prompt / Command`, `Model & Reasoning` with color-coded SVG harness badge + reasoning effort dot, `Lane`, `Classification` with color-coded dot + matched tags/fallback sub-label, `Decision`, and right-aligned `Time` + `duration_ms`).
   - Clicking any row highlights it with a soft accent left bar and slides open the sticky `396px` **Push-Over Right Inspector** (`.audit-inspector`), automatically hiding the `Decision` column so remaining columns stay spacious. Closes on `✕` or `Esc`.

---

## Guardrails

- **Do** preserve both Stone Light (`data-theme="light"`) and Soft Graphite Dark (`data-theme="dark"`) token sets and persist theme choice in `localStorage`.
- **Do** keep `.harness-bottom { margin-top: auto; }` so Harness card model disclosures and telemetry controls always stay bottom-aligned.
- **Do** use clean inline SVGs (`stroke-width: 1.6–1.8`), accessible focus-visible outlines, keyboard fallbacks alongside drag-and-drop, and inline forms/confirmations (never `window.prompt()` or `window.confirm()`).
- **Do** keep `POST /api/simulate` strictly side-effect-free (no writes to `inflight.json` or `audit.jsonl`) and wire all UI state directly to the Go HTTP API.
- **Don't** reintroduce sequential wizard chrome (`01–06` step rail or `Back / Next` footer), nested buttons inside buttons, or hardcoded mock data.
